import {AnnualPanel,Columns} from './AnnualPanel';
import type {Entry} from './annual';
import {latestDecision} from './latestDecision';
import { useLive } from './useLive';
import { Sidebar } from './WorkspaceChrome';
import { ProfileDialog } from './SettingsPage';
import { EstimateBreakdown } from './EstimateBreakdown';
import React, { useCallback, useEffect, useRef, useState } from 'react';
import { ApiClient, ApiError, money, decisionLabel } from './apiClient';
import { PrecheckPanel, HistoricalPrecheck } from './PrecheckPanel';
import type { PrecheckDraft } from './PrecheckPanel';
import { findVersionLabel, versionLabel, attemptLabel } from './versionPresentation';
import { analyticsCsv } from './analyticsCsv';
import { SettingsPage } from './SettingsPage';
import { ObserversPanel } from './ObserversPanel';
import { FinancialPlan } from './FinancialPlan';
import { ImportedBreakdown } from './ImportedBreakdown';
import { financialBars, sumAmounts } from './analyticsSeries';
import type { Accepted, Analytics, Card, CardInput, Finance, FinancialAggregate, HistoryVersion, Message, Task, User } from './apiClient';

type Notice = {text:string;status?:number};
function explanation(e:unknown):Notice {if(e instanceof ApiError)return {text:`${e.message}${e.requestId?' Код запроса: '+e.requestId:''}`,status:e.status};return {text:e instanceof Error?e.message:'Операция не выполнена.'}}
function Alert({error}:{error:Notice|null}){return error?<p className="error" role="alert">{error.text}{error.status===409?' Данные на сервере изменились. Обновите карточку и проверьте введённые значения.':''}</p>:null}
function useIntent(){const ref=useRef<{signature:string;key:string}|null>(null);return {key:(signature:string)=>{if(!ref.current||ref.current.signature!==signature) ref.current={signature,key:crypto.randomUUID()};return ref.current.key},done:()=>{ref.current=null}}}
const EMPTY:CardInput={title:'',description:'',department:'',stage:'idea',process:'',expected_outcome:'',reviewer_id:''};
const labels:Record<string,string>={queued:'В очереди',running:'В работе',waiting_clarification:'Ожидает уточнений',waiting_manual_review:'Ожидает ручной проверки',manual_reviewed:'Рассмотрена вручную',manual_review:'Ручная проверка',precheck:'Предварительная проверка',completed:'Обработка завершена',failed:'Технический сбой',publish:'Публикация файла',novelty:'Проверка новизны',finance:'Финансовая проверка',done:'Завершено',verified:'Проверено',insufficient_data:'Недостаточно данных',verification_error:'Ошибка проверки',new:'Новая',similar:'Возможное сходство',approved:'Одобрено',changes_requested:'Запрошены изменения',idea:'Идея',pilot:'Пилот',implemented:'Внедрена'};
const label=(s:string|null|undefined)=>s?(labels[s]??s):'Нет данных';
const groups = [
 ['blocker','Блокирующие ошибки'],
 ['clarification','Нужно уточнить'],
 ['recommendation','Рекомендации'],
 ['passed','Без замечаний'],
] as const;
const ruleLabels:Record<string,string> = {
 sources:'Источники', presentation:'Представление результата', baseline:'База сравнения', attribution:'Вклад ИИ', net_costs:'Затраты', period_units:'Период и единицы',
 realization:'Денежный эффект', arithmetic:'Арифметика', double_count:'Двойной учёт', uncertainty:'Допущения и риски',
 monitoring:'Мониторинг', formula_trace:'Источники формулы', excel_error:'Ошибка Excel', net_reconciliation:'Сверка итога',
};
function FinanceView({finance}:{finance:Finance|null|undefined}){
 if(!finance)return <p>Финансовое заключение отсутствует.</p>;
 const checks=finance.checks??[];
 return <div className="finance-review">
   <p>Финансовая проверка: <strong>{label(finance.status)}</strong>{finance.source?` · источник: ${finance.source}`:''}</p>
   {finance.label&&<p>{finance.label}</p>}
   {finance.auto_returned&&<p className="return-notice">Расчёт автоматически возвращён автору на доработку.</p>}
   {finance.amount&&<p>Итог: <strong>{money(finance.amount.kopecks)}</strong> · {finance.amount.period} · {finance.amount.kind}</p>}
   {groups.map(([level,title])=>{
     const items=checks.filter(check=>{
       if(check.severity==='recommendation')return level==='recommendation';
       if(check.outcome==='ok'||check.outcome==='na')return level==='passed';
       return (check.severity??'clarification')===level;
     });
     if(!items.length)return null;
     return <div key={level} data-severity={level} className="finding-group">
       <h3>{title} · {items.length}</h3>
       {items.map((check,i)=><div className="finding" key={check.finding_id||i}>
         <strong>{check.method_rule&&check.method_rule+' · '}{ruleLabels[check.rule]??check.rule}</strong> <small>{check.verified_by==='server'?'Сверка по файлу':check.verified_by==='model'?'Проверка ИИ':check.rule+': '+check.outcome}</small>
         <p>{check.explanation}</p>
         {check.evidence?.map((v,j)=><small key={j}>{v.sheet}: {v.cell}　</small>)}
         {check.next_action&&<p className="finding-action">{check.next_action}</p>}
       </div>)}
     </div>
   })}
 </div>
}
function CardFields({client,value,onChange,children}:{children?:React.ReactNode;client:ApiClient;value:CardInput;onChange:(v:CardInput)=>void}){const [directions,setDirections]=useState<Array<{name:string;active:boolean}>>([]);useEffect(()=>{let active=true;client.request<{items:Array<{name:string;active:boolean}>}>('/api/v1/directions').then(v=>{if(active&&Array.isArray(v.items))setDirections(v.items)}).catch(()=>{});return()=>{active=false}},[client]);const field=(key:keyof CardInput)=>(e:React.ChangeEvent<HTMLInputElement|HTMLTextAreaElement|HTMLSelectElement>)=>onChange({...value,[key]:e.target.value});return <>
  <label htmlFor="api-title">Название инициативы *</label><input id="api-title" required maxLength={250} value={value.title} onChange={field('title')}/>
<label htmlFor="api-department">Направление *</label><input id="api-department" list="api-direction-options" required maxLength={160} value={value.department} onChange={field('department')}/><datalist id="api-direction-options">{directions.filter(d=>d.active).map(d=><option key={d.name} value={d.name}/>)}</datalist>
  <label htmlFor="api-description">Описание *</label><textarea id="api-description" required maxLength={4000} value={value.description} onChange={field('description')}/>
  {children}
  <details open={!children}>
   <summary>Дополнительные сведения</summary>
   <label htmlFor="api-stage">Стадия</label><select id="api-stage" value={value.stage} onChange={field('stage')}><option value="idea">Идея</option><option value="pilot">Пилот</option><option value="implemented">Внедрена</option></select>
  <div className="initiative-fields"><div><label htmlFor="api-process">Процесс</label><textarea id="api-process" maxLength={1000} value={value.process} onChange={field('process')}/></div><div><label htmlFor="api-outcome">Ожидаемый результат</label><textarea id="api-outcome" maxLength={1000} value={value.expected_outcome} onChange={field('expected_outcome')}/></div></div>
  </details>
 </>
}
function ReviewerField({client,value,onChange,authorId,locked=false}:{client:ApiClient;value:CardInput;onChange:(value:CardInput)=>void;authorId:string;locked?:boolean}){
 const [items,setItems]=useState<Array<{id:string;role:string}>|null>(null),[error,setError]=useState<Notice|null>(null),[reload,setReload]=useState(0);
 useEffect(()=>{let active=true;setItems(null);setError(null);client.validators().then(result=>{if(!Array.isArray(result.items)||result.items.some(item=>!item||typeof item.id!=='string'))throw Error('Сервер вернул некорректный список валидаторов.');if(active)setItems(result.items)}).catch(e=>{if(active)setError(explanation(e))});return()=>{active=false}},[client,reload]);
 return <><label htmlFor="api-reviewer">Валидатор</label><select id="api-reviewer" value={value.reviewer_id??''} disabled={!items||locked} onChange={e=>onChange({...value,reviewer_id:e.target.value})}><option value="">Не назначен</option>{value.reviewer_id&&items&&!items.some(item=>item.id===value.reviewer_id)&&<option value={value.reviewer_id}>{value.reviewer_id}</option>}{items?.filter(item=>item.id!==authorId).map(item=><option key={item.id} value={item.id}>{item.id}</option>)}</select>{!items&&!error&&<p role="status">Загрузка списка валидаторов…</p>}{error&&<><Alert error={error}/><button type="button" onClick={()=>setReload(n=>n+1)}>Повторить загрузку валидаторов</button></>}<p className="muted">{locked?'Для изменения используйте передачу ответственности в карточке.':'Валидатор рассматривает чужую инициативу; при необходимости его можно назначить позже.'}</p></>
}
type Transfer = {id:string|number;role:'validator'|'executor';from_id:string;to_id:string;reason:string;actor:string;version_id:string|null;revision:number;created_at:string};
function RoleTransfers({client,card,canWrite,onUpdated}:{client:ApiClient;card:Card;canWrite:boolean;onUpdated:()=>Promise<unknown>}){
 const [items,setItems]=useState<Transfer[]>([]),[users,setUsers]=useState<User[]>([]),[open,setOpen]=useState(false),[target,setTarget]=useState(''),[reason,setReason]=useState(''),[error,setError]=useState<Notice|null>(null),[busy,setBusy]=useState(false),[reload,setReload]=useState(0),[userReload,setUserReload]=useState(0),[historyOffset,setHistoryOffset]=useState(0),[hasMore,setHasMore]=useState(false);const intent=useIntent();
 useEffect(()=>{let active=true;client.request<{items:Transfer[]}>(`/api/v1/initiatives/${encodeURIComponent(card.id)}/role-transfers?limit=50&offset=0`).then(data=>{if(!Array.isArray(data.items))throw Error('Некорректная история передач.');if(active){setItems(data.items);setHistoryOffset(data.items.length);setHasMore(data.items.length===50);setError(null)}}).catch(e=>{if(active){setError(explanation(e));if(e instanceof ApiError&&(e.status===403||e.status===404))void onUpdated()}});return()=>{active=false}},[client,card.id,reload]);
 useEffect(()=>{if(!open)return;let active=true;client.users().then(data=>{if(!Array.isArray(data.items))throw Error('Некорректный список пользователей.');if(active)setUsers(data.items as User[])}).catch(e=>{if(active){setError(explanation(e));if(e instanceof ApiError&&(e.status===403||e.status===404))void onUpdated()}});return()=>{active=false}},[client,open,userReload]);
 const loadMore=async()=>{setBusy(true);try{const data=await client.request<{items:Transfer[]}>(`/api/v1/initiatives/${encodeURIComponent(card.id)}/role-transfers?limit=50&offset=${historyOffset}`);if(!Array.isArray(data.items))throw Error('Некорректная история передач.');setItems(prev=>[...prev,...data.items.filter(item=>!prev.some(existing=>existing.id===item.id))]);setHistoryOffset(n=>n+data.items.length);setHasMore(data.items.length===50);setError(null)}catch(e){setError(explanation(e));if(e instanceof ApiError&&(e.status===403||e.status===404))void onUpdated()}finally{setBusy(false)}};
 const assigned=card.reviewer_id;
 const transfers=items.filter(item=>item.role==='validator');
 if(!error&&!hasMore&&!transfers.length&&!(canWrite&&assigned))return null;
 return <section className="rule"><h2>Передача ответственности</h2>{transfers.length>0&&<ul>{transfers.map(item=><li key={item.id}>Валидатор: {item.from_id} → {item.to_id} · {item.reason} · {item.actor} · {new Date(item.created_at).toLocaleString('ru-RU')}</li>)}</ul>}{hasMore&&<button type="button" disabled={busy} onClick={()=>void loadMore()}>Показать ещё передачи</button>}{error&&<><Alert error={error}/><button type="button" onClick={()=>{setReload(n=>n+1);setUserReload(n=>n+1)}}>Повторить загрузку передач</button></>}{canWrite&&assigned&&!open&&<button type="button" onClick={()=>setOpen(true)}>Передать ответственность</button>}{canWrite&&assigned&&open&&<form onSubmit={async e=>{e.preventDefault();if(!target||!reason.trim()||!assigned)return;const payload={role:'validator',target_id:target,reason:reason.trim(),expected_revision:card.revision};setBusy(true);setError(null);try{await client.json(`/api/v1/initiatives/${encodeURIComponent(card.id)}/role-transfers`,'POST',payload,intent.key(JSON.stringify(payload)));intent.done();setReason('');setTarget('');setOpen(false);await onUpdated();setReload(n=>n+1)}catch(e){setError(explanation(e));if(e instanceof ApiError&&(e.status===403||e.status===404))void onUpdated()}finally{setBusy(false)}}}><p>Текущий валидатор: {assigned}</p><label>Новый участник <select value={target} onChange={e=>setTarget(e.target.value)}><option value="">Не выбран</option>{users.filter(u=>u.id!==assigned&&(u.role==='reviewer'||u.role==='admin')&&u.id!==card.created_by).map(u=><option key={u.id} value={u.id}>{u.id}</option>)}</select></label><label>Причина передачи <textarea maxLength={4000} value={reason} onChange={e=>setReason(e.target.value)}/></label><button type="submit" disabled={busy||!target||!reason.trim()||!assigned}>Сохранить передачу</button> <button type="button" onClick={()=>setOpen(false)}>Отмена</button></form>}</section>
}
function Discussion({client,card,canPost=true,onDenied,epoch}:{epoch?:number;client:ApiClient;card:Card;canPost?:boolean;onDenied?:()=>Promise<unknown>}){
 const [items,setItems]=useState<Message[]>([]),[text,setText]=useState(''),[error,setError]=useState<Notice|null>(null),[loading,setLoading]=useState(true),[busy,setBusy]=useState(false),[reload,setReload]=useState(0),[more,setMore]=useState(false);
 const intent=useIntent();
 useEffect(()=>{let active=true;setLoading(true);client.request<{items:Message[]}>(`/api/v1/initiatives/${encodeURIComponent(card.id)}/messages?limit=200&offset=0`).then(data=>{if(!Array.isArray(data.items))throw Error('Сервер вернул некорректное обсуждение.');if(active){setItems(data.items);setMore(data.items.length===200);setError(null)}}).catch(e=>{if(active){setError(explanation(e));if(e instanceof ApiError&&(e.status===403||e.status===404))void onDenied?.()}}).finally(()=>{if(active)setLoading(false)});return()=>{active=false}},[client,card.id,reload,epoch]);
 const loadMore=async()=>{setBusy(true);try{const data=await client.request<{items:Message[]}>(`/api/v1/initiatives/${encodeURIComponent(card.id)}/messages?limit=200&offset=${items.length}`);setItems(prev=>[...prev,...data.items.filter(item=>!prev.some(existing=>existing.id===item.id))]);setMore(data.items.length===200);setError(null)}catch(e){setError(explanation(e));if(e instanceof ApiError&&(e.status===403||e.status===404))void onDenied?.()}finally{setBusy(false)}};
 return <section className="rule"><h2>Обсуждение</h2><p className="muted">Текст сообщений доступен наблюдателям инициативы.</p>{loading?<p role="status">Загрузка обсуждения…</p>:items.length?items.map(m=><article className="message" key={m.id}><strong>{m.author_id}</strong><small> · {m.version_no?`Версия ${m.version_no}`:'До загрузки файла'} · {new Date(m.created_at).toLocaleString('ru-RU')}</small><p>{m.text}</p></article>):!error&&<p>Сообщений пока нет.</p>}{more&&<button type="button" disabled={busy} onClick={()=>void loadMore()}>Показать ещё</button>}<Alert error={error}/>{error&&<button type="button" onClick={()=>setReload(n=>n+1)}>Повторить загрузку обсуждения</button>}{canPost&&<form onSubmit={async e=>{e.preventDefault();const clean=text.trim();if(!clean||clean.length>4000)return;const payload={text:clean,version_id:card.current_version_id??''};setBusy(true);setError(null);try{const sent=await client.json<Message>(`/api/v1/initiatives/${encodeURIComponent(card.id)}/messages`,'POST',payload,intent.key(JSON.stringify(payload)));intent.done();setText('');setItems(prev=>prev.some(item=>item.id===sent.id)?prev:[sent,...prev])}catch(e){setError(explanation(e));if(e instanceof ApiError&&(e.status===403||e.status===404))void onDenied?.()}finally{setBusy(false)}}}><label htmlFor="api-message">Сообщение</label><textarea id="api-message" maxLength={4000} value={text} onChange={e=>setText(e.target.value)}/><button type="submit" disabled={loading||busy||!text.trim()}>Отправить</button></form>}</section>
}
function Login({onLogin}:{onLogin:(login:string,password:string)=>Promise<void>}){const [login,setLogin]=useState(''),[password,setPassword]=useState(''),[error,setError]=useState<Notice|null>(null),[busy,setBusy]=useState(false);return <main className="login-page"><div className="login-brand">ГПБ <span>ИИ-инициативы</span></div><section className="login-card"><h1>Вход в рабочее пространство</h1><p>Войдите, чтобы работать с инициативами команды.</p><form onSubmit={async e=>{e.preventDefault();setBusy(true);setError(null);try{await onLogin(login,password);setPassword('')}catch(err){setError(explanation(err))}finally{setBusy(false)}}}><label htmlFor="api-login">Логин</label><input id="api-login" required autoComplete="username" value={login} onChange={e=>setLogin(e.target.value)}/><label htmlFor="api-password">Пароль</label><input id="api-password" type="password" required autoComplete="current-password" value={password} onChange={e=>setPassword(e.target.value)}/><Alert error={error}/><button className="primary login-submit" disabled={busy}>{busy?'Вход…':'Войти'}</button><p className="login-hint">Вход действует до выхода или истечения сессии.</p></form></section></main>}
export function ApiApp(){
 const [auth,setAuth]=useState<{client:ApiClient;user:User}|null>(null),[expired,setExpired]=useState(false),[sessionError,setSessionError]=useState('');const current=useRef<ApiClient|null>(null),generation=useRef(0);
 const install=(data:{user:User;csrf_token:string})=>{let client:ApiClient;client=ApiClient.cookie(data.csrf_token,()=>{if(current.current!==client)return;client.clear();current.current=null;setAuth(null);setExpired(true)});current.current=client;setExpired(false);setSessionError('');setAuth({client,user:data.user})};
 useEffect(()=>{const ticket=++generation.current;let active=true;ApiClient.session('GET').then(data=>{if(active&&ticket===generation.current)install(data)}).catch(e=>{if(active&&ticket===generation.current&&!(e instanceof ApiError&&e.status===401))setSessionError(explanation(e).text)});return()=>{active=false}},[]);
 const logout=()=>{const client=current.current;if(!client)return;void client.endSession().then(()=>{if(current.current!==client)return;generation.current++;current.current=null;setAuth(null);setSessionError('')}).catch(e=>setSessionError(explanation(e).text))};
 return auth?<><Workspace client={auth.client} user={auth.user} logout={logout}/>{sessionError&&<p role="alert" className="api-expired">{sessionError}</p>}</>:<><Login onLogin={async(login,password)=>{generation.current++;const data=await ApiClient.session('POST',login,password);install(data)}}/>{expired&&<p role="alert" className="api-expired">Срок доступа истёк или учётные данные отклонены. Войдите снова.</p>}{sessionError&&<p role="alert" className="api-expired">{sessionError}</p>}</>
}
function Workspace({client,user,logout}:{client:ApiClient;user:User;logout:()=>void}){const [path,setPath]=useState(location.pathname),[mobileOpen,setMobileOpen]=useState(false);const [profile,setProfile]=useState(false);
 const [pending,setPending]=useState<{path:string;file:File}|null>(null);
 const go=(p:string,file?:File|null)=>{setPending(file?{path:p,file}:null);setProfile(false);history.pushState(null,'',p);setPath(p);setMobileOpen(false);window.scrollTo(0,0);setTimeout(()=>document.getElementById('api-content')?.focus({preventScroll:true}),0)};useEffect(()=>{const onPop=()=>{setPending(null);setProfile(false);setMobileOpen(false);setPath(location.pathname)};window.addEventListener('popstate',onPop);return()=>window.removeEventListener('popstate',onPop)},[]);let id='';let bad=false;if(path.startsWith('/initiatives/')&&path!=='/initiatives/new'){try{id=decodeURIComponent(path.slice('/initiatives/'.length));bad=!id}catch{bad=true}}const isList=['/','/initiatives','/my-initiatives','/assigned-reviews','/observed-initiatives','/login'].includes(path);const participation=path==='/my-initiatives'?'author':path==='/assigned-reviews'?'reviewer':path==='/observed-initiatives'?'observer':'all';return <div className="app"><Sidebar mobileOpen={mobileOpen} setMobileOpen={setMobileOpen} path={path}
 registryActive={isList||path.startsWith('/initiatives/')} identity={user.id}
 links={url=>e=>{e.preventDefault();go(url)}} onLogout={logout} openProfile={()=>setProfile(true)}/>
 {profile&&<ProfileDialog user={user} client={client} close={()=>setProfile(false)} settings={()=>go('/settings')}/>}
 <div className="body"><header><span>ИИ-инициативы</span><span>Рабочее пространство</span></header><main id="api-content" tabIndex={-1}>{isList&&<Registry client={client} user={user} go={go} initialParticipation={participation}/ >}{path==='/initiatives/new'&&<Create client={client} user={user} go={go}/ >}{id&&!bad&&<Detail key={id} initialFile={pending?.path===path?pending.file:null} client={client} user={user} id={id} go={go}/ >}{path==='/analytics'&&<AnalyticsPage client={client}/ >}{path==='/settings'&&<SettingsPage client={client} user={user}/ >}{(bad||(!isList&&!id&&!['/initiatives/new','/analytics','/settings'].includes(path)))&&<><h1>Страница не найдена</h1><button onClick={()=>go('/initiatives')}>Реестр инициатив</button></>}</main></div></div>}
