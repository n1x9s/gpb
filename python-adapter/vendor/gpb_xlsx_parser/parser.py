import datetime as dt
import hashlib
import io
import json
import posixpath
import re
import warnings
import zipfile
from pathlib import Path
from xml.etree import ElementTree as ET

import openpyxl
from openpyxl.utils.cell import range_boundaries

DEFAULT_CONFIG = Path(__file__).resolve().parent / 'config.json'

class ParserError(Exception):
    def __init__(self, code, message):
        super().__init__(message)
        self.code = code

def clean(v):
    if isinstance(v, (dt.datetime, dt.date, dt.time)):
        return v.isoformat()
    if isinstance(v, dt.timedelta):
        return str(v)
    return v

def norm(s):
    return re.sub(r'\s+', ' ', str(s).casefold().replace('ё','е')).strip()

def configuration(path):
    try:
        cfg=json.loads(Path(path or DEFAULT_CONFIG).read_text(encoding='utf-8'))
        lim=cfg['limits']; params=cfg['parameters']; profiles=cfg['profiles']
        for k in ('file_bytes','archive_bytes','entry_bytes','entries','compression_ratio','sheets','rows','columns','cells'):
            if not isinstance(lim[k],(int,float)) or lim[k] <= 0: raise ValueError()
        for p in params.values():
            if p['type'] not in ('number','text') or not p['synonyms'] or not all(isinstance(s,str) and s.strip() for s in p['synonyms']): raise ValueError()
        if any(k not in params for keys in profiles.values() for k in keys): raise ValueError()
        return cfg
    except (OSError,ValueError,TypeError,KeyError,json.JSONDecodeError) as e:
        raise ParserError('invalid_config','Invalid configuration') from e

