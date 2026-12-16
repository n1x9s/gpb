"""Private, local subprocess adapter for the pinned GPB XLSX precheck.

Input envelope is read from a bounded request file. JSON output is atomically installed at a new
result path; stdout/stderr are never used for book contents or diagnostics.
"""
import argparse
import hashlib
import json
import os
import re
import stat
import sys
import tempfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent / 'vendor'))
from gpb_xlsx_parser import parse, precheck, load_rules, ParserError
from gpb_xlsx_parser.precheck import _in_area, _id, _confirmed, _unit_key, _currency_unit
from gpb_xlsx_parser.simple_precheck import simple_precheck, POLICY as SIMPLE_POLICY

MAX_XLSX=12*1024*1024
MAX_REQUEST=256*1024
MAX_OUTPUT=4*1024*1024

class Failure(Exception):
    def __init__(self, code, message):
        super().__init__(message)
        self.code=code
        self.message=message

def _string(value):
    return isinstance(value,str) and bool(value.strip())

def _fail(code, message, identity=None, source_sha256=None):
    ident=identity or {}
    try:
        context=ident.get('context')
        rules_version=load_rules()['version'] if isinstance(context,dict) and context.get('gate_mode')=='methodology_profile' else SIMPLE_POLICY if isinstance(context,dict) else None
    except (OSError,ValueError,TypeError,KeyError): rules_version=None
    return {'schema_version':'precheck-1.0','adapter_schema_version':'adapter-1.0','status':'processing_failed',
            'task_id':ident.get('task_id'),'version_id':ident.get('version_id'),
            'context_version':ident.get('context_version'),'initiative_id':ident.get('expected_initiative_id'),'source_sha256':source_sha256,
            'rules_version':rules_version,'questions':[],'draft_selection':{},'ai_input':None,
            'error':{'code':code,'message':message}}

def _encode(value):
    return json.dumps(value,ensure_ascii=False,sort_keys=True,separators=(',',':'),allow_nan=False).encode('utf-8')

def _check_request(raw):
    if len(raw)>MAX_REQUEST: raise Failure('request_too_large','Размер контекста превышает допустимый предел.')
    try:
        obj=json.loads(raw)
    except (ValueError,UnicodeDecodeError,RecursionError): raise Failure('invalid_request','Некорректный JSON запроса.')
    if not isinstance(obj,dict): raise Failure('invalid_request','Некорректный формат запроса.')
    for key in ('task_id','version_id','context_version','expected_initiative_id'):
        if not _string(obj.get(key)) or len(obj[key])>256: raise Failure('invalid_identity','Не заданы идентификаторы запуска и версии контекста.')
    # Accept flattened request or explicit context envelope. Both carry only
    # server-owned identity at top level; nested identity must agree.
    if 'context' in obj and not isinstance(obj['context'],dict): raise Failure('invalid_request','Контекст должен быть объектом.')
    if 'context' not in obj:
        obj['context']={k:v for k,v in obj.items() if k not in ('task_id','version_id','context_version','expected_initiative_id','expected_sha256')}
    if not isinstance(obj.get('expected_sha256'),str) or not re.fullmatch(r'[0-9a-f]{64}',obj['expected_sha256']): raise Failure('invalid_hash','Некорректный хеш файла.')
    # Identity is owned by Go; it must never be smuggled in via user context.
    for key in ('task_id','version_id','context_version','expected_initiative_id'):
        if key in obj['context'] and obj['context'][key]!=obj[key]: raise Failure('identity_mismatch','Идентификаторы контекста не совпадают с запуском.')
    initiative=obj['context'].get('initiative')
    if initiative is not None and not isinstance(initiative,dict): raise Failure('invalid_request','Некорректная инициатива в контексте.')
    if isinstance(initiative,dict) and initiative.get('initiative_id') not in (None,'',obj['expected_initiative_id']):
        raise Failure('identity_mismatch','Инициатива контекста не совпадает с заданием.')
    return obj