const columns=[
 ['draft','Ожидает рассмотрения','Черновик'],
 ['review','В работе','На валидации'],
 ['clarification','Возвращено','Ожидает уточнения'],
 ['confirmed','Подтверждено','Подтверждено']
] as const;
function Registry({client,user,go,initialParticipation}:{client:ApiClient;user:User;go:(path:string)=>void;initialParticipation:'all'|'author'|'reviewer'|'observer'}){
 const empty={q:'',department:'',board_status:'',quarter:'',stage:'',validation_status:'',novelty_status:'',from:'',to:''};
 const [draft,setDraft]=useState(empty),[filterOpen,setFilterOpen]=useState(false);
 const [directions,setDirections]=useState<string[]>([]);
 const participation=initialParticipation;
 const [search,setSearch]=useState('');
 useEffect(()=>{
   const timer=setTimeout(()=>{setFilter(f=>f.q===search?f:{...f,q:search});setOffset(0)},250);
   return ()=>clearTimeout(timer);
 },[search]);
 useEffect(()=>{
   if(!filterOpen)return;
   let active=true;
   client.request<{items:{name:string}[]}>('/api/v1/directions').then(res=>{
     if(active&&Array.isArray(res.items))setDirections(res.items.map(d=>d.name));
   }).catch(()=>{});
   return ()=>{active=false};
 },[client,filterOpen]);
 const [live,setLive]=useState(0);
 useLive("/api/v1/events",()=>setLive(n=>n+1));
 const [filter,setFilter]=useState(draft),[offset,setOffset]=useState(0),[data,setData]=useState<{items:Card[];total:number}|null>(null),[error,setError]=useState<Notice|null>(null),[retry,setRetry]=useState(0);useEffect(()=>{let active=true;setError(null);const q=new URLSearchParams({limit:'20',offset:String(offset)});if(participation!=='all')q.set('participation',participation);Object.entries(filter).forEach(([k,v])=>{if(v)q.set(k,v)});client.list(q).then(v=>{if(active)setData(v)}).catch(e=>{if(active)setError(explanation(e))});return()=>{active=false}},[client,filter,offset,retry,participation,live]);return <><div className="heading"><div><h1>Реестр инициатив</h1><p>Инициативы команды и их текущий статус</p></div>{user.role!=='manager'&&<button onClick={()=>go('/initiatives/new')}>Новая инициатива</button>}</div><div className="tabs" role="tablist" aria-label="Участие">{([['all','Доступные'],['author','Я автор'],['reviewer','Я валидатор'],['observer','Наблюдаю']] as const).map(([id,title])=><button type="button" role="tab" aria-selected={participation===id} className={participation===id?'selected':''} key={id} onClick={()=>{setOffset(0);go(({all:'/initiatives',author:'/my-initiatives',reviewer:'/assigned-reviews',observer:'/observed-initiatives'})[id])}}>{title}</button>)}</div>
 <div className="toolbar">
   <label className="sr-only" htmlFor="search">Поиск по названию или ID</label>
   <input id="search" value={search} placeholder="Поиск по названию или ID" onChange={e=>setSearch(e.target.value)}/>
   <button onClick={()=>setFilterOpen(!filterOpen)} aria-expanded={filterOpen}>Фильтры {filterOpen?'−':'+'}</button><span>Доска</span>
 </div>
 {filterOpen&&<form className="filter registry-filter" onSubmit={e=>{e.preventDefault();setOffset(0);setFilter({...draft,q:search});setFilterOpen(false)}}>
 <label>Статус <select value={draft.board_status} onChange={e=>setDraft({...draft,board_status:e.target.value})}><option value="">Все статусы</option>
 {columns.map(([key,,name])=><option key={key} value={key}>{name}</option>)}</select></label>
 <label>Направление <select value={draft.department} onChange={e=>setDraft({...draft,department:e.target.value})}><option value="">Все направления</option>
 {Array.from(new Set([...directions,...(data?.items??[]).map(c=>c.department),draft.department])).filter(Boolean).map(d=><option key={d}>{d}</option>)}</select></label>
 <label>Квартал эффекта <select value={draft.quarter} onChange={e=>setDraft({...draft,quarter:e.target.value})}><option value="">Все кварталы</option>{[1,2,3,4].map(q=><option key={q} value={q}>{q} квартал</option>)}</select></label>
 <button>Применить</button> <button type="button" onClick={()=>{setSearch('');setDraft(empty);setFilter(empty);setOffset(0)}}>Сбросить</button>
 <details><summary>Дополнительные фильтры</summary>
 <label>Стадия <select value={draft.stage} onChange={e=>setDraft({...draft,stage:e.target.value})}><option value="">Все</option><option value="idea">Идея</option><option value="pilot">Пилот</option><option value="implemented">Внедрена</option></select></label><label>Финансовый статус <select value={draft.validation_status} onChange={e=>setDraft({...draft,validation_status:e.target.value})}><option value="">Все</option><option value="verified">Проверено</option><option value="insufficient_data">Недостаточно данных</option><option value="verification_error">Ошибка проверки</option><option value="not_validated">Не проверено</option></select></label><label>Новизна <select value={draft.novelty_status} onChange={e=>setDraft({...draft,novelty_status:e.target.value})}><option value="">Все</option><option value="new">Новая</option><option value="similar">Похожая</option><option value="not_checked">Не проверена</option></select></label><label>Создана с <input type="date" value={draft.from} onChange={e=>setDraft({...draft,from:e.target.value})}/></label><label>по <input type="date" value={draft.to} onChange={e=>setDraft({...draft,to:e.target.value})}/></label></details></form>}
 {filter.quarter&&<p className="muted">Показаны только инициативы с указанным кварталом в действующем финансовом плане.</p>}
 <Alert error={error}/>{error&&<button onClick={()=>setRetry(x=>x+1)}>Повторить</button>}{!data&&!error&&<p role="status">Загрузка реестра…</p>}{data&&<>
 <p className="sr-only">Найдено: {data.total}</p>
 <div className="board" aria-label="Доска инициатив">
 {columns.map(([key,title,status])=>{
   const items=data.items.filter(item=>(item.auto_returned?'clarification':item.board_status??(item.processing_status==='waiting_clarification'?'clarification':item.processing_status?'review':'draft'))===key);
   return <section className="column" key={key} data-column={key}>
    <div className="column-title"><strong>{title}</strong><span>{items.length}</span></div>
    {items.length?items.map(item=><a className="tile" key={item.id} href={'/initiatives/'+item.id} onClick={e=>{e.preventDefault();go('/initiatives/'+item.id)}}>
     <small>{item.external_id||item.id.split('-')[0]}</small><b>{item.title}</b><small>{item.department}</small>
     <small className={item.auto_returned?'return-status':undefined}>{item.auto_returned?'На доработке · автоматический возврат':key==='review'&&['waiting_manual_review','failed'].includes(item.processing_status??'')?label(item.processing_status):status}{item.version_no?' · v'+item.version_no:''}</small>
    </a>):<p>Нет инициатив</p>}
   </section>
 })}
 </div>
 {(data.total>20||offset>0)&&<div className="form-actions"><button disabled={offset===0} onClick={()=>setOffset(Math.max(0,offset-20))}>Назад</button>
 <span>{Math.min(offset+1,data.total)}–{Math.min(offset+data.items.length,data.total)} из {data.total}</span>
 <button disabled={offset+20>=data.total} onClick={()=>setOffset(offset+20)}>Далее</button></div>}
 </>}</>}
