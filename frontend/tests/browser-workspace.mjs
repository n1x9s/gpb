// Disposable local acceptance stack only. Two independent browser contexts
// verify that permissions actually change for the recipient of a grant.
import {registryReady, registryTab} from './browser-registry.mjs';
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
const {chromium} = await import(process.env.PLAYWRIGHT_MODULE || 'playwright');
const browser=await chromium.launch({executablePath:process.env.CHROMIUM_PATH});
const demo=await browser.newPage(), peer=await browser.newPage();
const base='http://127.0.0.1:8095/';
const errors=[];
const id=Date.now().toString();
const name='Приёмка '+id;
const button=(p,n)=>p.getByRole('button',{name:n,exact:true});
const nav=(p,n)=>p.getByRole('link',{name:n,exact:true}).click();
const label=(p,n)=>p.getByLabel(n,{exact:true});
const visible=(p,n)=>p.getByText(n,{exact:true}).first().waitFor();
const choose=(p,n,v)=>p.getByRole('combobox',{name:n,exact:true}).selectOption(v);
const card=(p,n)=>p.locator('.tile').filter({hasText:n}).first();
const submit=async(p,n,path,method='POST',scope=p)=>{
 const [r]=await Promise.all([p.waitForResponse(r=>r.request().method()===method && new URL(r.url()).pathname.endsWith(path)),button(scope,n).click()]);
 assert.ok(r.ok(),n+' '+r.status()+' '+(await r.text()).slice(0,200));
};
async function submitDialog(p,n,path){
 const dialog=p.getByRole('dialog');
 await submit(p,n,path,'POST',dialog);
 await dialog.waitFor({state:'hidden'});
}
async function login(p,user,password){
 p.setDefaultTimeout(9000);
 p.on('pageerror',e=>errors.push(String(e)));
 p.on('response',r=>{if(r.status()>=400 && !r.url().endsWith('/session')) errors.push(r.status()+' '+r.url())});
 await p.goto(base);
 await label(p,'Логин').fill(user);
 await label(p,'Пароль').fill(password);
 await button(p,'Войти').click();
 await registryReady(p);
}
async function setObserver(enabled){
 await button(demo,'Изменить наблюдателей').click();
 await label(demo,'another').setChecked(enabled);
 await submit(demo,'Сохранить наблюдателей','/observers','PUT');
 await button(demo,'Изменить наблюдателей').waitFor();
}
async function assignments(p){
 await registryTab(p,'Я валидатор');
}
async function settings(p){
 await nav(p,'Настройки');
 const dialog=p.getByRole('dialog');
 await button(dialog,'Другие настройки').click();
 await dialog.waitFor({state:'hidden'});
 await p.getByRole('heading',{name:'Настройки',level:1,exact:true}).waitFor();
}
try{
 await login(demo,'demo','gpb-demo');
 await login(peer,'another','demo-another');
 await settings(demo);
 await button(demo,'Создать направление').waitFor();
 // A failed previous run may have left its test grant active.
 const stale=demo.locator('li').filter({hasText:/demo → another .*Документооборот.*Приёмка [0-9]{13}/}).getByRole('button',{name:'Отозвать'});
 if(await stale.count()){
  await stale.first().click();
  await stale.first().waitFor({state:'hidden'});
 }
 await button(demo,'Создать направление').click();
 await label(demo,'Название направления').fill(name);
 await label(demo,'Код направления').fill('T'+id);
 await choose(demo,'Руководитель направления','demo');
 await submitDialog(demo,'Создать направление','/directions');
 await button(demo,'Изменить '+name).click();
 await choose(demo,'Руководитель','ivan');
 await label(demo,'Направление активно').uncheck();
 await submit(demo,'Сохранить направление','/directions/T'+id,'PATCH');
 await demo.reload();
 await demo.locator('li').filter({hasText:name}).filter({hasText:'неактивно'}).filter({hasText:'ivan'}).waitFor();
 console.log('PASS direction, lead, archive after reload');
 await registryTab(demo,'Наблюдаю');
 await card(demo,'Контроль качества документов').click();
 await visible(demo,'Подготовили документы к проверке.');
 assert.equal(await demo.locator('input[type=file]').count(),0);
 await registryTab(demo,'Я автор');
 const target='Распознавание входящих договоров';
 await card(demo,target).click();
 await setObserver(true);
 await registryTab(peer,'Наблюдаю');
 await card(peer,target).click();
 await peer.getByText(/Вы наблюдаете инициативу/).waitFor();
 assert.equal(await peer.locator('input[type=file]').count(),0);
 await peer.locator('#api-message').waitFor();
 const detail=base+'api/v1'+new URL(peer.url()).pathname;
 const checkAccess=async status=>{
  for(const endpoint of [detail,detail+'/messages?limit=200&offset=0']){
   assert.equal((await peer.request.get(endpoint)).status(),status,endpoint);
  }
 };
 await checkAccess(200);
 await registryTab(peer,'Наблюдаю');
 await setObserver(false);
 await checkAccess(404);
 await registryTab(peer,'Наблюдаю');
 assert.equal(await card(peer,target).count(),0);
 console.log('PASS observer grant, read-only view, discussion, removal');
 await settings(demo);
 await assignments(peer);
 const assignedIds=()=>peer.locator('.tile').evaluateAll(nodes=>nodes.map(n=>n.getAttribute('href')).sort());
 const previousAssignments=await assignedIds();
 await registryTab(peer,'Доступные');
 await button(demo,'Настроить замещение').click();
 await choose(demo,'Роль замещения','validator');
 await choose(demo,'Заместитель','another');
 await choose(demo,'Область замещения','Документооборот');
 await choose(demo,'Часовой пояс','UTC');
 const date=delta=>new Date(Date.now()+delta).toISOString().slice(0,16);
 await label(demo,'Начало').fill(date(-120000));
 await label(demo,'Окончание').fill(date(3600000));
 await label(demo,'Причина замещения').fill(name);
 await submitDialog(demo,'Назначить заместителя','/delegations');
 await assignments(peer);
 const incoming=peer.locator('.tile').filter({hasText:'Ожидает ручной проверки'}).filter({hasText:/Автоматизация сверки счетов|Проверка заявлений клиентов|Учебная проверка/}).first();
 await incoming.click();
 await button(peer,'Скачать файл').first().waitFor();
 await submit(peer,'Сохранить решение','/reviews');
 await button(peer,'Заполнить показатели').click();
 await label(peer,'Команда').fill(name);
 await label(peer,'Год запуска').fill('2025');
 await label(peer,'Год эффекта').fill('2026');
 await label(peer,'Источник показателей').fill('Учебный пример');
 await choose(peer,'Номер квартала 1','2');
 for(const [field,v] of Object.entries({'Доход':'12345,67','Оплата труда':'1000','Инфраструктура':'20','Оборудование':'10','Найм':'0'})){
  await label(peer,field+', ₽ — квартал 1').fill(v);
 }
 await submit(peer,'Сохранить показатели','/financial-plan','PUT');
 await peer.reload();
 await visible(peer,'История показателей');
 await assignments(demo);
 await nav(demo,'Аналитика');
 await label(demo,'Год запуска').fill('2025');
 await label(demo,'Год эффекта').fill('2026');
 await label(demo,'Команда').fill(name);
 await choose(demo,'Квартал','2');
 await button(demo,'Применить').click();
 await demo.getByText(/^11\s*315,67/).first().waitFor();
 const breakdown=demo.locator('details').filter({hasText:'Дополнительная детализация по кварталам'});
 assert.equal(await breakdown.locator('.bar-group').count(),1);
 await breakdown.getByRole('row',{name:/2026 · 2 квартал/}).waitFor();
 const [csv]=await Promise.all([demo.waitForEvent('download'),button(demo,'Скачать CSV').click()]);
 const exported=await readFile(await csv.path(),'utf8');
 assert.ok(exported.includes(name) && exported.includes('Квартал 2') && !exported.includes('Квартал 1'));
 await choose(demo,'Квартал','1');
 await button(demo,'Применить').click();
 await visible(demo,'Для выбранного среза показатели не заполнены.');
 await button(demo,'Сбросить').click();
 await demo.getByRole('heading',{name:'Состав затрат',includeHidden:true}).waitFor({state:'attached'});
 if(await breakdown.getAttribute('open')===null)await breakdown.locator('summary').click();
 await demo.getByRole('heading',{name:'Состав затрат'}).waitFor();
 const cumulative=label(demo,'Нарастающим итогом с начала года');
 await cumulative.check();
 await breakdown.locator('table').first().getByText('Недоступно').first().waitFor();
 await cumulative.uncheck();
 await demo.setViewportSize({width:390,height:844});
 assert.ok(await demo.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'analytics overflow');
 await demo.setViewportSize({width:1280,height:840});
 console.log('PASS active substitute, decision, plan, exact amounts, quarter filter, CSV, mobile');
 await settings(demo);
 const row=demo.locator('li').filter({hasText:name}).filter({hasText:'→'});
 await row.getByRole('button',{name:'Отозвать'}).click();
 await row.filter({hasText:'Отозвано'}).waitFor();
 await assignments(peer);
 assert.deepEqual(await assignedIds(),previousAssignments);
 for(const role of ['reader','lead','admin']){
  await button(demo,'Настроить замещение').click();
  await choose(demo,'Роль замещения',role);
  await choose(demo,'Заместитель','another');
  if(role!=='admin') await choose(demo,'Область замещения','Документооборот');
  await choose(demo,'Часовой пояс','UTC');
  await label(demo,'Начало').fill(date(-120000));
  await label(demo,'Окончание').fill(date(3600000));
  const reason=role+' '+id;
  await label(demo,'Причина замещения').fill(reason);
  await submitDialog(demo,'Назначить заместителя','/delegations');
  const current=demo.locator('li').filter({hasText:reason});
  if(role==='reader'){
   await registryTab(peer,'Наблюдаю');
   await card(peer,target).click();
   await peer.getByText(/Вы наблюдаете инициативу/).waitFor();
   await checkAccess(200);
   await registryTab(peer,'Наблюдаю');
  }else{
   await peer.goto(base+'settings');
   await button(peer,'Изменить Документооборот').waitFor();
   assert.equal(await button(peer,'Создать направление').isVisible(),role==='admin');
   await button(peer,'Изменить Документооборот').click();
   assert.equal(await peer.getByRole('combobox',{name:'Руководитель',exact:true}).isEnabled(),role==='admin');
  }
  await current.getByRole('button',{name:'Отозвать'}).click();
  await current.filter({hasText:'Отозвано'}).waitFor();
  if(role==='reader')await checkAccess(404);
  await peer.goto(base+'settings');
  await peer.locator('li').filter({hasText:'Документооборот · DOC'}).waitFor();
  assert.equal(await button(peer,'Изменить Документооборот').count(),0);
  assert.equal(await button(peer,'Создать направление').count(),0);
  console.log('PASS grant and revoke',role);
 }
 await nav(demo,'Аналитика');
 await label(demo,'Команда').fill('Операционная команда');
 await button(demo,'Применить').click();
 await breakdown.locator('summary').click();
 await breakdown.getByText(/^12\s*000\s*000,00/).first().waitFor();
 await cumulative.check();
 await breakdown.locator('table').first().getByText(/^12\s*000\s*000,00/).waitFor();
 assert.equal(await breakdown.locator('table').first().getByText('Недоступно').count(),0);
 console.log('PASS complete cumulative series through Q4');
 assert.deepEqual(errors,[]);
 console.log('PASS revocation and no browser errors');
} catch(e) {
 for(const p of [demo,peer]) console.error(p.url(),(await p.locator('body').innerText()).slice(0,1500));
 console.error(errors);
 throw e;
} finally { await browser.close(); }