def _read_snapshot(path):
    if Path(path).suffix.lower()!='.xlsx': raise Failure('unsupported_format','Поддерживается только XLSX.')
    try:
        flags=os.O_RDONLY | getattr(os,'O_CLOEXEC',0) | getattr(os,'O_NOFOLLOW',0)
        fd=os.open(path,flags)
        with os.fdopen(fd,'rb') as f:
            if not stat.S_ISREG(os.fstat(f.fileno()).st_mode): raise Failure('invalid_input','Файл недоступен для обработки.')
            data=f.read(MAX_XLSX+1)
    except OSError as e: raise Failure('input_unavailable','Файл недоступен для обработки.') from e
    if len(data)>MAX_XLSX: raise Failure('input_too_large','Размер XLSX превышает допустимый предел.')
    return data

def _same(a,b):
    # Python equality considers True == 1; canonical JSON comparison does not.
    return _encode(a)==_encode(b)

def _expected_requirements(req,rules):
    profile=rules.get('profiles',{}).get(req.get('profile'))
    m=req.get('methodology'); initiative=req.get('initiative')
    if not isinstance(profile,dict) or profile.get('methodology_based') is not True or not _confirmed(m) or not _confirmed(initiative): raise ValueError()
    if not all(_string(initiative.get(k)) for k in ('initiative_id','name')): raise ValueError()
    if not all(_string(m.get(k)) for k in ('version','method','baseline','process_scope','attribution_source','period','currency','financial_basis','assessment_type','evidence')): raise ValueError()
    if m['financial_basis'] not in ('PnL','CF') or m['assessment_type'] not in ('forecast','actual'): raise ValueError()
    methods=profile.get('methods',{}); method=methods.get(m['method'])
    if not isinstance(method,dict): raise ValueError()
    decisions=m.get('components'); fields={}; derived=[]
    names={'income_delta':'Дополнительный доход','expense_reduction':'Сокращение сопоставимых расходов','incremental_cost':'Дополнительные расходы'}
    if not isinstance(decisions,dict): raise ValueError()
    for key,name in names.items():
        d=decisions.get(key)
        if not _confirmed(d) or d.get('status') not in ('direct','derived','not_applicable'): raise ValueError()
        if d['status']=='not_applicable' and not _string(d.get('reason')): raise ValueError()
        if d['status']=='direct': fields[key]={'name':name,'type':'number','require_unit':True}
        if d['status']=='derived':
            if key=='incremental_cost': raise ValueError()
            derived.append(key)
    if len(derived)>1 or not any(decisions[k]['status'] in ('direct','derived') for k in ('income_delta','expense_reduction')): raise ValueError()
    if derived:
        if m['method']=='direct' or not _string(m.get('formula_source')): raise ValueError()
        if req['profile']=='labor' and (derived!=['expense_reduction'] or not _string(m.get('financial_realization_source'))): raise ValueError()
        if req['profile']=='sales' and derived!=['income_delta']: raise ValueError()
        fields.update(method['required'])
        if req['profile']=='labor' and m['method']=='per_operation':
            coverage=m.get('coverage')
            if not _confirmed(coverage) or coverage.get('mode') not in ('included_in_volume','apply_to_volume'): raise ValueError()
            if coverage['mode']=='apply_to_volume': fields['coverage']='Доля охвата'
    for key in ('unit_time','time_after','hour_cost','effort_before','effort_after','loss_before','loss_after'):
        if key in fields: fields[key]={'name':fields[key],'type':'number','require_unit':True}
    groups=[]
    for group_id,keys in [('time_units',('unit_time','time_after')),('effort_units',('effort_before','effort_after')),('loss_units',('loss_before','loss_after'))]:
        if all(k in fields for k in keys): groups.append({'id':group_id,'kind':'unit','fields':list(keys),'unknown':'clarify'})
    money=[k for k in ('income_delta','expense_reduction','incremental_cost') if k in fields]
    if len(money)>1: groups.append({'id':'direct_money_units','kind':'unit','fields':money,'unknown':'clarify'})
    return fields,groups

