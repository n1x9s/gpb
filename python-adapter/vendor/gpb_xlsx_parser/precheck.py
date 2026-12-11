"""Local, human-confirmed data sufficiency check; no model invocation."""
import copy
import json
import math
import re
from pathlib import Path
from openpyxl.utils.cell import range_boundaries, coordinate_from_string, column_index_from_string
from .parser import unit_from

RULES=Path(__file__).with_name('precheck_profiles.json')

def load_rules(path=None):
    return json.loads(Path(path or RULES).read_text(encoding='utf-8'))

def _text(x): return isinstance(x,str) and bool(x.strip())
def _currency_unit(text):
    if not _text(text): return None
    # An optional Russian preposition describes the unit; it is not a scale.
    expression=re.sub(r'(?i)^\s*в\s+', '', text.strip())
    unit=unit_from(expression)
    if not unit or re.sub(r'\s+','',unit).casefold()!=re.sub(r'\s+','',expression).casefold(): return None
    if not re.search(r'(?i)(?:руб|у\.\s*е\.|ден\.\s*ед\.)',unit): return None
    return unit
def _unit_key(value):
    unit=re.sub(r'\s+','',value).casefold()
    if unit in ('ч','ч.','час','час.','часа','часы','часов'): return 'час'
    if unit in ('мин','мин.','минута','минуты','минут'): return 'минута'
    return unit
def _confirmed(obj): return isinstance(obj,dict) and obj.get('confirmed') is True and _text(obj.get('provenance'))
def _num(v): return isinstance(v,(int,float)) and not isinstance(v,bool) and math.isfinite(v)
def _id(c): return 'file:'+json.dumps([c['sheet'],c['label_coordinate'],c['value_coordinate']],ensure_ascii=False,separators=(',',':'))
def _in_area(c,areas):
    for a in areas:
        if a.get('sheet')!=c.get('sheet') or not _confirmed(a): continue
        try:
            x1,y1,x2,y2=range_boundaries(a['range'])
            if not all(isinstance(x,int) for x in (x1,y1,x2,y2)): continue
            def inside(coord):
                col,row=coordinate_from_string(coord); col=column_index_from_string(col)
                return x1<=col<=x2 and y1<=row<=y2
            if inside(c['label_coordinate']) and inside(c['value_coordinate']): return True
        except (ValueError,TypeError,KeyError): continue
    return False

