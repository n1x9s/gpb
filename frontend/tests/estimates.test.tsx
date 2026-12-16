// @vitest-environment jsdom
import React from 'react';
import { afterEach, expect, it, vi } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import { EstimateBreakdown } from '../src/EstimateBreakdown';
import { FinancialPlan } from '../src/FinancialPlan';
import { ApiClient, checkEstimates } from '../src/apiClient';
import type { Card, Estimate } from '../src/apiClient';
import { analyticsCsv } from '../src/analyticsCsv';

afterEach(cleanup);
const resource: Estimate = {
  kind: 'resource', amount: '580.4888375', unit: 'у.е.', period: 'За год',
  source: 'Лист!C21', label: 'Экономия труда', warning: 'Требуется подтверждение реализации',
};
const potential: Estimate = {...resource, kind:'potential_income', amount:'7556.88', source:'Лист!H21', label:'Новый бизнес'};
const risk: Estimate = {...resource, kind:'risk_limit', source:'Проверка!A8', label:'Прирост базы', warning:'Возможно пересечение событий'};

it('показывает оценки в исходных единицах и не суммирует их', () => {
  render(<EstimateBreakdown items={[resource, potential, {...risk, title:'Задача 1', department:'ОП-1'}]} />);
  expect(screen.getAllByRole('article')).toHaveLength(3);
  for (const text of ['580,4888375 у.е.', '7556,88 у.е.', 'Задача 1', risk.warning, 'Потенциальный доход']) {
    expect(screen.getAllByText(text).length).toBeGreaterThan(0);
  }
  expect(screen.queryByText(/₽|8137/)).toBeNull();
});

it('защищает CSV и оставляет колонку суммы PnL пустой', () => {
  const csv=analyticsCsv({total:1,without_amount:1,counts:[],monthly:[],effects:[],estimates:[{...risk,source:'=Ссылка!A8',title:'Проект'}]});
  expect(csv).toContain('"Оценка вне PnL";"Единица";"Ограничения"');
  expect(csv).toContain('"За год";"";"";"";"";"";"Проект";"\'=Ссылка!A8";"580,4888375";"у.е.";"Возможно пересечение событий"');
});

it('сохраняет ноль и отклоняет неизвестную сумму', () => {
  expect(() => checkEstimates([{...potential, amount:'0'}])).not.toThrow();
  for (const amount of [null, 0, 'NaN', '']) expect(() => checkEstimates([{...potential, amount}])).toThrow();
});

it('скрывает ручной ввод и очищает оценки при смене версии', async () => {
  const client={request:vi.fn().mockResolvedValueOnce({history:[],can_edit:true,plan:null,estimates:[resource]})
    .mockResolvedValueOnce({history:[],can_edit:true,plan:null})} as unknown as ApiClient;
  const props={client,card:{id:'1',revision:1,current_task_id:'t1'} as Card,onUpdated:async()=>{}};
  const {rerender}=render(<FinancialPlan {...props}/>);
  await screen.findByText(/Лист!C21/);
  expect(screen.queryByText('Заполнить показатели')).toBeNull();
  expect(screen.queryByText('Показатели не заполнены.')).toBeNull();
  rerender(<FinancialPlan {...props} card={{...props.card,current_task_id:'t2',revision:2}}/>);
  await screen.findByText('Заполнить показатели');
  expect(screen.queryByText(/Лист!C21/)).toBeNull();
});
