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
    buffer: Buffer.from(JSON.stringify({ format: 'faucet.business-knowledge', schema_version: '1.0.0', items: [{
      key: 'invoice-copy', kind: 'A', locale: 'en-US', title: 'Invoice terms', description: 'Terms for invoices',
      aliases: [], targets: [], sensitivity: 'internal', source: { type: 'manual' }, payload_schema_version: '1.0.0',
      payload: { system_name: 'Billing' },
    }] })),
  });
  await page.getByRole('button', { name: 'Preview import' }).click();
  await expect(page.getByTestId('knowledge-import-preview-kind')).toHaveText('Data Source Knowledge');
  await expect(page.getByText('Same knowledge content with a different natural key; review manually')).toBeVisible();
  await expect(page.getByText('invoice (#17)')).toBeVisible();
  await page.getByRole('button', { name: 'Inspect full JSON' }).click();
  const importDetails = page.getByTestId('knowledge-import-detail-summary');
  await expect(page.getByTestId('knowledge-import-detail-kind')).toHaveText('Data Source Knowledge');
  await expect(page.locator('pre').filter({ hasText: '"kind": "A"' })).toBeVisible();
  await page.getByLabel('Approve all created or updated knowledge as the administrator').check();
  await page.getByLabel('Review note').fill('Reviewed with the business owner');
  await page.getByRole('button', { name: 'Import and approve' }).click();
  await expect.poll(() => applyBody).toEqual({ plan_token: 'preview-token', file_sha256: 'abc123', approve: true, review_note: 'Reviewed with the business owner' });
  await expect(page.getByText('Imported and approved by the administrator.')).toBeVisible();
});

test('uses descriptive type names in filters, rows, and review previews while sending schema codes', async ({ page }) => {
  const queriedKinds: string[] = [];
  let previewBody: Record<string, unknown> | null = null;
  const knowledgeItem = (id: number, kind: string, title: string, artifactType?: string) => ({
    id, key: title.toLowerCase().replaceAll(' ', '-'), kind, locale: 'en-US', title, description: 'Test knowledge',
    aliases: [], targets: [], sensitivity: kind === 'E' ? 'restricted' : 'internal', source: { type: 'manual' },
    payload_schema_version: '1.0.0', payload: artifactType ? { artifact_type: artifactType } : {},
    revision: 1, review_status: 'needs_review', state: 'current', exposure: 'internal',
  });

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
      const kind = url.searchParams.get('kind') || '';
      queriedKinds.push(kind);
      const item = kind === 'B'
        ? knowledgeItem(12, 'B', 'Invoice table')
        : knowledgeItem(11, 'E', 'Invoice query', 'verified_sql');
      return route.fulfill({ json: { items: [item], total: 1, limit: 50, offset: 0, has_more: false } });
    }
    if (url.pathname.endsWith('/knowledge/service/sales_ro/review/preview') && method === 'POST') {
      previewBody = route.request().postDataJSON();
      return route.fulfill({ json: { plan_token: 'review-token', action: 'approve', count: 1, items: [{ id: 11, key: 'invoice-query', kind: 'E', revision: 1, review_status: 'needs_review' }] } });
    }
    return route.fulfill({ json: { resource: [] } });
  });

  await page.goto('/business-knowledge');
  await page.getByRole('link', { name: 'Business knowledge' }).click();
  const kindFilter = page.getByLabel('Knowledge type');
  const kindOptions = kindFilter.locator('option');
  await expect(kindOptions.nth(1)).toHaveText('Data Source Knowledge');
  await expect(kindOptions.nth(2)).toHaveText('Table & View Knowledge');
  await expect(kindOptions.nth(3)).toHaveText('Column Knowledge');
  await expect(kindOptions.nth(4)).toHaveText('Business Relationships');
  await expect(kindOptions.nth(5)).toHaveText('Business Rules & Query Knowledge');
  await expect(page.getByRole('table').getByText('Business Rules & Query Knowledge', { exact: true })).toBeVisible();
  await expect(page.getByText('Verified SQL', { exact: true })).toBeVisible();
  await expect(page.getByText('E', { exact: true })).toHaveCount(0);

  const knowledgeRow = page.getByRole('row', { name: /Invoice query/ });
  await knowledgeRow.getByRole('button', { name: 'Edit' }).click();
  const selectedDetails = page.getByRole('dialog').getByTestId('knowledge-editor-kind-summary');
  await expect(selectedDetails).toContainText('Business Rules & Query Knowledge');
  await expect(selectedDetails).toContainText('Verified SQL');
  await expect(selectedDetails).toContainText('Internal type codes A–E are retained in imported and exported JSON and API data.');
  const selectedJson = page.getByRole('dialog').getByRole('textbox', { name: 'Knowledge item JSON' });
  expect(JSON.parse(await selectedJson.inputValue()).kind).toBe('E');
  await page.getByRole('dialog').getByRole('button', { name: 'Close' }).click();

  await knowledgeRow.getByRole('checkbox').check();
  await page.getByRole('button', { name: 'Review and approve' }).click();
  await expect.poll(() => previewBody).toEqual({ action: 'approve', ids: [11] });
  await expect(page.getByTestId('knowledge-review-preview-kind')).toHaveText('Business Rules & Query Knowledge');
  await expect(page.getByText('E', { exact: true })).toHaveCount(0);

  await kindFilter.selectOption('B');
  await expect.poll(() => queriedKinds.at(-1)).toBe('B');
  await expect(page.getByRole('table').getByText('Table & View Knowledge', { exact: true })).toBeVisible();
  await expect(page.getByText('B', { exact: true })).toHaveCount(0);

  await page.getByRole('button', { name: 'Add knowledge' }).click();
  const editor = page.getByRole('dialog');
  const editorKind = editor.getByLabel('Knowledge type');
  await editorKind.selectOption('E');
  await expect(editor.getByTestId('knowledge-editor-kind-summary')).toContainText('Business Rules & Query Knowledge');
  await expect(editor.getByTestId('knowledge-editor-kind-summary')).toContainText('Business Term');
  const editorJson = editor.getByRole('textbox', { name: 'Knowledge item JSON' });
  const editorValue = JSON.parse(await editorJson.inputValue());
  expect(editorValue.kind).toBe('E');
  expect(editorValue.payload.artifact_type).toBe('business_term');
  editorValue.payload.artifact_type = 'query_template';
  await editorJson.fill(JSON.stringify(editorValue, null, 2));
  await expect(editor.getByTestId('knowledge-editor-kind-summary')).toContainText('Query Template');
});

