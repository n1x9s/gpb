"""Conservative document-sufficiency gate; it does not assess finances."""
import copy
import json
import math
import re
from openpyxl.utils.cell import range_boundaries, coordinate_from_string, column_index_from_string, get_column_letter
from .precheck import _text, _confirmed, _extraction_failure, load_rules, _in_area, _id
from .parser import numeric_text_candidate

POLICY='document-sufficiency-2026-12-15-v3'

# The input gate recognises coherent series, not the validity of a claim.
# A labelled calculation may measure capacity, risk or priority without any
# revenue line. Keep each value as evidence, never turn it into a PnL amount.
_metric = re.compile(
    r'\b(?:эффект\w*|результат\w*|расход\w*|затрат\w*|стоимост\w*|'
    r'время|длительност\w*|трудо\w*|объ[её]м\w*|численност\w*|'
    r'высвобожд\w*|автоматизац\w*|поток\w*|выплат\w*|окупаемост\w*|'
    r'дол[яи]|конверси\w*|охват\w*|уверенност\w*|доход\w*|'
    r'ненайм|сокращен\w*|значимост\w*|порог\w*|горизонт\w*|изменени\w*|'
    r'точност\w*|ошиб\w*|качеств\w*|скорост\w*|nps|ставк\w*|срок\w*|'
    r'размещени\w*|ликвидност\w*|резерв\w*|капитал\w*|фондировани\w*|риск\w*|'
    r'impact|roi(?:_rices)?|rices|npv|cltv|cf|pnl)\b', re.I)
_result = re.compile(
    r'\b(?:эффект\w*|высвобожд\w*|окупаемост\w*|стоимост\w*\s+обработк\w*|'
    r'(?:накоп\w*|распредел\w*|консолид\w*|итогов\w*|суммарн\w*)\s+(?:затрат\w*|расход\w*)|'
    r'точност\w*|nps|дол[яи]\s+ошиб\w*|доход\w*\s+(?:от\s+)?размещени\w*|'
    r'(?:изменени\w*|стоимост\w*|экономи\w*|снижени\w*|восстановлени\w*)\s+(?:резерв\w*|капитал\w*)|'
    r'roi(?:_rices)?|rices|npv|cltv)\b', re.I)
_metric_unit = re.compile(
    r'(?:(?:тыс|млн|млрд)\.?\s*)?(?:руб(?:лей)?\.?|₽|rub|у\.?\s*е\.?|'
    r'час(?:а|ов)?|ч\.?|мин\.?|минут\w*|мес\.?|шт\.?|%|балл\w*|пше|fte|'
    r'п\.?\s*п\.?|пункт\w*|дн\.?|дней|год\w*|лет|сек\.?|секунд\w*|'
    r'коэф\.?|коэффициент|доля)(?:\s*/\s*\w+\.?)?', re.I)


def _series_evidence(sheets, areas, numbers):
    groups = {}
    for ref in numbers:
        sheet, coord = ref['sheet'], ref['coordinate']
        cells = sheets[sheet]
        fact = cells[coord]
        n = fact.get('cached_value') if fact.get('formula') else fact.get('value')
        if type(n) not in (int, float) or not math.isfinite(n):
            continue
        row, col = fact['row'], fact['column']
        for across in (False, True):
            pos, axis = (col, row) if across else (row, col)
            if axis < 3:
                continue
            def address(k):
                return get_column_letter(pos)+str(k) if across else get_column_letter(k)+str(pos)
            label, unit = cells.get(address(axis-2), {}), cells.get(address(axis-1), {})
            if label.get('formula') or unit.get('formula'):
                continue
            title, scale = label.get('value'), unit.get('value')
            if not isinstance(title, str) or not isinstance(scale, str):
                continue
            title = ' '.join(title.casefold().split())
            if not _metric.search(title) or not _metric_unit.fullmatch(scale.strip()):
                continue
            for i, (area, (left, top, right, bottom)) in enumerate(areas):
                if (area['sheet'] == sheet and left <= label['column'] <= col <= right
                        and top <= label['row'] <= row <= bottom):
                    groups.setdefault((i, across, axis), []).append((pos, title, coord))
                    break
    locations = set()
    for (i, _, _axis), points in groups.items():
        block = []
        for point in sorted(points) + [None]:
            if block and (point is None or point[0] != block[-1][0]+1):
                titles = {p[1] for p in block}
                if len(titles) == len(block) >= 3 and any(_result.search(s) for s in titles):
                    locations.update((areas[i][0]['sheet'], p[2]) for p in block)
                block = []
            if point:
                block.append(point)
    return locations