def preflight(data, limits):
    if not data: raise ParserError('empty_file','File is empty')
    if len(data)>limits['file_bytes']: raise ParserError('limit_file','File size limit exceeded')
    if data.startswith(bytes.fromhex('d0cf11e0a1b11ae1')):
        raise ParserError('encrypted_or_unsupported','OLE/encrypted or unsupported file; password decryption is not supported')
    try:
        with zipfile.ZipFile(io.BytesIO(data)) as z:
            infos=z.infolist()
            if len(infos)>limits['entries']: raise ParserError('limit_entries','Archive entry limit exceeded')
            if sum(i.file_size for i in infos)>limits['archive_bytes']: raise ParserError('limit_archive','Uncompressed archive limit exceeded')
            for i in infos:
                if i.flag_bits & 1: raise ParserError('encrypted','Encrypted ZIP entry is not supported')
                if i.file_size>limits['entry_bytes']: raise ParserError('limit_entry','Archive entry size limit exceeded')
                if i.file_size and i.file_size/max(i.compress_size,1)>limits['compression_ratio']: raise ParserError('limit_ratio','Archive compression ratio limit exceeded')
            names=z.namelist()
            if len(names)!=len(set(names)): raise ParserError('invalid_archive','Duplicate archive entries')
            if '[Content_Types].xml' not in names or 'xl/workbook.xml' not in names: raise ParserError('unsupported','Not an XLSX workbook')
            types=z.read('[Content_Types].xml').lower()
            if b'macroenabled' in types or any('vbaproject' in n.lower() for n in names): raise ParserError('unsupported','Macro-enabled files are not supported')
            # Reject non-standard worksheet relationship targets rather than allowing
            # load_workbook to consume a sheet that preflight did not inspect.
            try:
                root=ET.fromstring(z.read('xl/workbook.xml'))
                rels=ET.fromstring(z.read('xl/_rels/workbook.xml.rels'))
                relationships={}
                for rel in rels:
                    rid=rel.get('Id')
                    if not rid or rid in relationships: raise ParserError('invalid_workbook','Invalid workbook relationships')
                    relationships[rid]=rel
                workbook_sheets=root.findall('.//{*}sheets/{*}sheet')
                if len(workbook_sheets)>limits['sheets']: raise ParserError('limit_sheets','Sheet limit exceeded')
                sheet_names=[]
                for sheet in workbook_sheets:
                    rid=sheet.get('{http://schemas.openxmlformats.org/officeDocument/2006/relationships}id')
                    rel=relationships.get(rid)
                    if rel is None or rel.get('TargetMode')=='External' or not rel.get('Type','').endswith('/worksheet'):
                        raise ParserError('unsupported_sheet_relationship','Unsupported workbook sheet relationship')
                    target=rel.get('Target','')
                    if not (re.fullmatch(r'worksheets/sheet[0-9]+\.xml',target) or re.fullmatch(r'/xl/worksheets/sheet[0-9]+\.xml',target)):
                        raise ParserError('unsupported_sheet_relationship','Unsupported worksheet target path')
                    name=posixpath.normpath(target.lstrip('/') if target.startswith('/') else posixpath.join('xl',target))
                    if name not in names or name in sheet_names: raise ParserError('invalid_workbook','Missing or duplicate worksheet target')
                    sheet_names.append(name)
            except (KeyError,ET.ParseError) as e: raise ParserError('invalid_workbook','Invalid workbook relationships') from e
            count=0; merged_area=0
            try:
                for name in sheet_names:
                    with z.open(name) as stream:
                        for event,elem in ET.iterparse(stream,events=('end',)):
                            tag=elem.tag.rsplit('}',1)[-1]
                            if tag=='c':
                                count+=1
                                if count>limits['cells']: raise ParserError('limit_cells','Worksheet XML cell limit exceeded')
                                coord=elem.get('r','')
                                from openpyxl.utils.cell import coordinate_from_string, column_index_from_string
                                try:
                                    col,row=coordinate_from_string(coord)
                                    if row>limits['rows'] or column_index_from_string(col)>limits['columns']: raise ParserError('limit_range','Sheet range limit exceeded')
                                except ValueError: raise ParserError('invalid_workbook','Invalid cell coordinate')
                            elif tag=='dimension':
                                try:
                                    box=range_boundaries(elem.get('ref','A1'))
                                    if box[2] and box[2]>limits['columns'] or box[3] and box[3]>limits['rows']: raise ParserError('limit_range','Sheet range limit exceeded')
                                except ValueError: raise ParserError('invalid_workbook','Invalid sheet dimension')
                            elif tag=='mergeCell':
                                ref=elem.get('ref','')
                                if not re.fullmatch(r'\$?[A-Z]{1,3}\$?[1-9][0-9]*(?::\$?[A-Z]{1,3}\$?[1-9][0-9]*)?',ref):
                                    raise ParserError('invalid_workbook','Invalid merged range')
                                try:
                                    left,top,right,bottom=range_boundaries(ref)
                                    if right<left or bottom<top or left<1 or top<1: raise ValueError()
                                    if right>min(limits['columns'],16384) or bottom>min(limits['rows'],1048576): raise ParserError('limit_range','Merged range limit exceeded')
                                    # Sum all range areas (including overlaps), an upper bound on
                                    # expansion work and allocated merged-cell objects.
                                    merged_area+=(right-left+1)*(bottom-top+1)
                                    if merged_area>limits['cells']: raise ParserError('limit_cells','Merged range area limit exceeded')
                                except ValueError as e: raise ParserError('invalid_workbook','Invalid merged range') from e
                            if count+merged_area>limits['cells']: raise ParserError('limit_cells','Combined cells and merged range area limit exceeded')
                            elem.clear()
            except ET.ParseError as e: raise ParserError('invalid_workbook','Invalid worksheet XML') from e
            return names
    except zipfile.BadZipFile as e: raise ParserError('invalid_archive','Invalid or damaged ZIP archive') from e

def unknown_currency_scale(value):
    """Detect an explicitly or ambiguously scaled currency without converting it."""
    text=re.sub(r'(?i)(?<!\w)T\s*[+-]\s*\d+(?!\w)',lambda m:' '*len(m.group(0)),str(value))
    currency=r'(?:рубл(?:ь|я|и|ей|ю|е|ям|ями|ях)(?!\w)|руб\.?(?!\w)|у\.\s*е\.|ден\.\s*ед\.)'
    # Conservative: a numeric factor immediately preceding currency is unknown,
    # unless the surrounding words explicitly state that it is an amount.
    number=r'(?:\d[\d\s\u00a0\u202f.,]*(?:[eE][+\-]?\d+)?|10\s*\^\s*\d+)'
    for match in re.finditer(r'(?i)('+number+r')\s*[-–—]?\s*(?:[а-яёa-z]+\.?\s+){0,2}'+currency,text):
        prefix=text[:match.start()]
        if re.search(r'(?i)(?:сумма|цена|стоимость|расходы|затраты)\s*(?:составляет|составили|равна|равны|=|:)\s*$',prefix):
            continue
        return True
    # Explicit multipliers such as ×1000 or 10^3 near a currency, even when
    # intervening scale notation makes exact interpretation uncertain.
    return bool(re.search(r'(?i)(?:масштаб|множитель|коэффициент)\s*[:=]?\s*'+number+r'\s*'+currency,text))

