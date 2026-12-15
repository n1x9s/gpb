// Disposable acceptance profile. Supply the original six-sheet educational workbook.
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
 await page.getByRole('link',{name:'Мои инициативы'}).waitFor();
}
async function check(area,missing=false){
 const title='OCR '+area+' '+Date.now();
 await nav(author,'Мои инициативы');
 await button(author,'Новая инициатива').click();
 await author.locator('#api-title').fill(title);
 await author.locator('#api-description').fill('Учебный расчёт по регламентной отчётности');
 await author.locator('#api-department').fill('Документооборот');
 await author.locator('#api-reviewer').selectOption('another');
 await button(author,'Создать карточку').click();
 await author.getByRole('heading',{name:title}).waitFor();
 const url=author.url();
 await author.locator('#api-file').setInputFiles(book);
 await button(author,'Отправить файл на проверку').click();
 await author.getByLabel('Название инициативы для подтверждения').fill(title);
 await author.getByLabel('Источник подтверждения инициативы').fill('Учебный пример');
 await author.getByLabel(/Подтверждаю принадлежность/).check();
 await button(author,'Добавить область').click();
 await author.getByLabel('Лист 1').fill('OCR отчётность');
 await author.getByLabel('Диапазон 1').fill(area);
 await author.getByLabel('Источник области 1').fill('Учебная книга v5.1');
 await author.getByLabel('Подтверждаю область 1').check();
 const submit=button(author,'Сохранить уточнения и повторить проверку');
 await submit.click();
 if(missing){
   await author.getByLabel('Расход, ₽',{exact:true}).fill('12,34');
   assert.equal(await author.getByLabel('Доход, ₽',{exact:true}).count(),0);
   await author.getByLabel('Источник: расход',{exact:true}).fill('Пример уточнения инициатора');
   await submit.click();
 }
 await author.getByRole('heading',{name:'Ручное рассмотрение'}).waitFor({timeout:30000});
 assert.equal(await button(author,'Сохранить решение').count(),0);
 console.log('PASS upload, scope and precheck',area);
 await reviewer.goto(url);
 await reviewer.getByLabel('Комментарий',{exact:true}).fill('Проверено на учебном примере');
 await button(reviewer,'Сохранить решение').click();
 await reviewer.getByText(/Решение после ручного рассмотрения без ИИ: Одобрено/).first().waitFor();
 await reviewer.reload();
 await reviewer.getByText(/OCR отчётность!/).first().waitFor();
 assert.equal(await button(reviewer,'Заполнить показатели').count(),0);
 await nav(author,'Аналитика');
 await author.reload();
 const rows=author.locator('article').filter({hasText:title});
 await rows.first().waitFor();
 assert.equal(await rows.count(),area==='A1:M35'?8:1);
 const display=(await rows.allTextContents()).join(' ').replace(/\s/g,'');
 assert.match(display,/2186,16/);
 assert.match(display,missing?/12,34/:/1323,92/);
 assert.match(display,missing?/2173,82/:/862,24/);
 assert.match(display,area==='A1:M35'?/!M16/:/!E4/);
 const [csv]=await Promise.all([author.waitForEvent('download'),button(author,'Скачать CSV').click()]);
 const exported=await readFile(await csv.path(),'utf8');
 assert.ok(exported.includes(title)&&exported.includes(missing?'Пример уточнения инициатора':area==='A1:M35'?'!M24':'!F4'));
 console.log('PASS review without retyping, reload, analytics, source and CSV',area);
}
try {
 await login(author,'demo','gpb-demo');
 await login(reviewer,'another','demo-another');
 await check('A1:M35');
 await check('B3:H4');
 await check('B3:E4',true);
 assert.deepEqual(errors,[]);
} catch(e){
 for(const page of [author,reviewer])console.error(page.url(),(await page.locator('body').innerText()).slice(-800));
 throw e;
} finally {await browser.close()}
