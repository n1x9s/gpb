import React,{useState,useRef,useEffect} from 'react'
import {createPortal} from 'react-dom'
import {annualRows,kinds,totals,type Kind,type Entry} from './annual'
import {money,type Analytics} from './apiClient'
import './annual.css'

export function Bar({context,label,value,style,className=''}:{context:string;label:string;value:string;style:React.CSSProperties;className?:string}){
 const ref=useRef<HTMLDivElement>(null)
 const [pos,place]=useState<{left:number;top:number}|null>(null)
 function show(){
   const rect=ref.current!.getBoundingClientRect()
   place({left:Math.max(8,Math.min(innerWidth-264,rect.left+rect.width/2-128)),top:rect.top>145?rect.top-10:rect.bottom+10})
 }
 function hide(){place(null)}
 useEffect(()=>{
   if(!pos)return
   window.addEventListener('scroll',hide,true);window.addEventListener('resize',hide)
   return()=>{window.removeEventListener('scroll',hide,true);window.removeEventListener('resize',hide)}
 },[pos])
 return <div ref={ref} className={'hoverBar '+className} style={style} tabIndex={0} role="img" aria-label={context+' · '+label+' · '+value}
 onMouseEnter={show} onFocus={show} onClick={show} onBlur={hide} onMouseLeave={hide} onKeyDown={e=>{if(e.key==='Escape')hide()}}>
 {pos&&createPortal(<div role="tooltip" className="amountTip" style={{...pos,transform:(ref.current?.getBoundingClientRect().top??0)>145?'translateY(-100%)':undefined}}>
 <small>{context}</small>{label}<strong>{value}</strong></div>,document.body)}
 </div>
}
const fmt=(n:bigint)=>money(String(n))
const metrics=[['income','Доход','#155eef'],['savings','Экономия','#087764'],['cost','Затраты','#7895be'],['netAmount','Чистый эффект','#142f58']] as const
type Column={label:string;value:bigint|null;color?:string}
type Group={label:string;context:string;values:Column[]}
const colorOf=(c:Column)=>c.color??metrics.find(m=>m[1]===c.label)?.[2]??'#155eef'
export function Columns({groups,count,conditional,hideLegend}:{groups:Group[];count?:boolean;conditional?:boolean;hideLegend?:boolean}){
 const amounts=groups.flatMap(g=>g.values.map(v=>v.value??0n))
 const max=amounts.reduce((a,b)=>a>b?a:b,0n)
 const min=amounts.reduce((a,b)=>a<b?a:b,0n)
 const span=max-min||1n
 const y=(n:bigint)=>Number(n*164n/span)
 const zero=y(-min)
 return <div className="columns">
 <div className="colPlot">{groups.map((g,i)=><div key={i} className="colSet">
 <div className="bar-group" style={{'--base':zero+'px'} as React.CSSProperties}>{g.values.map((c,j)=>{
   const n=c.value??0n
   if(c.value===null)return <div key={j} className="colSlot"/>
   const h=Math.abs(y(n))
   return <Bar key={j} className="bar" context={g.context} label={c.label} value={count?String(n):money(String(n),conditional)}
   style={{background:colorOf(c),height:Math.max(h,2),bottom:zero-(n<0n?h:0)}}/>
 })}</div>
 <div className="colTitle">{g.label}</div>
 </div>)}</div>
 {!hideLegend&&<div className="colLegend">{groups[0]?.values.map(c=><span key={c.label}><i style={{background:colorOf(c)}}/>{c.label}</span>)}</div>}
 </div>
}

