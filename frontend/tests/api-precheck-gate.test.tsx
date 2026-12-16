// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ApiApp } from '../src/ApiApp';
const json=(v:unknown,status=200)=>new Response(JSON.stringify(v),{status,headers:{'Content-Type':'application/json'}});
const id='11111111-1111-1111-1111-111111111111',hash='b'.repeat(64);
beforeEach(()=>{history.replaceState(null,'','/initiatives/'+id);window.scrollTo=vi.fn()});afterEach(()=>{cleanup();vi.unstubAllGlobals();vi.restoreAllMocks()});
async function mount(status:string,sha=hash,taskStatus='completed',noveltyOnly=false,reviewerId='reviewer',snapshotCurrent=true,canReview=reviewerId==='reviewer',finance:unknown=null){const card={id,title:'Карточка',description:'Описание',department:'Команда',stage:'idea',process:'',expected_outcome:'',created_by:'author',reviewer_id:reviewerId,can_review:canReview,observer_only:false,snapshot_current:snapshotCurrent,revision:1,current_version_id:'v1',current_task_id:'t1',processing_status:'completed',validation_status:null,validation_task_id:null,current_finance_status:null,novelty_status:null,versions:[{id:'v1',version_no:1,publication_status:'ready'},{id:'v2',version_no:2,publication_status:'ready'},{id:'v3',version_no:3,publication_status:'ready'}]};vi.stubGlobal('fetch',vi.fn(async(url:string,init?:RequestInit)=>{if(url==='/api/v1/session')return init?.method==='POST'?json({user:{id:'reviewer',role:'reviewer'},csrf_token:'token'}):json({},401);if(url.includes('/history?'))return json({versions:noveltyOnly?[{version_id:'v1',version_no:1,filename:'test.xlsx',publication_status:'ready',tasks:[{task_id:'t1',status:'completed',step:'done',block_reason:'similar_initiatives',finance:null}],reviews:[{id:'r1',run_id:'t1',decision:'approved',reviewer_id:'reviewer',comment:''}]}]:[]});if(url.includes('/file-versions/'))return json({id:'v1',initiative_id:id,sha256:hash});if(url.includes('/precheck'))return json({task_id:'t1',initiative_id:id,version_id:'v1',source_sha256:sha,context_version:'ctx1',rules_version:'rules1',status,questions:[],draft_selection:{}});if(url.includes('/tasks/'))return json({task_id:'t1',initiative_id:id,version_id:'v1',processing_status:taskStatus,step:taskStatus==='waiting_manual_review'?'manual_review':'done',attempt:1,block_reason:noveltyOnly?'similar_initiatives':null,novelty:noveltyOnly?{status:'similar',source:'fixture'}:null,finance});if(url.endsWith(id))return json(card);throw Error(url)}));render(<ApiApp/>);fireEvent.change(screen.getByLabelText('Логин'),{target:{value:'reviewer'}});fireEvent.change(screen.getByLabelText('Пароль'),{target:{value:'pw'}});fireEvent.click(screen.getByRole('button',{name:'Войти'}));await screen.findByText('Текущая: Версия 1')}
describe('review gate for exact precheck result',()=>{it('allows reviewer only after ready for the same file and task',async()=>{await mount('ready_for_ai');await screen.findByText(/Данных достаточно для следующего этапа/);expect(await screen.findByRole('button',{name:'Сохранить решение'})).toBeTruthy()});it('does not allow review while clarification is needed',async()=>{await mount('needs_clarification');await screen.findByText(/Нужны уточнения/);expect(screen.queryByRole('button',{name:'Сохранить решение'})).toBeNull()});it('does not allow review when the file hash mismatches',async()=>{await mount('ready_for_ai','a'.repeat(64));await screen.findByText(/Не удалось подтвердить принадлежность/);await waitFor(()=>expect(screen.queryByRole('button',{name:'Сохранить решение'})).toBeNull())})});

it('labels a completed novelty-only review and its history without implying financial approval',async()=>{await mount('ready_for_ai',hash,'completed',true);await screen.findByText(/Данных достаточно для следующего этапа/);expect(await screen.findByRole('heading',{name:'Решение по новизне / похожести'})).toBeTruthy();expect(screen.getByText(/Финансовая проверка не выполнялась. Решение относится только/)).toBeTruthy();expect(screen.getByRole('option',{name:'Одобрить результат проверки новизны'})).toBeTruthy();expect(screen.getByText(/Решение по результату новизны \/ похожести: Одобрено/)).toBeTruthy();expect(screen.getByRole('button',{name:'Сохранить решение'})).toBeTruthy()});
for(const taskStatus of ['waiting_clarification','failed','running'] as const)it(`does not allow review with a ${taskStatus} task even when precheck is ready`,async()=>{await mount('ready_for_ai',hash,taskStatus,true);await screen.findByText(/Данных достаточно для следующего этапа/);expect(screen.queryByRole('button',{name:'Сохранить решение'})).toBeNull()});
it('does not allow review after a failed precheck even if the task is completed',async()=>{await mount('processing_failed');await screen.findByText(/Технический сбой предварительной проверки/);expect(screen.queryByRole('button',{name:'Сохранить решение'})).toBeNull()});

