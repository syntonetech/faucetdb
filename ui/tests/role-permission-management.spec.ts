import { test, expect } from '@playwright/test';

const services = [{ id: 2, name: 'Orders', label: 'Orders DB', driver: 'postgres', is_active: true }];
const role = {
  id: 11,
  name: 'Read only',
  description: 'Current reader',
  is_active: true,
  revision: 1,
  access: [{ id: 5, role_id: 11, service_name: 'Orders', component: '_knowledge/跨对象', verb_mask: 1, requestor_mask: 1, filters: [], filter_op: 'AND' }],
};
const catalog = [{
  id: 'data.read',
  name_zh: '查询数据',
  name_en: 'Query data',
  description_zh: '读取获准数据表。',
  description_en: 'Read permitted tables.',
  category: 'query',
  service_scope: 'one exact data source',
  operations: ['GET'],
  rules: [{ component: '_table', verb_mask: 1 }, { component: '_table/*', verb_mask: 1 }],
  grantable: true,
  derived: false,
  mcp_tools: ['faucet_list_tables', 'faucet_query'],
}];

async function openRoles(page: import('@playwright/test').Page, roleData: Record<string, any>[] = [role], permissionCatalog: Record<string, any>[] = catalog) {
  await page.addInitScript(() => {
    localStorage.setItem('faucet_locale', 'en-US');
    localStorage.setItem('faucet_session', 'test-session');
  });
  await page.route('**/api/v1/**', async (route) => {
    const url = new URL(route.request().url());
    const method = route.request().method();
    if (url.pathname.endsWith('/setup')) return route.fulfill({ json: { needs_setup: false } });
    if (url.pathname.endsWith('/system/info')) return route.fulfill({ json: { version: 'test', drivers: ['postgres'] } });
    if (url.pathname.endsWith('/system/role') && method === 'GET') return route.fulfill({ json: { resource: roleData } });
    if (url.pathname.endsWith('/system/api-key') && method === 'GET') return route.fulfill({ json: { resource: [
      { id: 1, label: 'Active key', role_id: 11, is_active: true },
      { id: 2, label: 'Revoked key', role_id: 11, is_active: false },
    ] } });
    if (url.pathname.endsWith('/system/service')) return route.fulfill({ json: { resource: services } });
    if (url.pathname.endsWith('/system/permission-catalog')) return route.fulfill({ json: { resource: permissionCatalog } });
    if (url.pathname.endsWith('/_table')) return route.fulfill({ json: { resource: [{ name: 'orders' }, { name: 'invoices' }] } });
    return route.fulfill({ json: { resource: [] } });
  });
  await page.goto('/');
  await page.locator('a[href="/roles"]').first().click();
}

test('grants a business permission by data source and previews affected keys and rules', async ({ page }) => {
  let updateBody: Record<string, any> | null = null;
  await openRoles(page);
  await page.route('**/api/v1/system/role/11', async (route) => {
    if (route.request().method() === 'PUT') {
      updateBody = route.request().postDataJSON();
      return route.fulfill({ json: { ...role, ...updateBody, revision: 2 } });
    }
    return route.fallback();
  });
  await page.getByRole('button', { name: 'Edit' }).click();

  const queryGroup = page.locator('summary').filter({ hasText: 'Database queries' }).first();
  await queryGroup.click();
  await page.getByRole('button', { name: /Orders: Query data — Not granted/ }).click();
  await expect(page.getByText('Associated API keys: 2 (including revoked keys)')).toBeVisible();
  await expect(page.getByText('2 added, 0 removed')).toBeVisible();

  await page.getByRole('button', { name: 'Save', exact: true }).click();
  const confirmation = page.getByRole('dialog');
  await expect(confirmation.getByRole('heading', { name: 'Confirm this permission change?' })).toBeVisible();
  await confirmation.getByRole('button', { name: 'Confirm and save' }).click();

  await expect.poll(() => updateBody).toEqual({
    name: 'Read only',
    description: 'Current reader',
    is_active: true,
    access: [
      { service_name: 'Orders', component: '_knowledge/跨对象', verb_mask: 1, requestor_mask: 1, filters: [], filter_op: 'AND' },
      { service_name: 'Orders', component: '_table', verb_mask: 1, requestor_mask: 1, filters: [], filter_op: 'AND' },
      { service_name: 'Orders', component: '_table/*', verb_mask: 1, requestor_mask: 1, filters: [], filter_op: 'AND' },
    ],
    revision: 1,
  });
});

