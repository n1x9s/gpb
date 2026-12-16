// Shared Playwright navigation for the API acceptance scenarios.
export async function registryReady(page) {
  await page.getByRole('heading', {name:'Реестр инициатив', exact:true, level:1}).waitFor();
}

export async function registryTab(page, name) {
  await page.getByRole('navigation', {name:'Основная навигация'})
    .getByRole('link', {name:'Реестр инициатив', exact:true}).click();
  await registryReady(page);
  await page.getByRole('tab', {name, exact:true}).click();
  await page.getByRole('tab', {name, exact:true, selected:true}).waitFor();
  await page.getByText(/^Найдено:/).waitFor();
}
