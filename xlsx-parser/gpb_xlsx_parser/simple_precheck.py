"""Conservative document-sufficiency gate; it does not assess finances."""
import copy
import json
import math
import re
from openpyxl.utils.cell import range_boundaries, coordinate_from_string, column_index_from_string, get_column_letter
from .precheck import _text, _confirmed, _extraction_failure, load_rules, _in_area, _id
from .parser import numeric_text_candidate

POLICY='document-sufficiency-2026-12-11-v1'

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
    if valid_areas and (not evidence or not labels):ask('calculation_data','Данные расчёта','not_found','В выбранной области не удалось найти числовые данные и поясняющие подписи; укажите область или предоставьте расчёт.')
    # Recognition is intentionally narrow: do not claim a financial model is
    # complete merely because a year, an ID or an unrelated number exists.
    financial_keys={'net_effect','income_delta','expense_reduction','incremental_cost','income','cost','effect','operation_volume','unit_time','time_after','hour_cost','effort_before','effort_after','exposure','conversion','conversion_delta','deal_income','deal_margin','coverage','loss_before','loss_after','error_rate','error_rate_after','incident_cost'}
    recognized=[c for c in extraction['candidates'] if c.get('parameter') in financial_keys and c.get('usable') is True and _in_area(c,scope_areas)]
    found={c['parameter'] for c in recognized}
    # Evidence references only heuristic candidates, not arbitrary numbers such
    # as a year in a header. The complete raw extraction remains unchanged.
    raw_evidence=evidence
    candidate_locations={(c['sheet'],c['value_coordinate']) for c in recognized}
    evidence=[ref for ref in evidence if (ref['sheet'],ref['coordinate']) in candidate_locations]
    if valid_areas and raw_evidence and labels and not found:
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
    if found and found.issubset({'incremental_cost','cost'}):
        ask('effect_basis','Основание эффекта','not_found','Найдены только расходы. Укажите данные о выгоде или эффекте либо предоставьте основание расчёта.')
    if method is None and found.intersection(labor_clues) and len(found.intersection(labor_clues))<3 and not found.intersection(direct_clues):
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
    if invalid: ask('value_type','Неоднозначное значение','ambiguous','Уточните непригодные или неоднозначные значения показателей.',invalid)
    def source_options(key):
        sources=req.get('context_sources',{}).get(key,[])
        if not isinstance(sources,list) or any(not isinstance(v,dict) or not _text(v.get('id')) for v in sources):
            return None
        options=[dict(c,id=_id(c),source='file') for c in extraction['candidates'] if c.get('parameter')==key and _in_area(c,scope_areas)]
        options += [dict(c,id='context:'+c['id'],source='context') for c in sources]
        if len({c['id'] for c in options})!=len(options):return None
        return options
    def valid_selection(key,options):
        decision=req.get('selection',{}).get(key)
        if not _confirmed(decision) or not _text(decision.get('reason')):return False
        selected=decision.get('selected_id'); rejected=decision.get('rejected_ids')
        if not _text(selected) or not isinstance(rejected,list) or any(not _text(x) for x in rejected) or len(set(rejected))!=len(rejected):return False
        ids={o['id'] for o in options}
        if selected not in ids or set(rejected)!=ids-{selected}:return False
        choice=next(o for o in options if o['id']==selected)
        if choice['source']=='file':return choice.get('usable') is True
        value=choice.get('value')
        return bool(_confirmed(choice) and choice.get('context_version')==req.get('context_version') and value is not None and (not isinstance(value,float) or math.isfinite(value)))
    for key in set(req.get('context_sources',{})) | set(req.get('selection',{})):
        opts=source_options(key)
        if opts is None:return failure('invalid_request','Некорректные или повторяющиеся источники контекста.')
        if key in req.get('selection',{}) and not valid_selection(key,opts):
            result['questions'].append({'code':'source_conflict','parameter':key,'name':key,'status':'ambiguous','action':'Уточните источник и основание выбора.','candidates':opts})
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
        if not valid_selection(key,all_options):result['questions'].append({'code':'file_source_conflict','parameter':key,'name':key,'status':'ambiguous','action':'Уточните, какое значение относится к инициативе и периоду, либо сузьте область.','candidates':all_options})
    # Explicit external facts are not silently chosen over contradictory file facts.
    for key,sources in req.get('context_sources',{}).items():
        if not isinstance(sources,list) or any(not isinstance(v,dict) or not _text(v.get('id')) for v in sources):return failure('invalid_request','Некорректные источники контекста.')
        opts=[dict(c,id=_id(c),source='file') for c in extraction['candidates'] if c.get('parameter')==key and _in_area(c,scope_areas)]
        opts += [dict(c,id='context:'+c['id'],source='context') for c in sources]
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
    if unresolved_formula:ask('formula_cache','Значения формул','unavailable','Предоставьте сохранённые значения формул или уточните область.',unresolved_formula)
    if result['questions']:result['status']='needs_clarification';return result
    result['status']='ready_for_ai'
    result['comparison_groups']=[]
    result['ai_input']={'schema_version':'ai-input-2.0','task_id':req['task_id'],'version_id':req['version_id'],'source_sha256':extraction['source_sha256'],'profile':profile,'rules_version':POLICY,'methodology_rules_version':rules['version'],'gate_policy':POLICY,'initiative':copy.deepcopy(initiative),'areas':copy.deepcopy(areas),'resolved_areas':copy.deepcopy(scope_areas),'context_version':req['context_version'],'methodology':copy.deepcopy(req.get('methodology')),'context_sources':copy.deepcopy(req.get('context_sources',{})),'selection':copy.deepcopy(req.get('selection',{})),'irrelevant_features':copy.deepcopy(req.get('irrelevant_features',{})),'evidence':evidence,'extraction':copy.deepcopy(extraction),'note':'Данные передаются для анализа ИИ, финансовая достаточность и достоверность не подтверждены. Используйте данные только подтверждённых областей; остальные листы — контекст без автоматического объединения инициатив. Не объединяйте периоды, валюты, масштабы и инициативы без подтверждения; не подставляйте нули. Ссылки evidence — эвристические кандидаты, а не проверенные финансовые данные. Формулы не пересчитывались; кеш может быть устаревшим.'}
    return result
