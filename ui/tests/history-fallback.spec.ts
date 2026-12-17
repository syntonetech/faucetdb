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
