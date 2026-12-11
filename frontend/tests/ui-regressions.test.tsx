// @vitest-environment jsdom
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { Workspace as App } from '../src/main';
import { FixtureRepository } from '../src/repository';

beforeEach(()=>{localStorage.clear(); window.scrollTo=vi.fn(); history.replaceState(null,'','/');});
afterEach(()=>{cleanup();localStorage.clear();vi.useRealTimers();vi.unstubAllEnvs();});

describe('QA regressions',()=>{
  it('keeps the fixture answer consistent with the complete analytics slice',()=>{
    const repo=new FixtureRepository(localStorage);
    repo.decide('DEMO-042','v2','demo-result');
    history.replaceState(null,'','/analytics');
    render(<App/>);
    fireEvent.change(screen.getByRole('combobox',{name:'Год запуска'}),{target:{value:'2025'}});
    expect(screen.getByText('Для выбранного периода нет подтверждённых инициатив.')).toBeTruthy();
    fireEvent.click(screen.getByRole('button',{name:'Задать вопрос'}));
    fireEvent.change(screen.getByRole('textbox',{name:'Вопрос'}),{target:{value:'Что в срезе?'}});
    fireEvent.click(screen.getByRole('button',{name:'Показать демонстрационный ответ'}));
    expect(screen.getByRole('status').textContent).toContain('данные недоступны');
    expect(screen.getByRole('status').textContent).not.toContain('показан пример');
    expect(screen.getByText(/год запуска 2025/)).toBeTruthy();
  });
  it('applies and resets the explicitly modelled effect-quarter filter',()=>{
    render(<App/>);
    fireEvent.click(screen.getByRole('button',{name:'Фильтры +'}));
    fireEvent.change(screen.getByRole('combobox',{name:'Квартал эффекта'}),{target:{value:'2'}});
    fireEvent.click(screen.getByRole('button',{name:'Применить'}));
    expect(screen.getByRole('link',{name:/DEMO-042/})).toBeTruthy();
    expect(screen.queryByRole('link',{name:/DEMO-050/})).toBeNull();
    fireEvent.click(screen.getByRole('button',{name:'Фильтры +'}));
    fireEvent.click(screen.getByRole('button',{name:'Сбросить'}));
    expect(screen.getByRole('link',{name:/DEMO-050/})).toBeTruthy();
  });
  it('does not expose a masked financial quarter through filtering',()=>{
    new FixtureRepository(localStorage);const initial=JSON.parse(localStorage.getItem('gpb-demo-schema-1')!);
    initial.permissions.oleg.viewFinance=false;localStorage.setItem('gpb-demo-schema-1',JSON.stringify(initial));render(<App/>);
    fireEvent.click(screen.getByRole('button',{name:'Фильтры +'}));
    fireEvent.change(screen.getByRole('combobox',{name:'Квартал эффекта'}),{target:{value:'2'}});
    fireEvent.click(screen.getByRole('button',{name:'Применить'}));
    expect(screen.queryByRole('link',{name:/DEMO-042/})).toBeNull();
  });
  it('shows selected archived contents and keeps the current version separate',()=>{
    history.replaceState(null,'','/initiatives/DEMO-042');
    render(<App/>);
    fireEvent.click(screen.getByRole('button',{name:'v1 · архивная'}));
    const archive=screen.getByRole('region',{name:'Содержимое версии v1'});
    expect(within(archive).getByText(/Расчёт_обращения_v1.xlsx/)).toBeTruthy();
    expect(within(archive).getByText(/не запускалась/)).toBeTruthy();
    expect(within(archive).getByText(/Финансовые данные для этой версии не заданы/)).toBeTruthy();
    expect(within(archive).queryByText(/Расчёт_обращения_v2.xlsx/)).toBeNull();
    expect(screen.getByText(/Ваша роль:.*v2/)).toBeTruthy();
  });
  it('does not disclose archive file or financial details without the corresponding rights',()=>{
    const repo=new FixtureRepository(localStorage);const initial=JSON.parse(localStorage.getItem('gpb-demo-schema-1')!);
    initial.permissions.oleg.viewFiles=false;initial.permissions.oleg.viewFinance=false;localStorage.setItem('gpb-demo-schema-1',JSON.stringify(initial));
    void repo;history.replaceState(null,'','/initiatives/DEMO-042');render(<App/>);
    fireEvent.click(screen.getByRole('button',{name:'v2 · текущая'}));
    const details=screen.getByRole('region',{name:'Содержимое версии v2'});
    expect(within(details).getByText('Файл и результат проверки недоступны.')).toBeTruthy();
    expect(within(details).queryByText(/Расчёт_обращения_v2.xlsx/)).toBeNull();
    expect(within(details).queryByText(/доход 12/)).toBeNull();
  });
  it('exposes quarterly numbers as a semantic table and filters its rows',()=>{
    const repo=new FixtureRepository(localStorage);repo.decide('DEMO-042','v2','demo-result');
    history.replaceState(null,'','/analytics');render(<App/>);
    let table=screen.getByRole('table',{name:/Финансовый эффект по кварталам/});
    expect(within(table).getAllByRole('row')).toHaveLength(5);
    expect(within(table).getByRole('rowheader',{name:'II квартал'}).closest('tr')?.textContent).toContain('2,5');
    fireEvent.change(screen.getByRole('combobox',{name:'Квартал'}),{target:{value:'3'}});
    table=screen.getByRole('table',{name:/Финансовый эффект по кварталам/});
    expect(within(table).getAllByRole('row')).toHaveLength(2);
    expect(within(table).getByRole('rowheader',{name:'III квартал'}).closest('tr')?.textContent).toContain('4,5');
  });
  it('restores a board column position after visiting a card',()=>{
    const {container}=render(<App/>);const column=container.querySelector<HTMLElement>('[data-column="draft"]')!;
    column.scrollTop=180;fireEvent.scroll(column);fireEvent.click(screen.getByRole('link',{name:/DEMO-051/}));
    fireEvent.click(within(screen.getByRole('main')).getByRole('link',{name:'Реестр инициатив'}));
    expect(container.querySelector<HTMLElement>('[data-column="draft"]')!.scrollTop).toBe(180);
  });
  it('shows active and ended delegation states without losing the saved record',()=>{
    vi.useFakeTimers();vi.setSystemTime(new Date('2026-12-02T12:00:00Z'));render(<App/>);
    fireEvent.click(screen.getByRole('link',{name:'Настройки'}));fireEvent.click(screen.getByRole('button',{name:'Назначить заместителя'}));
    fireEvent.change(screen.getByLabelText('Заместитель'),{target:{value:'third'}});
    fireEvent.change(screen.getByLabelText('Начало'),{target:{value:'2026-12-02T14:55'}});
    fireEvent.change(screen.getByLabelText('Окончание'),{target:{value:'2026-12-02T15:05'}});
    fireEvent.change(screen.getByLabelText('Основание'),{target:{value:'отпуск'}});
    fireEvent.click(screen.getByRole('button',{name:'Сохранить'}));
    fireEvent.click(screen.getByRole('link',{name:'Настройки'}));expect(screen.getByText(/third · Активно/)).toBeTruthy();
    act(()=>{vi.setSystemTime(new Date('2026-12-02T12:06:00Z'));vi.advanceTimersByTime(30000);});
    expect(screen.getByText(/third · Завершено/)).toBeTruthy();
  });
  it('renders the reproducible analytics error and allows retry',()=>{
    vi.stubEnv('VITE_GPB_ANALYTICS_STATE','error');history.replaceState(null,'','/analytics');render(<App/>);
    expect(screen.getByRole('alert').textContent).toContain('Демонстрационная ошибка аналитики');
    fireEvent.click(screen.getByRole('button',{name:'Повторить'}));
    expect(screen.queryByRole('alert')).toBeNull();
  });
  it('renders the reproducible analytics loading state without a data table',()=>{
    vi.stubEnv('VITE_GPB_ANALYTICS_STATE','loading');history.replaceState(null,'','/analytics');render(<App/>);
    expect(screen.getByRole('status').textContent).toContain('ожидание данных аналитики');
    expect(screen.queryByRole('table')).toBeNull();
  });
  it('does not present an invalidated draft run as the current result',()=>{
    const repo=new FixtureRepository(localStorage);const id=repo.create('Черновик','liza','До','same.xlsx');
    repo.startProcessing(id,'v1','old');repo.finishProcessing(id,'v1','old','complete');repo.saveDraft(id,'Черновик','После','same.xlsx');
    history.replaceState(null,'',`/initiatives/${id}`);render(<App/>);
    expect(screen.getByText('Демонстрационная проверка: не запускалась')).toBeTruthy();
    fireEvent.click(screen.getByRole('button',{name:'v1 · текущая'}));
    const prior=screen.getByText(/Предыдущие запуски для изменённого содержимого/).closest('details')!;
    expect(within(prior).getByText(/Черновик · same.xlsx · До/)).toBeTruthy();
  });
  it('places financial summary in the main column alongside participants and shows sourced metadata',()=>{
    history.replaceState(null,'','/initiatives/DEMO-042');const {container}=render(<App/>);
    const grid=container.querySelector('.detail-grid');
    expect(grid?.firstElementChild?.querySelector('.metrics')).toBeTruthy();
    expect(grid?.querySelector(':scope > aside.participants')).toBeTruthy();
    expect(within(grid as HTMLElement).getByText(/Обновлено:.*17\.11\.2026/)).toBeTruthy();
    expect(within(grid as HTMLElement).getByText(/Год эффекта:.*2026/)).toBeTruthy();
  });
});

