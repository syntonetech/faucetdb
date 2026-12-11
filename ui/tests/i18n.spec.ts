import { test, expect } from '@playwright/test';
import path from 'node:path';

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => { if (!localStorage.getItem('faucet_locale')) localStorage.setItem('faucet_locale', 'en-US'); });
  await page.route('**/api/v1/setup', (route) => route.fulfill({ json: { needs_setup: false } }));
  await page.goto('/login');
  await expect(page.getByRole('heading', { name: 'Sign in to Faucet' })).toBeVisible();
});

test('switches language without reloading or losing the login form and persists the choice', async ({ page }) => {
  const email = page.locator('input[type="email"]');
  const password = page.locator('input[type="password"]');
  await email.fill('operator@example.test');
  await password.fill('not-a-real-secret');

  await page.getByLabel('Language').selectOption('zh-CN');
  await expect(page.getByRole('heading', { name: '登录 Faucet' })).toBeVisible();
  await expect(page.locator('html')).toHaveAttribute('lang', 'zh-CN');
  await expect(email).toHaveValue('operator@example.test');
  await expect(password).toHaveValue('not-a-real-secret');
  await expect(page.getByRole('button', { name: '登录', exact: true })).toBeVisible();

  const screenshot = path.resolve(process.cwd(), '../../Development/I18n/Screenshots/login-zh-CN.png');
  await page.screenshot({ path: screenshot, fullPage: true });
  await page.reload();
  await expect(page.getByRole('heading', { name: '登录 Faucet' })).toBeVisible();
  await expect(page.locator('html')).toHaveAttribute('lang', 'zh-CN');
  await expect(page.getByLabel('语言')).toHaveValue('zh-CN');
});

test('switches back to English immediately', async ({ page }) => {
  await page.getByLabel('Language').selectOption('zh-CN');
  await page.getByLabel('语言').selectOption('en-US');
  await expect(page.getByRole('heading', { name: 'Sign in to Faucet' })).toBeVisible();
  await expect(page.locator('html')).toHaveAttribute('lang', 'en-US');
  await page.screenshot({ path: path.resolve(process.cwd(), '../../Development/I18n/Screenshots/login-en-US.png'), fullPage: true });
});

test('keeps the language control usable on a narrow screen', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByLabel('Language').selectOption('zh-CN');
  await expect(page.getByLabel('语言')).toBeVisible();
  await expect(page.getByRole('heading', { name: '登录 Faucet' })).toBeVisible();
  await page.screenshot({ path: path.resolve(process.cwd(), '../../Development/I18n/Screenshots/login-mobile-zh-CN.png'), fullPage: true });
});

test('follows the browser language when the preference is set to system', async ({ browser }) => {
  const context = await browser.newContext({ locale: 'zh-CN' });
  const page = await context.newPage();
  await page.addInitScript(() => localStorage.setItem('faucet_locale', 'system'));
  await page.route('**/api/v1/setup', (route) => route.fulfill({ json: { needs_setup: false } }));
  await page.goto('/login');
  await expect(page.getByRole('heading', { name: '登录 Faucet' })).toBeVisible();
  await expect(page.getByLabel('语言')).toHaveValue('system');
  await expect(page.locator('html')).toHaveAttribute('lang', 'zh-CN');
  await context.close();
});

test('falls back to English for an unsupported browser language', async ({ browser }) => {
  const context = await browser.newContext({ locale: 'fr-FR' });
  const page = await context.newPage();
  await page.addInitScript(() => localStorage.setItem('faucet_locale', 'system'));
  await page.route('**/api/v1/setup', (route) => route.fulfill({ json: { needs_setup: false } }));
  await page.goto('/login');
  await expect(page.getByRole('heading', { name: 'Sign in to Faucet' })).toBeVisible();
  await expect(page.getByLabel('Language')).toHaveValue('system');
  await expect(page.locator('html')).toHaveAttribute('lang', 'en-US');
  await context.close();
});

