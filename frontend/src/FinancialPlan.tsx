import { EstimateBreakdown } from './EstimateBreakdown';
import React, { useEffect, useRef, useState } from 'react';
import { ApiClient, ApiError, checkEstimates, money } from './apiClient';
import type { Card, Estimate, ImportedMoney } from './apiClient';
import { ImportedBreakdown } from './ImportedBreakdown';

type AmountField='income'|'payroll'|'infrastructure'|'equipment'|'hiring';
type Quarter={quarter:number;income:number;payroll:number;infrastructure:number;equipment:number;hiring:number};
type Plan={task_id:string;team:string;launch_year:number;effect_year:number;quarters:Quarter[];source:string};
type History=Plan&{actor:string;revision:number;version_no:number};
type DraftQuarter={quarter:string}&Record<AmountField,string>;
const fields:Array<[AmountField,string]>=[['income','Доход'],['payroll','Оплата труда'],['infrastructure','Инфраструктура'],['equipment','Оборудование'],['hiring','Найм']];
const blank=():DraftQuarter=>({quarter:'',income:'',payroll:'',infrastructure:'',equipment:'',hiring:''});
export function rublesToKopecks(value:string):number|null {const trimmed=value.trim();if(!/^\d+(?:[.,]\d{1,2})?$/.test(trimmed))return null;const [r,k='']=trimmed.replace(',','.').split('.');const n=BigInt(r)*100n+BigInt(k.padEnd(2,'0'));return n<=BigInt(Number.MAX_SAFE_INTEGER)?Number(n):null}
function rubles(value:number):string {return Number.isSafeInteger(value)&&value>=0?`${Math.floor(value/100)}.${String(value%100).padStart(2,'0')}`:''}
function draftFrom(q:Quarter):DraftQuarter {return {quarter:String(q.quarter),...Object.fromEntries(fields.map(([key])=>[key,rubles(q[key])]))} as DraftQuarter}
export function FinancialPlan({client,card,onUpdated,onPeriodPending}:{onPeriodPending?:(pending:boolean)=>void;client:ApiClient;card:Card;onUpdated:()=>Promise<unknown>}){
 const [period,setPeriod]=useState<Period>()
 const [estimates,setEstimates]=useState<Estimate[]>([]);
 const [imported,setImported]=useState<ImportedMoney[]>([]),[plan,setPlan]=useState<Plan|null>(null),[history,setHistory]=useState<History[]>([]),[canEdit,setCanEdit]=useState(false),[error,setError]=useState(''),[loading,setLoading]=useState(false),[editing,setEditing]=useState(false),[busy,setBusy]=useState(false),[reload,setReload]=useState(0),[team,setTeam]=useState(''),[source,setSource]=useState(''),[launch,setLaunch]=useState(''),[effect,setEffect]=useState(''),[quarters,setQuarters]=useState<DraftQuarter[]>([blank()]),[editRevision,setEditRevision]=useState<number|null>(null);const intent=useRef<{signature:string;key:string}|null>(null);
 useEffect(()=>{if(!card.current_task_id)return;let active=true;setLoading(true);setPeriod(undefined);setImported([]);setEstimates([]);setPlan(null);setHistory([]);setCanEdit(false);client.request<{period?:Period;can_edit:boolean;plan:Plan|null;history:History[];estimates?:Estimate[];imported?:ImportedMoney[]}>(`/api/v1/initiatives/${encodeURIComponent(card.id)}/financial-plan`).then(v=>{if(!v||typeof v.can_edit!=='boolean'||!Array.isArray(v.history))throw Error('Некорректный финансовый план.');if(v.imported!==undefined&&!Array.isArray(v.imported))throw Error('Некорректные данные импорта.');checkEstimates(v.estimates);if(active){setPeriod(v.period);onPeriodPending?.(!!v.period&&(!v.period.confirmed||!v.period.kind||(v.period.kind==='actual'&&!v.period.measurement)));setEstimates(v.estimates??[]);setImported(v.imported??[]);setPlan(v.plan);setHistory(v.history);setCanEdit(v.can_edit);setError('')}}).catch(e=>{if(active){setError(e instanceof Error?e.message:'Ошибка загрузки');if(e instanceof ApiError&&(e.status===403||e.status===404))void onUpdated()}}).finally(()=>{if(active)setLoading(false)});return()=>{active=false}},[client,card.id,card.current_task_id,card.processing_status,card.revision,reload]);
 const hasFileData=imported.length>0 || estimates.length>0;
 const edit=()=>{setEditRevision(card.revision);setTeam(plan?.team??'');setSource(plan?.source??'');setLaunch(plan?String(plan.launch_year):'');setEffect(plan?String(plan.effect_year):'');setQuarters(plan?.quarters?.length?plan.quarters.map(draftFrom):[blank()]);setEditing(true)};
 if(!card.current_task_id)return <section className="rule"><h2>Показатели для аналитики</h2><p>Показатели можно заполнить после рассмотрения версии.</p></section>;
 return <section className="rule"><h2>Показатели для аналитики</h2>{loading&&<p role="status">Загрузка показателей…</p>}{error&&<><p role="alert" className="error">{error}</p><button type="button" onClick={()=>setReload(n=>n+1)}>Обновить показатели</button></>}{period&&<PeriodConfirmation key={card.current_task_id+":"+card.revision} period={period} client={client} card={card} onUpdated={onUpdated}/>}{!period&&!loading&&!plan&&!error&&!hasFileData&&<p>Показатели не заполнены.</p>}{imported.length>0&&<ImportedBreakdown items={imported}/>} <EstimateBreakdown items={estimates}/>{hasFileData?(plan||history.length>0)&&<details><summary>Предыдущая квартальная детализация</summary><p>Эти сведения не прибавляются к данным из файла.</p>{plan&&<><p>Команда: {plan.team} · запуск: {plan.launch_year} · эффект: {plan.effect_year} · источник: {plan.source}</p><table><thead><tr><th>Квартал</th>{fields.map(([,title])=><th key={title}>{title}</th>)}</tr></thead><tbody>{plan.quarters.map(q=><tr key={q.quarter}><td>{q.quarter}</td>{fields.map(([key])=><td key={key}>{money(q[key])}</td>)}</tr>)}</tbody></table></>}{history.length>0&&<details><summary>История показателей</summary>{history.map((h,i)=><article key={`${h.revision}-${i}`}><p>Версия {h.version_no} · изменение {h.revision} · {h.actor} · {h.team} · источник: {h.source}</p><p>Год запуска: {h.launch_year} · год эффекта: {h.effect_year}</p>{h.quarters.map(q=><p key={q.quarter}>Квартал {q.quarter}: {fields.map(([key,title])=>`${title}: ${money(q[key])}`).join(' · ')}</p>)}</article>)}</details>}</details>:<>{plan&&<><p>Команда: {plan.team} · запуск: {plan.launch_year} · эффект: {plan.effect_year} · источник: {plan.source}</p><table><thead><tr><th>Квартал</th>{fields.map(([,title])=><th key={title}>{title}</th>)}</tr></thead><tbody>{plan.quarters.map(q=><tr key={q.quarter}><td>{q.quarter}</td>{fields.map(([key])=><td key={key}>{money(q[key])}</td>)}</tr>)}</tbody></table></>}{history.length>0&&<details><summary>История показателей</summary>{history.map((h,i)=><article key={`${h.revision}-${i}`}><p>Версия {h.version_no} · изменение {h.revision} · {h.actor} · {h.team} · источник: {h.source}</p><p>Год запуска: {h.launch_year} · год эффекта: {h.effect_year}</p>{h.quarters.map(q=><p key={q.quarter}>Квартал {q.quarter}: {fields.map(([key,title])=>`${title}: ${money(q[key])}`).join(' · ')}</p>)}</article>)}</details>}</>}{canEdit&&!editing&&!hasFileData&&<button type="button" onClick={edit}>{plan?'Изменить показатели':'Заполнить показатели'}</button>}
 {editing&&canEdit&&!loading&&!hasFileData&&<form onSubmit={async e=>{e.preventDefault();if(editRevision===null||editRevision!==card.revision){setError('Карточка изменилась. Сохраните введённые данные отдельно и заново откройте форму.');return}const launchYear=Number(launch),effectYear=Number(effect);const parsed=quarters.map(q=>({quarter:Number(q.quarter),...Object.fromEntries(fields.map(([key])=>[key,rublesToKopecks(q[key])]))} as {quarter:number}&Record<AmountField,number|null>));if(!team.trim()||!source.trim()||!Number.isInteger(launchYear)||launchYear<1900||launchYear>2200||!Number.isInteger(effectYear)||effectYear<1900||effectYear>2200||!quarters.length||new Set(parsed.map(q=>q.quarter)).size!==quarters.length||parsed.some(q=>!Number.isInteger(q.quarter)||q.quarter<1||q.quarter>4||fields.some(([key])=>q[key]===null))){setError('Укажите команду, источник, годы, разные кварталы и все суммы в рублях. Неизвестные значения нельзя считать нулём.');return}const payload={expected_revision:editRevision,task_id:card.current_task_id,team:team.trim(),source:source.trim(),launch_year:launchYear,effect_year:effectYear,quarters:parsed};const signature=JSON.stringify(payload);if(!intent.current||intent.current.signature!==signature)intent.current={signature,key:crypto.randomUUID()};setBusy(true);setError('');try{await client.json(`/api/v1/initiatives/${encodeURIComponent(card.id)}/financial-plan`,'PUT',payload,intent.current.key);intent.current=null;setEditing(false);await onUpdated();setReload(n=>n+1)}catch(e){setError(e instanceof Error?e.message:'Ошибка сохранения');if(e instanceof ApiError&&(e.status===403||e.status===404))void onUpdated()}finally{setBusy(false)}}}><p>Введите известные суммы в рублях; ноль вводится только для подтверждённого нулевого значения.</p><label>Команда <input required value={team} onChange={e=>setTeam(e.target.value)}/></label><label>Год запуска <input type="number" min="1900" max="2200" required value={launch} onChange={e=>setLaunch(e.target.value)}/></label><label>Год эффекта <input type="number" min="1900" max="2200" required value={effect} onChange={e=>setEffect(e.target.value)}/></label><label>Источник показателей <input required value={source} onChange={e=>setSource(e.target.value)}/></label>{quarters.map((q,i)=><fieldset key={i}><legend>Квартал {i+1}</legend><label>Номер квартала {i+1} <select value={q.quarter} onChange={e=>setQuarters(quarters.map((v,j)=>j===i?{...v,quarter:e.target.value}:v))}><option value="">Не выбран</option>{[1,2,3,4].map(n=><option key={n} value={n}>{n}</option>)}</select></label>{fields.map(([key,title])=><label key={key}>{title}, ₽ — квартал {i+1} <input inputMode="decimal" required value={q[key]} onChange={e=>setQuarters(quarters.map((v,j)=>j===i?{...v,[key]:e.target.value}:v))}/></label>)}{quarters.length>1&&<button type="button" onClick={()=>setQuarters(quarters.filter((_,j)=>j!==i))}>Удалить квартал {i+1}</button>}</fieldset>)}{quarters.length<4&&<button type="button" onClick={()=>setQuarters([...quarters,blank()])}>Добавить квартал</button>}{editRevision!==card.revision&&<p className="notice">Карточка изменилась. Скопируйте введённые данные и заново откройте форму.</p>}<button disabled={busy||editRevision!==card.revision}>Сохранить показатели</button> <button type="button" onClick={()=>setEditing(false)}>Отмена</button></form>}
 </section>
}

