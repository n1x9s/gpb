import {it,expect} from 'vitest'
import {annualRows,totals} from '../src/annual'
const s={id:'a',title:'Проект',department:'Банк',team:null,process:'Тест',file_group:1,kind:'forecast',net:'800',quarters:null,year:null}
const r={id:'a',period:'2027',income:1000,expense:500,savings:300,expense_source:'B3',income_source:'B2'}
it('only adds annual ruble amounts, preserves type and sign',()=>{
 const rows=annualRows([s,{...s,id:'b',file_group:2,process:'other',kind:'actual',net:'-100'}],[r,{...r,period:'Итого'},{...r,id:'b',expense:1400}])
 expect(rows.map(v=>v.category)).toEqual(['forecast','unknown'])
 expect(totals(rows).netAmount).toBe(700n)
 expect(annualRows([s],[{...r,savings:0}])[0].category).toBe('unknown')
 expect(annualRows([s],[{...r,conditional_units:true}])[0].reason).toBeTruthy()
})
it('flags overlap without deleting the original rows',()=>{
 for(const other of [{...s,id:'b',file_group:2,process:' тест '},{...s,id:'b',process:'another'}]){
  expect(annualRows([s,other],[r,{...r,id:'b'}]).filter(row=>!row.reason)).toHaveLength(0)
 }
 expect(annualRows([s],[r,r]).every(row=>row.reason)).toBe(true)
 expect(annualRows([s],[r,{...r,period:'2026'}]).some(row=>row.reason)).toBe(false)
})
it('counts an annual team plan once and excludes incomplete years',()=>{
 const quarters=[1,2,3,4].map(quarter=>({quarter,income:100,payroll:20,infrastructure:10,equipment:5,hiring:5}))
 const plan={...s,team:'Банк',quarters,year:2026}
 expect(annualRows([plan],[])[0].netAmount).toBe(240n)
 expect(annualRows([{...plan,quarters:quarters.slice(1)}],[])[0].reason).toBeTruthy()
})
it('uses the owner declaration on approved rows, preserving separate totals',()=>{
 const rows=annualRows([{...s,confirmed_kind:'actual'},{...s,id:'b',file_group:2,process:'другой',kind:null,confirmed_kind:'forecast'}],[r,{...r,id:'b',income:1200}])
 expect(totals(rows.filter(x=>x.category==='forecast')).netAmount).toBe(1000n)
 expect(totals(rows.filter(x=>x.category==='actual')).netAmount).toBe(800n)
})
