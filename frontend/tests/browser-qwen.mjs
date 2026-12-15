// Browser acceptance on a fresh isolated registry, with the original educational workbook.
// Compare timestamps with the model server logs to verify the configured deployment.
import assert from 'node:assert/strict';
import {randomUUID} from 'node:crypto';
import {readFile,access} from 'node:fs/promises';

import {setTimeout as delay} from 'node:timers/promises';
import {registryReady,registryTab} from './browser-registry.mjs';

const env=process.env, book=env.GPB_OCR_XLSX;
assert(book,'Set GPB_OCR_XLSX to the original educational OCR workbook');
await access(book);
const base=new URL(env.BASE_URL||'http://127.0.0.1:8095/');
assert(['http:','https:'].includes(base.protocol)&&!base.username&&!base.password&&base.pathname==='/'&&!base.search&&!base.hash);
const selector=env.SCENARIO??env.SCENARIO_INDEX??process.argv[2]??'all';
assert(/^(all|[0-4])$/.test(selector),'SCENARIO=0..4 or all');
const timeout=Number(env.MODEL_TIMEOUT_MS||600000);
assert(Number.isSafeInteger(timeout)&&timeout>0);
const run=Date.now()+'-'+randomUUID().slice(0,8);
const specs=[
 ['Перенос реквизитов платёжных поручений','Операторы переносят реквизиты первичных документов в АС «Профиль». Для шести направлений сопоставляются нормативы до и после автоматизации. Массовые платежи обрабатываются отдельно.','Ввод данных в платёжные поручения','Оценка высвобождаемой трудоёмкости и стоимости ресурса по годам T+1…T+3.','Автоматизация ввода данных',['D13','K18','E25','F25','G25']],
 ['Обработка регламентной отчётности О-РГ','Поток регламентных отчётов обрабатывается распознаванием вместо ручного ввода. В финансовой модели выделены подготовка, внедрение, эксплуатация и поступления по кварталам и плановым годам.','Приём и сверка О-РГ','Сопоставление доходов и затрат с сохранением квартальной и годовой детализации.','OCR отчётность',['E4','F4','M16','M24']],
 ['Анализ файлов заёмщиков сегмента А','При работе с корпоративными заёмщиками часть документов проверяется вручную. В модели рассматриваются длительность обработки, стоимость ошибок и возможность привлечения новых клиентов.','Обработка файлов юридических лиц','Отдельные оценки трудозатрат и потенциального операционного дохода.','OCR отчётность ЮЛ',['C21','H21']],
 ['Контроль согласий на обработку персональных данных','В клиентских досье проверяется наличие согласия на обработку персональных данных. Сравниваются два охвата контроля — новые клиенты и действующая база.','Проверка наличия согласий','Оценка верхней границы издержек по каждому охвату.','Проверка первичных документов',['A8','A9']],
 ['Контроль корректности идентификации при открытии досье','При оформлении нового клиента проверяются паспортные реквизиты и наличие подтверждающих документов. Оценка исходит из планового прироста клиентской базы и частоты ошибок ручной обработки.','Проверка документов при идентификации','Предельные издержки по инцидентам идентификации.','Проверка первичных документов',['A16','A4:B5']],
];
const rules=['baseline','attribution','net_costs','period_units','realization','arithmetic','double_count','uncertainty','monitoring'];
const statuses={verified:'Проверено',insufficient_data:'Недостаточно данных',verification_error:'Ошибка проверки',not_validated:'Не проверено'};
const button=(page,name)=>page.getByRole('button',{name,exact:true});
const path=r=>new URL(r.url()).pathname;
const {chromium}=await import(env.PLAYWRIGHT_MODULE||'playwright');
const browser=await chromium.launch({executablePath:env.CHROMIUM_PATH});
async function login(page,rec,user,pw){
 page.setDefaultTimeout(100000);
 page.on('pageerror',e=>rec.errors.push(e.message));
 page.on('response',r=>{
  if(r.status()>=400&&!(path(r)==='/api/v1/session'&&r.status()===401&&r.request().method()==='GET'))rec.errors.push(r.status()+' '+path(r));
 });
 await page.goto(base.href);
 assert.equal(new URL(page.url()).origin,base.origin);
 await page.getByLabel('Логин').fill(user);
 await page.getByLabel('Пароль').fill(pw);
 await button(page,'Войти').click();
 await registryReady(page);
}
async function submit(p,name,suffix){
 const [r]=await Promise.all([p.waitForResponse(r=>r.request().method()==='POST'&&path(r).endsWith(suffix)),button(p,name).click()]);
 assert(r.ok(),name+' HTTP '+r.status());
 return r.json();
}
async function create(p,rec){
 const [title,desc,processName,outcome,sheet,cells]=specs[rec.index];
 rec.title=title+' · '+run;
 rec.description=desc+' Учебный пример, все денежные значения в условных единицах.';
 await registryTab(p,'Я автор');
 await button(p,'Новая инициатива').click();
 await p.getByText('Дополнительные сведения',{exact:true}).click();
 for(const [key,value] of Object.entries({title:rec.title,description:rec.description,department:'Документооборот',process:processName,outcome})){
  await p.locator('#api-'+key).fill(value);
 }
 await p.locator('#api-reviewer').selectOption(rec.reviewer);
 const {id}=await submit(p,'Сохранить черновик','/api/v1/initiatives');
 rec.id=id;
 rec.url=new URL('/initiatives/'+id,base).href;
 console.log(rec.index,rec.url);

 await p.getByRole('heading',{name:rec.title,exact:true}).waitFor();
 assert.equal(p.url(),rec.url);
 await p.locator('#api-file').setInputFiles(book);
 const upload=await submit(p,'Отправить файл на проверку','/uploads');
 const chooser=p.getByRole('combobox',{name:'Инициатива из книги'});
 await chooser.waitFor({timeout:120000});
 assert.equal(await chooser.inputValue(),'');
 assert.equal(await chooser.locator('option').count(),6);
 await p.getByText('Листы книги',{exact:true}).click();
 const body=await p.locator('body').innerText();
 for(const name of ['О датасете','Свод',...specs.map(s=>s[4])])assert(body.includes(name),name);
 await chooser.selectOption(String(rec.index));
 rec.selected=await chooser.locator('option:checked').innerText();
 const preview=await p.locator('body').innerText();
 assert(preview.includes(sheet));
 for(const cell of cells)assert(preview.includes(cell),'Missing '+cell);
 assert.match(preview,/условные денежные единицы/);
 // Capture only task responses emitted by the actual UI. Ignore the first upload job.
 const observed=new Map();
 p.on('response',async r=>{
  const match=path(r).match(/^\/api\/v1\/tasks\/([^/]+)(\/result)?$/);
  if(!match||!r.ok()||r.request().method()!=='GET')return;
  const state=await r.json().catch(()=>null);
  if(!state||state.initiative_id!==id||state.task_id===upload.task_id)return;
  if(state.processing_status==='completed'&&!match[2])return;
  observed.set(state.task_id,state);
 });
 rec.accepted=await submit(p,'Подтвердить расчёт','/precheck-runs');
 assert.equal(rec.accepted.initiative_id,id);
 assert.notEqual(rec.accepted.task_id,upload.task_id);
 if(upload.version_id)assert.equal(rec.accepted.version_id,upload.version_id);

 const deadline=Date.now()+timeout;
 while(Date.now()<deadline){
  rec.task=observed.get(rec.accepted.task_id);
  if(rec.task&&!['queued','running'].includes(rec.task.processing_status))break;
  await delay(400);
 }

 assert(rec.task&&!['queued','running'].includes(rec.task.processing_status),'Model timeout');
 const task=rec.task;
 assert.equal(task.version_id,rec.accepted.version_id);
 assert.equal(task.snapshot_current,true);
 if(task.processing_status==='completed'){
  await p.getByText(/Обработка завершена.*решение человека/).first().waitFor();
  const [stored]=await Promise.all([
   p.waitForResponse(r=>path(r)==='/api/v1/tasks/'+task.task_id+'/result'),
   p.reload()
  ]);
  assert.deepEqual((await stored.json()).finance,task.finance,'Result changed after reload');
  await p.getByText(/Обработка завершена.*решение человека/).first().waitFor();
 }
 assert.equal(await button(p,'Сохранить решение').count(),0);
 rec.cardText=await p.locator('main').innerText();

 console.log(rec.index,task.processing_status,task.finance?.status,task.finance?.source,task.block_reason,task.error_code);
}
function verifyModel(rec){
 const task=rec.task, f=task.finance;
 assert.equal(task.processing_status,'completed',task.error_message||task.processing_status);
 assert(f,'No finance result: '+(task.block_reason||task.novelty?.status||task.step));
 assert.equal(f.source,'llm','Expected a live LLM path, not fixture/manual');
 assert(rec.cardText.includes('Финансовая проверка: '+statuses[f.status]),'Finance status absent from UI');
 for(const rule of rules)assert(f.checks.some(c=>c.rule===rule),'Missing '+rule);
 for(const c of f.checks){
  assert(['error','missing','ok','na'].includes(c.outcome));
  assert(c.explanation?.trim());
  assert(rec.cardText.includes(c.rule+': '+c.outcome),'Missing UI finding '+c.rule);
  if(['missing','error'].includes(c.outcome))assert(c.next_action?.trim());
  if(c.outcome==='error'||c.outcome==='ok')assert(c.evidence?.length);
  for(const ref of c.evidence??[]){
   assert.equal(ref.sheet,specs[rec.index][4],'Evidence from a different worksheet '+ref.sheet+'!'+ref.cell);
   const area=[/^[A-K]([1-9]|1[0-9]|2[0-7])$/,/^[B-M]([3-9]|[12][0-9]|3[0-5])$/,/^[A-H]([3-9]|1[0-9]|2[01])$/,/^[AB][2-9]$/,/^[AB]([45]|1[4-7])$/][rec.index];
   assert.match(ref.cell,area,'Evidence outside the selected area: '+ref.cell);
  }
 }
 const outcomes=f.checks.filter(c=>c.severity!=='recommendation').map(c=>c.outcome);
 assert.equal(f.status,outcomes.includes('error')?'verification_error':outcomes.includes('missing')?'insufficient_data':'verified');
 assert(!f.amount,'Educational workbook uses synthetic units, not a confirmed RUB amount');
}
async function analytics(p,rec){
 await p.getByRole('navigation').getByRole('link',{name:'Аналитика',exact:true}).click();
 await button(p,'Скачать CSV').waitFor();
 await p.getByText('Дополнительные фильтры',{exact:true}).click();
 await p.getByLabel('Поиск',{exact:true}).fill(rec.id);
 const [response]=await Promise.all([
  p.waitForResponse(r=>path(r)==='/api/v1/analytics'&&new URL(r.url()).searchParams.get('q')===rec.id),
  button(p,'Применить').click()
 ]);
 assert(response.ok());
 const data=await response.json();
 const snapshot={data};
 await p.getByText('Всего инициатив: 1',{exact:true}).waitFor();
 const [csv]=await Promise.all([p.waitForEvent('download'),button(p,'Скачать CSV').click()]);
 snapshot.csv=await readFile(await csv.path(),'utf8');
 snapshot.ui=await p.locator('main').innerText();

 const status=rec.task?.finance?.status||'not_validated';
 assert.equal(data.total,1);
 assert.equal(data.counts.length,1);assert.equal(data.counts[0].status,status);
 assert.equal(data.counts[0].initiatives,1);
 assert(snapshot.csv.includes('Количество инициатив')&&snapshot.csv.includes('"'+status+'"'));
 assert(snapshot.ui.includes(statuses[status]));
 assert.equal(data.effects.length,0,'Unexpected RUB effect');
 assert.equal(data.without_amount,1);
 assert.equal(data.imported?.length??0,0);
 assert.equal(data.estimates?.length??0,0);
 assert(!snapshot.csv.includes(rec.title),'Unapproved workbook rows in CSV');
}
for(const index of selector==='all'?[2,1,3,4,0]:[Number(selector)]){
 const rec={index,run,reviewer:env.REVIEWER_LOGIN||'another',decision:'not_submitted',errors:[],started:new Date().toISOString()};
 const author=await browser.newPage();
 try{
  await login(author,rec,env.AUTHOR_LOGIN||'demo',env.AUTHOR_PASSWORD||'gpb-demo');
  await create(author,rec);
  const test=async(label,fn)=>{try{await fn()}catch(err){rec.errors.push(label+': '+err.message)}};
  await test('model',()=>verifyModel(rec));
  await test('analytics',()=>analytics(author,rec));
 }catch(err){
  rec.errors.push(err.stack||String(err));
 }finally{
  rec.finished=new Date().toISOString();

  console.log(JSON.stringify({index,url:rec.url,status:rec.task?.processing_status,finance:rec.task?.finance?.status,decision:rec.decision,errors:rec.errors}));
  if(rec.errors.length)process.exitCode=1;
  await author.close();
 }
}
await browser.close();
