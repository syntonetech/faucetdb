import { test, expect } from '@playwright/test';

test('API keys can be permanently removed only after revocation', async ({ page }) => {
  let keys: Record<string, any>[] = [
    { id: 1, label: 'Active client', key_prefix: 'faucet_a', role_id: 3, is_active: true, created_at: '2026-12-01T00:00:00Z' },
    { id: 2, label: 'Revoked client', key_prefix: 'faucet_r', role_id: 3, is_active: false, created_at: '2026-12-02T00:00:00Z' },
  ];
  const permanentDeletes: string[] = [];

  await page.addInitScript(() => {
    localStorage.setItem('faucet_locale', 'en-US');
    localStorage.setItem('faucet_session', 'test-session');
  });
  await page.route('**/api/v1/**', async (route) => {
    const url = new URL(route.request().url());
    const method = route.request().method();
    if (url.pathname.endsWith('/setup')) return route.fulfill({ json: { needs_setup: false } });
    if (url.pathname.endsWith('/system/info')) return route.fulfill({ json: { version: 'test', drivers: ['postgres'] } });
    if (url.pathname.endsWith('/system/api-key') && method === 'GET') return route.fulfill({ json: { resource: keys } });
    if (url.pathname.endsWith('/system/role')) return route.fulfill({ json: { resource: [{ id: 3, name: 'Read only', is_active: true, access: [] }] } });
    if (url.pathname.endsWith('/system/service')) return route.fulfill({ json: { resource: [] } });
    if (method === 'DELETE' && url.pathname.endsWith('/api-key/2/permanent')) {
      permanentDeletes.push(url.pathname);
      keys = keys.filter((key) => key.id !== 2);
      return route.fulfill({ json: { success: true } });
    }
    return route.fulfill({ json: { resource: [] } });
  });

  await page.goto('/');
  await page.locator('a[href="/api-keys"]').first().click();
  await expect(page.getByRole('heading', { name: 'Active client' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Permanently delete key' })).toHaveCount(0);

  await page.getByRole('button', { name: 'Show 1 revoked keys' }).click();
  await page.getByRole('button', { name: 'Permanently delete key' }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('heading', { name: 'Permanently delete Revoked client?' })).toBeVisible();
  await expect(dialog.getByText(/cannot be undone/i)).toBeVisible();
  await dialog.getByRole('button', { name: 'Permanently delete key' }).click();

  await expect.poll(() => permanentDeletes).toEqual(['/api/v1/system/api-key/2/permanent']);
  await expect(page.getByRole('heading', { name: 'Revoked client' })).toHaveCount(0);
});

test('roles must be inactive and have no key references before permanent deletion', async ({ page }) => {
  let roles: Record<string, any>[] = [
    { id: 1, name: 'Active role', is_active: true, access: [] },
    { id: 2, name: 'Role with key', is_active: false, access: [] },
    { id: 3, name: 'Unused role', is_active: false, access: [] },
  ];
  const keys = [{ id: 11, role_id: 2, is_active: false }];
  const calls: string[] = [];

  await page.addInitScript(() => {
    localStorage.setItem('faucet_locale', 'en-US');
    localStorage.setItem('faucet_session', 'test-session');
  });
  await page.route('**/api/v1/**', async (route) => {
    const url = new URL(route.request().url());
    const method = route.request().method();
    if (url.pathname.endsWith('/setup')) return route.fulfill({ json: { needs_setup: false } });
    if (url.pathname.endsWith('/system/info')) return route.fulfill({ json: { version: 'test', drivers: ['postgres'] } });
    if (url.pathname.endsWith('/system/role') && method === 'GET') return route.fulfill({ json: { resource: roles } });
    if (url.pathname.endsWith('/system/api-key')) return route.fulfill({ json: { resource: keys } });
    if (url.pathname.endsWith('/system/service')) return route.fulfill({ json: { resource: [] } });
    if (method === 'PUT' && url.pathname.endsWith('/system/role/1')) {
      calls.push(`PUT ${url.pathname}`);
      roles = roles.map((role) => role.id === 1 ? { ...role, ...route.request().postDataJSON() } : role);
      return route.fulfill({ json: roles[0] });
    }
    if (method === 'DELETE' && url.pathname.endsWith('/system/role/3')) {
      calls.push(`DELETE ${url.pathname}`);
      roles = roles.filter((role) => role.id !== 3);
      return route.fulfill({ json: { success: true } });
    }
    return route.fulfill({ json: { resource: [] } });
  });

  await page.goto('/');
  await page.locator('a[href="/roles"]').first().click();
  await page.getByRole('button', { name: 'Deactivate role' }).click();
  const deactivateDialog = page.getByRole('dialog');
  await expect(deactivateDialog.getByRole('heading', { name: 'Deactivate Active role?' })).toBeVisible();
  await deactivateDialog.getByRole('button', { name: 'Deactivate role' }).click();
  await expect.poll(() => calls).toEqual(['PUT /api/v1/system/role/1']);

  await page.getByRole('button', { name: 'Permanently delete Role with key?' }).click();
  const dependencyDialog = page.getByRole('dialog');
  await expect(dependencyDialog.getByText(/Revoke and permanently delete every API key/i)).toBeVisible();
  await dependencyDialog.getByRole('button', { name: 'Done' }).click();
  await expect(calls).toHaveLength(1);

  await page.getByRole('button', { name: 'Permanently delete Unused role?' }).click();
  const deleteDialog = page.getByRole('dialog');
  await expect(deleteDialog.getByText(/permission rules.*cannot be undone/i)).toBeVisible();
  await deleteDialog.getByRole('button', { name: 'Delete role permanently' }).click();
  await expect.poll(() => calls).toEqual(['PUT /api/v1/system/role/1', 'DELETE /api/v1/system/role/3']);
  await expect(page.getByRole('heading', { name: 'Unused role' })).toHaveCount(0);
});
