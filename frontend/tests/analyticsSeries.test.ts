import { expect, it } from 'vitest';
import { financialBars } from '../src/analyticsSeries';
import type { FinancialAggregate } from '../src/apiClient';
const row=(effect_year:number,quarter:number,income:number):FinancialAggregate=>({effect_year,quarter,quarter_complete:true,income,launch_year:2025,team:'t',department:'d',payroll:10,infrastructure:20,equipment:30,hiring:40,initiatives:1});
it('accumulates from the start of each year using exact integer amounts',()=>{const bars=financialBars([row(2026,2,200),row(2027,1,300),row(2026,1,100)],true);expect(bars.map(x=>[x.year,x.quarter,x.income,x.costs])).toEqual([[2026,1,100n,100n],[2026,2,300n,200n],[2027,1,300n,100n]])});
it('does not treat a missing previous quarter as zero',()=>{const bars=financialBars([row(2026,1,100),row(2026,3,200)],true);expect(bars[1].income).toBeNull();expect(bars[1].costs).toBeNull();expect(financialBars([row(2026,3,200)],false)[0].income).toBe(200n)});
it('does not sum unsafe JSON integers',()=>{expect(financialBars([row(2026,1,Number.MAX_SAFE_INTEGER+1)],false)[0].income).toBeNull()});

it('does not present accumulated amounts if any initiative lacks a quarter',()=>{const incomplete={...row(2026,1,100),quarter_complete:false};const bars=financialBars([incomplete,row(2026,2,200)],true);expect(bars.map(x=>x.income)).toEqual([null,null]);expect(bars.map(x=>x.costs)).toEqual([null,null])});
