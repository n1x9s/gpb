import { estimateKinds, estimateAmount } from './EstimateBreakdown';
import { money, decisionLabel } from './apiClient';
import type { Analytics } from './apiClient';
import { importedAmount, importedEffect } from './ImportedBreakdown';

// CSV values are always quoted. Prefix formula-like strings even when whitespace
// precedes the formula; embedded quotes/newlines stay inside the quoted cell.
export function csvCell(value: string | number): string {
  let cell = String(value);
  if (/^[\t\r\n]/.test(cell) || /^[\s\u0000-\u001f\uFEFF]*[=+\-@]/u.test(cell)) cell = "'" + cell;
  return '"' + cell.replace(/"/g, '""') + '"';
}

export function analyticsCsv(data: Analytics): string {
  const rows: Array<Array<string | number>> = [
    ['Раздел', 'Результат автопроверки', 'Подразделение', 'Стадия / вид', 'Период', 'Количество', 'Сумма', 'Год запуска', 'Год эффекта', 'Полнота квартала', 'Инициатива', 'Источник', 'Оценка вне PnL', 'Единица', 'Ограничения', 'Решение валидатора'],
    ['Всего инициатив', '', '', '', '', data.total, ''],
    ['Результаты модельной проверки • Без денежной суммы', '', '', '', '', data.without_amount, ''],
    ...data.counts.map(row => ['Количество инициатив', row.status, row.department, row.stage, '', row.initiatives, ...Array(9).fill(''), decisionLabel(row.decision)]),
    ...data.effects.map(row => ['Результаты модельной проверки • Денежный эффект', row.status, row.department, row.kind, row.period, row.initiatives, money(row.total_kopecks)]),
    ...data.monthly.map(row => ['Инициативы по месяцам создания', '', '', '', row.month, row.initiatives, '']),
    ...(data.imported??[]).flatMap(row => {
      const conditional=row.conditional_units;
      const amounts=[
        ['Доход',importedAmount(row.income,true,conditional),row.income_source],
        ...(row.savings===undefined?[]:[['Экономия',importedAmount(row.savings,true,conditional),row.savings_source??'']]),
        ['Расход',importedAmount(row.expense,false,conditional),row.expense_source],
        ['Эффект',importedEffect(row.income,row.expense,conditional,row.savings),row.savings===undefined?'Доход − расход':'Доход + экономия − расход'],
      ];
      return amounts.map(([name,value,source])=>[
        'Импорт из файла • '+name,'',row.department??'','',row.period,1,conditional?'':value,'','','',row.title??'',source,
        conditional?value.replace(/ у\.е\.$/,''):'',conditional?'у.е.':'₽',conditional?'Условные единицы книги':'',
      ]);
    }),
    ...(data.estimates??[]).map(row => [
      'Оценка • '+estimateKinds[row.kind], '', row.department??'', row.label, row.period, '', '', '', '', '',
      row.title??'', row.source, estimateAmount(row), row.unit, row.warning,
    ]),
    ...(data.financial??[]).flatMap(row => ([['Доход',row.income],['Оплата труда',row.payroll],['Инфраструктура',row.infrastructure],['Оборудование',row.equipment],['Найм',row.hiring]] as Array<[string,number]>).map(([name,value]) => ['Показатели • '+name,'',row.department,row.team,`Квартал ${row.quarter}`,row.initiatives,money(value),row.launch_year,row.effect_year,row.quarter_complete?'Полный':'Не подтверждена'])),
  ];
  return '\uFEFF' + rows.map(row => [...row,...Array(Math.max(0,rows[0].length-row.length)).fill('')].map(csvCell).join(';')).join('\r\n') + '\r\n';
}