test('replaces a service-wide knowledge capability with an object-scoped grant', async ({ page }) => {
  const editorRole = {
    ...role,
    access: [{ id: 9, role_id: 11, service_name: 'Orders', component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.create', requestor_mask: 1, filters: [], filter_op: 'AND' }],
  };
  const knowledgeCatalog = [{
    id: 'knowledge.create',
    name_zh: '新增知识',
    name_en: 'Create knowledge',
    description_zh: '在授权范围新增知识。',
    description_en: 'Create knowledge in the granted scope.',
    category: 'knowledge',
    service_scope: 'one exact data source and selected object scope',
    operations: ['knowledge capability'],
    rules: [{ component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.create' }],
    grantable: true,
    derived: false,
    object_scoped: true,
    mcp_tools: ['faucet_create_knowledge'],
  }, {
    id: 'knowledge.key_namespace',
    name_zh: '查看全服务自然键冲突元数据',
    name_en: 'View service-wide natural-key conflict metadata',
    description_zh: '只允许识别全服务自然键冲突。',
    description_en: 'Allows identifying service-wide natural-key conflicts only.',
    category: 'knowledge',
    service_scope: 'one exact data source; entire natural-key namespace',
    operations: ['knowledge namespace metadata'],
    rules: [{ component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.key_namespace' }],
    grantable: true,
    derived: false,
    object_scoped: false,
    mcp_tools: [],
  }];
  let updateBody: Record<string, any> | null = null;
  await openRoles(page, [editorRole], knowledgeCatalog);
  await page.route('**/api/v1/system/role/11', async (route) => {
    if (route.request().method() === 'PUT') {
      updateBody = route.request().postDataJSON();
      return route.fulfill({ json: { ...editorRole, ...updateBody, revision: 2 } });
    }
    return route.fallback();
  });
  await page.getByRole('button', { name: 'Edit' }).click();
  const objectScope = page.getByRole('region', { name: 'Grant knowledge permissions to selected objects' });
  await expect(objectScope.getByRole('combobox').nth(1).locator('option[value="knowledge.key_namespace"]')).toHaveCount(0);
  await objectScope.getByRole('combobox').nth(0).selectOption('Orders');
  await objectScope.getByRole('combobox').nth(1).selectOption('knowledge.create');
  await objectScope.getByRole('combobox').nth(2).selectOption('orders');
  await page.getByRole('button', { name: 'Add scoped permission' }).click();
  await expect(page.getByText('Orders · Create knowledge · orders')).toBeVisible();
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Confirm and save' }).click();
  await expect.poll(() => updateBody?.access).toEqual([
    { service_name: 'Orders', component: '_knowledge/orders', verb_mask: 0, permission_id: 'knowledge.create', requestor_mask: 1, filters: [], filter_op: 'AND' },
  ]);
});

test('grants natural-key conflict metadata at exact data-source scope', async ({ page }) => {
  const emptyRole = { ...role, access: [] };
  const namespaceCatalog = [{
    id: 'knowledge.create',
    name_zh: '新增知识',
    name_en: 'Create knowledge',
    description_zh: '在获准范围新增知识。',
    description_en: 'Create knowledge in the granted scope.',
    category: 'knowledge',
    service_scope: 'one exact data source and selected object scope',
    operations: ['knowledge capability'],
    rules: [{ component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.create' }],
    grantable: true,
    derived: false,
    object_scoped: true,
    mcp_tools: ['faucet_create_knowledge'],
  }, {
    id: 'knowledge.key_namespace',
    name_zh: '查看全服务自然键冲突元数据',
    name_en: 'View service-wide natural-key conflict metadata',
    description_zh: '只允许识别全服务自然键冲突。',
    description_en: 'Allows identifying service-wide natural-key conflicts only.',
    category: 'knowledge',
    service_scope: 'one exact data source; entire natural-key namespace',
    operations: ['knowledge namespace metadata'],
    rules: [{ component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.key_namespace' }],
    grantable: true,
    derived: false,
    object_scoped: false,
    mcp_tools: [],
  }];
  let updateBody: Record<string, any> | null = null;
  await openRoles(page, [emptyRole], namespaceCatalog);
  await page.route('**/api/v1/system/role/11', async (route) => {
    if (route.request().method() === 'PUT') {
      updateBody = route.request().postDataJSON();
      return route.fulfill({ json: { ...emptyRole, ...updateBody, revision: 2 } });
    }
    return route.fallback();
  });
  await page.getByRole('button', { name: 'Edit' }).click();
  await page.getByText('Business knowledge (2)', { exact: false }).click();
  await page.getByRole('button', { name: /Orders: View service-wide natural-key conflict metadata — Not granted/ }).click();
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Confirm and save' }).click();
  await expect.poll(() => updateBody?.access).toEqual([
    { service_name: 'Orders', component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.key_namespace', requestor_mask: 1, filters: [], filter_op: 'AND' },
  ]);
});

test('copies a role policy without copying credentials', async ({ page }) => {
  const sourceRole = {
    ...role,
    access: [{ id: 1, role_id: 11, service_name: 'Orders', component: '_table/*', verb_mask: 1, requestor_mask: 1, filters: [], filter_op: 'AND' }],
  };
  let createBody: Record<string, any> | null = null;
  let keyCreationCalls = 0;
  await openRoles(page, [sourceRole]);
  await page.getByRole('button', { name: 'Copy' }).click();
  await expect(page.getByText('The role name, description and permission rules were copied.', { exact: false })).toBeVisible();
  await expect(page.getByLabel('Name')).toHaveValue('Read only copy');

  page.route('**/api/v1/system/role', async (route) => {
    if (route.request().method() === 'POST') {
      createBody = route.request().postDataJSON();
      return route.fulfill({ status: 201, json: { id: 12, ...createBody, revision: 1 } });
    }
    return route.fallback();
  });
  page.route('**/api/v1/system/api-key', async (route) => {
    if (route.request().method() === 'POST') keyCreationCalls++;
    return route.fallback();
  });

  await page.getByRole('dialog').getByRole('button', { name: 'Create role', exact: true }).click();
  await expect.poll(() => createBody).toMatchObject({
    name: 'Read only copy',
    description: 'Current reader',
    access: [{ service_name: 'Orders', component: '_table/*', verb_mask: 1 }],
  });
  expect(createBody).not.toHaveProperty('api_keys');
  expect(createBody).not.toHaveProperty('key_hash');
  expect(createBody).not.toHaveProperty('credentials');
  expect(keyCreationCalls).toBe(0);
});