def _precheck_legacy(extraction, request, rules=None):
    """Use a complete parser result and explicit, versioned human confirmations.

    This is sufficiency checking, not validation of financial claims.
    """
    req=request if isinstance(request,dict) else {}
    result={'schema_version':'precheck-1.0','status':None,'task_id':req.get('task_id'),'version_id':req.get('version_id'),'source_sha256':extraction.get('source_sha256') if isinstance(extraction,dict) else None,'profile':req.get('profile'),'context_version':req.get('context_version'),'questions':[],'draft_selection':{},'ai_input':None,'error':None}
    def failure(code,message):
        result['status']='processing_failed'; result['error']={'code':code,'message':message}; return result
    if not isinstance(extraction,dict) or extraction.get('processing_status')!='completed':
        return failure('extraction_failed','Обработка файла не завершена.',) if not isinstance(extraction,dict) else _extraction_failure(result,extraction)
    if not isinstance(request,dict): return failure('invalid_request','Некорректный запрос предварительной проверки.')
    if not (isinstance(extraction.get('sheets'),list) and isinstance(extraction.get('candidates'),list) and isinstance(extraction.get('warnings'),list) and isinstance(extraction.get('limitations'),list) and isinstance(extraction.get('unsupported_detected'),list) and re.fullmatch(r'[0-9a-f]{64}',str(extraction.get('source_sha256','')))):
        return failure('incomplete_extraction','Результат извлечения неполон или не имеет хеша.')
    if not _text(req.get('task_id')) or not _text(req.get('version_id')) or any(extraction.get(k)!=req.get(k) for k in ('task_id','version_id')):
        return failure('identity_mismatch','Нужны совпадающие task_id и version_id извлечения и запроса.')
    try:
        rules=load_rules() if rules is None else rules
        if not isinstance(rules,dict) or not _text(rules.get('version')) or not isinstance(rules.get('profiles'),dict): raise ValueError()
    except (OSError,ValueError,TypeError,json.JSONDecodeError): return failure('invalid_rules','Некорректные правила проверки.')
    profile=rules['profiles'].get(req.get('profile')) if _text(req.get('profile')) else None
    questions=result['questions']
    def ask(key,name,status,action,options=None): questions.append({'parameter':key,'name':name,'status':status,'action':action,'candidates':options or []})
    if isinstance(profile,dict) and profile.get('methodology_based') is True:
        # External JSON may not silently replace the methodology matrix while
        # presenting itself as the built-in version.
        try: canonical=load_rules()
        except (OSError,ValueError,TypeError,json.JSONDecodeError): return failure('invalid_rules','Встроенные правила недоступны.')
        if rules.get('version')!=canonical.get('version') or profile!=canonical.get('profiles',{}).get(req.get('profile')):
            ask(None,'Применимость методологии','ambiguous','Изменённый профиль требует отдельного согласования; готовность по нему не установлена.')
            result['status']='needs_clarification';return result
        profile=copy.deepcopy(profile)
        methodology=req.get('methodology') if isinstance(req.get('methodology'),dict) else {}
        method=methodology.get('method')
        methods=profile.get('methods',{})
        valid_method=isinstance(method,str) and isinstance(methods,dict) and method in methods
        if not (_confirmed(methodology) and _text(methodology.get('version'))):
            ask(None,'Методология','ambiguous','Подтвердите версию методологии и источник описания расчёта.')
        for field,title in [('baseline','База сравнения'),('process_scope','Границы процесса'),('attribution_source','Обоснование влияния ИИ'),('period','Период оценки'),('currency','Валюта и масштаб'),('financial_basis','Основа PnL или CF'),('assessment_type','Прогноз или факт'),('evidence','Источники и подтверждения')]:
            if not _text(methodology.get(field)): ask(None,title,'not_found','Укажите '+title.lower()+' и источник в описании расчёта.')
        if methodology.get('financial_basis') not in ('PnL','CF') and _text(methodology.get('financial_basis')): ask(None,'Основа PnL или CF','ambiguous','Укажите PnL или CF; показатели не смешиваются.')
        if methodology.get('assessment_type') not in ('forecast','actual') and _text(methodology.get('assessment_type')): ask(None,'Прогноз или факт','ambiguous','Укажите forecast или actual.')
        if not valid_method: ask(None,'Вариант расчёта','ambiguous','Выберите и подтвердите применимый вариант расчёта для профиля.')
        components=methodology.get('components') if isinstance(methodology.get('components'),dict) else {}
        required={}; derived=[]
        for key,title in [('income_delta','Дополнительный доход'),('expense_reduction','Сокращение сопоставимых расходов'),('incremental_cost','Дополнительные расходы')]:
            decision=components.get(key)
            if not (_confirmed(decision) and decision.get('status') in ('direct','derived','not_applicable') and (decision.get('status')!='not_applicable' or _text(decision.get('reason')))):
                ask(key,title,'ambiguous','Укажите, применим ли компонент и откуда он берётся; пропуск не означает ноль.')
                continue
            if decision['status']=='direct': required[key]={'name':title,'type':'number','require_unit':True}
            elif decision['status']=='derived':
                if key=='incremental_cost': ask(key,title,'ambiguous','Укажите дополнительные расходы напрямую или обоснуйте неприменимость.')
                else: derived.append(key)
        if len(derived)>1: ask(None,'Разделение компонентов','ambiguous','Обоснуйте раздельные источники компонентов, чтобы исключить двойной учёт; текущий вариант допускает один производный компонент.')
        if not any(isinstance(components.get(k),dict) and components[k].get('status') in ('direct','derived') for k in ('income_delta','expense_reduction')):
            ask(None,'Состав эффекта','ambiguous','Укажите применимый компонент дохода или сокращения расходов либо уточните назначение расчёта.')
        if derived and valid_method:
            if method=='direct': ask(None,'Вариант расчёта','ambiguous','Для производного компонента выберите вариант с исходными показателями.')
            elif (req.get('profile')=='labor' and derived!=['expense_reduction']) or (req.get('profile')=='sales' and derived!=['income_delta']):
                ask(None,'Вид эффекта','ambiguous','Уточните связь показателей выбранного варианта с компонентом эффекта.')
            else: required.update(methods[method]['required'])
            if not _text(methodology.get('formula_source')): ask(None,'Формула и перевод в деньги','not_found','Укажите формулу и источник, связывающий показатели с денежным компонентом.')
            if req.get('profile')=='labor' and not _text(methodology.get('financial_realization_source')):
                ask(None,'Реализация экономии','not_found','Укажите источник механизма денежной реализации высвобождённого ресурса либо уточните тип оценки.')
            if req.get('profile')=='labor' and method=='per_operation':
                coverage=methodology.get('coverage')
                if not (_confirmed(coverage) and coverage.get('mode') in ('included_in_volume','apply_to_volume')):
                    ask(None,'Охват операций','ambiguous','Укажите, уже включён ли охват в объём, или требуется применить его отдельно.')
                elif coverage['mode']=='apply_to_volume': required['coverage']='Доля охвата'
        # Unit presence is needed for measured times and hourly rates; it is
        # not inferred from proximity or silently manufactured.
        for field in ('unit_time','time_after','hour_cost','effort_before','effort_after','loss_before','loss_after'):
            if field in required: required[field]={'name':required[field],'type':'number','require_unit':True}
        profile['required']=required
        profile['comparison_groups']=[]
        if 'unit_time' in required and 'time_after' in required:
            profile['comparison_groups'].append({'id':'time_units','kind':'unit','fields':['unit_time','time_after'],'unknown':'clarify'})
        if 'effort_before' in required and 'effort_after' in required:
            profile['comparison_groups'].append({'id':'effort_units','kind':'unit','fields':['effort_before','effort_after'],'unknown':'clarify'})
        if 'loss_before' in required and 'loss_after' in required:
            profile['comparison_groups'].append({'id':'loss_units','kind':'unit','fields':['loss_before','loss_after'],'unknown':'clarify'})
        money=[k for k in ('income_delta','expense_reduction','incremental_cost') if k in required]
        if len(money)>1: profile['comparison_groups'].append({'id':'direct_money_units','kind':'unit','fields':money,'unknown':'clarify'})
        profile['methodology_selection']=copy.deepcopy(methodology)
    if isinstance(profile,dict) and profile.get('methodology_based') is not True:
        ask(None,'Применимость методологии','ambiguous','Этот произвольный профиль не содержит согласованных правил применимости; используйте профиль по методологии или подготовьте обоснованные правила.')
    if not isinstance(profile,dict) or not isinstance(profile.get('required'),dict) or not profile['required']=={} and not all(_text(k) and ( _text(v) or isinstance(v,dict) and _text(v.get('name'))) for k,v in profile['required'].items()):
        ask(None,'Профиль и правила','not_found','Укажите профиль с версией и явно определёнными обязательными параметрами.'); result['status']='needs_clarification'; return result
    if not profile['required'] and not profile.get('methodology_based'):
        ask(None,'Профиль и правила','not_found','Определите обязательные параметры профиля.'); result['status']='needs_clarification'; return result
    # Reject incomplete/inconsistent extraction rather than trusting detached candidates.
    try:
        sheet_map={s['name']:{c['coordinate']:c for c in s['cells']} for s in extraction['sheets']}
        if len(sheet_map)!=len(extraction['sheets']): raise ValueError()
        for c in extraction['candidates']:
            sheet=sheet_map[c['sheet']]; label=sheet[c['label_coordinate']]; value=sheet[c['value_coordinate']]
            if c.get('label')!=label.get('value') or any(c.get(k)!=value.get(k) for k in ('value','formula','cached_value','cached_type')): raise ValueError()
    except (KeyError,TypeError,ValueError): return failure('incomplete_extraction','Кандидаты не соответствуют исходным извлечённым ячейкам.')
    initiative=req.get('initiative'); areas=req.get('areas',[]); contexts=req.get('context_sources',{}); selections=req.get('selection',{})
    if not isinstance(areas,list) or not isinstance(contexts,dict) or not isinstance(selections,dict): return failure('invalid_request','Области, источники контекста или карта выбора имеют неверный формат.')
    if not (_confirmed(initiative) and _text(initiative.get('initiative_id')) and _text(initiative.get('name')) and _text(req.get('context_version'))):
        ask(None,'Инициатива и версия контекста','ambiguous','Подтвердите инициативу, источник подтверждения и новую версию контекста.')
    if any(not isinstance(a,dict) for a in areas): return failure('invalid_request','Некорректная область.')
    if not areas and not contexts: ask(None,'Область инициативы','ambiguous','Подтвердите область одной инициативы или предоставьте подтверждённый структурированный контекст; автоматическое выделение области не поддерживается.')
    def valid_area(a):
        if not (_confirmed(a) and _text(a.get('sheet')) and a['sheet'] in sheet_map and _text(a.get('range'))): return False
        try:
            x1,y1,x2,y2=range_boundaries(a['range'])
            return all(isinstance(v,int) and v>0 for v in (x1,y1,x2,y2)) and x1<=x2 and y1<=y2
        except (ValueError,TypeError): return False
    if any(not valid_area(a) for a in areas): ask(None,'Область инициативы','ambiguous','Подтвердите существующий лист, корректный диапазон и основание принадлежности области одной инициативе.')
    if extraction.get('context') is not None:
        ask(None,'Контекст извлечения','ambiguous','Перенесите контекст извлечения в подтверждённые структурированные источники запроса и повторите извлечение без неразрешённого контекста.')
    parser_scope=extraction.get('scope')
    if not isinstance(parser_scope,dict) or parser_scope.get('sheet') is not None or parser_scope.get('range') is not None: return failure('incomplete_extraction','Для проверки требуется полный поиск кандидатов по книге.')
    unresolved=[]
    for feature in extraction['unsupported_detected']:
        decisions=req.get('irrelevant_features',{})
        decision=decisions.get(feature) if isinstance(decisions,dict) else None
        if not (_confirmed(decision) and _text(decision.get('reason'))): unresolved.append(feature)
    if unresolved: ask(None,'Необработанные источники','unavailable','Подтвердите с основанием, что эти источники не нужны, либо предоставьте данные в читаемом виде.',unresolved)
    if any('unsupported features' in str(w).lower() for w in extraction['warnings']):
        ask(None,'Ограничения чтения','unavailable','Уточните значимость неподдержанных возможностей файла и предоставьте читаемые данные.')
    selected={}
    for key,spec in profile['required'].items():
        spec={'name':spec} if isinstance(spec,str) else spec; name=spec['name']; expected_type=spec.get('type','text' if key in ('period','unit') else 'number')
        if expected_type not in ('number','text') or not isinstance(spec.get('require_period',False),bool) or not isinstance(spec.get('require_unit',False),bool): return failure('invalid_rules','Неверные требования к параметру.')
        options=[]
        try:
            for c in extraction['candidates']:
                if c.get('parameter')==key and _in_area(c,areas):
                    cc=copy.deepcopy(c); cc['id']=_id(c); cc['source']='file'; options.append(cc)
            sources=contexts.get(key,[])
            if not isinstance(sources,list): return failure('invalid_request','Источники контекста должны быть списками.')
            for c in sources:
                if not isinstance(c,dict) or not _text(c.get('id')): return failure('invalid_request','У источника контекста должен быть id.')
                cc=copy.deepcopy(c);cc['id']='context:'+c['id'];cc['source']='context';options.append(cc)
        except (KeyError,TypeError): return failure('incomplete_extraction','Некорректная запись кандидата.')
        ids=[o['id'] for o in options]
        if len(set(ids))!=len(ids): return failure('invalid_request','Источники параметра имеют повторяющиеся идентификаторы.')
        valid=[]
        for o in options:
            val=o.get('cached_value') if o['source']=='file' and o.get('formula') else o.get('value')
            usable=(_num(val) if expected_type=='number' else _text(val))
            if o['source']=='file': usable=usable and o.get('usable') is True and not o.get('period_conflict') and o.get('cached_type')!='e'
            else: usable=usable and _confirmed(o) and _text(o.get('context_version')) and o.get('context_version')==req.get('context_version')
            if spec.get('require_period'): usable=usable and _text(o.get('period'))
            if spec.get('require_unit'): usable=usable and _text(o.get('unit'))
            if usable: valid.append(o)
        if len(valid)==1 and len(options)==1: result['draft_selection'][key]=valid[0]['id']
        choice=selections.get(key); chosen=None
        # Unique valid source in a confirmed area/context needs no per-cell approval.
        if len(valid)==1 and len(options)==1 and choice is None:
            chosen=valid[0]
            choice={'selected_id':chosen['id'],'method':'unique_candidate','reason':'Единственный пригодный кандидат без неразрешённых альтернатив.'}
        if isinstance(choice,dict) and choice.get('confirmed') is True and _text(choice.get('provenance')):
            chosen=next((x for x in valid if x['id']==choice.get('selected_id')),None)
            if chosen and len(options)>1:
                rejected=choice.get('rejected_ids')
                if not isinstance(rejected,list) or set(rejected)!=set(ids)-{chosen['id']} or not _text(choice.get('reason')): chosen=None
        if chosen:
            selected[key]={'source':copy.deepcopy(chosen),'decision':copy.deepcopy(choice),'task_id':req['task_id'],'version_id':req['version_id'],'source_sha256':extraction['source_sha256'] if chosen['source']=='file' else None} 
        elif not options: ask(key,name,'not_found','Не удалось найти параметр в подтверждённой области. Укажите источник и значение.',options)
        elif not valid: ask(key,name,'unavailable','Уточните пригодное значение, единицу/период или предоставьте сохранённое значение формулы.',options)
        else: ask(key,name,'ambiguous','Подтвердите источник; при альтернативных значениях укажите отклонённые источники и основание.',options)
    # Explicit, profile-specific comparison groups. Conservative compatibility
    # defaults preserve older rules that explicitly require both money units or
    # a scenario period and per-field periods.
    groups=profile.get('comparison_groups')
    if groups is None:
        groups=[]
        def field_rule(key):
            v=profile['required'][key]
            return v if isinstance(v,dict) else {}
        if all(k in profile['required'] and field_rule(k).get('require_unit') is True for k in ('income','cost')):
            groups.append({'id':'income_cost_unit','kind':'unit','fields':['income','cost'],'unknown':'clarify','origin':'default:required_income_cost_units'})
        if 'period' in profile['required']:
            fields=['period']+[k for k in profile['required'] if k!='period' and field_rule(k).get('require_period') is True]
            if len(fields)>1: groups.append({'id':'scenario_period','kind':'period','fields':fields,'unknown':'clarify','origin':'default:scenario_period'})
    if not isinstance(groups,list): return failure('invalid_rules','Некорректные группы сопоставимости.')
    result['comparison_groups']=copy.deepcopy(groups)
    for group in groups:
        if not isinstance(group,dict) or not _text(group.get('id')) or group.get('kind') not in ('unit','period') or not isinstance(group.get('fields'),list) or len(group['fields'])<2 or any(not _text(k) or k not in profile['required'] for k in group['fields']) or len(set(group['fields']))!=len(group['fields']) or group.get('unknown','clarify') not in ('clarify','allow'):
            return failure('invalid_rules','Некорректная группа сопоставимости.')
        evidence=[]
        for key in group['fields']:
            entry=selected.get(key)
            if not entry: continue
            source=entry['source']; kind=group['kind']
            # The dedicated period parameter stores its period as the value, not metadata.
            if kind=='period' and key=='period':
                value=source.get('cached_value') if source.get('formula') else source.get('value')
            else: value=source.get(kind)
            evidence.append({'parameter':key,'name':(profile['required'][key] if isinstance(profile['required'][key],str) else profile['required'][key]['name']),'value':value,'source_id':source['id'],'sheet':source.get('sheet'),'label_coordinate':source.get('label_coordinate'),'value_coordinate':source.get('value_coordinate')})
        if len(evidence)<2: continue
        known=[x['value'] for x in evidence if _text(x['value'])]
        # Compare representations conservatively: no currency conversion, implied
        # scaling, calendar inference, or proof of financial comparability.
        normalized={(_unit_key(v) if group['kind']=='unit' else re.sub(r'\s+','',v).casefold()) for v in known}
        if len(normalized)>1 or (len(known)<len(evidence) and group.get('unknown','clarify')=='clarify'):
            name='Единицы выбранных данных' if group['kind']=='unit' else 'Периоды выбранных данных'
            ask(None,name,'ambiguous','Уточните сопоставимость указанных полей; автоматическое приведение и финансовый вывод не выполнялись.',evidence)
    methodology=profile.get('methodology_selection')
    if methodology and _text(methodology.get('period')):
        expected=re.sub(r'\s+','',methodology['period']).casefold()
        declared_currency=_currency_unit(methodology.get('currency'))
        if not declared_currency:
            ask(None,'Валюта и масштаб','ambiguous','Укажите распознаваемую валюту и масштаб; автоматическое приведение не выполняется.')
        for key,entry in selected.items():
            source=entry['source']; period=source.get('period')
            if key in ('income_delta','expense_reduction','incremental_cost','loss_before','loss_after') and declared_currency and _text(source.get('unit')):
                observed_unit=_currency_unit(source['unit'])
                if not observed_unit or re.sub(r'\s+','',observed_unit).casefold()!=re.sub(r'\s+','',declared_currency).casefold():
                    ask(key,profile['required'][key]['name'],'ambiguous','Единица денежного компонента отличается от валюты и масштаба расчёта или не распознана полностью.',[{'unit':source['unit'],'source_id':source['id'],'sheet':source.get('sheet'),'value_coordinate':source.get('value_coordinate')},{'unit':declared_currency,'source':'methodology','provenance':methodology.get('provenance')}])
            if _text(period) and re.sub(r'\s+','',period).casefold()!=expected:
                ask(key,profile['required'][key] if isinstance(profile['required'][key],str) else profile['required'][key]['name'],'ambiguous','Период показателя отличается от подтверждённого периода расчёта; уточните сопоставимость.',[{'period':period,'source_id':source['id'],'sheet':source.get('sheet'),'value_coordinate':source.get('value_coordinate')},{'period':methodology['period'],'source':'methodology','provenance':methodology.get('provenance')}])
    if questions: result['status']='needs_clarification'; return result
    result['status']='ready_for_ai'
    result['ai_input']={'schema_version':'ai-input-1.0','task_id':req['task_id'],'version_id':req['version_id'],'source_sha256':extraction['source_sha256'],'profile':req['profile'],'rules_version':rules['version'],'comparison_groups':copy.deepcopy(groups),'applied_requirements':copy.deepcopy(profile['required']),'methodology':copy.deepcopy(profile.get('methodology_selection')),'rules_notice':rules.get('notice'),'initiative':copy.deepcopy(initiative),'areas':copy.deepcopy(areas),'context_version':req['context_version'],'selected_fields':selected,'context_sources':copy.deepcopy(contexts),'irrelevant_features':copy.deepcopy(req.get('irrelevant_features',{})),'extraction':copy.deepcopy(extraction),'note':'Локальный пакет; ИИ не запущен. Формулы не пересчитывались, свежесть кешей не подтверждена.'}
    return result

def _extraction_failure(result,extraction):
    result['status']='processing_failed'; result['task_id']=result['task_id'] or extraction.get('task_id'); result['version_id']=result['version_id'] or extraction.get('version_id'); result['error']=copy.deepcopy(extraction.get('error')) or {'code':'extraction_failed','message':'Обработка файла не завершена.'}; return result


def precheck(extraction,request,rules=None):
    """Prepare bounded evidence for AI, without claiming financial completeness.

    Previous matrix gate remains opt-in via gate_mode=methodology_profile.
    """
    if isinstance(request,dict) and request.get('gate_mode')=='methodology_profile':
        return _precheck_legacy(extraction,request,rules)
    from .simple_precheck import simple_precheck
    return simple_precheck(extraction,request,rules)