def unit_from(s):
    # Units remain labels, never currency conversions.
    if unknown_currency_scale(s): return None
    # Keep recognized scales attached to the currency; no implicit conversion.
    m=re.search(r'(?i)((?:(?:тыс\.?|млн\.?|млрд\.?|трлн\.?|тысяч(?:а|и|у|е|ей|ам|ами|ах)?|миллион(?:а|ы|ов|у|е|ам|ами|ах)?|миллиард(?:а|ы|ов|у|е|ам|ами|ах)?|триллион(?:а|ы|ов|у|е|ам|ами|ах)?)\s*)?(?:условных\s*)?(?:ден\.\s*ед\.|у\.\s*е\.|рубл(?:ь|я|и|ей|ю|е|ям|ями|ях)(?!\w)|руб\.?(?!\w))|шт\./год|минут(?:а|ы)?|мин\b|час\./шт\.|час(?:ов|ы)?\.?(?!\w)|(?<!\w)ч\.?(?!\w)|чел\b|%)',str(s))
    if not m: return None
    # Do not silently drop an additional multiplier immediately before the match.
    prefix=str(s)[:m.start()]
    if re.search(r'(?i)\b(?:десят(?:ки|ков|ках|ками)|сот(?:ни|ен|нях|нями)|половина|полтора)\s*$',prefix): return None
    # An unrecognized or interrupted scale immediately before a bare currency
    # must not be discarded. Leave such text unresolved instead.
    if re.match(r'(?i)(?:руб|у\.\s*е\.|ден\.\s*ед\.)',m.group(0)) and re.search(r'(?i)\b(?:тысяч|миллион|миллиард|триллион|тыс|млн|млрд|трлн)[\w.]*\s+(?:[\w]+\s+){0,2}$',prefix): return None
    return m.group(0)

def period_mentions(s):
    # Distinct explicit periods remain ambiguous; do not choose one from a range.
    pattern=r'(?i)(?:\b[1-4]Q\s*T\b|(?<!\w)T(?:\s*[+-]\s*\d+)?(?!\w)|(?<![\w\d])(?:19|20|21)\d{2}(?![\w\d]))'
    values=[];seen=set()
    for match in re.finditer(pattern,str(s)):
        value=match.group(0);key=re.sub(r'\s+','',value).casefold()
        if key not in seen:values.append(value);seen.add(key)
    return values

def period_from(s):
    values=period_mentions(s)
    return values[0] if len(values)==1 else None

def numeric_text_candidate(value):
    """Keep plausible text values as unparsed alternatives, never coerce them."""
    if not isinstance(value,str): return False
    value=value.strip()
    if not value: return False
    if value.casefold() in ('нет данных','н/д','н.д.','неизвестно','n/a','na','-','—'): return True
    return bool(re.fullmatch(r"[+\-−]?\s*[\d\s\u00a0\u202f.,]+\s*(?:%|у\.\s*е\.|руб\.?)?",value,re.IGNORECASE))

def unusable_reason(fact, value, usable):
    if usable: return None
    if fact['formula'] and (value is None or fact['cached_type']=='e'): return 'missing_or_error_cache'
    if fact['type']=='e': return 'excel_error'
    if isinstance(value,bool): return 'boolean_not_numeric'
    if fact['type']=='d': return 'date_not_numeric'
    if isinstance(value,str): return 'text_value_not_parsed'
    return 'unsupported_value_type'

def header_period(f):
    value=f['value']
    if isinstance(value,(int,float)) and not isinstance(value,bool) and 1900<=value<=2200 and int(value)==value: return str(int(value))
    if isinstance(value,str):
        value=value.strip()
        if re.fullmatch(r'(?:19|20|21)\d{2}',value): return value
        return period_from(value)
    return None