import './initiative-detail.css';
function Create({client,user,go}:{client:ApiClient;user:User;go:(path:string,file?:File|null)=>void}){const [selected,setSelected]=useState<File|null>(null);const [value,setValue]=useState(EMPTY),[error,setError]=useState<Notice|null>(null),[busy,setBusy]=useState(false);const intent=useIntent();return <>
 <a href="/initiatives" onClick={e=>{e.preventDefault();go('/initiatives')}}>Реестр инициатив</a>
 <h1>Новая инициатива</h1>
 <p className="muted">Основные сведения и расчёт эффекта</p>
 <div className="detail-grid initiative-layout">
 <form onSubmit={async e=>{e.preventDefault();if(!value.title.trim()||!value.description.trim()||!value.department.trim()){setError({text:'Заполните название, описание и подразделение.'});return}setBusy(true);setError(null);try{const result=await client.json<{id:string}>('/api/v1/initiatives','POST',value,intent.key(JSON.stringify(value)));intent.done();go('/initiatives/'+result.id,selected)}catch(err){setError(explanation(err))}finally{setBusy(false)}}}>
  <CardFields client={client} value={value} onChange={setValue}>
   <label htmlFor="draft-file">Расчёт финансового эффекта · Excel</label>
   <input type="file" id="draft-file" accept=".xlsx" disabled={busy} onChange={e=>setSelected(e.target.files?.[0]??null)}/>
   <p className="muted">Файл можно отправить на проверку из карточки. До отправки он хранится только до обновления страницы.</p>
   <ReviewerField client={client} value={value} onChange={setValue} authorId={user.id}/>
  </CardFields>
  <Alert error={error}/>
  <div className="form-actions"><button className="primary" disabled={busy}>{busy?'Сохранение…':'Сохранить черновик'}</button> <button type="button" onClick={()=>go('/initiatives')}>Отмена</button></div>
 </form>
 <aside className="participants">
  <h2>Участники</h2>
  <p><small>Автор</small><br/>{user.id} · вы</p>
  <p><small>Валидатор</small><br/>{value.reviewer_id||'Не назначен'}</p>
  <hr/>
  <p><small>Версия</small><br/>Черновик</p>
 </aside>
 </div>
 </>}
