// @vitest-environment jsdom
import { afterEach, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { ApiApp } from '../src/ApiApp';
import type { Analytics } from '../src/apiClient';

afterEach(()=>{cleanup();vi.unstubAllGlobals();vi.restoreAllMocks()});

async function openPanel(data: Partial<Analytics>) {
  history.replaceState(null,'','/analytics');
  window.scrollTo=vi.fn();
  const response={total:2,without_amount:2,monthly:[],counts:[],effects:[],...data};
  vi.stubGlobal('fetch',vi.fn(async (url:string)=>new Response(JSON.stringify(
    url==='/api/v1/session'?{user:{id:'demo',role:'reviewer'},csrf_token:'token'}:response
  ),{headers:{'Content-Type':'application/json'}})));
  const {container}=render(<ApiApp/>);
  await screen.findByRole('button',{name:'Скачать CSV'});
  return container;
}

it('keeps Excel periods and initiatives distinct in the graph and selected metrics',async()=>{
  const base={id:'a',title:'Проект А',period:'T',income:1000,expense:40,income_source:'Файл!A1',expense_source:'Файл!B1'};
  const panel=await openPanel({imported:[
    base,{...base,period:'Итого',income:1300},{...base,id:'b',title:'Проект Б',income:-100},
  ]});
  const metrics=within(panel.querySelector<HTMLElement>('.metrics')!);
  expect(metrics.getByText('9,60 ₽')).toBeTruthy();
  expect(panel.querySelectorAll('.bar-group')).toHaveLength(2);
  fireEvent.change(screen.getByRole('combobox',{name:'Период показателей'}),{target:{value:'1'}});
  expect(metrics.getByText('12,60 ₽')).toBeTruthy();
  fireEvent.change(screen.getByRole('combobox',{name:'Инициатива'}),{target:{value:'1'}});
  expect(metrics.getByText('−1,40 ₽')).toBeTruthy();
  expect(panel.querySelectorAll('.bar-group')).toHaveLength(0);
  expect(screen.getByText(/есть отрицательные значения/)).toBeTruthy();
  expect(screen.getAllByRole('article')).toHaveLength(3);
});

it('switches quarterly charts and cost components while retaining cumulative mode',async()=>{
  const row={effect_year:2026,launch_year:2025,quarter:1,quarter_complete:true,team:'Проект',department:'Группа',income:300,payroll:80,infrastructure:60,equipment:40,hiring:20,initiatives:1};
  const panel=await openPanel({financial:[row,{...row,quarter:2}]});
  fireEvent.click(screen.getByLabelText('Нарастающим итогом с начала года'));
  expect(within(screen.getByRole('table')).getByText('6,00 ₽')).toBeTruthy();
  fireEvent.click(screen.getByRole('button',{name:'Состав затрат'}));
  expect(panel.querySelectorAll('.bar-group')).toHaveLength(4);
  expect(screen.getByText('1,60 ₽')).toBeTruthy();
  fireEvent.click(screen.getByRole('button',{name:'Доход и затраты'}));
  expect(panel.querySelectorAll('.bar-group')).toHaveLength(2);
  expect(within(screen.getByRole('table')).getByText('6,00 ₽')).toBeTruthy();
});

it('separates workbook units and rubles even when initiative and period coincide',async()=>{
  const base={id:'a',title:'Проект А',period:'T',income:1000,expense:40,income_source:'Файл!A1',expense_source:'Файл!B1'};
  const panel=await openPanel({imported:[
    {...base,conditional_units:true},{...base,conditional_units:false},
  ]});
  const metrics=within(panel.querySelector<HTMLElement>('.metrics')!);
  expect(metrics.getByText('9,60 у.е.')).toBeTruthy();
  expect(within(screen.getByRole('table')).getByText('10,00 у.е.')).toBeTruthy();
  expect(panel.querySelectorAll('.bar-group')).toHaveLength(1);
  fireEvent.change(screen.getByRole('combobox',{name:'Инициатива'}),{target:{value:'1'}});
  expect(metrics.getByText('9,60 ₽')).toBeTruthy();
  expect(screen.getAllByRole('article')[0].textContent).not.toContain('₽');
});

it('includes standalone savings once in the approved workbook and sources',async()=>{
  const base={id:'a',title:'Проект А',period:'T',income:1000000000,expense:500000000,income_source:'Файл!D6',expense_source:'Файл!D8'};
  const panel=await openPanel({imported:[{...base,savings:300000000,savings_source:'Файл!D7'},{...base,period:'T+1'}]});
  const metrics=within(panel.querySelector<HTMLElement>('.metrics')!);
  expect(metrics.getByText('3 000 000,00 ₽')).toBeTruthy();
  expect(metrics.getByText('8 000 000,00 ₽')).toBeTruthy();
  expect(screen.getByText(/Файл!D7/)).toBeTruthy();
  expect(screen.getByRole('columnheader',{name:'Экономия'})).toBeTruthy();
  fireEvent.change(screen.getByRole('combobox',{name:'Период показателей'}),{target:{value:'1'}});
  expect(metrics.queryByText('Экономия')).toBeNull();
  expect(metrics.getAllByText('5 000 000,00 ₽')).toHaveLength(2);
});

it('separates validator decisions for the same automated result',async()=>{
 const row={department:'Аналитика',stage:'idea',status:'insufficient_data',initiatives:1}
 await openPanel({total:3,counts:[{...row,decision:'approved'},{...row,decision:'changes_requested'},{...row,decision:'none'}]})
 const table=within(screen.getByText('Результат автопроверки').closest('table')!)
 expect(table.getByText('Решение валидатора')).toBeTruthy()
 expect(table.getAllByText('Недостаточно данных')).toHaveLength(3)
 for(const label of ['Подтверждено','Запрошены изменения','Решения пока нет'])expect(table.getByText(label)).toBeTruthy()
})
