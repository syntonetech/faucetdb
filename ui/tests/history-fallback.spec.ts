import { test, expect } from '@playwright/test';

test('business knowledge survives direct navigation and refresh through the embedded server', async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem('faucet_locale', 'en-US');
    localStorage.setItem('faucet_session', 'test-session');
  });
  await page.route('**/api/v1/**', async (route) => {
    const { pathname } = new URL(route.request().url());
    if (pathname === '/api/v1/setup') return route.fulfill({ json: { needs_setup: false, setup_complete: true } });
    if (pathname === '/api/v1/system/info') return route.fulfill({ json: { version: 'test', drivers: ['sqlite'] } });
    if (pathname === '/api/v1/system/service') {
      return route.fulfill({ json: { resource: [{ name: 'sales_ro', driver: 'sqlite', schema: 'main', is_active: true }] } });
    }
    if (pathname === '/api/v1/system/knowledge/service/sales_ro/items') {
      return route.fulfill({ json: { items: [], total: 0, limit: 50, offset: 0, has_more: false } });
    }
    return route.fulfill({ json: { resource: [] } });
  });

  const homeResponse = await page.goto('/');
  expect(homeResponse?.status()).toBe(200);
  await expect(page.getByRole('link', { name: 'Business knowledge' })).toBeVisible();

  await page.goto('/services');
  await page.getByRole('link', { name: 'Business knowledge' }).click();
  await expect(page).toHaveURL(/\/business-knowledge$/);
  await expect(page.getByRole('heading', { name: 'Business knowledge' })).toBeVisible();

  const directResponse = await page.reload();
  expect(directResponse?.status()).toBe(200);
  await expect(page.getByRole('heading', { name: 'Business knowledge' })).toBeVisible();

  // The editor is transient modal state on the registered page, not a separate
  // URL. Refresh must reload the page successfully and discard unsaved modal state.
  await page.getByRole('button', { name: 'Add knowledge' }).click();
  await expect(page.getByRole('heading', { name: 'Add knowledge' })).toBeVisible();
  const editorRefresh = await page.reload();
  expect(editorRefresh?.status()).toBe(200);
  await expect(page.getByRole('heading', { name: 'Business knowledge' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Add knowledge' })).toHaveCount(0);

  const missingRoute = await page.goto('/definitely-not-a-frontend-route');
  expect(missingRoute?.status()).toBe(200);
  await expect(page.getByRole('heading', { name: "This page doesn't exist" })).toBeVisible();
});

test('sidebar navigation from roles updates the routed page content', async ({ page }) => {
  const pageErrors: string[] = [];
  page.on('pageerror', (error) => pageErrors.push(error.message));
  await page.addInitScript(() => {
    localStorage.setItem('faucet_locale', 'en-US');
    localStorage.setItem('faucet_session', 'test-session');
  });
  await page.route('**/api/v1/**', async (route) => {
    const { pathname } = new URL(route.request().url());
    if (pathname === '/api/v1/setup') return route.fulfill({ json: { needs_setup: false } });
    if (pathname === '/api/v1/system/info') return route.fulfill({ json: { version: 'test', drivers: ['sqlite'] } });
    if (pathname === '/api/v1/system/service') return route.fulfill({ json: { resource: [] } });
    if (pathname === '/api/v1/system/role' || pathname === '/api/v1/system/api-key') {
      return route.fulfill({ json: { resource: [] } });
    }
    if (pathname === '/api/v1/system/permission-catalog') {
      return route.fulfill({ json: { resource: [{
        id: 'procedure.list', name_zh: '查看存储过程列表', name_en: 'List stored procedures',
        description_zh: '', description_en: '', category: 'structure', service_scope: 'one exact data source',
        operations: ['GET'], rules: [{ component: '_proc', verb_mask: 1 }], grantable: true, derived: false,
        mcp_tools: null,
      }] } });
    }
    if (pathname === '/api/v1/system/mcp') {
      return route.fulfill({ json: { mcp_endpoint: 'http://localhost:8080/mcp', tools: [], resources: [], services: [] } });
    }
    if (pathname === '/api/v1/system/knowledge/service/sales_ro/items') {
      return route.fulfill({ json: { items: [], total: 0, limit: 50, offset: 0, has_more: false } });
    }
    return route.fulfill({ json: { resource: [] } });
  });

  const catalogResponse = page.waitForResponse((response) => new URL(response.url()).pathname === '/api/v1/system/permission-catalog');
  await page.goto('/roles');
  const catalog = await catalogResponse;
  expect(catalog.ok()).toBeTruthy();
  expect((await catalog.json()).resource[0].mcp_tools).toBeNull();
  await expect(page.getByRole('heading', { name: 'Roles' })).toBeVisible();
  await expect(page.getByText('Create your first role')).toBeVisible();
  expect(pageErrors).toEqual([]);
  await page.getByRole('link', { name: 'Business knowledge' }).click();
  await expect(page).toHaveURL(/\/business-knowledge$/);
  await expect(page.getByRole('heading', { name: 'Business knowledge' })).toBeVisible();
});

test('MCP config uses the browser origin for the public endpoint', async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem('faucet_locale', 'en-US');
    localStorage.setItem('faucet_session', 'test-session');
  });
  await page.route('**/api/v1/**', async (route) => {
    const { pathname } = new URL(route.request().url());
    if (pathname === '/api/v1/setup') return route.fulfill({ json: { needs_setup: false } });
    if (pathname === '/api/v1/system/info') return route.fulfill({ json: { version: 'test', drivers: ['sqlite'] } });
    if (pathname === '/api/v1/system/mcp') {
      return route.fulfill({ json: {
        mcp_endpoint: 'http://internal-faucet:8080/mcp',
        tools: [], resources: [], services: [],
        transports: [{ type: 'http', endpoint: 'http://internal-faucet:8080/mcp' }],
      } });
    }
    return route.fulfill({ json: { resource: [] } });
  });

  await page.goto('/mcp-config');
  const expectedEndpoint = `${new URL(page.url()).origin}/mcp`;
  await expect(page.locator('code.flex-1')).toHaveText(expectedEndpoint);
});