function initiativeDate(value:unknown){
 if(typeof value!=='string'||!Number.isFinite(Date.parse(value)))return null;
 return <time dateTime={value}>{new Date(value).toLocaleString('ru-RU',{dateStyle:'medium',timeStyle:'short',timeZone:'Europe/Moscow'})} МСК</time>
}

function Detail({client,user,id,go,initialFile}:{initialFile:File|null;client:ApiClient;user:User;id:string;go:(path:string)=>void}){
 const [card,setCard]=useState<Card|null>(null),[error,setError]=useState<Notice|null>(null),[loading,setLoading]=useState(true),[task,setTask]=useState<Task|null>(null),[taskError,setTaskError]=useState<Notice|null>(null),[hist,setHist]=useState<HistoryVersion[]|null>(null),[histError,setHistError]=useState<Notice|null>(null),[histOffset,setHistOffset]=useState(0),[histReload,setHistReload]=useState(0),[edit,setEdit]=useState<CardInput|null>(null),[editRevision,setEditRevision]=useState<number|null>(null),[editError,setEditError]=useState<Notice|null>(null),[file,setFile]=useState<File|null>(initialFile),[base,setBase]=useState<string|null>(null),[uploadError,setUploadError]=useState<Notice|null>(null),[actionError,setActionError]=useState<(Notice & {scope:string})|null>(null),[busy,setBusy]=useState(''),[decision,setDecision]=useState<'approved'|'changes_requested'>('approved'),[comment,setComment]=useState(''),[pollReload,setPollReload]=useState(0),[pendingUpload,setPendingUpload]=useState<{task_id:string;version_id?:string;baseTask:string|null;baseVersion:string|null}|null>(null),[syncWarning,setSyncWarning]=useState(''),[info,setInfo]=useState(''),[precheckReadyFor,setPrecheckReadyFor]=useState<string|null>(null),[expectedPrecheck,setExpectedPrecheck]=useState<{task:string;context:string}|null>(null);
 const [periodPending,setPeriodPending]=useState(false);
 const detailRequest=useRef(0);const precheckDraft=useRef<{version:string;draft:PrecheckDraft}|null>(null);
 const editIntent=useIntent(),uploadIntent=useIntent(),runIntent=useIntent(),retryIntent=useIntent(),reviewIntent=useIntent();
 const refresh=useCallback(async()=>{const request=++detailRequest.current;try{const next=await client.detail(id);if(request===detailRequest.current){setCard(next);setError(null)}return next}catch(e){if(request===detailRequest.current){if(e instanceof ApiError&&(e.status===403||e.status===404)){setCard(null);setTask(null);setHist(null)}setError(explanation(e))}return null}finally{if(request===detailRequest.current)setLoading(false)}},[client,id]);
 const [currentHistory,setCurrentHistory]=useState<HistoryVersion[]>([]);
 const [epoch, setEpoch] = useState(0);
 const syncCard = () => {
   void refresh()
   setHistReload(n=>n+1)
   setEpoch(n=>n+1)
 }
 useLive('/api/v1/initiatives/'+encodeURIComponent(id)+'/events', syncCard)
 useEffect(()=>{void refresh()},[refresh])
 useEffect(()=>{if(!card||card.observer_only)return;let active=true;setHist(null);setHistError(null);Promise.all([client.history(id,histOffset),histOffset ? client.history(id,0) : null]).then(([page,first])=>{
   if(active){setHist(page.versions);setCurrentHistory((first??page).versions)}
 }).catch(e=>{if(active)setHistError(explanation(e))});return()=>{active=false}},[client,id,histOffset,histReload,!!card,card?.observer_only]);
 const pendingState=!pendingUpload||!card?'none':card.current_task_id===pendingUpload.task_id&&(!pendingUpload.version_id||card.current_version_id===pendingUpload.version_id)?'confirmed':card.current_task_id!==pendingUpload.baseTask||card.current_version_id!==pendingUpload.baseVersion?'conflict':'waiting';
 const currentTask=pendingState==='waiting'?pendingUpload!.task_id:card?.current_task_id;
 useEffect(()=>{if(pendingState==='confirmed'){setPendingUpload(null);setInfo('');setSyncWarning('')}else if(pendingState==='conflict'){setPendingUpload(null);setInfo('');setSyncWarning('Пока отправленная версия ожидала публикации, текущая версия или проверка изменилась. Показаны актуальные данные сервера; состояние отправленного файла смотрите в истории.')}},[pendingState]);
 useEffect(()=>{if(!currentTask||!card||card.observer_only){setTask(null);setTaskError(null);return}let active=true;let timer:ReturnType<typeof setTimeout>;let done=false;const poll=async()=>{try{const state=await client.task(currentTask);const next=state.processing_status==='completed'?await client.result(currentTask):state;if(!active)return;setTask(next);setTaskError(null);if(next.error_code==='base_version_conflict'){setPendingUpload(p=>p?.task_id===next.task_id?null:p);setInfo('');setSyncWarning('Отправленная версия не стала текущей из-за конфликта. Показаны актуальные данные сервера; проверьте историю.');await refresh();if(active)setHistReload(n=>n+1);return}if(next.processing_status==='queued'||next.processing_status==='running'){await refresh();if(active)timer=setTimeout(poll,3000)}else if(!done){done=true;await refresh();if(active)setHistReload(n=>n+1)}}catch(e){if(active){setTaskError(explanation(e));if(e instanceof ApiError&&(e.status===403||e.status===404))void refresh()}}};setTask(null);poll();return()=>{active=false;clearTimeout(timer)}},[client,currentTask,refresh,pollReload,!!card,card?.observer_only]);
 const mutate=async(name:string,fn:()=>Promise<unknown>,onSuccess?:()=>void)=>{setBusy(name);setActionError(null);try{await fn();onSuccess?.();await refresh();setHistReload(n=>n+1);setPollReload(n=>n+1)}catch(e){setActionError({...explanation(e),scope:name});if(e instanceof ApiError&&(e.status===403||e.status===404||e.status===409))await refresh()}finally{setBusy('')}};
 if(loading&&!card)return <p role="status">Загрузка карточки…</p>;if(!card)return <><Alert error={error}/><button onClick={()=>{setLoading(true);void refresh()}}>Повторить</button> <button onClick={()=>go('/initiatives')}>Реестр</button></>;
 const registryLink=<a href="/initiatives" onClick={e=>{e.preventDefault();go('/initiatives')}}>Реестр инициатив</a>;
 const description=<>
  <h2>Описание</h2>
  <p className="initiative-text">{card.description}</p>
  <p className="muted">Направление: {card.department} · {label(card.stage)}</p>
  {card.process&&<p className="initiative-text"><small>Процесс</small><br/>{card.process}</p>}
  {card.expected_outcome&&<p className="initiative-text"><small>Ожидаемый результат</small><br/>{card.expected_outcome}</p>}
 </>;
 if(card.observer_only)return <>
  {registryLink}
  <div className="heading detail-heading"><div><h1>{card.title}</h1><p>Ваша роль: Наблюдатель</p></div></div>
  <div className="detail-grid initiative-layout">
   <div><section>{description}</section><p className="notice">Вы наблюдаете инициативу. Можно обсуждать расчёт. Исходный Excel доступен автору и валидатору.</p>
    <section className="rule"><h2>Финансовый эффект</h2>
    {card.observer_summary?.length ? card.observer_summary.map((row,i)=>
      <div key={i}>
        <p><strong>{row.period}</strong> · {row.kind==='forecast'?'Прогноз':row.kind==='actual'?'Факт':'Тип эффекта не подтверждён'}</p>
        <dl className="observer-values">
          {"total" in row ? <div><dt>Сумма расчёта</dt><dd>{money(row.total)}</dd></div> : <>
          <div><dt>Доход</dt><dd>{money(row.income,row.conditional)}</dd></div>
          <div><dt>Экономия</dt><dd>{money(row.savings,row.conditional)}</dd></div>
          <div><dt>Затраты</dt><dd>{money(row.expense,row.conditional)}</dd></div>
          <div><dt>Чистый эффект</dt><dd>{money(row.net,row.conditional)}</dd></div></>}
        </dl>
      </div>) : <p className="muted">{card.current_version_id?'В текущей версии пока нет сводки для показа.':'Автор пока не загрузил расчёт.'}</p>}
    </section>
    <Discussion epoch={epoch} client={client} card={card} onDenied={refresh}/>
   </div>
   <aside className="participants"><h2>Участники</h2><p>Автор: {card.created_by}</p></aside>
  </div>
 </>;
 const canWrite=user.id===card.created_by||user.role==='admin';const canRun=canWrite||((user.role==='reviewer'||user.role==='admin')&&user.id===card.reviewer_id);const canReview=card.can_review===true;
 const visibleTask=task?.task_id===currentTask?task:null; const manualReview=visibleTask?.processing_status==='waiting_manual_review'&&visibleTask.step==='manual_review';const currentOk=!!visibleTask&&!taskError&&!error&&card.snapshot_current!==false&&visibleTask.task_id===card.current_task_id&&visibleTask.version_id===card.current_version_id&&(visibleTask.processing_status==='completed'||manualReview)&&precheckReadyFor===visibleTask.task_id; const noveltyOnly=visibleTask?.processing_status==='completed'&&visibleTask.block_reason==='similar_initiatives'&&!visibleTask.finance;
 const startEdit=()=>{setEdit({title:card.title,description:card.description,department:card.department,stage:card.stage,process:card.process||'',expected_outcome:card.expected_outcome||'',reviewer_id:card.reviewer_id||''});setEditRevision(card.revision);setEditError(null)};
 const currentFile=currentHistory.find(v=>v.version_id===card.current_version_id);
 const autoReturned=card.snapshot_current!==false&&(card.auto_returned===true||
   (visibleTask?.task_id===card.current_task_id&&visibleTask?.version_id===card.current_version_id&&visibleTask?.finance?.auto_returned===true));
 const financeStatus=visibleTask?.finance?.status;
 const explainApproval=decision==='approved'&&!manualReview&&!noveltyOnly&&
   (financeStatus==='insufficient_data'||financeStatus==='verification_error');
 const commentRequired=decision==='changes_requested'||explainApproval;
 const savedDecision=card.snapshot_current===true?latestDecision(currentFile,card.current_task_id):null;
 const currentVersion=findVersionLabel(card.current_version_id,card.versions);
 const role=user.id===card.created_by?'Автор':user.id===card.reviewer_id?'Валидатор':canReview?'Валидатор · заместитель':user.role==='admin'?'Администратор':'Просмотр';
 const updated=initiativeDate('updated_at' in card?card.updated_at:null);
 const download=async(versionId:string,filename:string)=>{setActionError(null);try{const blob=await client.download(versionId);const url=URL.createObjectURL(blob);const a=document.createElement('a');a.href=url;a.download=filename;a.click();setTimeout(()=>URL.revokeObjectURL(url),1000)}catch(e){setActionError({...explanation(e),scope:'download'});if(e instanceof ApiError&&(e.status===403||e.status===404))await refresh()}};
 return <>
 {registryLink}
 <div className="heading detail-heading initiative-heading">
  <div>
   <p>{card.external_id||card.id.split('-')[0]}</p>
   <h1>{card.title}</h1>
   <p><span className={autoReturned?"badge return-status":"badge"}>{autoReturned?"На доработке":savedDecision==='approved'?'Подтверждено':savedDecision==='changes_requested'?'Ожидает уточнения':card.processing_status?label(card.processing_status):'Черновик'}</span>　Ваша роль: {role}　{currentVersion}</p>
  </div>
  <div className="initiative-actions">
   {card.current_version_id&&<button onClick={()=>void download(card.current_version_id!,currentFile?.filename||'Расчёт.xlsx')}>Скачать расчёт</button>}
   <button onClick={syncCard}>Обновить</button>
  </div>
 </div>
 <Alert error={error}/>
 <Alert error={actionError?.scope==='download'?actionError:null}/>
 <div className="detail-grid initiative-layout">
 <div>
 <section>
 {description}
 {canWrite&&!edit&&<button onClick={startEdit}>Редактировать карточку</button>}{edit&&<form onSubmit={async e=>{e.preventDefault();if(!edit.title.trim()||!edit.description.trim()||!edit.department.trim()){setEditError({text:'Заполните обязательные поля.'});return}const payload={...edit,expected_revision:editRevision};setBusy('edit');setEditError(null);try{await client.json(`/api/v1/initiatives/${encodeURIComponent(id)}`,'PATCH',payload,editIntent.key(JSON.stringify(payload)));editIntent.done();setEdit(null);await refresh()}catch(e){setEditError(explanation(e));if(e instanceof ApiError&&e.status===409)await refresh()}finally{setBusy('')}}}><h2>Редактирование</h2><CardFields client={client} value={edit} onChange={setEdit}/><ReviewerField client={client} value={edit} onChange={setEdit} authorId={card.created_by} locked={!!card.reviewer_id}/><p>Редактируется ревизия {editRevision}.</p><Alert error={editError}/>{editError?.status===409&&<button type="button" onClick={()=>{setEditRevision(card.revision);setEditError(null)}}>Использовать текущую ревизию {card.revision} с моими полями</button>}<div className="form-actions"><button className="primary" disabled={!!busy}>Сохранить</button> <button type="button" onClick={()=>setEdit(null)}>Отмена</button></div></form>}</section>
 <section className="rule"><h2>Расчёт и проверка</h2>
 {autoReturned&&<p role="status" className="return-notice">{canWrite?"Скачайте расчёт, исправьте блокирующие ошибки и загрузите новую версию Excel.":"Автору нужно исправить блокирующие ошибки и загрузить новую версию Excel."}</p>}
 {currentFile&&<p className="initiative-text">{currentFile.filename}</p>}
 <p>Текущая: {currentVersion}</p>{canWrite&&<>{file&&file===initialFile&&<p className="notice">Выбран файл {file.name}. Он ещё не отправлен. <button onClick={()=>setFile(null)}>Убрать файл</button></p>}
 <label htmlFor="api-file">{file===initialFile&&file?'Выбрать другой Excel':'Выбрать Excel'}</label><input id="api-file" type="file" accept=".xlsx" onChange={e=>{setFile(e.target.files?.[0]??null);setBase(card.current_version_id);uploadIntent.done();setUploadError(null)}}/><p className="muted">Поддерживается только XLSX. Файл будет отправлен только после нажатия кнопки. {file?`Основа выбранного файла: ${base?findVersionLabel(base,card.versions):'первая версия'}.`:'Основа будет зафиксирована при выборе файла.'}</p><button className="primary" disabled={!file||!!busy} onClick={async()=>{if(!file)return;if(!file.name.toLowerCase().endsWith('.xlsx')){setUploadError({text:'Поддерживается только XLSX; форматы XLS и XLSM не поддерживаются.'});return}setBusy('upload');setUploadError(null);try{const sig=JSON.stringify([id,file.name,file.size,file.lastModified,base]);const accepted=await client.upload(id,file,base,uploadIntent.key(sig));uploadIntent.done();setFile(null);const input=document.getElementById('api-file') as HTMLInputElement|null;if(input)input.value='';setInfo('Файл принят в очередь. Номер версии появится после публикации.');setSyncWarning('');setPendingUpload({task_id:accepted.task_id,version_id:accepted.version_id,baseTask:card.current_task_id,baseVersion:card.current_version_id});setTask(null);await refresh();setPollReload(n=>n+1);setHistReload(n=>n+1)}catch(e){setUploadError(explanation(e));if(e instanceof ApiError&&e.status===409)await refresh()}finally{setBusy('')}}}>Отправить файл на проверку</button><Alert error={uploadError}/>{info&&<p role="status">{info}</p>}</>}
 {syncWarning&&<p role="status" className="notice">{syncWarning}</p>}{pendingState==='waiting'&&<p className="notice">Отправленная проверка ещё не подтверждена сервером как текущая; текущая версия карточки указана выше.</p>}{taskError&&<><Alert error={taskError}/><button onClick={()=>setPollReload(x=>x+1)}>Повторить получение статуса</button></>}{currentTask&&!visibleTask&&!taskError&&<p role="status">Загрузка состояния проверки…</p>}{visibleTask&&<><p>{pendingState==='waiting'?'Отправленная проверка (ещё не текущая)':'Текущая проверка'}: <strong>{label(visibleTask.processing_status)}</strong> · {label(visibleTask.step)}</p><p>{findVersionLabel(visibleTask.version_id,card.versions)} · {attemptLabel(visibleTask.attempt)}</p>{visibleTask.error_message&&<p role="alert" className="error">{visibleTask.error_message} {visibleTask.error_code&&`(${visibleTask.error_code})`}</p>}{visibleTask.block_reason&&<p className="notice">Причина: {visibleTask.block_reason}</p>}{visibleTask.processing_status==='completed'&&<><p>Обработка завершена; решение человека отображается отдельно.</p><FinanceView finance={visibleTask.finance}/>{visibleTask.novelty&&<p>Новизна: {label(visibleTask.novelty.status)} · источник: {visibleTask.novelty.source||'не указан'}</p>}</>}{canRun&&visibleTask.processing_status==='failed'&&visibleTask.error_code!=='base_version_conflict'&&<button disabled={!!busy} onClick={()=>void mutate('retry',()=>client.request(`/api/v1/tasks/${encodeURIComponent(visibleTask.task_id)}/retry`,{method:'POST'},retryIntent.key(visibleTask.task_id)),()=>retryIntent.done())}>Повторить после сбоя</button>}{visibleTask.error_code==='base_version_conflict'&&<p>Версии изменились параллельно. Сверьте данные и загрузите объединённый файл на актуальной основе.</p>}</>}
 {visibleTask&&<PrecheckPanel key={visibleTask.task_id} client={client} taskId={visibleTask.task_id} versionId={visibleTask.version_id} card={card} canEdit={canWrite&&visibleTask.task_id===card.current_task_id&&visibleTask.version_id===card.current_version_id} taskStatus={visibleTask.processing_status} attempt={visibleTask.attempt} onAccessDenied={refresh} expectedContext={expectedPrecheck?.task===visibleTask.task_id?expectedPrecheck.context:undefined} draft={precheckDraft.current?.version===visibleTask.version_id?precheckDraft.current.draft:undefined} onDraftChange={draft=>{precheckDraft.current={version:visibleTask.version_id,draft}}} onReady={ready=>setPrecheckReadyFor(ready?visibleTask.task_id:null)} onStarted={accepted=>{setPrecheckReadyFor(null);setExpectedPrecheck({task:accepted.task_id,context:accepted.context_version!});setTask(null);setSyncWarning('');setInfo('Уточнения приняты. Проверка запущена.');setPendingUpload({task_id:accepted.task_id,version_id:accepted.version_id??visibleTask.version_id,baseTask:card.current_task_id,baseVersion:card.current_version_id});void refresh();setPollReload(n=>n+1);setHistReload(n=>n+1)}}/>}{card.current_version_id&&canRun&&<button disabled={!!busy} onClick={()=>void mutate('run',()=>client.json<Accepted>(`/api/v1/file-versions/${encodeURIComponent(card.current_version_id!)}/tasks`,'POST',{expected_revision:card.revision},runIntent.key(JSON.stringify([card.current_version_id,card.revision]))),()=>{runIntent.done();setPendingUpload(null);setInfo('')})}>Новый прогон текущей версии</button>}<Alert error={actionError?.scope==='run'||actionError?.scope==='retry'?actionError:null}/></section>
 <FinancialPlan onPeriodPending={setPeriodPending} client={client} card={card} onUpdated={refresh}/>
 <Discussion epoch={epoch} client={client} card={card} onDenied={refresh}/>
 <section className="rule"><h2>История версий и решений</h2>{hist&&hist.length>1&&<div className="initiative-actions">
  {hist.map((v,i)=><button key={v.version_id} onClick={()=>document.getElementById('history-version-'+i)?.focus()}>{versionLabel(v.version_no)}{v.version_id===card.current_version_id?' · текущая':''}</button>)}
 </div>}{histError&&<><Alert error={histError}/><button onClick={()=>setHistReload(n=>n+1)}>Повторить</button></>}{!hist&&!histError&&<p role="status">Загрузка истории…</p>}{hist?.length===0&&<p>Версий на этой странице нет.</p>}{hist?.map((v,i)=><article key={v.version_id} className="api-history archive-detail" id={'history-version-'+i} tabIndex={-1}>
  <div className="heading">
   <div>
    <h3>{versionLabel(v.version_no)} · {v.filename}</h3>
    <p className="muted">{v.version_id===card.current_version_id?'Текущая версия':v.publication_status==='ready'?'Архивная версия':'Ожидает публикации'}{'uploaded_at' in v&&<> · {initiativeDate(v.uploaded_at)}</>}</p>
   </div>
   <button onClick={()=>void download(v.version_id,v.filename)}>Скачать файл</button>
  </div>
  {v.tasks.map(t=><div key={t.task_id}><p>{attemptLabel(t.attempt)} · {label(t.status)} · {label(t.step)}</p><FinanceView finance={t.finance}/><HistoricalPrecheck client={client} taskId={t.task_id} versionId={v.version_id} card={card} taskStatus={t.status} attempt={t.attempt} onAccessDenied={refresh}/></div>)}{v.reviews.map(r=>{const reviewTask=v.tasks.find(t=>t.task_id===r.run_id);const reviewNoveltyOnly=reviewTask?.block_reason==='similar_initiatives'&&!reviewTask.finance;return <p key={r.id}>{r.review_mode==='manual_without_ai'?'Решение после ручного рассмотрения без ИИ':reviewNoveltyOnly?'Решение по результату новизны / похожести':'Решение'}: {label(r.decision)} · {r.reviewer_id} {r.comment&&`· ${r.comment}`}{reviewNoveltyOnly&&' · финансовая проверка не выполнялась'}</p>})}</article>)}{(histOffset>0||(hist&&hist.length>=20))&&<div className="initiative-actions"><button disabled={histOffset===0} onClick={()=>setHistOffset(Math.max(0,histOffset-20))}>Предыдущие</button> <button disabled={!hist||hist.length<20} onClick={()=>setHistOffset(histOffset+20)}>Следующие</button></div>}
 </section>
 </div>
 <aside className="participants">
  <h2>Участники</h2>
  <p><small>Автор</small><br/>{card.created_by}{user.id===card.created_by?' · вы':''}</p>
  <p>Валидатор: {card.reviewer_id||'не назначен'}</p>
  <hr/>
  <h2>Версия и даты</h2>
  <p>{currentVersion}</p>
  {updated&&<p className="muted">Обновлено: {updated}</p>}
  <p className="muted">Ревизия карточки: {card.revision}</p>
  <ObserversPanel client={client} card={card} canManage={canWrite} onUpdated={refresh}/>
  <RoleTransfers client={client} card={card} canWrite={canWrite} onUpdated={refresh}/>
 </aside>
 </div>
 <div className="decision initiative-decision">
  <section><h2>{manualReview?'Ручное рассмотрение':noveltyOnly?'Решение по новизне / похожести':'Решение проверяющего'}</h2>{manualReview&&<p className="notice">Проверка ИИ и финансовое заключение не выполнялись. Решение относится только к ручному рассмотрению предоставленных данных.</p>}{noveltyOnly&&<p className="notice">Финансовая проверка не выполнялась. Решение относится только к результату проверки новизны и похожести; это не подтверждение финансового эффекта.</p>}{card.snapshot_current===false&&<p className="notice">Карточка изменилась после запуска. Для решения запустите проверку актуальной версии.</p>}{autoReturned?<p>Решение недоступно до проверки исправленного расчёта.</p>:visibleTask?.processing_status==='manual_reviewed'?<p>Решение сохранено.</p>:!canReview?<p>Действие доступно назначенному валидатору; автор не может проверять свою инициативу.</p>:!currentOk?<p>Для решения необходимы актуальная версия и готовый результат предварительной проверки; дождитесь завершения проверки или передачи на ручное рассмотрение.</p>:<form onSubmit={e=>{e.preventDefault();if(!visibleTask||autoReturned||(periodPending&&decision==='approved'))return;if(commentRequired&&!comment.trim()){setActionError({text:explainApproval?'Обоснуйте одобрение расчёта.':'Укажите причину возврата.',scope:'review'});return}const body={version_id:visibleTask.version_id,task_id:visibleTask.task_id,expected_revision:card.revision,decision,comment,...(manualReview?{review_mode:'manual_without_ai'}:{})};void mutate('review',()=>client.json(`/api/v1/initiatives/${encodeURIComponent(id)}/reviews`,'POST',body,reviewIntent.key(JSON.stringify(body))),()=>{reviewIntent.done();setComment('')})}}>{periodPending&&<p className="notice">Для одобрения автору нужно подтвердить год и тип эффекта. Для факта нужен замер. Вы можете запросить изменения.</p>}<label>Решение <select value={decision} onChange={e=>setDecision(e.target.value as typeof decision)}><option value="approved">{manualReview?'Одобрить после ручного рассмотрения':noveltyOnly?'Одобрить результат проверки новизны':'Одобрить'}</option><option value="changes_requested">Запросить изменения</option></select></label>{explainApproval&&<p id="approval-hint">Объясните, почему вы одобряете расчёт при наличии замечаний и на какие данные опираетесь.</p>}
 <label>{explainApproval?'Обоснование одобрения (обязательно)':'Комментарий'} <textarea required={commentRequired} aria-describedby={explainApproval?'approval-hint':undefined} value={comment} onChange={e=>setComment(e.target.value)}/></label><button className="primary" disabled={!!busy||(periodPending&&decision==='approved')||(explainApproval&&!comment.trim())}>Сохранить решение</button><Alert error={actionError?.scope==='review'?actionError:null}/></form>}</section>

 </div>
 </>
}
function AnalyticsPage({client}:{client:ApiClient}) {
  const empty={q:'',department:'',stage:'',validation_status:'',novelty_status:'',from:'',to:'',effect_year:'',launch_year:'',quarter:'',team:''};
  const [draft,setDraft]=useState(empty), [filter,setFilter]=useState(empty);
  const [data,setData]=useState<Analytics|null>(null), [error,setError]=useState<Notice|null>(null), [retry,setRetry]=useState(0);
  const [detailView,setDetailView]=useState(false)
  const [chosen,setChosen]=useState<Entry>()
  useLive("/api/v1/events",()=>setRetry(n=>n+1));
  useEffect(()=>{
    let active=true;
    setError(null);
    const q=new URLSearchParams();
    Object.entries(filter).forEach(([k,v])=>{if(v)q.set(k,v)});
    client.analytics(q).then(v=>{if(active)setData(v)}).catch(e=>{if(active){setData(null);setError(explanation(e))}});
    return()=>{active=false};
  },[client,filter,retry]);
  const field=(key:keyof typeof empty)=>({
    value:draft[key],
    onChange:(e:React.ChangeEvent<HTMLInputElement|HTMLSelectElement>)=>setDraft({...draft,[key]:e.target.value}),
  });
  const exportRows=()=>{
    if(!data)return;
    const url=URL.createObjectURL(new Blob([analyticsCsv(data)],{type:'text/csv;charset=utf-8'}));
    const a=document.createElement('a');
    a.href=url;
    a.download='gpb-analytics.csv';
    a.click();
    setTimeout(()=>URL.revokeObjectURL(url),1000);
  };
  return <>
    <div style={{display:'flex',alignItems:'center',justifyContent:'space-between',gap:12,flexWrap:'wrap'}}>
      <h1>Аналитическая панель</h1>
      {data&&<button type="button" onClick={exportRows}>Скачать CSV</button>}
    </div>
    <form onSubmit={e=>{e.preventDefault();setData(null);setChosen(undefined);setFilter({...draft})}}>
      <div className="toolbar api-filters" style={{margin:'8px 0 12px'}}>
        <label>Год эффекта <input type="number" min="1900" max="2200" placeholder="Все годы" {...field('effect_year')}/></label>
        <label>Год запуска <input type="number" min="1900" max="2200" placeholder="Все годы" {...field('launch_year')}/></label>
        <label>Квартал <select {...field('quarter')}><option value="">Весь год</option>{['I','II','III','IV'].map((q,i)=><option key={q} value={i+1}>{q} квартал</option>)}</select></label>
        <label>Подразделение <input placeholder="Все направления" {...field('department')}/></label>
        <label>Команда <input placeholder="Все команды" {...field('team')}/></label>
      </div>
      <details>
        <summary>Дополнительные фильтры</summary>
        <div className="api-filters">
          <label>Поиск <input {...field('q')}/></label>
          <label>Стадия <select {...field('stage')}><option value="">Все</option><option value="idea">Идея</option><option value="pilot">Пилот</option><option value="implemented">Внедрена</option></select></label>
          <label>Финансовый статус <select {...field('validation_status')}><option value="">Все</option><option value="verified">Проверено</option><option value="insufficient_data">Недостаточно данных</option><option value="verification_error">Ошибка проверки</option><option value="not_validated">Не проверено</option></select></label>
          <label>Новизна <select {...field('novelty_status')}><option value="">Все</option><option value="new">Новая</option><option value="similar">Похожая</option><option value="not_checked">Не проверена</option></select></label>
          <label>Создана с <input type="date" {...field('from')}/></label>
          <label>по <input type="date" {...field('to')}/></label>
        </div>
      </details>
      <div className="toolbar" style={{margin:'12px 0',flexWrap:'wrap'}}>
        <button className="primary">Применить</button>
        <button type="button" onClick={()=>{setData(null);setChosen(undefined);setDraft(empty);setFilter(empty)}}>Сбросить</button>
        {data&&<p className="muted" style={{margin:'0 0 0 auto'}}>Всего инициатив: {data.total}</p>}
      </div>
      <p className="muted">Год эффекта относится к расчёту. Фильтры по запуску, кварталу и команде применяются к квартальным планам.</p>
    </form>
    <Alert error={error}/>
    {error&&<button onClick={()=>setRetry(x=>x+1)}>Повторить</button>}
    {!data&&!error&&<p role="status">Загрузка аналитики…</p>}
    {data&&<>
      {data.annual&&<div className="yrSwitch">
       <button aria-pressed={!detailView} onClick={()=>setDetailView(false)}>Все инициативы</button>
       <button aria-pressed={detailView} onClick={()=>setDetailView(true)}>По инициативе</button>
      </div>}
      {data.annual&&!detailView&&!filter.quarter&&<AnnualPanel data={data} year={filter.effect_year} onOpen={r=>{setChosen(r);setDetailView(true)}}/>}
      {(!data.annual||detailView)&&!!data.imported?.length&&<WorkbookAnalytics key={JSON.stringify([chosen?.id,chosen?.period,data.imported.map(r=>[r.id,r.period])])} rows={data.imported} chosen={chosen}/>}
      {data.annual&&detailView&&!data.imported?.length&&<p>Для выбранных фильтров нет одобренных показателей из Excel.</p>}
      <details open={!!filter.quarter||(!data.annual&&!!data.financial?.length)}>
        <summary>Дополнительная детализация по кварталам</summary>
        <FinancialAnalytics rows={data.financial??[]} quarterFilter={filter.quarter} department={filter.department}/>
      </details>

      <EstimateBreakdown items={data.estimates??[]}/>
      <section className="rule">
        <h2>Количество инициатив</h2>
        <p className="muted">Решение валидатора не меняет результат автопроверки. Оба относятся к текущей версии.</p>
        {data.counts.length?<table><thead><tr><th>Результат автопроверки</th><th>Решение валидатора</th><th>Подразделение</th><th>Стадия</th><th>Количество</th></tr></thead><tbody>
          {data.counts.map((v,i)=><tr key={i}><td>{v.status==='not_validated'?'Не проверено':label(v.status)}</td><td><span className="reviewOutcome" data-decision={v.decision}>{decisionLabel(v.decision)}</span></td><td>{v.department}</td><td>{label(v.stage)}</td><td>{v.initiatives}</td></tr>)}
        </tbody></table>:<p>Данных нет.</p>}
        <h2>Инициативы по месяцам создания</h2>
        {data.monthly.length?<Columns count groups={data.monthly.map(v=>({label:v.month,context:v.month,values:[{label:'Создано инициатив',value:BigInt(v.initiatives)}]}))}/>:<p>Данных нет.</p>}
      </section>
      <section className="rule">
        <h2>Последние результаты модельной проверки</h2>
        <p>Могут относиться к прошлым версиям. Без денежной суммы: {data.without_amount}.</p>
        <h3>Денежный эффект</h3>
        {data.effects.length?<table><thead><tr><th>Статус</th><th>Подразделение</th><th>Вид</th><th>Период</th><th>Количество</th><th>Сумма</th></tr></thead><tbody>
          {data.effects.map((v,i)=><tr key={i}><td>{label(v.status)}</td><td>{v.department}</td><td>{v.kind}</td><td>{v.period}</td><td>{v.initiatives}</td><td>{money(v.total_kopecks)}</td></tr>)}
        </tbody></table>:<p>Денежных данных для выбранного среза нет.</p>}
      </section>
    </>}
    <p className="muted">Вопросы к аналитике через ИИ пока недоступны.</p>
  </>;
}

