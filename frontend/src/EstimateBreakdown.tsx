import React from 'react';
import type { Estimate } from './apiClient';

export const estimateKinds: Record<Estimate['kind'], string> = {
  resource: 'Стоимость высвобождаемого ресурса',
  potential_income: 'Потенциальный доход',
  risk_limit: 'Верхняя граница предотвращаемых потерь',
};

// Preserve source precision. These decimal strings are in workbook units, not kopecks.
export function estimateAmount(row: Estimate): string {
  return row.amount.replace('.', ',');
}

export function EstimateBreakdown({items}: {items: Estimate[]}) {
  if (!items.length) return null;
  return <section className="rule">
    <h3>Оценки из расчёта</h3>
    <p>Показаны сохранённые значения из Excel. Эти оценки не суммируются и не включаются в прибыль периода (PnL).</p>
    {items.map(row => <article className="notice" key={JSON.stringify([row.id, row.source, row.period, row.kind])}>
      {row.title && <p><strong>{row.title}</strong>{row.department && <> · {row.department}</>}</p>}
      <h4>{estimateKinds[row.kind]}</h4>
      <p>{row.label}</p>
      <p><strong>{estimateAmount(row)} {row.unit}</strong> · {row.period}</p>
      <p>Источник в Excel · {row.source}</p>
      {row.warning && <p>{row.warning}</p>}
    </article>)}
  </section>;
}
