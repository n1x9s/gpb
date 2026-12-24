// Disposable acceptance profile. Supply the original six-sheet educational workbook.
import {registryReady, registryTab} from './browser-registry.mjs';
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
const {chromium}=await import(process.env.PLAYWRIGHT_MODULE || 'playwright');
const book=process.env.GPB_OCR_XLSX;
assert(book,'Set GPB_OCR_XLSX to the local path of OCR v5.1');
const browser=await chromium.launch({executablePath:process.env.CHROMIUM_PATH});
const errors=[];
const author=await browser.newPage(), reviewer=await browser.newPage();
const button=(page,name)=>page.getByRole('button',{name,exact:true});
const nav=(page,name)=>page.getByRole('link',{name,exact:true}).click();
async function login(page,user,password){
 page.setDefaultTimeout(15000);
 page.on('pageerror',e=>errors.push(e.message));
 page.on('response',r=>{if(r.status()>=400&&!r.url().endsWith('/session'))errors.push(r.status()+' '+r.url())});
 await page.goto('http://127.0.0.1:8095/');
 await page.getByLabel('Логин').fill(user);
 await page.getByLabel('Пароль').fill(password);
 await button(page,'Войти').click();
 await registryReady(page);
}
async function check(area,missing=false,scenario=1){
 const title='OCR '+area+' '+Date.now();
 await registryTab(author,'Я автор');
 await button(author,'Новая инициатива').click();
 await author.locator('#api-title').fill(title);
 await author.locator('#api-description').fill('Учебный расчёт по регламентной отчётности');
 await author.locator('#api-department').fill('Документооборот');
 await author.locator('#api-reviewer').selectOption('another');
 if(area==='full')await author.locator('#draft-file').setInputFiles(book);
 await button(author,'Сохранить черновик').click();
 await author.getByRole('heading',{name:title}).waitFor();
 const url=author.url();
 if(area==='full')await author.getByText(/Выбран файл OCR/).waitFor();
 else await author.locator('#api-file').setInputFiles(book);
 await button(author,'Отправить файл на проверку').click();
 const chooser=author.getByRole('combobox',{name:'Инициатива из книги'});
 await chooser.waitFor({timeout:30000});
 assert.equal(await chooser.inputValue(),'');
 assert.equal(await chooser.locator('option').count(),6);
 await author.getByText('Листы книги',{exact:true}).click();
 for(const sheet of ['О датасете','Свод','Автоматизация ввода данных','OCR отчётность','OCR отчётность ЮЛ','Проверка первичных документов']){
   assert.ok((await author.locator('body').innerText()).includes(sheet));
 }
 await chooser.selectOption(String(scenario));
 const preview=await author.locator('body').innerText();
 for(const cell of [['E25','F25','G25','D13','K18'],['E4','F4','M16','M24'],['C21','H21'],['A8','A9'],['A16','A4:B5']][scenario]){
   assert.ok(preview.includes(cell),'missing '+cell);
 }
 assert.match(preview,/условные денежные единицы/);
 if(missing){
   await author.getByText('Указать область вручную',{exact:true}).click();
   await author.getByLabel('Название инициативы для подтверждения').fill(title);
   await author.getByLabel('Источник подтверждения инициативы').fill('Учебный пример');
   await author.getByLabel(/Подтверждаю принадлежность/).check();
   await author.getByLabel('Диапазон 1').fill('B3:E4');
   await author.getByLabel('Источник области 1').fill('Учебная книга v5.1');
   await author.getByLabel('Подтверждаю область 1').check();
 }
 if(area==='cells'||area==='one-cell'){
   await author.getByText('Исправить выбранные ячейки',{exact:true}).click();
   await author.getByLabel('Ячейка дохода').fill('$E$4');
   if(area==='cells')await author.getByLabel('Ячейка расхода').fill('F4');
   await author.getByLabel(/Подтверждаю, что указанные ячейки/).check();
 }
 await button(author,'Подтвердить расчёт').click();
 const submit=button(author,'Сохранить уточнения и повторить проверку');
 if(missing){
   await author.getByLabel('Расход, у.е.',{exact:true}).fill('12,34');
   assert.equal(await author.getByLabel('Доход, у.е.',{exact:true}).count(),0);
   await author.getByLabel('Источник: расход',{exact:true}).fill('Пример уточнения инициатора');
   await submit.click();
 }
 await author.getByRole('heading',{name:'Ручное рассмотрение'}).waitFor({timeout:30000});
 assert.equal(await button(author,'Сохранить решение').count(),0);
 console.log('PASS upload, scope and precheck',area);
 const needsYear=scenario===1 && area!=='full';
 if(needsYear){
   await reviewer.goto(url);
   await reviewer.getByText('Автор ещё не подтвердил год и тип эффекта.').waitFor();
   await reviewer.getByLabel('Комментарий',{exact:true}).fill('Проверено на учебном примере');
   assert.ok(await button(reviewer,'Сохранить решение').isDisabled());
   await author.getByLabel('Год эффекта',{exact:true}).fill('2026');
   await author.getByRole('combobox',{name:'Тип эффекта',exact:true}).selectOption('forecast');
   await button(author,'Подтвердить год и тип').click();
   await author.getByText('Год эффекта подтверждён · 2026 · Прогноз').waitFor();
 }
 if(scenario!==1){
   await author.reload();
   await author.getByRole('heading',{name:'Ручное рассмотрение'}).waitFor();
   await author.getByText('Оценки из расчёта',{exact:true}).waitFor();
   await nav(author,'Аналитика');
   await author.getByRole('button',{name:'Скачать CSV'}).waitFor();
   assert.equal(await author.locator('article').filter({hasText:title}).count(),0);
 }
 await reviewer.goto(url);
 await reviewer.getByLabel('Комментарий',{exact:true}).fill('Проверено на учебном примере');
 await button(reviewer,'Сохранить решение').click();
 await reviewer.getByText(/Решение после ручного рассмотрения без ИИ: Одобрено/).first().waitFor();
 await reviewer.reload();
 if(scenario!==1){
   const expected={
     0:[['E25','12285,86956','T+1'],['F25','12777,30434','T+2'],['G25','13288,39651','T+3']],
     2:[['C21','580,4888375','За год'],['H21','7556,88','За год']],
     3:[['A8','60044,81175','Период не указан'],['A9','194313,196','Период не указан']],
     4:[['A16','9669,5541','Период не указан']]
   }[scenario];
   await reviewer.getByText('Оценки из расчёта',{exact:true}).waitFor();
   assert.equal(await button(reviewer,'Заполнить показатели').count(),0);
   await nav(author,'Аналитика');
   await author.reload();
   const rows=author.locator('article').filter({hasText:title});
   await rows.first().waitFor();
   assert.equal(await rows.count(),expected.length);
   const [file]=await Promise.all([author.waitForEvent('download'),button(author,'Скачать CSV').click()]);
   const lines=(await readFile(await file.path(),'utf8')).split('\n').filter(line=>line.includes(title));
   for(const [cell,value,period] of expected){
     const text=await rows.filter({hasText:'!'+cell}).innerText();
     assert.ok(text.includes(value+' у.е.')&&text.includes(period),text);
     if(cell==='A9')assert.ok(text.includes('68 тыс.')&&text.includes('80240'));
     assert.ok(lines.some(line=>line.includes('!'+cell)&&line.replaceAll('.',',').includes(value)&&line.includes('у.е.')),cell);
   }
   console.log('PASS approved separate estimates, reload, sources and CSV',area);
   return;
 }
 await reviewer.getByText(/OCR отчётность!/).first().waitFor();
 assert.equal(await button(reviewer,'Заполнить показатели').count(),0);
 await nav(author,'Аналитика');
 await author.reload();
 await button(author,'По инициативе').click();
 const rows=author.locator('article').filter({hasText:title});
 await rows.first().waitFor();
 assert.equal(await rows.count(),area==='full'?8:1);
 const display=(await rows.allTextContents()).join(' ').replace(/\s/g,'');
 assert.match(display,/2186,16у\.е\./);
 assert.ok(!display.includes('₽'));
 assert.match(display,missing?/12,34/:/1323,92/);
 assert.match(display,missing?/2173,82/:/862,24/);
 assert.match(display,area==='full'?/!M16/:/!E4/);
 const [csv]=await Promise.all([author.waitForEvent('download'),button(author,'Скачать CSV').click()]);
 const exported=await readFile(await csv.path(),'utf8');
 const excelLines=exported.split('\n').filter(line=>line.includes(title)&&line.startsWith('"Импорт из файла'));
 assert.equal(excelLines.length,area==='full'?24:3);
 for(const line of excelLines) {
   const cols=line.split(';');
   if(needsYear)assert.equal(cols[4],'"2026"');
   assert.equal(cols[6],'""');
   assert.notEqual(cols[12],'""');
   assert.equal(cols[13],'"у.е."');
 }
 assert.ok(exported.includes(title)&&exported.includes(missing?'Пример уточнения инициатора':area==='full'?'!M24':'!F4'));
 console.log('PASS review without retyping, reload, analytics, source and CSV',area);
}
try {
 await login(author,'demo','gpb-demo');
 await login(reviewer,'another','demo-another');
 await check('full');
 await check('cells');
 await check('one-cell');
 await check('partial',true);
 for(const i of [0,2,3,4]) await check('scenario-'+i,false,i);
 assert.deepEqual(errors,[]);
} catch(e){
 for(const page of [author,reviewer])console.error(page.url(),(await page.locator('body').innerText()).slice(0,2400));
 throw e;
} finally {await browser.close()}
