import { test, expect, type Page } from '@playwright/test';

const services = [
  { id: 1, name: 'ERP', label: 'ERP production', driver: 'sqlite', is_active: true },
  { id: 2, name: 'Archive', label: 'Archive database', driver: 'sqlite', is_active: true },
];

const catalog = [
  {
    id: 'datasource.info', name_zh: '查看数据源信息', name_en: 'View data-source information',
    description_zh: '可见性由该数据源上的实际规则派生。', description_en: 'Visibility is derived from effective rules on this data source.',
    category: 'datasource', service_scope: 'one exact data source', operations: ['derived visibility'],
    rules: [], grantable: false, derived: true, object_scoped: false, mcp_tools: [],
  },
  {
    id: 'schema.read', name_zh: '查看数据库结构', name_en: 'Read database structure',
    description_zh: '允许列出结构和读取表说明。', description_en: 'Allows listing schemas and reading table descriptions.',
    category: 'structure', service_scope: 'one exact data source', operations: ['GET'],
    rules: [{ component: '_schema', verb_mask: 1 }, { component: '_schema/*', verb_mask: 1 }], grantable: true, derived: false, object_scoped: false, mcp_tools: [],
  },
  {
    id: 'data.read', name_zh: '查询数据', name_en: 'Query data',
    description_zh: '读取获准的数据表。', description_en: 'Read permitted tables.',
    category: 'query', service_scope: 'one exact data source', operations: ['GET'],
    rules: [{ component: '_table', verb_mask: 1 }, { component: '_table/*', verb_mask: 1 }], grantable: true, derived: false, object_scoped: false, mcp_tools: [],
  },
  {
    id: 'sql.execute', name_zh: '执行原始 SQL', name_en: 'Execute raw SQL',
    description_zh: '允许执行数据源配置允许的原始 SQL。', description_en: 'Allows raw SQL when the data source permits it.',
    category: 'query', service_scope: 'one exact data source', operations: ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'],
    rules: [{ component: '_sql', verb_mask: 31 }], grantable: true, derived: false, object_scoped: false, mcp_tools: [],
  },
  {
    id: 'knowledge.read', name_zh: '查看已审核业务知识', name_en: 'Read approved business knowledge',
    description_zh: '读取该数据源中获准的已审核知识。', description_en: 'Read approved knowledge in this data source.',
    category: 'knowledge_read', service_scope: 'one exact data source', operations: ['GET'],
    rules: [
      { component: '_knowledge', verb_mask: 1 },
      { component: '_knowledge/*', verb_mask: 1 },
      { component: '_schema/*', verb_mask: 1 },
    ], grantable: true, derived: false, object_scoped: false, mcp_tools: [],
  },
  {
    id: 'knowledge.create', name_zh: '新增知识', name_en: 'Create knowledge',
    description_zh: '在获准的数据源和对象范围内新增待审核知识。', description_en: 'Create pending knowledge in the granted source and object scope.',
    category: 'knowledge_write', service_scope: 'one exact data source and selected object scope', operations: ['knowledge.create'],
    rules: [{ component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.create' }], grantable: true, derived: false, object_scoped: true, mcp_tools: [],
  },
  {
    id: 'knowledge.key_namespace', name_zh: '查看全服务自然键冲突元数据', name_en: 'View service-wide natural-key conflict metadata',
    description_zh: '只读取自然键冲突元数据，不读取知识内容。', description_en: 'Read natural-key conflict metadata only; this does not read knowledge content.',
    category: 'knowledge_write', service_scope: 'one exact data source', operations: ['knowledge namespace metadata'],
    rules: [{ component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.key_namespace' }], grantable: true, derived: false, object_scoped: false, mcp_tools: [],
  },
  {
    id: 'knowledge.publish', name_zh: '审核发布知识', name_en: 'Review and publish knowledge',
    description_zh: '审核并发布获准范围内的知识。', description_en: 'Review and publish knowledge within the granted scope.',
    category: 'knowledge_publish', service_scope: 'one exact data source and object scope', operations: ['knowledge.publish'],
    rules: [{ component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.publish' }], grantable: true, derived: false, object_scoped: true, mcp_tools: [],
  },
  {
    id: 'data.insert', name_zh: '新增数据', name_en: 'Insert data',
    description_zh: '向获准的数据表新增记录。', description_en: 'Insert records into permitted tables.',
    category: 'write', service_scope: 'one exact data source', operations: ['POST'],
    rules: [{ component: '_table/*', verb_mask: 2 }], grantable: true, derived: false, object_scoped: false, mcp_tools: [],
  },
  {
    id: 'admin.config', name_zh: '管理配置', name_en: 'Manage configuration',
    description_zh: '需要管理员会话，不属于普通角色可授予的规则。', description_en: 'Requires an administrator session and is not grantable to ordinary roles.',
    category: 'admin', service_scope: 'administrator session', operations: [],
    rules: [], grantable: false, derived: false, object_scoped: false, mcp_tools: [],
  },
  {
    id: 'system.audit.read', name_zh: '查看系统审计', name_en: 'Read system audit',
    description_zh: '系统只读目录映射测试条目。', description_en: 'Synthetic read-only catalog mapping for the UI regression test.',
    category: 'admin', service_scope: 'system', operations: ['GET'],
    rules: [{ component: '_system/audit', verb_mask: 1 }], grantable: false, derived: false, object_scoped: false, mcp_tools: [],
  },
];

const role = {
  id: 11,
  name: 'ERP readers',
  description: 'Scope-aware reader',
  is_active: true,
  revision: 1,
  access: [
    { id: 1, role_id: 11, service_name: 'ERP', component: '_table', verb_mask: 1, requestor_mask: 1, filters: [], filter_op: 'AND' },
    { id: 2, role_id: 11, service_name: 'ERP', component: '_table/*', verb_mask: 1, requestor_mask: 1, filters: [], filter_op: 'AND' },
    { id: 3, role_id: 11, service_name: 'ERP', component: '_legacy/private', verb_mask: 0, permission_id: 'legacy.shadow', requestor_mask: 1, filters: [], filter_op: 'AND' },
    { id: 4, role_id: 11, service_name: 'ERP', component: '_system/audit', verb_mask: 1, requestor_mask: 1, filters: [], filter_op: 'AND' },
    { id: 7, role_id: 11, service_name: 'ERP', component: '_knowledge/orders', verb_mask: 0, permission_id: 'knowledge.create', requestor_mask: 1, filters: [], filter_op: 'AND' },
  ],
};

const comparisonRole = {
  id: 12,
  name: 'Archive readers',
  description: 'Reader scoped to Archive',
  is_active: true,
  revision: 3,
  access: [
    { id: 5, role_id: 12, service_name: 'Archive', component: '_table', verb_mask: 1, requestor_mask: 1, filters: [], filter_op: 'AND' },
    { id: 6, role_id: 12, service_name: 'Archive', component: '_table/*', verb_mask: 1, requestor_mask: 1, filters: [], filter_op: 'AND' },
    { id: 8, role_id: 12, service_name: 'ERP', component: '_knowledge/invoices', verb_mask: 0, permission_id: 'knowledge.create', requestor_mask: 1, filters: [], filter_op: 'AND' },
  ],
};

async function openEditor(page: Page, locale: 'en-US' | 'zh-CN' = 'en-US') {
  await page.addInitScript((language) => {
    localStorage.setItem('faucet_locale', language);
    localStorage.setItem('faucet_session', 'test-session');
  }, locale);
  await page.route('**/api/v1/**', async (route) => {
    const { pathname } = new URL(route.request().url());
    const method = route.request().method();
    if (pathname === '/api/v1/setup') return route.fulfill({ json: { needs_setup: false } });
    if (pathname === '/api/v1/system/info') return route.fulfill({ json: { version: 'test', drivers: ['sqlite'] } });
    if (pathname === '/api/v1/system/role' && method === 'GET') return route.fulfill({ json: { resource: [role, comparisonRole] } });
    if (pathname === '/api/v1/system/api-key') return route.fulfill({ json: { resource: [{ id: 1, role_id: 11, is_active: true }] } });
    if (pathname === '/api/v1/system/service') return route.fulfill({ json: { resource: services } });
    if (pathname === '/api/v1/system/permission-catalog') return route.fulfill({ json: { resource: catalog } });
    return route.fulfill({ json: { resource: [] } });
  });
  await page.goto('/roles');
  await page.getByRole('button', { name: locale === 'zh-CN' ? '编辑' : 'Edit' }).first().click();
}

test('English permission matrix, business comparison, raw rules, and preview share the catalog', async ({ page }) => {
  await openEditor(page);
  const body = page.locator('body');
  await expect(body).toContainText('Knowledge Reading');
  await expect(body).toContainText('Knowledge Maintenance');
  await expect(body).toContainText('Knowledge Review and Publishing');
  await expect(body).toContainText('Data writes and schema changes');
  await expect(body).toContainText('Administration');
  expect(await body.innerText()).not.toContain('roles.permissionCategory.');
  expect(await body.innerText()).not.toContain('_table/*');

  await page.getByLabel('Compare with another role').selectOption('12');
  await expect(page.getByRole('heading', { name: 'Compare business permissions' })).toBeVisible();
  await expect(body).toContainText('Only the current role allows');
  await expect(body).toContainText('Only the compared role allows');
  await expect(body).toContainText('Authorization scope differs');
  await page.getByLabel('Filter by data source').selectOption('ERP');
  await page.getByLabel('Filter by business category').selectOption('query');
  await expect(body).toContainText('Database queries');
  await expect(body).toContainText('Query data');
  await page.getByLabel('Show differences only').uncheck();
  await expect(body).toContainText('Same for both');
  await page.getByText(/Raw rule differences/).click();
  await expect(body).toContainText('Custom rule');

  await page.getByText('What this role allows').click();
  await expect(body).toContainText('Read permitted tables.');
  await page.getByText(/Advanced details: raw rules/).click();
  await expect(body).toContainText('_table/*');

  await page.getByText(/Underlying access rules/).click();
  await expect(body).toContainText('Custom rule');
  await expect(body).toContainText('This rule is not mapped to the business permission catalog.');
  await expect(body).toContainText('This catalog rule is derived by the system or is not grantable');
});

test('Chinese permission management regions use business labels and never expose catalog keys', async ({ page }) => {
  await openEditor(page, 'zh-CN');
  const body = page.locator('body');
  await expect(body).toContainText('业务知识读取');
  await expect(body).toContainText('业务知识维护');
  await expect(body).toContainText('知识审核发布');
  await expect(body).toContainText('数据写入与结构变更');
  await expect(body).toContainText('管理配置');
  expect(await body.innerText()).not.toContain('roles.permissionCategory.');
  await page.getByLabel('与其他角色比较').selectOption('12');
  await expect(body).toContainText('按业务权限比较角色');
  await expect(body).toContainText('仅当前角色有');
  await page.getByText('此角色的权限预览').click();
  await expect(body).toContainText('预览依据当前角色规则');
  await page.getByText(/底层访问规则/).click();
  await expect(body).toContainText('自定义规则');
  await expect(body).toContainText('查看原始规则与高级信息');
});

test('unknown rules remain unchanged while identified read-only rules have no edit or remove control', async ({ page }) => {
  let updateBody: Record<string, any> | null = null;
  await openEditor(page);
  await page.route('**/api/v1/system/role/11', async (route) => {
    if (route.request().method() === 'PUT') {
      updateBody = route.request().postDataJSON();
      return route.fulfill({ json: { ...role, ...updateBody, revision: 2 } });
    }
    return route.fallback();
  });
  await page.getByText(/Underlying access rules/).click();
  const customRule = page.locator('fieldset').filter({ hasText: 'Custom rule' }).first();
  await expect(customRule.getByRole('button', { name: 'Explicitly edit this custom rule' })).toBeVisible();
  const readonlyRule = page.locator('fieldset').filter({ hasText: 'Read system audit' });
  await expect(readonlyRule).toContainText('This catalog rule is derived by the system or is not grantable');
  await expect(readonlyRule.getByRole('button')).toHaveCount(0);

  await page.getByRole('button', { name: 'Save', exact: true }).click();
  const preservedRules = role.access.map(({ id, role_id, ...rule }) => rule);
  await expect.poll(() => updateBody?.access).toEqual(preservedRules);
  expect(updateBody?.access).toContainEqual(preservedRules[2]);
  expect(updateBody?.access).toContainEqual(preservedRules[3]);
});