it('handles malformed and unknown client routes with a working return path',()=>{
 history.replaceState(null,'','/initiatives/%E0%A4%A');render(<App/>);expect(screen.getByRole('heading',{name:'Неверный адрес'})).toBeTruthy();fireEvent.click(screen.getByRole('button',{name:'Вернуться в реестр'}));expect(screen.getByRole('heading',{name:'Реестр инициатив'})).toBeTruthy();history.pushState(null,'','/initiatives/NO-SUCH-ID');fireEvent(window,new PopStateEvent('popstate'));expect(screen.getByRole('heading',{name:'Нет доступа'})).toBeTruthy();history.pushState(null,'','/no-such-route');fireEvent(window,new PopStateEvent('popstate'));expect(screen.getByRole('heading',{name:'Страница не найдена'})).toBeTruthy();
});

it('keeps comment text and shows a local alert when storage rejects saving',()=>{
 history.replaceState(null,'','/initiatives/DEMO-042');render(<App/>);const input=screen.getByLabelText('Сообщение');fireEvent.change(input,{target:{value:'Повторить сообщение'}});const before=localStorage.getItem('gpb-demo-schema-1');const spy=vi.spyOn(Storage.prototype,'setItem').mockImplementation(()=>{throw Error('blocked')});fireEvent.click(screen.getByRole('button',{name:'Отправить'}));expect((input as HTMLTextAreaElement).value).toBe('Повторить сообщение');expect(screen.getByRole('alert').closest('section')?.contains(input)).toBe(true);expect(localStorage.getItem('gpb-demo-schema-1')).toBe(before);spy.mockRestore();fireEvent.click(screen.getByRole('button',{name:'Отправить'}));expect((input as HTMLTextAreaElement).value).toBe('');expect(screen.getAllByText('Повторить сообщение')).toHaveLength(1);
});