type PlotAmounts={savings?:bigint|null;income:bigint|null;costs:bigint|null};
function formatAmount(value:bigint|null,conditional=false){return value===null?'Недоступно':money(value.toString(),conditional)}
function FinancialSummary({income,costs,savings,conditional=false}:PlotAmounts&{conditional?:boolean}){
  return <div className={savings===undefined?"metrics":"metrics with-savings"}>
    <div><span>Доход</span><strong>{formatAmount(income,conditional)}</strong></div>
    {savings!==undefined&&<div><span>Экономия</span><strong>{formatAmount(savings,conditional)}</strong></div>}
    <div><span>Затраты</span><strong>{formatAmount(costs,conditional)}</strong></div>
    <div><span>Чистый эффект</span><strong>{formatAmount(income===null||costs===null||savings===null?null:income+(savings??0n)-costs,conditional)}</strong></div>
  </div>;
}

function AmountPlot({bars,caption,conditional=false,subject}:{subject?:string;conditional?:boolean;bars:(PlotAmounts&{key:string})[];caption:string}){
  const hasSavings=bars.some(b=>b.savings!==undefined);
  // Do not display a negative amount as a zero-height positive bar.
  const negative=bars.some(b=>(b.income??0n)<0n||(b.costs??0n)<0n||(b.savings??0n)<0n);
  return <>
    {negative?<p>В этом расчёте есть отрицательные значения. Смотрите суммы в таблице.</p>:<>
      <Columns conditional={conditional} groups={bars.map(b=>({label:b.key,context:subject?b.key+' · '+subject:b.key,values:[
        {label:'Доход',value:b.income},...(hasSavings?[{label:'Экономия',value:b.savings??null}]:[]),{label:'Затраты',value:b.costs}
      ]}))}/>
    </>}
    <table><caption>{caption}</caption><thead><tr><th>Период</th><th>Доход</th>{hasSavings&&<th>Экономия</th>}<th>Затраты</th></tr></thead><tbody>
      {bars.map((b,i)=><tr key={i}><th scope="row">{b.key}</th><td>{formatAmount(b.income,conditional)}</td>{hasSavings&&<td>{b.savings===undefined?'—':formatAmount(b.savings,conditional)}</td>}<td>{formatAmount(b.costs,conditional)}</td></tr>)}
    </tbody></table>
  </>;
}

