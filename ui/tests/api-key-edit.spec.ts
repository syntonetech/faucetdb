import { test, expect } from '@playwright/test';

test('renames an API key and clears its description without rotating it', async ({ page }) => {
  let keyRecord: Record<string, any> = {
    id: 12,
    label: 'Old finance client',
    description: '旧说明',
    key_prefix: 'faucet_12',
    role_id: 3,
    role_name: 'Read only',
    is_active: true,
    created_at: '2026-12-01T00:00:00Z',
    expires_at: '2027-01-01T00:00:00Z',
  };
  let updateBody: Record<string, unknown> | null = null;

  await page.addInitScript(() => {
    localStorage.setItem('faucet_locale', 'en-US');
    localStorage.setItem('faucet_session', 'test-session');
  });
  await page.route('**/api/v1/**', async (route) => {
    const url = new URL(route.request().url());
    const method = route.request().method();
    if (url.pathname.endsWith('/setup')) return route.fulfill({ json: { needs_setup: false } });
    if (url.pathname.endsWith('/system/info')) return route.fulfill({ json: { version: 'test', drivers: ['postgres'] } });
    if (url.pathname.endsWith('/system/api-key') && method === 'GET') {
      return route.fulfill({ json: { resource: [keyRecord] } });
    }
    if (url.pathname.endsWith('/system/api-key/12') && method === 'PUT') {
      updateBody = route.request().postDataJSON();
      keyRecord = { ...keyRecord, ...updateBody };
      return route.fulfill({ json: keyRecord });
    }
    if (url.pathname.endsWith('/system/role')) {
      return route.fulfill({ json: { resource: [{ id: 3, name: 'Read only', is_active: true, access: [] }] } });
    }
    if (url.pathname.endsWith('/system/service')) return route.fulfill({ json: { resource: [] } });
    return route.fulfill({ json: { resource: [] } });
  });

  await page.goto('/');
  await page.locator('a[href="/api-keys"]').first().click();
  await expect(page.getByText('旧说明')).toBeVisible();
  await page.getByRole('button', { name: 'Edit' }).click();
  await page.getByLabel('Name').fill('East China reports');
  await page.getByLabel('Description').fill('');
  await page.getByRole('button', { name: 'Save' }).click();

  await expect.poll(() => updateBody).toEqual({ label: 'East China reports', description: '' });
  await expect(page.getByRole('heading', { name: 'East China reports' })).toBeVisible();
  await expect(page.getByText('旧说明')).toHaveCount(0);
});