def raw_numeric_values(data):
    """Read raw numeric OOXML values for date provenance, following workbook relationships."""
    result={}
    try:
        with zipfile.ZipFile(io.BytesIO(data)) as z:
            wb=ET.fromstring(z.read('xl/workbook.xml'))
            rel=ET.fromstring(z.read('xl/_rels/workbook.xml.rels'))
            targets={r.get('Id'):r.get('Target') for r in rel if r.get('TargetMode')!='External'}
            for sheet in wb.findall('.//{*}sheets/{*}sheet'):
                rid=sheet.get('{http://schemas.openxmlformats.org/officeDocument/2006/relationships}id')
                target=targets.get(rid,'')
                name=posixpath.normpath(target.lstrip('/') if target.startswith('/') else posixpath.join('xl',target))
                if not name.startswith('xl/worksheets/') or name not in z.namelist(): continue
                values={}
                with z.open(name) as stream:
                    for event,elem in ET.iterparse(stream,events=('end',)):
                        if elem.tag.rsplit('}',1)[-1]=='c':
                            value=elem.find('{*}v')
                            if value is not None and value.text is not None and elem.get('t','n') in ('n','d'):
                                values[elem.get('r')]=value.text
                            elem.clear()
                result[sheet.get('name')]=values
    except (KeyError,ET.ParseError,ValueError):
        # The primary reader reports malformed workbook errors. Missing raw provenance is explicit as null.
        pass
    return result

def parse(path, profile=None, config_path=None, task_id=None, version_id=None, scope_sheet=None, scope_range=None, context=None):
    # Hash only completely read bytes. Attach provenance to failures after the read.
    cfg=configuration(config_path)
    try:
        with open(path,'rb') as f: data=f.read(int(cfg['limits']['file_bytes'])+1)
    except OSError as e: raise ParserError('file_access','Cannot read input file') from e
    digest=hashlib.sha256(data).hexdigest() if len(data)<=cfg['limits']['file_bytes'] else None
    try:
        return _parse(data, cfg, profile, task_id, version_id, scope_sheet, scope_range, context)
    except ParserError as e:
        e.source_sha256=digest
        raise

