import React from 'react';
import type { Event, Version } from './domain';
import { processingLabel } from './format';
import { currentProcessing } from './processing';

export function VersionDetails({ version:v, currentVersionId, events, viewFiles, viewFinance, onExport }: {
  version: Version; currentVersionId:string; events:Event[]; viewFiles:boolean; viewFinance:boolean; onExport:()=>void;
}) {
  const decisions=events.filter(e=>e.type==='decision'&&e.versionId===v.id);
  return <section className="archive-detail" aria-label={`Содержимое версии ${v.id}`}>
    <h3>Версия {v.id} · {v.id===currentVersionId?'текущая':'архивная'}</h3>
    <p>{v.id!==currentVersionId?'Архивные сведения относятся только к выбранной версии.':'Сведения текущей версии.'}</p>
    <p><strong>Описание:</strong> {v.description||'Не задано'}</p>
    {viewFiles ? <><p><strong>Локальный файл:</strong> {v.fileName??'Не выбран'}</p><p><strong>Демонстрационная проверка:</strong> {processingLabel(currentProcessing(v)?.state)}</p><button onClick={onExport}>Скачать выбранную версию</button></> : <p>Файл и результат проверки недоступны.</p>}
    {viewFiles && v.processing.some(run=>run.contentRevision!==v.contentRevision) && <details><summary>Предыдущие запуски для изменённого содержимого</summary><p>Они не применяются к текущему содержимому.</p><ul>{v.processing.filter(run=>run.contentRevision!==v.contentRevision).map(run=><li key={run.actionId}>{processingLabel(run.state)} · {run.snapshot.title} · {run.snapshot.fileName} · {run.snapshot.description||'описание не задано'} · {run.snapshot.direction}</li>)}</ul></details>}
    {viewFinance && (v.financial ? <p><strong>Финансовые данные версии:</strong> доход {v.financial.income} млн ₽, внешние затраты {v.financial.costs} млн ₽, чистый эффект {v.financial.income-v.financial.costs} млн ₽ · {v.financial.year}.</p> : <p>Финансовые данные для этой версии не заданы.</p>)}
    <p><strong>Решение человека:</strong> {decisions.map(e=>e.text).join('; ')||'Нет записи решения для версии'}</p>
  </section>;
}
