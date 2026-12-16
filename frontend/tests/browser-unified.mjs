// Run only against the seeded local disposable Compose project. Writes a review.
import {registryTab} from './browser-registry.mjs';
import assert from 'node:assert/strict';
const {chromium} = await import(process.env.PLAYWRIGHT_MODULE || 'playwright');
const browser = await chromium.launch({executablePath:process.env.CHROMIUM_PATH});
const page = await browser.newPage({viewport:{width:1440,height:1000}});
page.setDefaultTimeout(15000);
const errors = [];
let loginCount = 0;
page.on('pageerror', error => errors.push(error.message));
page.on('response', r => {
  if (r.url().endsWith('/session') && r.request().method()==='POST') loginCount++;
  if (r.status()>=400 && !(r.url().endsWith('/session') && r.status()===401)) {
    errors.push(r.status() + ' ' + r.url());
  }
});
const button = name => page.getByRole('button',{name,exact:true});
const nav = name => page.getByRole('link',{name,exact:true}).click();
const title = 'Расчёт трудозатрат ' + Date.now();
try {
  await page.goto('http://127.0.0.1:8094/');
  await page.getByLabel('Логин').fill('demo');
  await page.getByLabel('Пароль').fill('gpb-demo');
  await button('Войти').click();
  await registryTab(page,'Я валидатор');
  await page.reload();
  await page.getByRole('tab',{name:'Я валидатор',exact:true,selected:true}).waitFor();
  const tile = page.locator('.tile').filter({hasText:'Ожидает ручной проверки'}).filter({hasText:/Учебная проверка |Автоматизация сверки счетов|Проверка заявлений клиентов/}).first();
  await tile.click();
  const review = page.url();
  await button('Сохранить решение').waitFor();
  const [file] = await Promise.all([page.waitForEvent('download'),button('Скачать файл').first().click()]);
  assert.equal(file.suggestedFilename(),'demo.xlsx');
  console.log('PASS login, reload, assignment, download');
  await registryTab(page,'Я автор');
  await page.getByText('Распознавание входящих договоров',{exact:true}).waitFor();
  await button('Новая инициатива').click();
  await page.locator('#api-title').fill(title);
  await page.locator('#api-description').fill('Снижение времени обработки документов');
  await page.locator('#api-department').fill('Документооборот');
  await page.locator('#api-reviewer').selectOption('anna');
  await button('Сохранить черновик').click();
  await page.getByRole('heading',{name:title}).waitFor();
  await page.locator('#api-file').setInputFiles({name:'demo.xlsx',mimeType:'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',buffer:await (await import('node:fs/promises')).readFile(await file.path())});
  await button('Отправить файл на проверку').click();
  await page.getByRole('combobox',{name:'Инициатива из книги'}).selectOption('0');
  await button('Подтвердить расчёт').click();
  await page.getByRole('heading',{name:'Ручное рассмотрение'}).waitFor({timeout:45000});
  assert.equal(await button('Сохранить решение').count(),0);
  await page.locator('#api-message').fill('Проверьте расчёт времени');
  await button('Отправить').click();
  const message = page.getByText('Проверьте расчёт времени',{exact:true});
  await message.waitFor();
  await page.reload();
  await message.waitFor();
  console.log('PASS create, upload, clarify, manual gate, no self-review, chat after reload');
  await nav('Аналитика');
  await page.getByRole('heading',{name:'Количество инициатив'}).waitFor();
  const [csv] = await Promise.all([page.waitForEvent('download'),button('Скачать CSV').click()]);
  assert.match(csv.suggestedFilename(), /[.]csv$/);
  assert.match(await (await import('node:fs/promises')).readFile(await csv.path(), 'utf8'), /Всего инициатив/);
  await page.goto(review);
  await page.getByLabel('Комментарий').fill('Учебный расчёт проверен вручную');
  await button('Сохранить решение').click();
  const result = page.getByText(/Решение после ручного рассмотрения без ИИ: Одобрено/).first();
  await result.waitFor();
  await page.reload();
  await result.waitFor();
  await page.setViewportSize({width:390,height:844});
  const fits = async () => assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'mobile overflow at ' + page.url());
  await fits();
  await button('Меню').click();
  await nav('Аналитика');
  await page.getByRole('heading',{name:'Количество инициатив'}).waitFor();
  await fits();
  if (!await button('Выйти').isVisible()) await button('Меню').click();
  await button('Выйти').click();
  await button('Войти').waitFor();
  await page.reload();
  await button('Войти').waitFor();
  assert.equal(loginCount,1);
  assert.deepEqual(errors,[]);
  console.log('PASS analytics CSV, mobile navigation, persistent manual approval, logout, exactly one login');
} catch (e) {
  console.error(errors, (await page.locator('body').innerText()).slice(0,2000));
  throw e;
} finally {
  await browser.close();
}
