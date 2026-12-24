import type {ImportedMoney} from './apiClient'

export type Source = {
 id:string;title:string;department:string;team:string|null;process:string;file_group:number
 confirmed_kind?:'forecast'|'actual'|null;kind:string|null;net:string|null;year:number|null
 quarters:{quarter:number;income:number;payroll:number;equipment:number;infrastructure:number;hiring:number}[]|null
}
export const kinds={forecast:'Прогноз',actual:'Факт',plan:'Квартальные планы',unknown:'Тип не указан'}
export type Kind=keyof typeof kinds
export type Entry=Source & {
 period:string;hasSavings:boolean;category:Kind;income:bigint;savings:bigint;cost:bigint;netAmount:bigint;reason:string
}
export function annualRows(sources:Source[],rows:ImportedMoney[]){
 const result:Entry[]=[]
 const byID=new Map<string,ImportedMoney[]>()
 for(const row of rows)if(row.id){
   const list=byID.get(row.id)??[]
   list.push(row);byID.set(row.id,list)
 }
 for(const s of sources){
   const items=byID.get(s.id)??[]
   const annual=items.filter(r=>/^(19\d\d|20\d\d|21\d\d|2200)$/.test(r.period))
   for(const r of annual){
     const valid=[r.income,r.expense,r.savings??0].every(Number.isSafeInteger)&&r.expense>=0
     const income=valid?BigInt(r.income):0n,savings=valid?BigInt(r.savings??0):0n,cost=valid?BigInt(r.expense):0n
     const netAmount=income+savings-cost
     const category=annual.length===1 && s.confirmed_kind?s.confirmed_kind:annual.length===1 && s.net===String(netAmount)&&s.kind==='forecast'?s.kind:'unknown'
     result.push({...s,period:r.period,hasSavings:r.savings!==undefined,category,income,savings,cost,netAmount,
       reason:r.conditional_units?'Условные единицы':!valid?'Проверьте суммы':''})
   }
   if(s.year && s.quarters?.length && !items.length){
     const q=s.quarters, amounts=q.flatMap(v=>[v.income,v.payroll,v.equipment,v.infrastructure,v.hiring])
     const valid=amounts.every(v=>Number.isSafeInteger(v)&&v>=0)
     const income=valid?q.reduce((n,v)=>n+BigInt(v.income),0n):0n
     const cost=valid?amounts.reduce((n,v)=>n+BigInt(v),0n)-income:0n
     result.push({...s,period:String(s.year),hasSavings:false,category:'plan',income,savings:0n,cost,netAmount:income-cost,
       reason:!valid?'Проверьте суммы':q.length===4&&[1,2,3,4].every(n=>q.some(v=>v.quarter===n))?'':'Неполный год'})
   }
 }
 // Never pick an arbitrary winner among potentially overlapping contributions.
 const keys=(r:Entry)=>[r.id,r.file_group,r.process?.trim().toLowerCase().replace(/\s+/g,' ')]
 const counts=new Map<string,number>()
 for(const row of result)if(!row.reason)keys(row).forEach((value,i)=>{
   const key=JSON.stringify([row.period,i,value])
   if(value)counts.set(key,1+(counts.get(key)??0))
 })
 for(const row of result)if(!row.reason){
   const idx=keys(row).findIndex((value,i)=>(counts.get(JSON.stringify([row.period,i,value]))??0)>1)
   if(idx>=0)row.reason=['Несколько итогов за год','Повтор файла','Общий процесс'][idx]
 }
 return result
}
export function totals(rows:Entry[]){
 return rows.reduce((t,r)=>({income:t.income+r.income,savings:t.savings+r.savings,cost:t.cost+r.cost,netAmount:t.netAmount+r.netAmount}),
 {income:0n,savings:0n,cost:0n,netAmount:0n})
}