type Measurement = {source:string;details:string;kopecks:number}
function amountInput(value:number){
 return (value<0?'-':'')+rubles(Math.abs(value))
}
function measuredAmount(text:string){
 const raw=text.trim().replace(/[ \u00a0\u202f]/g,'').replace(/^−/,'-')
 const value=rublesToKopecks(raw.replace(/^-/,''))
 return value===null?null:raw.startsWith('-')?-value:value
}
type Period = {measurement?:Measurement;kind?:string;suggested_kind?:string;can_edit:boolean;confirmed?:number;suggested?:number;source?:string}
function PeriodConfirmation({period,card,client,onUpdated}:{period:Period;card:Card;client:ApiClient;onUpdated:()=>Promise<unknown>}) {
 const [year,setYear]=useState(String(period.confirmed||period.suggested||''))
 const initialKind=period.kind||period.suggested_kind||''
 const [kind,setKind]=useState(initialKind)
 const m=period.measurement
 const [source,setSource]=useState(m?.source??'')
 const [details,setDetails]=useState(m?.details??'')
 const [amount,setAmount]=useState(m?amountInput(m.kopecks):'')
 const kopecks=measuredAmount(amount)
 const actual=kind==='actual'
 const incomplete=actual&&(!source.trim()||!details.trim()||kopecks===null)
 const unchanged=Number(year)===period.confirmed&&kind===period.kind&&(!actual||
   (source.trim()===m?.source&&details.trim()===m?.details&&kopecks===m?.kopecks))
 const [editing,setEditing]=useState(!period.confirmed||!period.kind||(period.kind==='actual'&&!m))
 const [busy,setBusy]=useState(false)
 const [error,setError]=useState('')
 const intent=useRef(crypto.randomUUID())
 if(!editing||!period.can_edit)return <div style={{overflowWrap:"anywhere"}}><p>
   {period.confirmed?<strong>Год эффекта подтверждён · {period.confirmed} · {period.kind==='forecast'?'Прогноз':period.kind==='actual'?'Факт':'Тип не подтверждён'}</strong>:'Автор ещё не подтвердил год и тип эффекта.'}
   {period.can_edit&&<button type="button" onClick={()=>setEditing(true)}>Изменить данные</button>}
 </p>
 {period.kind==='actual'&&(m?<div className="notice">
   <strong>Замер за {period.confirmed} год · {money(m.kopecks)}</strong>
   <p><b>Источник замера</b><br/>{m.source}</p>
   <p style={{whiteSpace:'pre-wrap'}}><b>Как получен результат</b><br/>{m.details}</p>
   {card.can_review&&<p>Перед одобрением сверьте замер с источником и расчётом Excel.</p>}
 </div>:<p>Замер не приложен. Сумма не входит в фактический эффект.</p>)}
 </div>
 return <form className="notice"  onSubmit={async e=>{
   e.preventDefault()
   if(busy||!kind||incomplete||unchanged)return
   setBusy(true);setError('')
   try{
     await client.json('/api/v1/initiatives/'+encodeURIComponent(card.id)+'/effect-period','PUT',
       {task_id:card.current_task_id,expected_revision:card.revision,effect_year:Number(year),kind,
        ...(actual?{measurement:{source:source.trim(),details:details.trim(),kopecks}}:{})},intent.current)
     await onUpdated()
   }catch(e){setError(e instanceof Error?e.message:'Не удалось подтвердить период')}
   finally{setBusy(false)}
 }}>
   <strong>Год и тип финансового эффекта</strong>
   <p>Выберите «Прогноз» для ожидаемого эффекта. «Факт» требует замера за указанный год.</p>
   <p>{period.suggested?'Найден '+period.suggested+' год · '+period.source:'Проверьте расчёт и укажите год вручную.'}</p>
   <div className="form-actions">
    <label>Год эффекта <input type="number" disabled={busy} min="1900" max="2200" required value={year}
      onChange={e=>{intent.current=crypto.randomUUID();setYear(e.target.value)}}/></label>
    <label>Тип эффекта <select required disabled={busy} value={kind} onChange={e=>{intent.current=crypto.randomUUID();setError('');setKind(e.target.value)}}>
      <option value="">Выберите тип</option><option value="forecast">Прогноз</option><option value="actual">Факт</option>
    </select></label>
   </div>
   {actual&&<fieldset disabled={busy} style={{display:'grid',gap:12,border:0,padding:'12px 0',minWidth:0,margin:0}}
    onChange={()=>{intent.current=crypto.randomUUID();setError('')}}>
     <legend><b>Подтверждение фактического эффекта</b></legend>
     <label>Источник замера<input style={{width:'100%'}} required maxLength={500} value={source} onChange={e=>setSource(e.target.value)}
       placeholder="Название отчёта, номер выгрузки или ссылка"/></label>
     <label>Чистый эффект по замеру, ₽<input inputMode="decimal" maxLength={30} required value={amount} onChange={e=>setAmount(e.target.value)}
       placeholder="Сумма в рублях" style={{width:'100%'}}/></label>
     {amount&&kopecks===null&&<span role="alert">Введите сумму с точностью до копеек.</span>}
     <label>Как получен результат<textarea style={{width:'100%',minHeight:80}} required maxLength={2000} value={details} onChange={e=>setDetails(e.target.value)}
       placeholder="Укажите период замера, базу сравнения, значения до и после внедрения и затраты."/></label>
     <span>Сервис сверит сумму с Excel. Если замера ещё нет, укажите «Прогноз».</span>
   </fieldset>}
   <div className="form-actions">
    <button className="primary" type="submit" disabled={busy||!kind||incomplete||unchanged}>{busy?'Сохраняем…':'Подтвердить год и тип'}</button>
    {period.confirmed&&period.kind&&<button type="button" disabled={busy} onClick={()=>{setEditing(false);setSource(m?.source??'');setDetails(m?.details??'');setAmount(m?amountInput(m.kopecks):'');setKind(initialKind);setYear(String(period.confirmed))}}>Отмена</button>}
   </div>
   {error&&<p role="alert">{error}</p>}
 </form>
}
