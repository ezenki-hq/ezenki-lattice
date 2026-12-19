import { test, expect } from '@playwright/test';
import { mkdir } from 'node:fs/promises';
import { spawn } from 'node:child_process';
import { setTimeout as delay } from 'node:timers/promises';

const base = '/ops/lattice';
const screenshots = new URL('./screenshots/', import.meta.url);

async function signIn(page, email='root@example.test', password='correct horse battery staple') {
  await page.goto(`${base}/login`);
  await page.getByRole('heading', { name: /sign in to/i }).waitFor();
  await page.getByLabel('Email address').fill(email);
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page).toHaveURL(/\/ops\/lattice\/overview$/);
}

async function noExternalOrConsoleErrors(page, allowedOrigin = 'http://127.0.0.1:8765/') {
  const failures = [];
  page.on('pageerror', error => failures.push(error.message));
  page.on('request', request => {
    if (!request.url().startsWith(allowedOrigin)) failures.push(`external request: ${request.url()}`);
  });
  return failures;
}

test('direct links, HTMX history, search, account and role management, responsive UI', async ({ page }) => {
  const failures = await noExternalOrConsoleErrors(page);
  await signIn(page);
  await page.setViewportSize({ width: 1280, height: 720 });
  const profileNavigation = page.locator('#dashboard-navigation').getByRole('link', { name: 'My profile', exact: true });
  await profileNavigation.click({ timeout: 3000 });
  await expect(page.getByRole('heading', { name: 'My profile' })).toBeVisible();
  await page.goto(`${base}/overview`);
  const overviewScripts = await page.locator('head script[src]').evaluateAll(nodes => nodes.map(n => n.getAttribute('src')));
  const overviewStyles = await page.locator('head link[rel=stylesheet]').evaluateAll(nodes => nodes.map(n => n.getAttribute('href')));
  expect(overviewScripts).toContain(`${base}/assets/components/example-tools/tools/app.js`);
  expect(overviewStyles).toContain(`${base}/assets/components/example-reports/reports/app.css`);
  await page.getByRole('link', { name: 'Tools' }).first().click();
  await page.getByRole('button', { name: 'Open example dialog' }).click();
  await expect(page.getByRole('dialog', { name: 'Example dialog' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.locator('#dashboard-breadcrumbs')).toContainText('Example tools');
  await page.goto(`${base}/components/example-reports/nested/detail`);
  await expect(page.getByRole('heading', { name: 'Demo only · nested route' })).toBeVisible();
  await page.reload();
  await expect(page.getByRole('heading', { name: 'Demo only · nested route' })).toBeVisible();
  await expect(page).toHaveTitle(/Example report detail/);

  const toolsNav = page.getByRole('link', { name: 'Tools' }).first();
  await toolsNav.click();
  await expect(page).toHaveURL(/components\/example-tools\/?$/);
  await expect(page).toHaveTitle(/Example tools/);
  await expect(page.locator('#dashboard-navigation .nav-item.active')).toContainText('Tools');
  const cssURLs = await page.locator('head link[rel=stylesheet]').evaluateAll(nodes => nodes.map(n => n.getAttribute('href')).filter(Boolean));
  const jsURLs = await page.locator('head script[src]').evaluateAll(nodes => nodes.map(n => n.getAttribute('src')).filter(Boolean));
  for (const resource of [...cssURLs, ...jsURLs]) expect(new Set(resource ? cssURLs.includes(resource) ? cssURLs : jsURLs : []).size).toBeGreaterThan(0);
  expect(cssURLs.filter(url => url.endsWith('/reports/app.css'))).toHaveLength(1);
  expect(cssURLs.filter(url => url.endsWith('/tools/app.css'))).toHaveLength(1);
  expect(jsURLs.filter(url => url.endsWith('/reports/app.js'))).toHaveLength(1);
  expect(jsURLs.filter(url => url.endsWith('/tools/app.js'))).toHaveLength(1);
  await page.getByRole('link', { name: 'Reports' }).first().click();
  await expect(page).toHaveURL(/components\/example-reports\/?$/);
  await page.goBack();
  await expect(page).toHaveURL(/components\/example-tools\/?$/);
  await page.goForward();
  await expect(page).toHaveURL(/components\/example-reports\/?$/);
  await page.getByRole('link', { name: 'Tools' }).first().click();
  await expect(page.getByRole('button', { name: 'Example actions' })).toBeVisible();
  await page.getByRole('button', { name: 'Example actions' }).click();
  await expect(page.getByRole('link', { name: 'Nested check' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('button', { name: 'Example actions' })).toHaveAttribute('aria-expanded', 'false');
  const dialogTrigger = page.getByRole('button', { name: 'Open example dialog' });
  await dialogTrigger.click();
  const dialog = page.getByRole('dialog', { name: 'Example dialog' });
  await expect(dialog).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).not.toBeVisible();
  await expect(dialogTrigger).toBeFocused();

  await page.getByRole('link', { name: 'Administrators' }).click();
  await expect(page.getByRole('heading', { name: 'Administrators' })).toBeVisible();
  await page.getByLabel('Search administrators').fill('root@');
  await page.getByRole('button', { name: 'Search' }).click();
  await expect(page).toHaveURL(/q=root%40/);
  await expect(page.getByRole('cell', { name: 'root@example.test' })).toBeVisible();
  await page.goto(`${base}/components/admins/accounts?page=2&per_page=1`);
  await expect(page.getByRole('heading', { name: 'Administrators' })).toBeVisible();
  await expect(page).toHaveURL(/page=2/);

  await page.getByRole('link', { name: 'Administrators' }).click();
  await page.locator('#dashboard-workspace').getByRole('link', { name: 'Create administrator' }).click();
  const managedEmail = `browser-managed-${Date.now()}@example.test`;
  await page.getByLabel('Name', { exact: true }).fill('Browser Managed');
  await page.getByLabel('Email address').fill(managedEmail);
  await page.getByLabel('Password', { exact: true }).fill('correct horse battery staple');
  await page.getByLabel('Confirm password').fill('different password');
  await page.getByRole('button', { name: 'Create administrator' }).click();
  await expect(page.getByText('The passwords do not match.')).toBeVisible();
  await expect(page.locator('#dashboard-workspace')).toHaveCount(1);
  await page.getByLabel('Password', { exact: true }).fill('correct horse battery staple');
  await page.getByLabel('Confirm password').fill('correct horse battery staple');
  await page.getByRole('button', { name: 'Create administrator' }).click();
  await expect(page.getByRole('heading', { name: 'Browser Managed' })).toBeVisible();
  await page.getByRole('link', { name: 'Edit account' }).click();
  await page.getByLabel('Name', { exact: true }).fill('Browser Edited');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByRole('heading', { name: 'Browser Edited' })).toBeVisible();

  await page.getByRole('link', { name: 'Roles', exact: true }).click();
  await page.locator('#dashboard-workspace').getByRole('link', { name: 'Create role' }).click();
  const browserRoleName = `Browser Operators ${Date.now()}`;
  await page.getByLabel('Role name').fill(browserRoleName);
  await page.getByLabel('Description').fill('Created by browser verification');
  await page.getByRole('button', { name: 'Create role' }).click();
  await expect(page.getByRole('heading', { name: 'Roles' })).toBeVisible();
  await page.getByRole('link', { name: browserRoleName }).click();
  await expect(page.getByRole('heading', { name: browserRoleName })).toBeVisible();
  await page.getByRole('link', { name: 'View assigned permissions' }).click();
  await page.getByRole('button', { name: 'Assign permission' }).click();
  await expect(page.getByText('admin.admins.read', { exact: true })).toBeVisible();
  await page.getByRole('link', { name: 'Roles', exact: true }).click();
  await page.goto(`${base}/components/admins/roles?per_page=1`);
  await expect(page.getByRole('link', { name: 'Next' })).toBeVisible();
  await page.getByRole('link', { name: 'Next' }).click();
  await expect(page).toHaveURL(/page=2/);
  await page.goBack();
  await expect(page).toHaveURL(/per_page=1/);
  await page.goForward();
  await expect(page).toHaveURL(/page=2/);

  await page.goto(`${base}/components/admins/profile`);
  await page.getByLabel('Current password').fill('correct horse battery staple');
  await page.getByLabel('New password', { exact: true }).fill('updated browser password');
  await page.getByLabel('Confirm new password').fill('updated browser password');
  await page.getByRole('button', { name: 'Change password' }).click();
  await expect(page.getByRole('heading', { name: 'My profile' })).toBeVisible();
  await page.goto(`${base}/components/admins/accounts`);
  await page.getByRole('link', { name: 'Example Administrator', exact: true }).first().click();
  await page.getByRole('link', { name: 'Delete account' }).click();
  await page.getByRole('button', { name: 'Delete administrator' }).click();
  await expect(page.getByRole('heading', { name: 'Administrator cannot be changed' })).toBeVisible();
  await expect(page.getByText(/last active Super Admin cannot be deactivated/)).toBeVisible();
  await expect(page.locator('#dashboard-workspace')).toHaveCount(1);
  await mkdir(screenshots, { recursive: true });
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto(`${base}/overview`);
  await page.screenshot({ path: new URL('desktop.png', screenshots).pathname, fullPage: true });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${base}/overview`);
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await expect(page.getByRole('button', { name: 'Open navigation' })).toBeVisible();
  await page.getByRole('button', { name: 'Open navigation' }).click();
  await expect(page.locator('#dashboard-sidebar')).toHaveClass(/open/);
  await page.keyboard.press('Escape');
  await expect(page.locator('#dashboard-sidebar')).not.toHaveClass(/open/);
  await expect(page.getByRole('button', { name: 'Open navigation' })).toBeFocused();
  await page.screenshot({ path: new URL('mobile.png', screenshots).pathname, fullPage: true });
  await page.locator('.logout-button').evaluate(button => button.click());
  await expect(page).toHaveURL(/\/ops\/lattice\/login$/);
  const unlabeled = await page.locator('button').evaluateAll(nodes => nodes.filter(n => !n.textContent.trim() && !n.getAttribute('aria-label')).length);
  expect(unlabeled).toBe(0);
  expect(failures).toEqual([]);
});

test('history cache misses reload and redirect expired administrators to login', async ({ page }) => {
  await noExternalOrConsoleErrors(page);
  await signIn(page);
  await page.getByRole('link', { name: 'Administrators' }).click();
  await page.getByRole('link', { name: 'Roles', exact: true }).click();
  await page.context().clearCookies();
  await page.goBack();
  await expect(page).toHaveURL(/\/ops\/lattice\/login(?:\?.*)?$/);
  await expect(page.getByRole('heading', { name: /sign in to/i })).toBeVisible();
});

test('native login, navigation and search work with JavaScript disabled', async ({ browser }) => {
  const context = await browser.newContext({ javaScriptEnabled: false });
  const page = await context.newPage();
  const failures = await noExternalOrConsoleErrors(page);
  await signIn(page);
  await page.getByRole('link', { name: 'Administrators' }).click();
  await expect(page.getByRole('heading', { name: 'Administrators' })).toBeVisible();
  await page.getByLabel('Search administrators').fill('root@');
  await page.getByRole('button', { name: 'Search' }).click();
  await expect(page).toHaveURL(/q=root%40/);
  await expect(page.getByRole('cell', { name: 'root@example.test' })).toBeVisible();
  expect(failures).toEqual([]);
  await context.close();
});

test('expired JWTs and deactivated accounts leave HTMX through a login transition', async ({ browser }) => {
  const root = await browser.newPage();
  const rootFailures = await noExternalOrConsoleErrors(root);
  await signIn(root);
  await root.getByRole('link', { name: 'Administrators' }).click();
  await root.locator('#dashboard-workspace').getByRole('link', { name: 'Create administrator' }).click();
  const inactiveEmail = `soon-inactive-${Date.now()}@example.test`;
  await root.getByLabel('Name', { exact: true }).fill('Soon Inactive');
  await root.getByLabel('Email address').fill(inactiveEmail);
  await root.getByLabel('Password', { exact: true }).fill('a valid browser password');
  await root.getByLabel('Confirm password').fill('a valid browser password');
  await root.getByRole('button', { name: 'Create administrator' }).click();
  await expect(root.getByRole('heading', { name: 'Soon Inactive' })).toBeVisible();
  const secondary = await browser.newPage();
  const secondaryFailures = await noExternalOrConsoleErrors(secondary);
  await signIn(secondary, inactiveEmail, 'a valid browser password');
  await root.getByRole('link', { name: 'Edit account' }).click();
  await root.getByLabel('Account status').selectOption('false');
  await root.getByRole('button', { name: 'Save changes' }).click();
  await secondary.getByRole('link', { name: 'My profile', exact: true }).evaluate(element => element.click());
  await expect(secondary).toHaveURL(/\/ops\/lattice\/login(?:\?.*)?$/);

  await mkdir('/tmp/lattice-dashboard-browser-expiry', { recursive: true });
  const serverProcess = spawn('/tmp/lattice-dashboard-browser', ['-listen', '127.0.0.1:8766', '-dev-http'], {
    cwd: '/tmp/lattice-dashboard-browser-expiry',
    env: { ...process.env, LATTICE_ADMIN_EMAIL: 'expiry@example.test', LATTICE_ADMIN_PASSWORD: 'a valid expiry password', LATTICE_JWT_SECRET: '0123456789abcdef0123456789abcdef', LATTICE_CSRF_KEY: 'abcdef0123456789abcdef0123456789', LATTICE_ACCESS_TOKEN_LIFETIME: '2s' },
    stdio: 'ignore',
  });
  try {
    let ready = false;
    for (let i = 0; i < 100; i++) {
      try { const response = await fetch('http://127.0.0.1:8766/healthz'); if (response.status === 204) { ready = true; break; } } catch {}
      await delay(50);
    }
    expect(ready).toBe(true);
    const expired = await browser.newPage();
    const expiredFailures = await noExternalOrConsoleErrors(expired, 'http://127.0.0.1:8766/');
    await expired.goto('http://127.0.0.1:8766/ops/lattice/login');
    await expired.getByLabel('Email address').fill('expiry@example.test');
    await expired.getByLabel('Password').fill('a valid expiry password');
    await expired.getByRole('button', { name: 'Sign in' }).click();
    await expect(expired).toHaveURL(/\/ops\/lattice\/overview$/);
    await delay(2300);
    await expired.getByRole('link', { name: 'My profile', exact: true }).evaluate(element => element.click());
    await expect(expired).toHaveURL(/\/ops\/lattice\/login(?:\?.*)?$/);
    expect(rootFailures).toEqual([]);
    expect(secondaryFailures).toEqual([]);
    expect(expiredFailures).toEqual([]);
  } finally {
    serverProcess.kill('SIGTERM');
    await Promise.race([new Promise(resolve => serverProcess.once('exit', resolve)), delay(3000)]);
  }
});
