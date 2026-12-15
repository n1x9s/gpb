import type { FinancialAggregate } from './apiClient';
export type FinancialBar={year:number;quarter:number;complete:boolean;key:string;income:bigint|null;costs:bigint|null};
export function sumAmounts(values:number[]):bigint|null {if(values.some(n=>!Number.isSafeInteger(n)||n<0))return null;return values.reduce((sum,n)=>sum+BigInt(n),0n)}
export function financialBars(rows:FinancialAggregate[],cumulative:boolean):FinancialBar[]{
 const groups=new Map<string,FinancialAggregate[]>();
 for(const row of rows){const key=`${row.effect_year}:${row.quarter}`;groups.set(key,[...(groups.get(key)??[]),row])}
 const raw=[...groups.values()].map(items=>({year:items[0].effect_year,quarter:items[0].quarter,complete:items.every(v=>v.quarter_complete===true),key:`${items[0].effect_year} · ${items[0].quarter} квартал`,income:sumAmounts(items.map(v=>v.income)),costs:sumAmounts(items.flatMap(v=>[v.payroll,v.infrastructure,v.equipment,v.hiring]))})).sort((a,b)=>a.year-b.year||a.quarter-b.quarter);
 if(!cumulative)return raw;
 let year=0,previous=0,income:bigint|null=0n,costs:bigint|null=0n;
 return raw.map(bar=>{if(bar.year!==year){year=bar.year;previous=0;income=0n;costs=0n}if(bar.quarter!==previous+1||!bar.complete){income=null;costs=null}income=income===null||bar.income===null?null:income+bar.income;costs=costs===null||bar.costs===null?null:costs+bar.costs;previous=bar.quarter;return {...bar,income,costs}});
}