def _parse(data, cfg, profile, task_id, version_id, scope_sheet, scope_range, context):
    lim=cfg['limits']
    if profile not in (None,'auto') and profile not in cfg['profiles']: raise ParserError('invalid_profile','Unknown profile')
    if scope_range and not scope_sheet: raise ParserError('invalid_scope','Range requires a sheet')
    names=preflight(data,lim); digest=hashlib.sha256(data).hexdigest()
    warning=[]
    with warnings.catch_warnings(record=True) as caught:
        warnings.simplefilter('always')
        try:
            wb=openpyxl.load_workbook(io.BytesIO(data),data_only=False,keep_links=False)
            cached=openpyxl.load_workbook(io.BytesIO(data),data_only=True,keep_links=False)
        except Exception as e: raise ParserError('invalid_workbook','Workbook could not be opened') from e
    if caught: warning.append('Workbook reader reported unsupported features; content may be incomplete.')
    if len(wb.worksheets)>lim['sheets']: raise ParserError('limit_sheets','Sheet limit exceeded')
    if scope_sheet and scope_sheet not in wb.sheetnames: raise ParserError('invalid_scope','Scope sheet not found')
    bounds=None
    if scope_range:
        try:
            bounds=range_boundaries(scope_range)
            if any(x is None for x in bounds): raise ValueError()
        except (ValueError,TypeError): raise ParserError('invalid_scope','Invalid cell range')
    limitations=['Formula cache is supplied by the file and may be stale; formulas are not recalculated.', 'Candidates are heuristic, not verified business facts; blocks and initiative membership may be unknown.', 'No OCR, interpretation of drawings, charts, embedded objects, external resources or macros.', 'Units and periods are extracted only from local labels/headers; unresolved or conflicting context requires review.', 'Shared formulas may be expanded by the reader; external and cross-sheet reference detection is heuristic.']
    flags=[]
    for prefix,label in [('xl/drawings/','drawings'),('xl/media/','images'),('xl/charts/','charts'),('xl/embeddings/','embedded objects'),('xl/externalLinks/','external links'),('xl/pivotTables/','pivot tables')]:
        if not any(n.startswith(prefix) for n in names): continue
        if label=='drawings':
            # Excel may include empty drawing containers. Ignore only when every
            # drawing is well-formed and empty and no drawing relationship exists.
            parts=[n for n in names if re.fullmatch(r'xl/drawings/drawing[0-9]+\.xml',n)]
            try:
                with zipfile.ZipFile(io.BytesIO(data)) as z:
                    if parts and not any(n.startswith('xl/drawings/_rels/') for n in names) and all(len(ET.fromstring(z.read(n)))==0 for n in parts): continue
            except (KeyError,ET.ParseError,zipfile.BadZipFile): pass
        flags.append(label)
    if flags: warning.append('Unsupported or partial content detected: '+', '.join(flags)+'.')
    if wb.security and (wb.security.lockStructure or wb.security.lockWindows): warning.append('Workbook structure protection is enabled; accessible data were read.')
    raw_serials=raw_numeric_values(data)
    out_sheets=[]; all_candidates=[]; total=0
    for idx,ws in enumerate(wb.worksheets,1):
        if ws.max_row>lim['rows'] or ws.max_column>lim['columns']: raise ParserError('limit_range','Sheet range limit exceeded')
        if ws.sheet_state!='visible': warning.append('Hidden sheet detected: '+ws.title)
        if ws.protection.sheet: warning.append('Sheet protection is enabled: '+ws.title)
        if any(d.hidden for d in ws.row_dimensions.values()) or any(d.hidden for d in ws.column_dimensions.values()): warning.append('Hidden rows or columns detected: '+ws.title)
        merges=list(ws.merged_cells.ranges); facts=[]; cells={}
        for cell in sorted(ws._cells.values(),key=lambda c:(c.row,c.column)):
            if cell.value is None: continue
            total+=1
            if total>lim['cells']: raise ParserError('limit_cells','Content cell limit exceeded')
            cv=cached[ws.title][cell.coordinate]; formula=None; extra=None
            if cell.data_type=='f':
                formula=cell.value if isinstance(cell.value,str) else getattr(cell.value,'text',str(cell.value))
                if not isinstance(cell.value,str): extra={'kind':type(cell.value).__name__,'ref':getattr(cell.value,'ref',None)}
            val=None if formula else clean(cell.value)
            cache=clean(cv.value) if formula else None
            fact={'coordinate':cell.coordinate,'row':cell.row,'column':cell.column,'type':cell.data_type,'value':val,'number_format':cell.number_format,'formula':formula,'formula_metadata':extra,'cached_value':cache,'cached_type':cv.data_type if formula and cv.value is not None else None,'merged_range':next((str(m) for m in merges if cell.coordinate in m),None),'hidden_row':bool(ws.row_dimensions[cell.row].hidden),'hidden_column':bool(ws.column_dimensions[cell.column_letter].hidden)}
            if cell.data_type=='d' or (formula and cv.data_type=='d'):
                fact['date_source']={'serial':raw_serials.get(ws.title,{}).get(cell.coordinate),'epoch':wb.epoch.date().isoformat(),'note':'Raw OOXML numeric value; normalized value is interpreted by openpyxl.'}
            if formula:
                fact['references']={'external':bool(re.search(r'\[[^]]+\]',formula)), 'cross_sheet':bool(re.search(r"(?:'[^']+'|[\w.]+)!",formula))}
                if cache is None: warning.append('Formula cache missing: '+ws.title+'!'+cell.coordinate)
                if cv.data_type=='e': warning.append('Formula cache contains an Excel error: '+ws.title+'!'+cell.coordinate)
            facts.append(fact); cells[(cell.row,cell.column)]=fact
        out_sheets.append({'index':idx,'name':ws.title,'visibility':ws.sheet_state,'protected':bool(ws.protection.sheet),'merged_ranges':[str(m) for m in merges],'cells':facts})
        if scope_sheet and ws.title!=scope_sheet: continue
        def in_scope(f):
            return not bounds or (bounds[0]<=f['column']<=bounds[2] and bounds[1]<=f['row']<=bounds[3])
        local=[f for f in facts if in_scope(f)]
        by_coordinate={f['coordinate']:f for f in facts}
        def period_header(row,col,label_col):
            # Walk upward through a contiguous numeric table column only.
            for previous in range(row-1,max(0,row-101),-1):
                f=cells.get((previous,col))
                if not f: return None
                # A non-period text in the row-label column makes this a data row,
                # even if a measured value happens to resemble a calendar year.
                left=cells.get((previous,label_col))
                left_text=norm(left['value']) if left and isinstance(left['value'],str) and not left['formula'] else ''
                is_data_row=bool(left_text and not re.fullmatch(r'(?:год|период|годы|периоды|показатель|показатели|статья|наименование|year|period|metric)',left_text))
                found=header_period(f)
                if found and not is_data_row: return (found,f['coordinate'])
                value=f['cached_value'] if f['formula'] else f['value']
                if not isinstance(value,(int,float)) or isinstance(value,bool): return None
            return None
        for lab in local:
            if lab['type'] not in ('s','inlineStr') or not isinstance(lab['value'],str): continue
            for key,definition in cfg['parameters'].items():
                matches=[s for s in definition['synonyms'] if norm(s) in norm(lab['value'])]
                if not matches: continue
                if key=='exposure' and re.match(r'(?i)^\s*если\b',lab['value']):
                    # A conditional line beneath an explicit cost-result heading
                    # describes the result scenario, not the input customer base.
                    for prev in range(lab['row']-1,max(0,lab['row']-6),-1):
                        prior=cells.get((prev,lab['column']));text=prior.get('value') if prior else None
                        if not isinstance(text,str):break
                        if re.match(r'(?i)^\s*если\b',text):continue
                        if re.search(r'(?i)оценк[а-яё]*\s+предотвраща[а-яё]*\s+издерж',text):matches=[]
                        break
                    if not matches:continue
                # Expand a merged label's right boundary but retain its anchor as evidence.
                edge=lab['column']
                if lab['merged_range']:
                    _,_,edge,_=range_boundaries(lab['merged_range'])
                possible=[]
                for dr,dc,rule in [(0,1,'right'),(0,-1,'left'),(1,0,'below'),(0,2,'right_after_unit')]:
                    row=lab['row']+dr; col=(edge+1 if rule=='right' else edge+2 if rule=='right_after_unit' else lab['column']+dc)
                    if rule=='right_after_unit':
                        between=cells.get((row,edge+1))
                        if not between or between['type']!='s' or not unit_from(between['value']): continue
                    v=cells.get((row,col))
                    if not v or not in_scope(v): continue
                    value=v['cached_value'] if v['formula'] else v['value']
                    if definition['type']=='number' and not (isinstance(value,(int,float)) and not isinstance(value,bool)) and not v['formula'] and not numeric_text_candidate(value) and not period_header(row,col,lab['column']): continue
                    if definition['type']=='text' and not isinstance(value,str) and not v['formula']: continue
                    if v['type']=='e' and not period_header(row,col,lab['column']): continue
                    usable=value is not None and v['type']!='e' and v['cached_type']!='e' and (definition['type']!='number' or (isinstance(value,(int,float)) and not isinstance(value,bool)))
                    u=unit_from(lab['value']); p=period_from(lab['value'])
                    if not u and rule=='right_after_unit': u=unit_from(between['value'])
                    # Local side unit and column heading are retained only when explicitly recognizable.
                    adjacent=cells.get((v['row'],v['column']+1)); header=cells.get((v['row']-1,v['column']))
                    if not u and adjacent and adjacent['type']=='s': u=unit_from(adjacent['value'])
                    if not p:
                        header_result=period_header(v['row'],v['column'],lab['column'])
                        p=header_result[0] if header_result else None
                    possible.append({'parameter':key,'sheet':ws.title,'label_coordinate':lab['coordinate'],'label':lab['value'],'value_coordinate':v['coordinate'],'value':v['value'],'formula':v['formula'],'cached_value':v['cached_value'],'cached_type':v['cached_type'],'usable':usable,'unusable_reason':unusable_reason(v,value,usable),'unit':u,'period':p,'rule':rule,'matched_synonym':max(matches,key=len),'confidence':'candidate','initiative':None,'block':'unresolved','context_status':'requires_review','alternatives':[]})
                # Retain contiguous numeric alternatives regardless of header coverage.
                first_right=next((x for x in possible if x['rule']=='right'),None)
                if first_right:
                    for col in range(edge+2,edge+102):
                        v=cells.get((lab['row'],col))
                        if not v or not in_scope(v): break
                        val=v['cached_value'] if v['formula'] else v['value']
                        heading=period_header(lab['row'],col,lab['column'])
                        if not (isinstance(val,(int,float)) and not isinstance(val,bool)) and not v['formula'] and not numeric_text_candidate(val) and not heading: break
                        usable=isinstance(val,(int,float)) and not isinstance(val,bool) and v['type']!='e' and v['cached_type']!='e'
                        candidate=dict(first_right,value_coordinate=v['coordinate'],value=v['value'],formula=v['formula'],cached_value=v['cached_value'],cached_type=v['cached_type'],usable=usable,unusable_reason=unusable_reason(v,val,usable),period=heading[0] if heading else None,rule='period_column' if heading else 'adjacent_unresolved')
                        possible.append(candidate)
                # Continue a numeric column below an explicit matching header, stopping at a gap.
                first=cells.get((lab['row']+1,lab['column']))
                if first and (isinstance(first['value'],(int,float)) or first['formula'] or numeric_text_candidate(first['value'])):
                    for row in range(lab['row']+2,lab['row']+101):
                        v=cells.get((row,lab['column']))
                        if not v or not in_scope(v): break
                        val=v['cached_value'] if v['formula'] else v['value']
                        if not (isinstance(val,(int,float)) and not isinstance(val,bool)) and not v['formula'] and not numeric_text_candidate(val): break
                        usable=isinstance(val,(int,float)) and not isinstance(val,bool) and v['cached_type']!='e'
                        possible.append({'parameter':key,'sheet':ws.title,'label_coordinate':lab['coordinate'],'label':lab['value'],'value_coordinate':v['coordinate'],'value':v['value'],'formula':v['formula'],'cached_value':v['cached_value'],'cached_type':v['cached_type'],'usable':usable,'unusable_reason':None if usable else ('text_value_not_parsed' if numeric_text_candidate(val) else 'missing_or_error_cache'),'unit':unit_from(lab['value']),'period':period_from(lab['value']),'rule':'column_header','matched_synonym':max(matches,key=len),'confidence':'candidate','initiative':None,'block':'unresolved','context_status':'requires_review','alternatives':[]})
                for candidate in possible:
                    target=by_coordinate.get(candidate['value_coordinate'])
                    label_periods=period_mentions(lab['value'])
                    heading=period_header(target['row'],target['column'],lab['column']) if target and target['row']==lab['row'] else None
                    sources=[]
                    sources.extend({'source':'label','coordinate':lab['coordinate'],'period':value} for value in label_periods)
                    if heading: sources.append({'source':'column_header','coordinate':heading[1],'period':heading[0]})
                    distinct={re.sub(r'\s+','',x['period']).casefold() for x in sources}
                    if not candidate.get('unit') and unknown_currency_scale(lab['value']):
                        candidate['unit_unresolved_reason']='possible_numeric_scale'
                    candidate['period_sources']=sources
                    candidate['period_conflict']=len(distinct)>1
                    if candidate['period_conflict']: candidate['period']=None
                    elif sources: candidate['period']=sources[0]['period']
                    candidate['alternatives']=[v['value_coordinate'] for v in possible if v is not candidate]
                    all_candidates.append(candidate)
    if not total: warning.append('Workbook contains no nonempty cells.')
    keys=cfg['profiles'][profile] if profile not in (None,'auto') else list(cfg['parameters'])
    checks=[]
    for key in keys:
        cs=[c for c in all_candidates if c['parameter']==key]; usable=[c for c in cs if c['usable']]
        # Workbook-wide candidates cannot establish initiative membership.
        if not cs: status='not_found'; reason='No candidate found in selected search scope; absence in the document is not established.'
        elif not usable: status='unavailable'; reason='Candidates have no usable value or formula cache.'
        elif any(c['period_conflict'] for c in cs): status='ambiguous'; reason='Conflicting periods in label and column header; review both sources.'
        elif len(cs)>1 or not (scope_sheet and scope_range): status='ambiguous'; reason='Multiple candidates or no explicit bounded area; initiative membership and context require review.'
        else: status='found'; reason='One usable candidate in the caller-selected area; interpretation requires review.'
        checks.append({'parameter':key,'status':status,'reason':reason,'scope':{'sheet':scope_sheet,'range':scope_range},'candidates':cs,'clarification':'Verify label, value, units, period, and initiative.'})
    return {'schema_version':'1.0','parser_version':'0.1.0','task_id':task_id,'version_id':version_id,'source_sha256':digest,'processing_status':'completed','warnings':sorted(set(warning)),'limitations':limitations,'unsupported_detected':flags,'profile':profile or 'auto','profile_assessment':'not_assessed' if profile in (None,'auto') else 'parameter_checks_only','context':context,'scope':{'sheet':scope_sheet,'range':scope_range},'sheets':out_sheets,'candidates':all_candidates,'checks':checks}