def simple_precheck(extraction,request,rules=None):
    req=request if isinstance(request,dict) else {}
    result={'schema_version':'precheck-1.0','status':None,'task_id':req.get('task_id'),'version_id':req.get('version_id'),'source_sha256':extraction.get('source_sha256') if isinstance(extraction,dict) else None,'profile':req.get('profile'),'context_version':req.get('context_version'),'rules_version':POLICY,'gate_policy':POLICY,'questions':[],'draft_selection':{},'ai_input':None,'error':None}
    def failure(code,message):
        result['status']='processing_failed';result['error']={'code':code,'message':message};return result
    def ask(code,name,status,action,candidates=None):
        result['questions'].append({'code':code,'parameter':None,'name':name,'status':status,'action':action,'candidates':candidates or []})
    if not isinstance(extraction,dict): return failure('extraction_failed','Обработка файла не завершена.')
    if extraction.get('processing_status')!='completed': return _extraction_failure(result,extraction)
    if not isinstance(request,dict): return failure('invalid_request','Некорректный запрос предварительной проверки.')
    if req.get('gate_mode') not in (None,'document_sufficiency'): return failure('invalid_request','Неизвестный режим предварительной проверки.')
    if not (isinstance(extraction.get('sheets'),list) and isinstance(extraction.get('candidates'),list) and isinstance(extraction.get('warnings'),list) and isinstance(extraction.get('limitations'),list) and isinstance(extraction.get('unsupported_detected'),list) and re.fullmatch(r'[0-9a-f]{64}',str(extraction.get('source_sha256','')))):
        return failure('incomplete_extraction','Результат извлечения неполон или не имеет хеша.')
    if not _text(req.get('task_id')) or not _text(req.get('version_id')) or any(extraction.get(k)!=req.get(k) for k in ('task_id','version_id')):
        return failure('identity_mismatch','Нужны совпадающие task_id и version_id извлечения и запроса.')
    try:
        canonical=load_rules()
        rules=canonical if rules is None else rules
        if not isinstance(rules,dict) or not _text(rules.get('version')) or not isinstance(rules.get('profiles'),dict): raise ValueError()
        if rules!=canonical: ask('rules','Правила','ambiguous','Изменённые правила требуют согласования; выберите стандартные правила.')
        sheets={s['name']:{c['coordinate']:c for c in s['cells']} for s in extraction['sheets']}
        if len(sheets)!=len(extraction['sheets']): raise ValueError()
        for c in extraction['candidates']:
            sh=sheets[c['sheet']];label=sh[c['label_coordinate']];value=sh[c['value_coordinate']]
            if c.get('label')!=label.get('value') or any(c.get(k)!=value.get(k) for k in ('value','formula','cached_value','cached_type')): raise ValueError()
    except (OSError,ValueError,TypeError,KeyError,json.JSONDecodeError): return failure('incomplete_extraction','Извлечение или правила повреждены.')
    if not isinstance(extraction.get('scope'),dict) or any(extraction['scope'].get(k) is not None for k in ('sheet','range')): return failure('incomplete_extraction','Для проверки требуется полное извлечение книги.')
    if not sheets or not any(c for sh in sheets.values() for c in sh.values()): return failure('empty_workbook','Книга не содержит данных.')
    profile=req.get('profile')
    if profile not in (None,'','auto') and (not isinstance(profile,str) or profile not in rules['profiles']): ask('profile','Тип расчёта','ambiguous','Укажите известный тип расчёта или оставьте его неопределённым.')
    initiative=req.get('initiative')
    if not (_confirmed(initiative) and _text(initiative.get('initiative_id')) and _text(initiative.get('name')) and _text(req.get('context_version'))):
        ask('initiative','Инициатива','ambiguous','Подтвердите инициативу и источник её связи с файлом.')
    areas=req.get('areas',[])
    if not isinstance(areas,list) or any(not isinstance(a,dict) for a in areas): return failure('invalid_request','Некорректная область файла.')
    scope_areas=list(areas)
    whole=initiative.get('scope') if isinstance(initiative,dict) else None
    if not areas and _confirmed(whole) and whole.get('mode')=='whole_workbook':
        for sheet,cells in sheets.items():
            if cells:
                maxrow=max(c['row'] for c in cells.values());maxcol=max(c['column'] for c in cells.values())
                scope_areas.append({'sheet':sheet,'range':'A1:'+get_column_letter(maxcol)+str(maxrow),'confirmed':True,'provenance':whole['provenance']})
    valid_areas=[]
    for a in scope_areas:
        try:
            bounds=range_boundaries(a.get('range',''))
            if not (_confirmed(a) and a.get('sheet') in sheets and all(isinstance(v,int) and v>0 for v in bounds) and bounds[0]<=bounds[2] and bounds[1]<=bounds[3]): raise ValueError()
            valid_areas.append((a,bounds))
        except (ValueError,TypeError,KeyError):
            ask('area_invalid','Область инициативы','ambiguous','Укажите существующий лист, диапазон и основание принадлежности инициативе.')
    if not scope_areas: ask('area','Область инициативы','ambiguous','Выберите области на листах или подтвердите, что вся книга относится к инициативе.')
    def inside(sheet,coord):
        try:
            col,row=coordinate_from_string(coord);col=column_index_from_string(col)
            return any(a['sheet']==sheet and b[0]<=col<=b[2] and b[1]<=row<=b[3] for a,b in valid_areas)
        except (ValueError,TypeError):return False
    if extraction.get('context') is not None: ask('extraction_context','Контекст','ambiguous','Передайте уточнения через контекст запроса с источником.')
    if not isinstance(req.get('context_sources',{}),dict) or not isinstance(req.get('selection',{}),dict) or not isinstance(req.get('irrelevant_features',{}),dict): return failure('invalid_request','Некорректный контекст или выбор источников.')
    unresolved=[]
    for f in extraction['unsupported_detected']:
        decision=req.get('irrelevant_features',{}).get(f)
        if not (_confirmed(decision) and _text(decision.get('reason'))):unresolved.append(f)
    if unresolved:ask('unsupported_content','Недоступное содержимое','unavailable','Уточните значимость недоступных объектов или предоставьте читаемые данные.',unresolved)
    if any('unsupported features' in str(w).lower() for w in extraction['warnings']): ask('unsupported_reader','Ограничения чтения','unavailable','Уточните значимость неподдержанного содержимого.')
    evidence=[]; problems=[]; labels=False
    for sheet,cells in sheets.items():
        for c in cells.values():
            if not inside(sheet,c['coordinate']): continue
            val=c.get('cached_value') if c.get('formula') else c.get('value')
            if isinstance(val,str) and not numeric_text_candidate(val) and val.strip(): labels=True
            valid_num=isinstance(val,(int,float)) and not isinstance(val,bool) and math.isfinite(val)
            text_num=isinstance(val,str) and numeric_text_candidate(val) and bool(re.search(r'\d',val))
            if valid_num or text_num:
                evidence.append({'sheet':sheet,'coordinate':c['coordinate']})
            if c.get('formula') and (val is None or c.get('cached_type')=='e'):
                problems.append({'sheet':sheet,'coordinate':c['coordinate'],'reason':'formula_cache_unavailable'})
    if valid_areas and not evidence:
        ask('calculation_numbers','Числовые данные','not_found','В выбранной области не найдены числовые данные; укажите область или предоставьте значения.')
    if valid_areas and not labels:
        nearby=[];seen=set()
        for ref in evidence:
            sh=ref['sheet'];fact=sheets[sh][ref['coordinate']];row=fact['row'];col=fact['column']
            coordinates=[get_column_letter(k)+str(row) for k in range(col-1,max(0,col-6),-1)]
            coordinates += [get_column_letter(col)+str(k) for k in range(row-1,max(0,row-26),-1)]
            for coord in coordinates:
                c=sheets[sh].get(coord);value=c.get('value') if c else None
                if inside(sh,coord) or not isinstance(value,str) or not value.strip() or numeric_text_candidate(value) or c.get('formula') or (sh,coord) in seen:continue
                nearby.append({'sheet':sh,'coordinate':coord,'text':value,'outside_confirmed_area':True});seen.add((sh,coord))
                if len(nearby)>=60:break
            if len(nearby)>=60:break
        ask('calculation_labels','Подписи и контекст','not_found','В выбранной области не найдены поясняющие подписи; подтвердите подходящие подписи и заголовки или расширьте область. Соседние данные находятся вне выбранной области.',nearby)
    # Recognition is intentionally narrow: do not claim a financial model is
    # complete merely because a year, an ID or an unrelated number exists.
    financial_keys={'net_effect','income_delta','expense_reduction','incremental_cost','income','cost','effect','operation_volume','unit_time','time_after','hour_cost','effort_before','effort_after','exposure','conversion','conversion_delta','deal_income','deal_margin','coverage','loss_before','loss_after','error_rate','error_rate_after','incident_cost'}
    recognized=[c for c in extraction['candidates'] if c.get('parameter') in financial_keys and c.get('usable') is True and _in_area(c,scope_areas)]
    found={c['parameter'] for c in recognized}
    # Evidence references only heuristic candidates, not arbitrary numbers such
    # as a year in a header. The complete raw extraction remains unchanged.
    raw_evidence=evidence
    series=_series_evidence(sheets,valid_areas,raw_evidence)
    candidate_locations=series | {(c['sheet'],c['value_coordinate']) for c in recognized}
    evidence=[ref for ref in evidence if (ref['sheet'],ref['coordinate']) in candidate_locations]
    if valid_areas and raw_evidence and labels and not found and not series:
        ask('calculation_relevance','Данные для финансового расчёта','not_found','Не удалось распознать показатели расчёта; укажите их расположение или предоставьте описанный расчёт.')
    # When the caller explicitly specifies a known method and no direct net
    # result is found, request the missing drivers for that method. This is a
    # draft rule, not a claim that the methodology prescribes a pre-AI gate.
    methodology=req.get('methodology') if isinstance(req.get('methodology'),dict) else {}
    method=methodology.get('method'); methods=rules.get('profiles',{}).get(profile,{}).get('methods',{}) if isinstance(profile,str) else {}
    context_sources=req.get('context_sources',{})
    if isinstance(context_sources,dict):
        for key,items in context_sources.items():
            if isinstance(items,list) and any(isinstance(v,dict) and _confirmed(v) and v.get('context_version')==req.get('context_version') and isinstance(v.get('value'),(int,float)) and not isinstance(v.get('value'),bool) and math.isfinite(v['value']) for v in items): found.add(key)
    if method is not None and (not isinstance(method,str) or method not in methods): ask('calculation_method','Способ расчёта','ambiguous','Уточните тип и способ расчёта либо оставьте способ неуказанным.')
    labor_clues={'operation_volume','unit_time','time_after','hour_cost','effort_before','effort_after'}
    direct_clues={'net_effect','income_delta','expense_reduction','incremental_cost','income','cost','effect','loss_before','loss_after','deal_margin','conversion_delta'}
    if not series and found and found.issubset({'incremental_cost','cost'}):
        ask('effect_basis','Основание эффекта','not_found','Найдены только расходы. Укажите данные о выгоде или эффекте либо предоставьте основание расчёта.')
    if not series and method is None and found.intersection(labor_clues) and len(found.intersection(labor_clues))<3 and not found.intersection(direct_clues):
        ask('calculation_basis','Основание расчёта','not_found','Для оценки одной ставки или времени укажите исходные показатели расчёта либо предоставьте готовый расчёт.')
    if isinstance(method,str) and method in methods and method!='direct' and 'net_effect' not in found:
        required=methods[method].get('required',{}); missing=[{'parameter':key,'name':name} for key,name in required.items() if key not in found]
        if missing: ask('calculation_inputs','Показатели выбранного расчёта','not_found','Не найдены показатели выбранного способа; укажите их источники либо готовый чистый расчёт.',missing)
    components=methodology.get('components') if isinstance(methodology.get('components'),dict) else {}
    for key,name in [('income_delta','Дополнительный доход'),('expense_reduction','Сокращение сопоставимых расходов'),('incremental_cost','Дополнительные расходы')]:
        d=components.get(key)
        if isinstance(d,dict) and d.get('status')=='direct' and key not in found:
            ask('declared_component_missing',name,'not_found','Не удалось найти указанный применимый компонент; укажите значение и источник.',[{'parameter':key,'name':name}])
    issues=[]
    for c in extraction['candidates']:
        if _in_area(c,scope_areas) and (c.get('period_conflict') or c.get('unit_unresolved_reason')):
            issues.append({'sheet':c['sheet'],'label_coordinate':c['label_coordinate'],'value_coordinate':c['value_coordinate'],'reason':'period_conflict' if c.get('period_conflict') else c.get('unit_unresolved_reason')})
    if issues:ask('context_conflict','Периоды или масштаб','ambiguous','Уточните противоречивый период или нераспознанный масштаб.',issues)
    invalid=[]
    for c in extraction['candidates']:
        if c.get('parameter') in financial_keys and _in_area(c,scope_areas) and not c.get('usable') and c.get('unusable_reason') in ('boolean_not_numeric','date_not_numeric','excel_error','text_value_not_parsed'):
            invalid.append({'sheet':c['sheet'],'label_coordinate':c['label_coordinate'],'value_coordinate':c['value_coordinate'],'reason':c['unusable_reason']})
    if invalid: ask('value_type','Неоднозначное значение','ambiguous','Уточните непригодные или неоднозначные значения показателей, включая прочерки; прочерк сам по себе не означает ноль или неприменимость.',invalid)
    def source_options(key):
        sources=req.get('context_sources',{}).get(key,[])
        if not isinstance(sources,list) or any(not isinstance(v,dict) or not _text(v.get('id')) for v in sources):
            return None
        options=[]
        for c in extraction['candidates']:
            if c.get('parameter')!=key or not _in_area(c,scope_areas):continue
            item=dict(c,id=_id(c),source='file')
            target=sheets[c['sheet']][c['value_coordinate']];row=target['row'];col=target['column']
            # Uninterpreted neighbouring text, bounded to the confirmed area.
            row_context=[]
            for k in range(max(1,col-4),col):
                coord=get_column_letter(k)+str(row);fact=sheets[c['sheet']].get(coord)
                if fact and inside(c['sheet'],coord) and isinstance(fact.get('value'),str) and not fact.get('formula') and fact['value'].strip():row_context.append({'coordinate':coord,'text':fact['value']})
            item['row_context']=row_context
            options.append(item)
        options += [dict(c,id='context:'+c['id'],source='context') for c in sources]
        if len({c['id'] for c in options})!=len(options):return None
        return options
    def valid_selection(key,options):
        decision=req.get('selection',{}).get(key)
        if not _confirmed(decision) or not _text(decision.get('reason')):return False
        rejected=decision.get('rejected_ids')
        if not isinstance(rejected,list) or any(not _text(x) for x in rejected) or len(set(rejected))!=len(rejected):return False
        if decision.get('mode')=='composite':
            selected=decision.get('selected_ids')
            if decision.get('selected_id') is not None or not isinstance(selected,list) or len(selected)<2 or any(not _text(x) for x in selected) or len(set(selected))!=len(selected):return False
            if decision.get('version_id')!=req['version_id'] or decision.get('context_version')!=req['context_version'] or decision.get('source_sha256')!=extraction['source_sha256']:return False
        else:
            if decision.get('mode') not in (None,'single') or decision.get('selected_ids') is not None or not _text(decision.get('selected_id')):return False
            selected=[decision['selected_id']]
        ids={o['id'] for o in options};chosen=set(selected)
        if not chosen.issubset(ids) or set(rejected)!=ids-chosen:return False
        choices=[o for o in options if o['id'] in chosen]
        locations=[(o.get('sheet'),o.get('value_coordinate')) for o in choices if o['source']=='file']
        if len(set(locations))!=len(locations):return False
        for choice in choices:
            if choice['source']=='file':
                if choice.get('usable') is not True or choice.get('period_conflict') or choice.get('unit_unresolved_reason'):return False
            else:
                value=choice.get('value')
                if not (_confirmed(choice) and choice.get('context_version')==req.get('context_version') and isinstance(value,(int,float)) and not isinstance(value,bool) and math.isfinite(value)):return False
        return True
    for key in set(req.get('context_sources',{})) | set(req.get('selection',{})):
        opts=source_options(key)
        if opts is None:return failure('invalid_request','Некорректные или повторяющиеся источники контекста.')
        if key in req.get('selection',{}) and not valid_selection(key,opts):
            result['questions'].append({'code':'source_conflict','parameter':key,'name':key,'status':'ambiguous','action':'Уточните источник и основание выбора.','candidates':opts})
    composite_tables=[]; table_suppressed=set(); table_protected=set()
    def structural_table(key,options):
        # Only expose a grid as separate facts when its row and column labels
        # are explicit and unique inside one confirmed area. Never aggregate.
        if len({c['sheet'] for c in options})!=1:return None
        sheet=options[0]['sheet'];facts=sheets[sheet]
        positions={(facts[c['value_coordinate']]['row'],facts[c['value_coordinate']]['column']) for c in options}
        rows=sorted({r for r,col in positions});cols=sorted({col for r,col in positions})
        if len(rows)<3:return None
        anchors={facts[c['label_coordinate']]['row'] for c in options if c.get('rule') in ('below','column_header') and facts[c['label_coordinate']]['row']<rows[0]}
        for header_row in sorted(anchors,reverse=True):
            headers=[]
            for col in cols:
                coord=get_column_letter(col)+str(header_row);f=facts.get(coord)
                if not f or not isinstance(f.get('value'),str) or not f['value'].strip() or f.get('formula'):break
                headers.append({'coordinate':coord,'text':f['value']})
            if len(headers)!=len(cols) or len({x['text'].strip().casefold() for x in headers})!=len(headers):continue
            if any(re.search(r'(?i)\b(?:источник|вариант|сценарий|версия|факт|прогноз|план)\b',x['text']) for x in headers):continue
            for label_col in range(cols[0]-1,0,-1):
                label_header=facts.get(get_column_letter(label_col)+str(header_row));label_title=label_header.get('value') if label_header else None
                if not isinstance(label_title,str) or not re.search(r'(?i)наименование\s+показател|направлени|категори|вид\s+операц',label_title):continue
                labels=[]
                for row in rows:
                    coord=get_column_letter(label_col)+str(row);f=facts.get(coord);v=f.get('value') if f else None
                    if not isinstance(v,str) or not v.strip() or f.get('formula') or re.search(r'(?i)\b(?:итого|всего|total|subtotal|источник|вариант|сценарий|версия|факт|прогноз|план)\b',v):break
                    labels.append({'coordinate':coord,'text':v})
                if len(labels)!=len(rows) or len({x['text'].strip().casefold() for x in labels})!=len(labels):continue
                needed=[c['value_coordinate'] for c in options]+[x['coordinate'] for x in headers+labels]
                if not any(a['sheet']==sheet and all(_in_area({'sheet':sheet,'value_coordinate':coord,'label_coordinate':coord},[a]) for coord in needed) for a,b in valid_areas):continue
                # Only cells under a column heading actually recognized as
                # this parameter can carry that hint. Row-neighbour matches
                # in other columns remain in the full extraction, not evidence.
                direct={(facts[c['value_coordinate']]['row'],facts[c['value_coordinate']]['column']) for c in options if facts[c['label_coordinate']]['row']==header_row and facts[c['label_coordinate']]['column']==facts[c['value_coordinate']]['column'] and c.get('rule') in ('below','column_header')}
                if len({r for r,col in direct})<3:return None
                direct_cols={col for row,col in direct}
                if len(direct_cols)>1:
                    # Do not silently interpret competing scenarios as periods.
                    if any(re.search(r'(?i)базов|целев|сценар|вариант|прогноз|план|факт|(?<!\w)(?:до|после)(?!\w)',headers[cols.index(col)]['text']) for col in direct_cols):return None
                    per_column=[]
                    for col in direct_cols:
                        periods={re.sub(r'\s+','',c.get('period','')).casefold() for c in options if (facts[c['value_coordinate']]['row'],facts[c['value_coordinate']]['column']) in direct and facts[c['value_coordinate']]['column']==col and facts[c['label_coordinate']]['row']==header_row and _text(c.get('period'))}
                        if len(periods)!=1:return None
                        if any(not _text(c.get('period')) for c in options if (facts[c['value_coordinate']]['row'],facts[c['value_coordinate']]['column']) in direct and facts[c['value_coordinate']]['column']==col and facts[c['label_coordinate']]['row']==header_row):return None
                        per_column.append(next(iter(periods)))
                    if len(set(per_column))!=len(per_column):return None
                cells=[]
                for row,col in sorted(direct):
                    coord=get_column_letter(col)+str(row);fact=facts[coord]
                    candidate=next(c for c in options if c['value_coordinate']==coord and facts[c['label_coordinate']]['row']==header_row and facts[c['label_coordinate']]['column']==col)
                    cells.append({'coordinate':coord,'value':fact.get('value'),'formula':fact.get('formula'),'cached_value':fact.get('cached_value'),'period':candidate.get('period'),'unit':candidate.get('unit'),'row_label':next(x for x in labels if x['coordinate'].endswith(str(row))),'column_header':headers[cols.index(col)]})
                return {'candidate_parameter_hint':key,'sheet':sheet,'cells':cells,'excluded_neighbour_coordinates':[get_column_letter(col)+str(row) for row,col in sorted(positions-direct)],'interpretation':'Распознаны отдельные ячейки под заголовком показателя; подсказка эвристическая. Роль, сопоставимость и агрегирование требуют проверки.'}
        return None
    def explicit_components(key,options):
        if len({c['sheet'] for c in options})!=1:return None
        sheet=options[0]['sheet'];facts=sheets[sheet]
        if key=='hour_cost':
            selected=[c for c in options if re.match(r'(?i)^\s*в\s*т\.\s*ч\.',c['label'])]
            if len(selected)<2:return None
            label_positions=[facts[c['label_coordinate']] for c in selected]
            if len({c['column'] for c in label_positions})!=1:return None
            rows=sorted(c['row'] for c in label_positions)
            if rows!=list(range(rows[0],rows[0]+len(rows))):return None
            col=label_positions[0]['column'];parent=facts.get(get_column_letter(col)+str(rows[0]-1));ptext=parent.get('value') if parent else None
            if not isinstance(ptext,str) or not re.search(r'(?i)стоимост[ьи]\s+одного\s+часа\s+сотрудник',ptext):return None
            def clean(x):return re.sub(r'\s+',' ',x.casefold().replace('ё','е')).strip()
            base=clean(ptext);suffixes=[]
            for c in selected:
                text=clean(re.sub(r'(?i)^\s*в\s*т\.\s*ч\.\s*','',c['label']))
                if not text.startswith(base):return None
                suffix=text[len(base):].strip()
                if not suffix or re.search(r'(?i)\b(?:источник|вариант|сценарий|факт|прогноз|план)\b',suffix):return None
                suffixes.append(suffix)
            if len(set(suffixes))!=len(suffixes):return None
            if not any(a['sheet']==sheet and all(_in_area({'sheet':sheet,'label_coordinate':coord,'value_coordinate':coord},[a]) for coord in [parent['coordinate']]+[x['label_coordinate'] for x in selected]+[x['value_coordinate'] for x in selected]) for a,b in valid_areas):return None
            heading={'coordinate':parent['coordinate'],'text':ptext}
        elif key=='cost':
            # A total and its explicitly named cost centres / launch outcomes
            # are different facts. Never choose between competing totals.
            if len(options)<3 or not all((sheet,c['value_coordinate']) in series for c in options):return None
            if len({c.get('period') for c in options})!=1 or len({c.get('unit') for c in options})!=1:return None
            if not any(all(_in_area(c,[area]) for c in options) for area,_ in valid_areas):return None
            values=[facts[c['value_coordinate']] for c in options]
            if len({v['column'] for v in values})!=1:return None
            col=values[0]['column']
            if not all((sheet,get_column_letter(col)+str(r)) in series for r in range(min(v['row'] for v in values),max(v['row'] for v in values)+1)):return None
            titles=[' '.join(c['label'].casefold().split()) for c in options]
            if len(set(titles))!=len(titles):return None
            totals=[t for t in titles if re.fullmatch(r'(?:итоговые|накопительные|консолидированные|суммарные) расходы',t)]
            if len(totals)!=1:return None
            detail=[t for t in titles if t not in totals]
            grouped=[t for t in detail if re.fullmatch(r'расходы (?:команды|отдела|подразделения) [\w-]+',t)]
            overhead=[t for t in detail if re.fullmatch(r'общие расходы на .+',t)]
            launches={t.removeprefix('расходы на ') for t in detail}
            if not (len(grouped)>=2 and len(overhead)<=1 and len(grouped)+len(overhead)==len(detail) or launches=={'успешный запуск','неудачный запуск'}):return None
            selected=options;heading=None
        elif key in ('error_rate','conversion'):
            # Distinct experimental groups or before/after observations are
            # separate facts, never competing estimates of a single group.
            if len(options)!=2:return None
            a,b=options
            names={re.sub(r'\s+',' ',c['label'].casefold().strip()) for c in options}
            if key=='error_rate':
                if names not in ({'доля ошибок до','доля ошибок после'},
                                 {'доля ошибок до внедрения','доля ошибок после внедрения'}):return None
            elif names not in ({'конверсия без ии','конверсия с ии'}, {'конверсия до внедрения','конверсия после внедрения'}):
                if not any(re.fullmatch(r'конверсия контрол(?:я|ьной группы)',name) for name in names):return None
                if not any(re.fullmatch(r'конверсия (?:теста|тестовой группы|экспериментальной группы)',name) for name in names):return None
            if a.get('unit') not in ('%', 'доля') or a.get('unit')!=b.get('unit') or a.get('period')!=b.get('period'):return None
            first,second=facts[a['value_coordinate']],facts[b['value_coordinate']]
            if first['column']!=second['column'] or abs(first['row']-second['row'])!=1:return None
            if not any(all(_in_area(c,[area]) for c in options) for area,_ in valid_areas):return None
            selected=options;heading=None
        elif key=='exposure':
            if len(options)!=2:return None
            current=[c for c in options if re.search(r'(?i)текущ[а-яё]*\s+клиентск[а-яё]*\s+баз',c['label'])]
            increment=[c for c in options if re.search(r'(?i)планов[а-яё]*\s+прирост\s+клиентск[а-яё]*\s+баз',c['label'])]
            if len(current)!=1 or len(increment)!=1:return None
            selected=current+increment;heading=None
        else:return None
        if len({(c['sheet'],c['value_coordinate']) for c in selected})!=len(selected):return None
        cells=[]
        for c in selected:
            item={'coordinate':c['value_coordinate'],'value':c['value'],'formula':c['formula'],'cached_value':c['cached_value'],'period':c.get('period'),'unit':c.get('unit'),'row_label':{'coordinate':c['label_coordinate'],'text':c['label']}}
            if heading:item['column_header']=heading
            cells.append(item)
        return {'candidate_parameter_hint':key,'sheet':sheet,'cells':cells,'excluded_neighbour_coordinates':[],'interpretation':'Явно подписанные компоненты сохранены раздельно; их сопоставимость, связь с другими строками и агрегирование не определены.'},selected
    # Conflicting values of the same recognized parameter are not automatically treated as one
    # initiative/period. Distinct explicit periods remain separate evidence.
    label_groups={}
    for c in extraction['candidates']:
        if c.get('parameter') in financial_keys and c.get('usable') is True and _in_area(c,scope_areas):
            key=c['parameter']
            label_groups.setdefault(key,[]).append(dict(c,id=_id(c),source='file'))
    for key,options in label_groups.items():
        if len(options)<2:continue
        values=[x.get('cached_value') if x.get('formula') else x.get('value') for x in options]
        if len({json.dumps(x,ensure_ascii=False,sort_keys=True) for x in values})<2:continue
        periods=[x.get('period') for x in options]
        if all(_text(x) for x in periods) and len(set(periods))==len(periods):continue
        all_options=source_options(key)
        if all_options is None:return failure('invalid_request','Некорректные источники контекста.')
        component=explicit_components(key,options) if key not in req.get('context_sources',{}) and key not in req.get('selection',{}) else None
        if component:
            table,members=component
            remaining=[c for c in options if c not in members]
            remaining_values={json.dumps(c.get('cached_value') if c.get('formula') else c.get('value'),ensure_ascii=False,sort_keys=True) for c in remaining}
            if len(remaining_values)<=1:
                composite_tables.append(table);continue
        table=structural_table(key,options)
        if table and key not in req.get('context_sources',{}) and key not in req.get('selection',{}):
            composite_tables.append(table)
            table_protected.update((table['sheet'],x['coordinate']) for x in table['cells'])
            table_suppressed.update((table['sheet'],coord) for coord in table['excluded_neighbour_coordinates'])
            continue
        if not valid_selection(key,all_options):result['questions'].append({'code':'file_source_conflict','parameter':key,'name':key,'status':'ambiguous','action':'Уточните источник или подтвердите несколько составных данных с их контекстом; при необходимости сузьте область.','candidates':all_options})
    # Explicit external facts are not silently chosen over contradictory file facts.
    for key,sources in req.get('context_sources',{}).items():
        if not isinstance(sources,list) or any(not isinstance(v,dict) or not _text(v.get('id')) for v in sources):return failure('invalid_request','Некорректные источники контекста.')
        opts=source_options(key)
        if opts is None:return failure('invalid_request','Некорректные источники контекста.')
        if len({c['id'] for c in opts})!=len(opts):return failure('invalid_request','Повторяющиеся источники контекста.')
        unconfirmed=[o for o in opts if o['source']=='context' and (not _confirmed(o) or o.get('context_version')!=req.get('context_version') or o.get('value') is None)]
        decision=req.get('selection',{}).get(key);ids={o['id'] for o in opts}
        resolved=valid_selection(key,opts)
        if unconfirmed and not (resolved and all(o['id'] in decision['rejected_ids'] for o in unconfirmed)):
            result['questions'].append({'code':'context_source','parameter':key,'name':key,'status':'ambiguous','action':'Подтвердите значение, источник и версию контекста.','candidates':unconfirmed})
        if len(opts)>1 and not resolved:
            result['questions'].append({'code':'source_conflict','parameter':key,'name':key,'status':'ambiguous','action':'Уточните источник и основание выбора.','candidates':opts})
    unresolved_formula=[]
    for problem in problems:
        matching=[c for c in extraction['candidates'] if c.get('sheet')==problem['sheet'] and c.get('value_coordinate')==problem['coordinate'] and _in_area(c,scope_areas)]
        # A caller may explicitly substitute a confirmed context value, while
        # preserving the original formula and unknown cache in extraction.
        resolved=False
        for candidate in matching:
            key=candidate['parameter']; decision=req.get('selection',{}).get(key); values=req.get('context_sources',{}).get(key,[])
            if not isinstance(values,list) or not _confirmed(decision) or not _text(decision.get('reason')):continue
            source=next((x for x in values if isinstance(x,dict) and 'context:'+str(x.get('id'))==decision.get('selected_id')),None)
            binding=source.get('resolves') if isinstance(source,dict) else None
            exact_binding=isinstance(binding,dict) and binding.get('sheet')==problem['sheet'] and binding.get('coordinate')==problem['coordinate'] and binding.get('version_id')==req['version_id'] and binding.get('source_sha256')==extraction['source_sha256']
            same_period=not _text(candidate.get('period')) or source and source.get('period')==candidate['period']
            if source and exact_binding and same_period and _confirmed(source) and source.get('context_version')==req.get('context_version') and isinstance(source.get('value'),(int,float)) and not isinstance(source.get('value'),bool) and math.isfinite(source['value']) and isinstance(decision.get('rejected_ids'),list) and _id(candidate) in decision['rejected_ids']:
                resolved=True;break
        if not resolved:unresolved_formula.append(problem)
    evidence=[ref for ref in evidence if (ref['sheet'],ref['coordinate']) not in table_suppressed-table_protected]
    # Keep rejected cells in extraction for audit, but never offer them as
    # evidence for analysis. Exact candidate IDs are validated above.
    rejected_locations=set()
    for key,decision in req.get('selection',{}).items():
        opts=source_options(key)
        if opts is not None and valid_selection(key,opts):
            rejected=set(decision['rejected_ids'])
            rejected_locations.update((o['sheet'],o['value_coordinate']) for o in opts if o['source']=='file' and o['id'] in rejected)
    evidence=[ref for ref in evidence if (ref['sheet'],ref['coordinate']) not in rejected_locations]
    result['composite_tables']=copy.deepcopy(composite_tables)
    resource_tables=[t for t in composite_tables if t['candidate_parameter_hint']=='effect' and any(re.search(r'(?i)\bпше\b',cell.get('column_header',{}).get('text','')) for cell in t['cells'])]
    if resource_tables and not found.intersection({'net_effect','income_delta','expense_reduction','income'}):
        hints=[{'sheet':t['sheet'],'coordinates':[c['coordinate'] for c in t['cells']]} for t in resource_tables]
        for c in extraction['candidates']:
            if c.get('parameter') not in ('hour_cost','net_effect','income_delta','expense_reduction','income') or c.get('usable') is not True or inside(c['sheet'],c['value_coordinate']):continue
            cell=sheets[c['sheet']][c['value_coordinate']]
            if any(a['sheet']==c['sheet'] and b[1]<=cell['row']<=b[3]+10 and b[0]<=cell['column']<=b[2] for a,b in valid_areas) and any(t['sheet']==c['sheet'] for t in resource_tables):
                hints.append({'sheet':c['sheet'],'label_coordinate':c['label_coordinate'],'value_coordinate':c['value_coordinate'],'label':c['label'],'value':c.get('value'),'formula':c.get('formula'),'cached_value':c.get('cached_value'),'period':c.get('period'),'unit':c.get('unit'),'outside_confirmed_area':True})
        ask('financial_translation','Перевод ресурсного эффекта в деньги','not_found','Укажите денежную оценку или основание перевода расчётных ПШЕ в финансовый эффект. Соседние данные за пределами области требуют подтверждения принадлежности.',hints)
    if unresolved_formula:ask('formula_cache','Значения формул','unavailable','Предоставьте сохранённые значения формул или уточните область.',unresolved_formula)
    from .money import project
    # A labour saving or a net result is not additional revenue.
    indirect = bool(found.intersection(labor_clues | {'net_effect', 'expense_reduction'}))
    imported = project(sheets, inside, req, result['questions'], rejected_locations, indirect) if valid_areas else []
    if result['questions']:
        result['status']='needs_clarification'
        from .discovery import discover
        result['discovery']=discover(extraction)
        return result
    result['status']='ready_for_ai'
    result['comparison_groups']=[]
    result['ai_input']={'schema_version':'ai-input-2.0','task_id':req['task_id'],'version_id':req['version_id'],'source_sha256':extraction['source_sha256'],'profile':profile,'rules_version':POLICY,'methodology_rules_version':rules['version'],'gate_policy':POLICY,'initiative':copy.deepcopy(initiative),'areas':copy.deepcopy(areas),'resolved_areas':copy.deepcopy(scope_areas),'context_version':req['context_version'],'methodology':copy.deepcopy(req.get('methodology')),'context_sources':copy.deepcopy(req.get('context_sources',{})),'selection':copy.deepcopy(req.get('selection',{})),'composite_tables':composite_tables,'irrelevant_features':copy.deepcopy(req.get('irrelevant_features',{})),'evidence':evidence,'extraction':copy.deepcopy(extraction),'note':'Подтверждённые составные источники сохраняйте отдельно с их контекстом; выбранные и отклонённые источники не смешивайте. Их нельзя автоматически суммировать или считать сопоставимыми. Данные передаются для анализа ИИ, финансовая достаточность и достоверность не подтверждены. Используйте данные только подтверждённых областей; остальные листы — контекст без автоматического объединения инициатив. Не объединяйте периоды, валюты, масштабы и инициативы без подтверждения; не подставляйте нули. Ссылки evidence — эвристические кандидаты, а не проверенные финансовые данные. Формулы не пересчитывались; кеш может быть устаревшим.'}
    if imported:
        result['ai_input']['imported'] = imported
    elif req.get('import_money') is True:
        from .estimates import project_estimates
        estimates = project_estimates(extraction, inside, rejected_locations)
        if estimates:
            result['ai_input']['estimates'] = estimates
    return result
