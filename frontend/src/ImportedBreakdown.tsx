import React from 'react';
import { money } from './apiClient';
import type { ImportedMoney } from './apiClient';

export function importedAmount(value:number, signed=false):string {return Number.isSafeInteger(value)&&(signed||value>=0)?money(value):'Недоступно'}
export function importedEffect(income:number,expense:number):string {return Number.isSafeInteger(income)&&Number.isSafeInteger(expense)&&expense>=0?money((BigInt(income)-BigInt(expense)).toString()):'Недоступно'}
export function ImportedBreakdown({items,heading='Импортированные данные из расчёта'}:{items:ImportedMoney[];heading?:string}){
 if(!items.length)return null;
 const groups=new Map<string,ImportedMoney[]>();for(const item of items){const period=item.period||'Период не указан';groups.set(period,[...(groups.get(period)??[]),item])}
 return <section className="rule"><h3>{heading}</h3><p>Показаны данные каждой инициативы и каждого периода отдельно. Формулы не пересчитывались: используются сохранённые в файле значения.</p>{[...groups].map(([period,rows])=><div key={period}><h4>{period}</h4>{rows.map((row,i)=><article className="notice" key={i}>{row.title&&<p><strong>{row.title}</strong>{row.department?` · ${row.department}`:''}</p>}<dl><dt>Доход</dt><dd>{importedAmount(row.income,true)} · источник: {row.income_source||'не указан'}</dd><dt>Расход</dt><dd>{importedAmount(row.expense)} · источник: {row.expense_source||'не указан'}</dd><dt>Эффект</dt><dd>{importedEffect(row.income,row.expense)}</dd></dl></article>)}</div>)}</section>
}