it('does not allow another reviewer to decide on the initiative',async()=>{await mount('ready_for_ai',hash,'completed',false,'other-reviewer');await screen.findByText(/Данных достаточно для следующего этапа/);expect(screen.queryByRole('button',{name:'Сохранить решение'})).toBeNull();expect(screen.getByText('Валидатор: other-reviewer')).toBeTruthy()});

it('sends an explicitly manual decision after the precheck without calling it AI validation',async()=>{await mount('ready_for_ai',hash,'waiting_manual_review');await screen.findByText(/Данных достаточно для следующего этапа/);expect(await screen.findByText(/Проверка ИИ и финансовое заключение не выполнялись/)).toBeTruthy();expect(screen.getByRole('option',{name:'Одобрить после ручного рассмотрения'})).toBeTruthy();fireEvent.click(screen.getByRole('button',{name:'Сохранить решение'}));await waitFor(()=>{const calls=vi.mocked(fetch).mock.calls;const sent=calls.find(([url,init])=>String(url).endsWith('/reviews')&&init?.method==='POST');expect(sent).toBeTruthy();expect(JSON.parse(String(sent?.[1]?.body)).review_mode).toBe('manual_without_ai')});});

it('does not present a decision for a stale snapshot',async()=>{await mount('ready_for_ai',hash,'waiting_manual_review',false,'reviewer',false);await screen.findByText(/Карточка изменилась после запуска/);expect(screen.queryByRole('button',{name:'Сохранить решение'})).toBeNull()});

it('allows the delegated reviewer according to the server access flag',async()=>{await mount('ready_for_ai',hash,'waiting_manual_review',false,'other-reviewer',true,true);await screen.findByText(/Данных достаточно для следующего этапа/);expect(await screen.findByRole('button',{name:'Сохранить решение'})).toBeTruthy()});
it('shows a completed manual decision without asking to wait',async()=>{await mount('ready_for_ai',hash,'manual_reviewed');await screen.findByText('Решение сохранено.');expect(screen.queryByText(/дождитесь завершения проверки/)).toBeNull()});

it('orders findings and prevents a decision on a returned workbook',async()=>{
 await mount('ready_for_ai',hash,'completed',false,'reviewer',true,true,{
   status:'verification_error',auto_returned:true,checks:[
    {rule:'monitoring',outcome:'na',explanation:'Расчёт прогнозный.'},
    {rule:'uncertainty',outcome:'missing',severity:'recommendation',explanation:'Можно уточнить прогноз.'},
    {rule:'baseline',outcome:'missing',severity:'clarification',explanation:'Неясна база.'},
    {rule:'arithmetic',outcome:'error',severity:'blocker',explanation:'Расходятся значения.',evidence:[{sheet:'Лист',cell:'D8'}],next_action:'Сверьте формулу.'},
   ]
 });
 await screen.findByText(/Данных достаточно для следующего этапа/);
 expect(screen.getByText('Решение недоступно до проверки исправленного расчёта.')).toBeTruthy();
 expect(screen.queryByRole('button',{name:'Сохранить решение'})).toBeNull();
 expect(screen.getByText(/Лист: D8/)).toBeTruthy();
 expect(screen.getByText('Сверьте формулу.')).toBeTruthy();
 expect(Array.from(document.querySelectorAll('.finding-group h3'),n=>n.textContent)).toEqual([
   'Блокирующие ошибки · 1','Нужно уточнить · 1','Рекомендации · 1','Без замечаний · 1'
 ]);
});

it('does not turn a legacy model error into an automatic return',async()=>{
 await mount('ready_for_ai',hash,'completed',false,'reviewer',true,true,{
   status:'verification_error',checks:[{rule:'baseline',outcome:'error',explanation:'Сверьте базу.'}]
 });
 await screen.findByRole('button',{name:'Сохранить решение'});
 expect(screen.getByText('Нужно уточнить · 1')).toBeTruthy();
 expect(screen.queryByText(/автоматически возвращён/)).toBeNull();
});

it.each(['insufficient_data','verification_error','verified'])('approval reason for %s',async status=>{
 await mount('ready_for_ai',hash,'completed',false,'reviewer',true,true,{status,checks:[]})
 const save=await screen.findByRole<HTMLButtonElement>('button',{name:'Сохранить решение'})
 expect(save.disabled).toBe(status!=='verified')
 if(status==='verified')return
 const reason=screen.getByLabelText(/Обоснование одобрения/)
 fireEvent.change(reason,{target:{value:'   '}})
 expect(save.disabled).toBe(true)
 fireEvent.change(reason,{target:{value:'Получен дополнительный замер'}})
 expect(save.disabled).toBe(false)
})
