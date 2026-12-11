import React from 'react';
const points=[{quarter:'I',income:2,costs:1},{quarter:'II',income:5,costs:2.5},{quarter:'III',income:9,costs:4.5},{quarter:'IV',income:12,costs:6}];
export function QuarterlyChart({quarter}:{quarter:string}) {
  const selected=points.filter((_,index)=>quarter==='all'||Number(quarter)===index+1);
  return <><div className="chart" aria-hidden="true">{selected.map(p=><div className="bar-group" key={p.quarter}><div className="bar" style={{height:p.income*14}}/><div className="bar cost" style={{height:p.costs*14}}/><span>{p.quarter} кв.</span></div>)}</div>
    <table><caption>Финансовый эффект по кварталам, нарастающим итогом, млн ₽</caption><thead><tr><th scope="col">Квартал</th><th scope="col">Доход</th><th scope="col">Внешние затраты</th></tr></thead><tbody>{selected.map(p=><tr key={p.quarter}><th scope="row">{p.quarter} квартал</th><td>{p.income}</td><td>{p.costs.toLocaleString('ru-RU')}</td></tr>)}</tbody></table>
  </>;
}