test('localizes business knowledge review and import enums without changing request codes', async ({ page }) => {
  let reviewBody: Record<string, unknown> | null = null;
  await page.addInitScript(() => {
    localStorage.setItem('faucet_locale', 'zh-CN');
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
      return route.fulfill({ json: { items: [{
        id: 11, key: 'invoice-terms', kind: 'A', locale: 'en-US', title: 'Invoice terms', description: 'Test knowledge',
        aliases: [], targets: [], sensitivity: 'internal', source: { type: 'manual' }, payload_schema_version: '1.0.0',
        payload: { system_name: 'Billing' }, revision: 1, review_status: 'needs_review', state: 'current', exposure: 'internal',
      }], total: 1, limit: 50, offset: 0, has_more: false } });
    }
    if (url.pathname.endsWith('/knowledge/service/sales_ro/imports/validate') && method === 'POST') {
      return route.fulfill({ json: {
        plan_token: 'preview-token', file_sha256: 'abc123', expires_in_seconds: 900,
        counts: { create: 1, update: 0, unchanged: 0, duplicate_candidates: 0 },
        items: [{ key: 'invoice-copy', kind: 'A', title: 'Invoice terms', action: 'create', sensitivity: 'internal', existing_sensitivity: 'public', targets: [] }],
      } });
    }
    if (url.pathname.endsWith('/knowledge/service/sales_ro/review/preview') && method === 'POST') {
      reviewBody = route.request().postDataJSON();
      return route.fulfill({ json: { plan_token: 'review-token', action: 'revoke', count: 1, items: [{ id: 11, key: 'invoice-terms', kind: 'A', revision: 1, review_status: 'verified' }] } });
    }
    return route.fulfill({ json: { resource: [] } });
  });

  await page.goto('/business-knowledge');
  await expect(page.getByRole('heading', { name: '业务知识' })).toBeVisible();
  await page.locator('input[type="file"]').setInputFiles({
    name: 'knowledge.json',
    mimeType: 'application/json',
    buffer: Buffer.from(JSON.stringify({ format: 'faucet.business-knowledge', schema_version: '1.0.0', items: [{
      key: 'invoice-copy', kind: 'A', locale: 'en-US', title: 'Invoice terms', description: 'Terms for invoices',
      aliases: [], targets: [], sensitivity: 'internal', source: { type: 'manual' }, payload_schema_version: '1.0.0',
      payload: { system_name: 'Billing' },
    }] })),
  });
  await page.getByRole('button', { name: '预览导入' }).click();
  const preview = page.getByTestId('knowledge-import-preview-item');
  await expect(preview).toContainText('新增');
  await expect(preview).toContainText('数据源知识');
  await expect(preview).toContainText('敏感等级: 内部 (原为: 公开)');

  const itemRow = page.getByRole('row', { name: /Invoice terms/ });
  await itemRow.getByRole('checkbox').check();
  await page.getByRole('button', { name: '批量撤销审核' }).click();
  await expect(page.getByRole('heading', { name: /撤销审核/ })).toBeVisible();
  await expect.poll(() => reviewBody).toEqual({ action: 'revoke', ids: [11] });
});