const categories:Kind[]=['forecast','actual','plan']
export function AnnualPanel({data,year,onOpen}:{data:Analytics;year:string;onOpen:(r:Entry)=>void}){
 const [team,setTeam]=useState(false)
 const [picked,setPicked]=useState('')
 const all=annualRows(data.annual??[],data.imported??[])
 const years=Array.from(new Set(all.map(r=>r.period))).sort().reverse()
 const current=year||(years.includes(picked)?picked:years[0])
 const rows=all.filter(r=>r.period===current)
 const clean=rows.filter(r=>!r.reason&&r.category!=='unknown')
 const groups:Group[]=[]
 const summaries=categories.map(k=>{
   const items=clean.filter(r=>r.category===k)
   const byName=new Map<string,Entry[]>()
   for(const r of items){
     const key=team?(r.team?r.department+' · '+r.team:'Команда не указана'):r.department||'Без направления'
     const list=byName.get(key)??[];list.push(r);byName.set(key,list)
   }
   for(const [name,list] of byName){
     const t=totals(list)
     groups.push({label:name+' · '+kinds[k],context:current+' · '+kinds[k]+' · '+name,values:metrics.map(([key,label])=>({label,value:key==='savings'&&!list.some(r=>r.hasSavings)?null:t[key]}))})
   }
   return {k,items,t:totals(items)}
 }).filter(s=>s.k!=='plan'||s.items.length)
 if(!rows.length)return <section className="rule"><h2>Годовая сводка {year}</h2><p>Здесь появятся суммы после подтверждения года и типа эффекта автором и одобрения валидатором.</p></section>
 return <section className="yr">
 <div className="yrHead"><h2>Финансовый результат за {current} год</h2>
 {!year&&years.length>1&&<label>Год сводки <select value={current} onChange={e=>setPicked(e.target.value)}>{years.map(y=><option key={y}>{y}</option>)}</select></label>}</div>
 <div className="yearTotals">{summaries.map(({items,t,k})=><div key={k}>
   <b>{kinds[k]}</b>
   {items.length?<><strong>{fmt(t.netAmount)}</strong><small>Чистый эффект</small>
   <div className="yrParts">{metrics.slice(0,3).map(([field,label,color])=><div key={field}><span><i style={{background:color}}/>{label}</span><b>{field==='savings'&&!items.some(r=>r.hasSavings)?'Не выделена':fmt(t[field])}</b></div>)}</div></>
   :<p className="muted">{k==='actual'?'Пока нет одобренных фактических данных за этот год.':'Пока нет одобренных прогнозов за этот год.'}</p>}
 </div>)}</div>
 {!!groups.length&&<>
 <div className="yrHead"><h3>{team?'Результат по командам':'Результат по направлениям'}</h3>
 <div className="yrSwitch"><button aria-pressed={!team} onClick={()=>setTeam(false)}>По направлениям</button>
 <button aria-pressed={team} onClick={()=>setTeam(true)}>По командам</button></div></div>
 <Columns groups={groups}/></>}
 <h3>Инициативы за {current} год · {new Set(rows.map(r=>r.id)).size}</h3>
 {rows.map((r,i)=><div className="yrItem" key={r.id+i}>
 {r.quarters?<a href={'/initiatives/'+r.id}>{r.title}</a>:<button onClick={()=>onOpen(r)}>{r.title}</button>}
 <span>{r.department} · {r.team||'Команда не указана'}</span><span>{r.reason||kinds[r.category]}</span>
 <b>{r.reason||r.category==='unknown'?'Вне итога':fmt(r.netAmount)}</b></div>)}
 {rows.some(r=>r.category==='unknown'&&!r.reason)&&<p className="muted">У расчётов без типа нельзя отличить прогноз от факта. Их суммы доступны в карточках и не входят в итог.</p>}
 <details><summary>Как считаем годовой результат</summary>
 <p>Доход + отдельно указанная экономия - затраты. Прогноз и факт считаем раздельно по одобренным годовым расчётам в рублях. В факт входят только суммы с замером. Для прежних прогнозов сверяем итог Excel с суммой проверки. Полные квартальные планы показаны отдельно.</p>
 <p>Повторы файла, процесса или годового итога исключены до сверки. Связи между процессами с разными названиями нужно проверять отдельно.</p></details>
 </section>
}