const aggregateFields:Array<[keyof Pick<FinancialAggregate,'income'|'payroll'|'infrastructure'|'equipment'|'hiring'>,string]>=[['income','Доход'],['payroll','Оплата труда'],['infrastructure','Инфраструктура'],['equipment','Оборудование'],['hiring','Найм']];
function FinancialAnalytics({rows,quarterFilter,department}:{rows:FinancialAggregate[];quarterFilter:string;department:string}){
  const [cumulative,setCumulative]=useState(false);
  const [costView,setCostView]=useState(false);
  if(!rows.length)return <section><h2>Подтверждённые показатели</h2><p>Для выбранного среза показатели не заполнены.</p></section>;
  const totals=aggregateFields.map(([key,title])=>({key,title,value:sumAmounts(rows.map(r=>r[key]))}));
  const income=totals[0].value;
  const expenses=totals.slice(1);
  const costs=expenses.every(t=>t.value!==null)?expenses.reduce((sum,t)=>sum+t.value!,0n):null;
  const accumulated=cumulative&&!quarterFilter;
  const bars=financialBars(rows,accumulated);
  return <section>
    <h2>Подтверждённые показатели</h2>
    <p className="muted">Суммы за выбранные кварталы по планам, заполненным вручную. Данные Excel учитываются отдельно.</p>
    <FinancialSummary income={income} costs={costs}/>
    <div className="analytic">
      <div style={{minWidth:0}}>
        <h2>Конструктор</h2>
        <p className="muted">Направление</p>
        <p style={{overflowWrap:'anywhere'}}>{department||'Все направления'}</p>
        <button className={!costView?'primary':''} aria-pressed={!costView} onClick={()=>setCostView(false)}>Доход и затраты</button>
        <button className={costView?'primary':''} aria-pressed={costView} onClick={()=>setCostView(true)}>Состав затрат</button>
        {!costView&&<>
          <label><input type="checkbox" checked={accumulated} disabled={!!quarterFilter} onChange={e=>setCumulative(e.target.checked)}/> Нарастающим итогом с начала года</label>
          {quarterFilter&&<p>Для нарастающего итога выберите все кварталы.</p>}
          {accumulated&&<p>Если в плане пропущен квартал, нарастающий итог недоступен с этого квартала до конца года.</p>}
        </>}
      </div>
      <section style={{minWidth:0}}>
        {!costView&&<>
          <h2>Финансовый эффект</h2>
          <AmountPlot bars={bars} caption={accumulated?'Нарастающим итогом с начала года, ₽':'Показатели по кварталам, ₽'}/>
        </>}
        <h3>Состав затрат</h3>
        {expenses.map(t=><div key={t.key} style={{marginBottom:14}}>
          <div style={{display:'flex',flexWrap:'wrap',justifyContent:'space-between',gap:8}}><span>{t.title}</span><strong>{formatAmount(t.value)}</strong></div>
        </div>)}
        {costView&&<Columns groups={expenses.map(t=>({label:t.title,context:bars.map(b=>b.key).join(', '),values:[{label:t.title,value:t.value,color:'#7895be'}]}))} hideLegend/>}
        {costView&&<p>Итого · <strong>{formatAmount(costs)}</strong></p>}
      </section>
    </div>
  </section>;
}

