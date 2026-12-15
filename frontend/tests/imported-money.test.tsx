// @vitest-environment jsdom
import React from 'react';
import { afterEach, expect, it } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import { ImportedBreakdown, importedEffect } from '../src/ImportedBreakdown';
import { contextToDraft, makeMoneyContext } from '../src/PrecheckPanel';
import { analyticsCsv } from '../src/analyticsCsv';
afterEach(cleanup);
const item={period:'T',income:1234,expense:200,income_source:'Отчётность B3',expense_source:'Отчётность B4'};
it('показывает источники и не складывает разные инициативы или периоды',()=>{render(<ImportedBreakdown items={[{...item,id:'1',title:'Первая'},{...item,id:'2',title:'Вторая'},{...item,period:'1Q T',id:'3',title:'Третья'}]}/>);expect(screen.getByText('T')).toBeTruthy();expect(screen.getByText('1Q T')).toBeTruthy();expect(screen.getAllByText(/Отчётность B3/)).toHaveLength(3);expect(screen.getByText(/Формулы не пересчитывались/)).toBeTruthy();expect(importedEffect(Number.MAX_SAFE_INTEGER+1,0)).toBe('Недоступно');expect(importedEffect(-100,0)).not.toBe('Недоступно')});
it('сохраняет область и подтверждение единиц, запрашивая только отсутствующий расход',()=>{const raw={areas:[{sheet:'Отчётность',range:'B3:H4',provenance:'Автор',confirmed:true}],money_answers:{income:{value:'12.34',source:'Документ'}},money_unit:'RUB'};const draft=contextToDraft(raw);draft.moneyAnswers!.expense={value:'0',source:'Автор'};const result=makeMoneyContext(draft,raw,[{code:'money_missing',parameter:'expense'}] as any);expect(result.errors).toEqual([]);expect(result.context).toMatchObject({areas:[{range:'B3:H4'}],money_unit:'RUB',money_answers:{income:{value:'12.34'},expense:{value:'0',source:'Автор'}}})});
it('требует явного подтверждения масштаба и подтверждённой области',()=>{const draft=contextToDraft({});const out=makeMoneyContext(draft,{},[{code:'money_unit'},{code:'money_scope'}] as any);expect(out.errors).toHaveLength(2);expect(out.context).not.toHaveProperty('money_unit');draft.moneyUnit=true;expect(makeMoneyContext(draft,{},[{code:'money_unit'}] as any).context.money_unit).toBe('RUB')});
it('экспортирует источники и защищает ячейки от формул',()=>{const csv=analyticsCsv({total:1,without_amount:0,counts:[],effects:[],monthly:[],imported:[{...item,id:'1',title:'=формула',department:'Отдел'}]} as any);expect(csv).toContain("\"'=формула\"");expect(csv).toContain('Отчётность B3');expect(csv).toContain('Импорт из файла • Эффект')});

it('сохраняет ответы по периодам и удаляет старые ответы при изменении области',()=>{const raw={areas:[{sheet:'Лист',range:'B3:H4'}],money_answers:{'expense:T+1':{value:'5',source:'Старый'}},money_unit:'RUB'};const draft=contextToDraft(raw);expect(draft.moneyAnswers?.['expense:T+1'].value).toBe('5');draft.moneyAnswers!['expense:T+2']={value:'12.34',source:'Документ'};let result=makeMoneyContext(draft,raw,[{code:'money_missing',parameter:'expense',period:'T+2'}] as any);expect(result.context.money_answers).toMatchObject({'expense:T+1':{value:'5'},'expense:T+2':{value:'12.34'}});draft.areas[0].range='C3:H4';draft.moneyAnswers={};draft.moneyUnit=false;result=makeMoneyContext(draft,raw,[]);expect(result.context).not.toHaveProperty('money_answers');expect(result.context).not.toHaveProperty('money_unit')});

it('includes savings and their source in preview and CSV, keeping explicit zero',()=>{
 const rows=[{...item,savings:250,savings_source:'Отчётность B5',conditional_units:true},{...item,savings:0}];
 render(<ImportedBreakdown items={rows}/>);
 expect(screen.getByText('12,84 у.е.')).toBeTruthy();
 expect(screen.getByText(/0,00 ₽ · источник/)).toBeTruthy();
 const csv=analyticsCsv({total:1,without_amount:0,counts:[],effects:[],monthly:[],imported:rows});
 expect(csv).toContain('Отчётность B5');
 expect(csv).toContain('Доход + экономия − расход');
 expect(csv).toContain('"12,84"');
 expect(importedEffect(100,50,false,Number.MAX_SAFE_INTEGER+1)).toBe('Недоступно');
});
