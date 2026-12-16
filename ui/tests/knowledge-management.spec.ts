import { test, expect } from '@playwright/test';
import { Buffer } from 'node:buffer';

test('previews exact duplicate candidates and applies an explicitly approved knowledge import', async ({ page }) => {
  let applyBody: Record<string, unknown> | null = null;

  await page.addInitScript(() => {
    localStorage.setItem('faucet_locale', 'en-US');
    localStorage.setItem('faucet_session', 'test-session');
  });
  await page.route('**/api/v1/**', async (route) => {
    const url = new URL(route.request().url());
    const method = route.request().method();
    if (url.pathname.endsWith('/setup')) return route.fulfill({ json: { needs_setup: false } });
    if (url.pathname.endsWith('/system/info')) return route.fulfill({ json: { version: 'test', drivers: ['sqlite'] } });
    if (url.pathname.endsWith('/system/service')) {
      return route.fulfill({ json: { resource: [{ name: 'sales_ro', driver: 'sqlite', schema: 'main', is_active: true }] } });
    }
    if (url.pathname.endsWith('/knowledge/service/sales_ro/items')) {
      return route.fulfill({ json: { items: [], total: 0, limit: 50, offset: 0, has_more: false } });
    }
    if (url.pathname.endsWith('/knowledge/service/sales_ro/imports/validate') && method === 'POST') {
      expect(route.request().postDataBuffer()?.toString('utf8')).toContain('faucet.business-knowledge');
      return route.fulfill({ json: {
        plan_token: 'preview-token', file_sha256: 'abc123', expires_in_seconds: 900,
        counts: { create: 1, update: 0, unchanged: 0, duplicate_candidates: 1 },
        items: [{ key: 'invoice-copy', kind: 'A', title: 'Invoice terms', action: 'create', sensitivity: 'internal', targets: [], duplicate_candidates: [{ id: 17, key: 'invoice', state: 'current' }] }],
      } });
    }
    if (url.pathname.endsWith('/knowledge/service/sales_ro/imports') && method === 'POST') {
      applyBody = route.request().postDataJSON();
      return route.fulfill({ json: { applied: 1, unchanged: 0, approved: true } });
    }
    return route.fulfill({ json: { resource: [] } });
  });

  await page.goto('/business-knowledge');
  await page.getByRole('link', { name: 'Business knowledge' }).click();
  await expect(page.getByRole('heading', { name: 'Business knowledge' })).toBeVisible();
  await page.locator('input[type="file"]').setInputFiles({
    name: 'knowledge.json',
    mimeType: 'application/json',
    buffer: Buffer.from(JSON.stringify({ format: 'faucet.business-knowledge', schema_version: '1.0.0', items: [] })),
  });
  await page.getByRole('button', { name: 'Preview import' }).click();
  await expect(page.getByText('Same knowledge content with a different natural key; review manually')).toBeVisible();
  await expect(page.getByText('invoice (#17)')).toBeVisible();
  await page.getByLabel('Approve all created or updated knowledge as the administrator').check();
  await page.getByLabel('Review note').fill('Reviewed with the business owner');
  await page.getByRole('button', { name: 'Import and approve' }).click();
  await expect.poll(() => applyBody).toEqual({ plan_token: 'preview-token', file_sha256: 'abc123', approve: true, review_note: 'Reviewed with the business owner' });
  await expect(page.getByText('Imported and approved by the administrator.')).toBeVisible();
});
