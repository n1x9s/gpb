import { money } from './apiClient';
import type { Analytics } from './apiClient';

// CSV values are always quoted. Prefix formula-like strings even when whitespace
// precedes the formula; embedded quotes/newlines stay inside the quoted cell.
export function csvCell(value: string | number): string {
  let cell = String(value);
  if (/^[\t\r\n]/.test(cell) || /^[\s\u0000-\u001f\uFEFF]*[=+\-@]/u.test(cell)) cell = "'" + cell;
  return '"' + cell.replace(/"/g, '""') + '"';
}

export function analyticsCsv(data: Analytics): string {
  const rows: Array<Array<string | number>> = [
    ['Раздел', 'Статус', 'Подразделение', 'Стадия / вид', 'Период', 'Количество', 'Сумма'],
    ['Всего инициатив', '', '', '', '', data.total, ''],
    ['Без денежной суммы', '', '', '', '', data.without_amount, ''],
    ...data.counts.map(row => ['Количество инициатив', row.status, row.department, row.stage, '', row.initiatives, '']),
    ...data.effects.map(row => ['Денежный эффект', row.status, row.department, row.kind, row.period, row.initiatives, money(row.total_kopecks)]),
    ...data.monthly.map(row => ['Инициативы по месяцам создания', '', '', '', row.month, row.initiatives, '']),
  ];
  return '\uFEFF' + rows.map(row => row.map(csvCell).join(';')).join('\r\n') + '\r\n';
}