def _validate_ready(payload, extraction, req, envelope, result):
    """Fail closed if a ready package omits or changes any source or decision."""
    if not isinstance(payload,dict): raise ValueError()
    if payload.get('schema_version')=='ai-input-2.0':
        # Re-evaluate the versioned gate over the same immutable input and
        # require the complete result to match, not only its identity fields.
        if req.get('gate_mode') not in (None,'document_sufficiency'): raise ValueError()
        replay=simple_precheck(extraction,req)
        if not isinstance(replay,dict) or replay.get('status')!='ready_for_ai' or not _same(replay,result): raise ValueError()
        if not isinstance(payload.get('initiative'),dict) or payload['initiative'].get('initiative_id')!=envelope['expected_initiative_id']: raise ValueError()
        if not _same(payload.get('extraction'),extraction) or not isinstance(payload.get('evidence'),list): raise ValueError()
        return True
    if payload.get('schema_version')!='ai-input-1.0': raise ValueError()
    required_keys={'schema_version','task_id','version_id','source_sha256','profile','rules_version','comparison_groups','applied_requirements','methodology','rules_notice','initiative','areas','context_version','selected_fields','context_sources','irrelevant_features','extraction','note'}
    if set(payload)!=required_keys or payload.get('note')!='Локальный пакет; ИИ не запущен. Формулы не пересчитывались, свежесть кешей не подтверждена.': raise ValueError()
    if result.get('questions')!=[] or result.get('error') is not None: raise ValueError()
    rules=load_rules()
    if payload.get('rules_version')!=rules['version'] or payload.get('rules_notice')!=rules.get('notice'): raise ValueError()
    if not _same(payload['extraction'],extraction): raise ValueError()
    for key,default in [('profile',None),('initiative',None),('areas',[]),('methodology',None),('context_sources',{}),('irrelevant_features',{})]:
        if not _same(payload[key],req.get(key,default)): raise ValueError()
    if not isinstance(payload['initiative'],dict) or payload['initiative'].get('initiative_id')!=envelope['expected_initiative_id']: raise ValueError()
    expected,groups=_expected_requirements(req,rules)
    if not _same(payload['applied_requirements'],expected) or not _same(payload['comparison_groups'],groups) or not _same(result.get('comparison_groups'),groups): raise ValueError()
    selections=payload['selected_fields']
    if not isinstance(selections,dict) or not expected or set(selections)!=set(expected): raise ValueError()
    areas=req.get('areas',[]); contexts=req.get('context_sources',{}); decisions=req.get('selection',{})
    if not isinstance(areas,list) or not isinstance(contexts,dict) or not isinstance(decisions,dict) or not (areas or contexts): raise ValueError()
    sheet_names={s['name'] for s in extraction['sheets']}
    from openpyxl.utils.cell import range_boundaries
    for area in areas:
        if not _confirmed(area) or area.get('sheet') not in sheet_names: raise ValueError()
        bounds=range_boundaries(area.get('range',''))
        if not all(isinstance(v,int) and v>0 for v in bounds) or bounds[0]>bounds[2] or bounds[1]>bounds[3]: raise ValueError()
    irrelevant=req.get('irrelevant_features',{})
    if not isinstance(irrelevant,dict): raise ValueError()
    for feature in extraction['unsupported_detected']:
        decision=irrelevant.get(feature)
        if not _confirmed(decision) or not _string(decision.get('reason')): raise ValueError()
    if extraction.get('context') is not None or any('unsupported features' in str(w).lower() for w in extraction['warnings']): raise ValueError()
    for key,entry in selections.items():
        if not isinstance(entry,dict) or set(entry)!={'source','decision','task_id','version_id','source_sha256'}: raise ValueError()
        if entry['task_id']!=envelope['task_id'] or entry['version_id']!=envelope['version_id']: raise ValueError()
        source=entry['source']; decision=entry['decision']
        if not isinstance(source,dict) or not isinstance(decision,dict): raise ValueError()
        options=[]
        for c in extraction['candidates']:
            if c.get('parameter')==key and _in_area(c,areas): options.append(dict(c,id=_id(c),source='file'))
        if not isinstance(contexts.get(key,[]),list): raise ValueError()
        for c in contexts.get(key,[]):
            if not isinstance(c,dict) or not _string(c.get('id')): raise ValueError()
            options.append(dict(c,id='context:'+c['id'],source='context'))
        if len({c['id'] for c in options})!=len(options) or not any(_same(source,c) for c in options): raise ValueError()
        if decision.get('selected_id')!=source.get('id'): raise ValueError()
        if key in decisions:
            if not _same(decision,decisions[key]) or not _confirmed(decision): raise ValueError()
            if len(options)>1 and (set(decision.get('rejected_ids',[]))!={c['id'] for c in options if c['id']!=source['id']} or not _string(decision.get('reason'))): raise ValueError()
        elif len(options)!=1 or not _same(decision,{'selected_id':source['id'],'method':'unique_candidate','reason':'Единственный пригодный кандидат без неразрешённых альтернатив.'}): raise ValueError()
        value=source.get('cached_value') if source.get('formula') else source.get('value')
        if not isinstance(value,(int,float)) or isinstance(value,bool): raise ValueError()
        if source.get('source')=='file':
            if entry['source_sha256']!=envelope['expected_sha256'] or source.get('usable') is not True or source.get('period_conflict') or source.get('cached_type')=='e': raise ValueError()
        elif source.get('source')=='context':
            if entry['source_sha256'] is not None or not _confirmed(source) or source.get('context_version')!=envelope['context_version']: raise ValueError()
        else: raise ValueError()
        spec=expected[key]
        if isinstance(spec,dict) and spec.get('require_unit') and not _string(source.get('unit')): raise ValueError()
    for group in groups:
        units=[selections[k]['source'].get('unit') for k in group['fields']]
        if not all(_string(u) for u in units) or len({_unit_key(u) for u in units})!=1: raise ValueError()
    declared=_currency_unit(req['methodology']['currency'])
    if not declared: raise ValueError()
    for key,entry in selections.items():
        source=entry['source']; period=source.get('period')
        if _string(period) and re.sub(r'\s+','',period).casefold()!=re.sub(r'\s+','',req['methodology']['period']).casefold(): raise ValueError()
        if key in ('income_delta','expense_reduction','incremental_cost','loss_before','loss_after'):
            unit=_currency_unit(source.get('unit'))
            if not unit or re.sub(r'\s+','',unit).casefold()!=re.sub(r'\s+','',declared).casefold(): raise ValueError()
    return True

