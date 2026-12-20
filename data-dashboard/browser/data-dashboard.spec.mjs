import { test, expect } from '@playwright/test';
import { mkdir } from 'node:fs/promises';

const base = '/ops/lattice';
const screenshots = new URL('./screenshots/', import.meta.url);

async function signIn(page) {
  await page.goto(`${base}/login`);
  await page.getByLabel('Email address').fill('root@example.test');
  await page.getByLabel('Password').fill('correct horse battery staple');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page).toHaveURL(/\/ops\/lattice\/overview$/);
}

test('Data Explorer CRUD, schema, relationships, sensitive values and responsive shell', async ({ page }) => {
  const failures = [];
  page.on('pageerror', error => failures.push(error.message));
  page.on('request', request => { if (!request.url().startsWith('http://127.0.0.1:8765/')) failures.push(`external request: ${request.url()}`); });
  await page.setViewportSize({ width: 1440, height: 1000 });
  await signIn(page);
  await page.goto(`${base}/components/data/?model=example.products`);
  await expect(page.locator('#dashboard-workspace')).toHaveCount(1);
  await expect(page.getByRole('heading', { name: 'Data Explorer' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Products' })).toBeVisible();
  await expect(page.getByText('Commerce', { exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: /Categories/ })).toBeVisible();
  await expect(page.getByText('$189.00')).toBeVisible();
  await expect(page.locator('body')).not.toContainText('dashboard-server-only-sample-token-do-not-expose');

  await page.getByRole('tab', { name: 'Schema' }).click();
  await expect(page.getByRole('columnheader', { name: 'Attributes' })).toBeVisible();
  await expect(page.getByText('CategoryID', { exact: true })).toBeVisible();
  const recordsTab = page.getByRole('tab', { name: /Records/ });
  await recordsTab.click();
  await expect(recordsTab).toHaveAttribute('aria-selected', 'true');
  await page.getByRole('link', { name: /Name/ }).first().click();
  await expect(page).toHaveURL(/sort=Name/);
  await page.locator('[data-per-page]').selectOption('15');
  await expect(page.locator('.dd-table tbody tr')).toHaveCount(12);
  await page.locator('[data-per-page]').selectOption('8');
  await expect(page.locator('.dd-table tbody tr')).toHaveCount(8);

  await page.getByRole('link', { name: /Filters/ }).click();
  await page.locator('[data-filter-field]').selectOption('Name');
  await page.getByPlaceholder('Enter a value').fill('Lattice');
  await page.locator('[name="filter_op"]').selectOption('contains');
  await page.getByRole('button', { name: 'Apply' }).click();
  await expect(page.locator('.dd-table tbody tr')).toHaveCount(4);
  await page.getByRole('link', { name: 'Clear filters' }).click();
  await expect(page.locator('.dd-table tbody tr')).toHaveCount(8);

  const newRecord = page.getByRole('link', { name: 'New record' });
  await newRecord.click();
  const createDialog = page.getByRole('dialog', { name: /Create Products/ });
  await expect(createDialog).toBeVisible();
  await page.getByRole('link', { name: 'Choose a record' }).click();
  await expect(page.getByRole('dialog', { name: /Create Products/ })).toBeVisible();
  await page.getByLabel('Lattice devices').check();
  await createDialog.getByLabel('Name', { exact: true }).fill('Browser-created node');
  await createDialog.getByLabel('SKU').fill(`BROWSER-${Date.now()}`);
  await createDialog.getByLabel('Description').fill('Created by Playwright acceptance');
  await createDialog.getByLabel('Price').fill('27500');
  await page.getByRole('button', { name: 'Create record' }).click();
  await expect(page.getByText('Browser-created node', { exact: true })).toBeVisible();
  await expect(page.getByText('$275.00')).toBeVisible();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'New record' })).toBeVisible();

  const edit = page.getByRole('row', { name: /Browser-created node/ }).getByTitle('Edit record');
  await edit.click();
  await expect(page.getByRole('dialog', { name: /Edit Products/ })).toBeVisible();
  await page.getByLabel('Name', { exact: true }).fill('Browser-updated node');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('Browser-updated node', { exact: true })).toBeVisible();
  await page.getByRole('row', { name: /Browser-updated node/ }).getByTitle('View record').click();
  await expect(page.getByRole('dialog')).toContainText('Browser-updated node');
  await page.getByRole('link', { name: 'Lattice devices' }).click();
  await expect(page.getByRole('dialog')).toContainText('Lattice devices');
  await expect(page).toHaveURL(/record_model=example\.categories/);

  await page.getByRole('link', { name: /API connections/ }).click();
  await expect(page.getByRole('heading', { name: 'API connections' })).toBeVisible();
  await expect(page.locator('body')).not.toContainText('dashboard-server-only-sample-token-do-not-expose');
  await expect(page.locator('.dd-mask').first()).toBeVisible();
  await page.getByRole('row', { name: /Primary service/ }).getByTitle('Edit record').click();
  await expect(page.getByRole('dialog', { name: /Edit API connections/ })).toBeVisible();
  const sensitiveInput = page.locator('input[name="field.Token"]');
  await expect(sensitiveInput).toHaveValue('');
  await expect(page.getByText('Leave blank to keep the existing value.')).toBeVisible();
  await page.getByLabel('Name', { exact: true }).fill('Primary service kept');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('Primary service kept', { exact: true })).toBeVisible();
  await expect(page.locator('body')).not.toContainText('dashboard-server-only-sample-token-do-not-expose');
  await page.getByRole('row', { name: /Primary service kept/ }).getByTitle('Edit record').click();
  await page.getByRole('checkbox', { name: 'Replace stored value' }).check();
  await page.locator('input[name="field.Token"]').fill('replacement-token-from-browser');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('Primary service kept', { exact: true })).toBeVisible();
  await expect(page.locator('body')).not.toContainText('replacement-token-from-browser');

  await page.goto(`${base}/components/data/?model=example.products`);
  const firstPageRecords = page.locator('[data-record-select]');
  await firstPageRecords.nth(0).check();
  await page.getByRole('link', { name: 'Next page' }).click();
  await expect(page).toHaveURL(/page=2/);
  await page.locator('[data-record-select]').first().check();
  await page.getByRole('button', { name: 'Delete selected (2)' }).click();
  await expect(page.getByRole('dialog')).toContainText('Delete 2 selected records?');
  await page.getByRole('link', { name: 'Cancel' }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await page.getByRole('button', { name: 'Delete selected (2)' }).click();
  await page.getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(page.getByRole('status')).toContainText('Record deleted.');

  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${base}/components/data/?model=example.products`);
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.getByRole('link', { name: 'New record' }).click();
  await expect(page.getByRole('dialog')).toBeVisible();
  await expect(page.getByRole('dialog')).toHaveCSS('width', '390px');
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page).toHaveURL(/model=example\.products/);
  await expect(page).not.toHaveURL(/drawer=create/);
  await expect(page.getByRole('link', { name: 'New record' })).toBeFocused();
  await mkdir(screenshots, { recursive: true });
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto(`${base}/components/data/?model=example.products`);
  await page.screenshot({ path: new URL('desktop.png', screenshots).pathname });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.evaluate(() => window.scrollTo(0, 0));
  await expect(page.locator('#dashboard-sidebar')).not.toHaveClass(/open/);
  await expect.poll(() => page.locator('#dashboard-sidebar').evaluate(element => element.getBoundingClientRect().right)).toBeLessThanOrEqual(0);
  await page.screenshot({ path: new URL('mobile.png', screenshots).pathname });
  expect(failures).toEqual([]);
});