function WorkbookAnalytics({rows,chosen}:{chosen?:Entry;rows:NonNullable<Analytics['imported']>}){
  const groups=new Map<string,typeof rows>();
  rows.forEach((row,index)=>{
    const key=JSON.stringify([row.id??index,!!row.conditional_units]);
    if(!groups.has(key))groups.set(key,[]);
    groups.get(key)!.push(row);
  });
  const series=Array.from(groups.values());
  const [selected,setSelected]=useState(()=>Math.max(0,series.findIndex(rs=>rs.some(r=>r.id===chosen?.id&&r.period===chosen?.period))));
  const [period,setPeriod]=useState(()=>Math.max(0,series[selected].findIndex(r=>r.period===chosen?.period)));
  const current=series[selected]??series[0];
  const conditional=current[0].conditional_units;
  const bars=current.map(row=>({
    key:row.period||'Период не указан',
    income:Number.isSafeInteger(row.income)?BigInt(row.income):null,
    savings:row.savings===undefined?undefined:Number.isSafeInteger(row.savings)?BigInt(row.savings):null,
    costs:Number.isSafeInteger(row.expense)&&row.expense>=0?BigInt(row.expense):null,
  }));
  return <section className="rule">
    <h2>Доходы и расходы из файлов</h2>
    <p className="muted">Показатели одной инициативы за выбранный период. Годовые значения, кварталы и итоги показаны по отдельности.</p>
    <div className="api-filters">
      <label style={{maxWidth:'100%',minWidth:0}}>Инициатива <select value={selected} onChange={e=>{setSelected(Number(e.target.value));setPeriod(0)}}>
        {series.map(([row],i)=><option key={i} value={i}>{row.title||'Расчёт '+(i+1)}{row.department?' · '+row.department:''}{row.conditional_units?' · у.е.':''}</option>)}
      </select></label>
      <label>Период показателей <select value={period} onChange={e=>setPeriod(Number(e.target.value))}>
        {bars.map((b,i)=><option key={i} value={i}>{b.key}</option>)}
      </select></label>
    </div>
    <FinancialSummary conditional={conditional} income={bars[period].income} savings={bars[period].savings} costs={bars[period].costs}/>
    <h3>Финансовый эффект по периодам</h3>
    <AmountPlot subject={current[0].title} conditional={conditional} bars={bars} caption={bars.some(b=>b.savings!==undefined)?(conditional?'Доход, экономия и затраты в условных единицах Excel':'Доход, экономия и затраты выбранной инициативы по данным Excel'):conditional?'Доход и затраты в условных единицах Excel':'Доход и затраты выбранной инициативы по данным Excel'}/>
    <ImportedBreakdown items={rows} heading="Все показатели из Excel и источники"/>
  </section>;
}