def process(envelope,path):
    data=_read_snapshot(path)
    digest=hashlib.sha256(data).hexdigest()
    if digest!=envelope['expected_sha256']: return _fail('hash_mismatch','Хеш файла не совпадает с версией задания.',envelope,digest)
    req=dict(envelope['context'])
    for key in ('task_id','version_id','context_version'): req[key]=envelope[key]
    # Parse a private snapshot of the exact bytes just hashed. The provided
    # path is never passed through to the parser, avoiding a second source read.
    try:
        with tempfile.TemporaryDirectory(prefix='gpb-parser-') as directory:
            snapshot=Path(directory)/'source.xlsx'
            fd=os.open(snapshot,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
            with os.fdopen(fd,'wb') as f: f.write(data)
            extraction=parse(snapshot,task_id=envelope['task_id'],version_id=envelope['version_id'])
        frozen_extraction=_encode(extraction)
        if req.get('gate_mode') in (None, 'document_sufficiency'):
            req['import_money'] = True
        frozen_request=_encode(req)
        result=precheck(extraction,req)
        if _encode(extraction)!=frozen_extraction or _encode(req)!=frozen_request:
            return _fail('invalid_precheck_result','Исходное извлечение или контекст были изменены.',envelope,digest)
    except ParserError as e:
        return _fail(e.code,'Не удалось обработать XLSX.',envelope,digest)
    except OSError:
        return _fail('temporary_storage_failure','Не удалось подготовить файл для обработки.',envelope,digest)
    except Exception:
        return _fail('adapter_failure','Технический сбой адаптера.',envelope,digest)
    if extraction.get('source_sha256')!=digest:
        return _fail('identity_mismatch','Идентичность обработанного файла не совпадает.',envelope,digest)
    if not isinstance(result,dict) or result.get('status') not in ('ready_for_ai','needs_clarification','processing_failed'):
        return _fail('invalid_precheck_result','Некорректный результат предварительной проверки.',envelope,digest)
    if any(result.get(key)!=envelope[key] for key in ('task_id','version_id','context_version')) or result.get('source_sha256')!=digest:
        return _fail('identity_mismatch','Идентичность предварительной проверки не совпадает.',envelope,digest)
    payload=result.get('ai_input')
    if result['status']=='ready_for_ai':
        if not isinstance(payload,dict) or payload.get('source_sha256')!=digest or any(payload.get(k)!=envelope[k] for k in ('task_id','version_id','context_version')):
            return _fail('identity_mismatch','Идентичность пакета для ИИ не совпадает.',envelope,digest)
        try: payload_size=len(_encode(payload))
        except (ValueError,TypeError,KeyError,AttributeError,RecursionError): return _fail('invalid_precheck_result','Некорректный пакет предварительной проверки.',envelope,digest)
        if payload_size>MAX_OUTPUT:
            return _fail('ai_input_too_large','Размер пакета для ИИ превышает допустимый предел.',envelope,digest)
        try: _validate_ready(payload,extraction,req,envelope,result)
        except (ValueError,TypeError,KeyError,AttributeError,RecursionError): return _fail('invalid_precheck_result','Некорректный или неполный пакет предварительной проверки.',envelope,digest)
    elif payload is not None:
        return _fail('invalid_precheck_result','Некорректный пакет предварительной проверки.',envelope,digest)
    out=dict(result)
    out['adapter_schema_version']='adapter-1.0'
    out['initiative_id']=envelope['expected_initiative_id']
    try:
        out['rules_version']=load_rules()['version'] if req.get('gate_mode')=='methodology_profile' else SIMPLE_POLICY
        if payload and payload.get('rules_version')!=out['rules_version']:
            return _fail('identity_mismatch','Версия правил пакета не совпадает.',envelope,digest)
        result_size=len(_encode(out))
    except (OSError,ValueError,TypeError,KeyError,RecursionError):
        return _fail('invalid_precheck_result','Некорректный результат предварительной проверки.',envelope,digest)
    if result_size+1>MAX_OUTPUT:
        return _fail('result_too_large','Размер результата превышает допустимый предел.',envelope,digest)
    return out

def _save_new(path, payload):
    # Temp is in output directory; linking creates output exclusively, so input,
    # symlinks, hardlinks and existing outputs are never overwritten.
    tmp=None
    try:
        with tempfile.NamedTemporaryFile(mode='wb',dir=Path(path).parent,prefix='.gpb-result-',delete=False) as f:
            tmp=f.name;f.write(payload);f.flush();os.fsync(f.fileno())
        os.link(tmp,path,follow_symlinks=False)
    finally:
        if tmp:
            try:os.unlink(tmp)
            except OSError:pass

def main(argv=None):
    p=argparse.ArgumentParser(description='Локальный адаптер предварительной проверки XLSX.')
    p.add_argument('input');p.add_argument('request');p.add_argument('output')
    args=p.parse_args(argv);identity=None;digest=None
    try:
        try:
            fd=os.open(args.request,os.O_RDONLY | getattr(os,'O_CLOEXEC',0) | getattr(os,'O_NOFOLLOW',0))
            with os.fdopen(fd,'rb') as f:
                if not stat.S_ISREG(os.fstat(f.fileno()).st_mode): raise Failure('invalid_request','Некорректный файл запроса.')
                raw=f.read(MAX_REQUEST+1)
        except OSError as e: raise Failure('invalid_request','Не удалось прочитать файл запроса.') from e
        if len(raw)<=MAX_REQUEST:
            try:
                preview=json.loads(raw)
                if isinstance(preview,dict):
                    identity={k:preview[k] for k in ('task_id','version_id','context_version','expected_initiative_id') if _string(preview.get(k)) and len(preview[k])<=256}
            except (ValueError,UnicodeDecodeError,RecursionError): pass
        identity=_check_request(raw)
        result=process(identity,args.input)
    except Failure as e:
        result=_fail(e.code,e.message,identity,digest)
    except Exception:
        # Do not log paths, contents, exception messages or tracebacks.
        result=_fail('adapter_failure','Технический сбой адаптера.',identity,digest)
    try:
        encoded=_encode(result)
        if len(encoded)+1>MAX_OUTPUT: encoded=_encode(_fail('result_too_large','Размер результата превышает допустимый предел.',identity,result.get('source_sha256')))
        _save_new(args.output,encoded+b'\n')
    except Exception:
        return 1
    return 1 if result['status']=='processing_failed' else 0
if __name__=='__main__': sys.exit(main())
