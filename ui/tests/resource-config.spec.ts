import { test, expect } from '@playwright/test';

test('new data source exposes resource defaults and sends edited seconds to the admin API', async ({ page }) => {
  let created: Record<string, any> | null = null;
  const savedService = {
    id: 7,
    name: 'analytics',
    driver: 'postgres',
    is_active: true,
    read_only: false,
    raw_sql_allowed: false,
    pool: { max_open_conns: 12, max_idle_conns: 4, conn_max_lifetime_seconds: 600, conn_max_idle_time_seconds: 120 },
    timeouts: { connect_timeout_seconds: 10, default_query_timeout_seconds: 45, max_query_timeout_seconds: 90 },
    pool_config_version: 1,
  };

  await page.addInitScript(() => {
    localStorage.setItem('faucet_locale', 'en-US');
    localStorage.setItem('faucet_session', 'test-session');
  });
  await page.route('**/api/v1/**', async (route) => {
    const url = new URL(route.request().url());
    const method = route.request().method();
    if (url.pathname.endsWith('/setup')) return route.fulfill({ json: { needs_setup: false } });
    if (url.pathname.endsWith('/system/info')) return route.fulfill({ json: { version: 'test', drivers: ['postgres'] } });
    if (url.pathname.endsWith('/system/service') && method === 'GET') {
      return route.fulfill({ json: { resource: created ? [savedService] : [] } });
    }
    if (url.pathname.endsWith('/system/connection/test') && method === 'POST') {
      return route.fulfill({ json: { table_count: 1, latency_ms: 2 } });
    }
    if (url.pathname.endsWith('/system/service') && method === 'POST') {
      created = route.request().postDataJSON();
      return route.fulfill({ json: savedService });
    }
    return route.fulfill({ json: { resource: [] } });
  });

  await page.goto('/services?add=1');
  await expect(page.getByRole('heading', { name: 'Add a database' })).toBeVisible();
  await page.getByLabel('API name').fill('analytics');
  await page.getByLabel('Description').fill('华东区域的销售分析库');
  await page.getByRole('button', { name: 'Access and schema options' }).click();

  await expect(page.getByLabel('Maximum open connections')).toHaveValue('10');
  await expect(page.getByLabel('Maximum idle connections')).toHaveValue('2');
  await expect(page.getByLabel('Connection maximum lifetime (seconds)')).toHaveValue('300');
  await expect(page.getByLabel('Connection maximum idle time (seconds)')).toHaveValue('60');
  await expect(page.getByLabel('Database connection timeout (seconds)')).toHaveValue('10');
  await expect(page.getByLabel('Default query timeout (seconds)')).toHaveValue('30');
  await expect(page.getByLabel('Maximum query timeout (seconds)')).toHaveValue('120');

  await page.getByLabel('Maximum open connections').fill('12');
  await page.getByLabel('Maximum idle connections').fill('4');
  await page.getByLabel('Connection maximum lifetime (seconds)').fill('600');
  await page.getByLabel('Connection maximum idle time (seconds)').fill('120');
  await page.getByLabel('Default query timeout (seconds)').fill('45');
  await page.getByLabel('Maximum query timeout (seconds)').fill('90');
  await page.getByRole('button', { name: 'Add database' }).click();

  await expect.poll(() => created).not.toBeNull();
  expect(created?.pool).toEqual({
    max_open_conns: 12,
    max_idle_conns: 4,
    conn_max_lifetime_seconds: 600,
    conn_max_idle_time_seconds: 120,
  });
  expect(created?.timeouts).toEqual({
    connect_timeout_seconds: 10,
    default_query_timeout_seconds: 45,
    max_query_timeout_seconds: 90,
  });
  expect(created?.description).toBe('华东区域的销售分析库');
  await expect(page.getByText('analytics', { exact: true })).toBeVisible();
});