test('first-run setup exposes the switcher and localizes its form', async ({ browser }) => {
  const context = await browser.newContext({ locale: 'en-US' });
  const page = await context.newPage();
  await page.addInitScript(() => localStorage.setItem('faucet_locale', 'system'));
  await page.route('**/api/v1/setup', (route) => route.fulfill({ json: { needs_setup: true } }));
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Welcome to Faucet' })).toBeVisible();
  await page.screenshot({ path: path.resolve(process.cwd(), '../../Development/I18n/Screenshots/setup-en-US.png'), fullPage: true });
  await page.getByLabel('Language').selectOption('zh-CN');
  await expect(page.getByRole('heading', { name: '欢迎使用 Faucet' })).toBeVisible();
  await expect(page.getByRole('button', { name: '创建账户' })).toBeVisible();
  await page.screenshot({ path: path.resolve(process.cwd(), '../../Development/I18n/Screenshots/setup-zh-CN.png'), fullPage: true });
  await context.close();
});

test('renders the Chinese locale across all authenticated pages', async ({ page }) => {
  await page.addInitScript(() => {
    if (!localStorage.getItem('faucet_locale')) localStorage.setItem('faucet_locale', 'en-US');
    localStorage.setItem('faucet_session', 'test-session');
  });
  await page.route('**/api/v1/**', async (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname;
    if (path.endsWith('/setup')) return route.fulfill({ json: { needs_setup: false } });
    if (path.endsWith('/system/info')) return route.fulfill({ json: { version: 'test', drivers: ['sqlite'] } });
    if (path.endsWith('/system/mcp')) return route.fulfill({ json: { server_name: 'Faucet', server_version: 'test', mcp_endpoint: 'http://localhost/mcp', transports: [], tools: [
      { name: 'faucet_search_schema', description: 'Search metadata by name.', read_only: true },
      { name: 'faucet_describe_tables', description: 'Describe selected tables.', read_only: true },
    ], resources: [], services: [] } });
    return route.fulfill({ json: { resource: [] } });
  });

  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();
  await page.screenshot({ path: path.resolve(process.cwd(), '../../Development/I18n/Screenshots/dashboard-en-US.png'), fullPage: true });
  await page.getByLabel('Language').selectOption('zh-CN');
  await expect(page.getByRole('heading', { name: '概览' })).toBeVisible();
  await expect(page.locator('html')).toHaveAttribute('lang', 'zh-CN');
  await expect(page).toHaveTitle('概览 | Faucet');
  await page.screenshot({ path: path.resolve(process.cwd(), '../../Development/I18n/Screenshots/dashboard-zh-CN.png'), fullPage: true });

  const pages = [
    ['/services', '数据源管理'], ['/schema', '数据库架构'], ['/api-explorer', 'API 调试'],
    ['/roles', '角色'], ['/api-keys', 'API 密钥'], ['/mcp-config', 'AI 智能体'], ['/settings', '系统设置'],
  ];
  for (const [url, heading] of pages) {
    await page.locator(`a[href="${url}"]`).first().click();
    await expect(page.getByRole('heading', { name: heading, exact: true })).toBeVisible();
    if (url === '/mcp-config') {
      await expect(page.getByText('在 SQL Server 和 PostgreSQL 系统目录中搜索对象名称、字段名和注释，并按 API 密钥权限过滤结果。')).toBeVisible();
      await expect(page.getByText('读取 1 至 20 张明确指定的数据表的字段、键、索引和注释；逐表检查访问权限。')).toBeVisible();
      await page.getByLabel('语言').selectOption('en-US');
      await expect(page.getByText('Search SQL Server and PostgreSQL catalog names, columns and comments. Results are filtered by API key permissions.')).toBeVisible();
      await page.getByLabel('Language').selectOption('zh-CN');
    }
    await expect(page.locator('html')).toHaveAttribute('lang', 'zh-CN');
    await page.screenshot({ path: path.resolve(process.cwd(), `../../Development/I18n/Screenshots/${url.slice(1)}-zh-CN.png`), fullPage: true });
  }
  await page.getByLabel('语言').selectOption('en-US');
  await expect(page).toHaveTitle('Settings | Faucet');
  const englishHeadings = ['Databases', 'Schema', 'API explorer', 'Roles', 'API keys', 'AI agents', 'Settings'];
  for (const [[url], heading] of pages.map((entry, index) => [entry, englishHeadings[index]] as const)) {
    await page.locator(`a[href="${url}"]`).first().click();
    await expect(page.getByRole('heading', { name: heading, exact: true })).toBeVisible();
    await expect(page.locator('html')).toHaveAttribute('lang', 'en-US');
    await page.screenshot({ path: path.resolve(process.cwd(), `../../Development/I18n/Screenshots/${url.slice(1)}-en-US.png`), fullPage: true });
  }
});
