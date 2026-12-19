import test from 'node:test';
import assert from 'node:assert/strict';
import {
  classifyRule,
  permissionCategoryLabel,
  permissionCoverage,
  permissionDescription,
  permissionName,
  permissionRuleReason,
  permissionScopeSignature,
  rewriteRules,
} from '../permission-catalog.ts';

const catalog = [
  {
    id: 'data.read', name_zh: '查询数据', name_en: 'Query data',
    description_zh: '读取获准的数据表。', description_en: 'Read permitted tables.',
    category: 'query', service_scope: 'one exact source', operations: ['GET'],
    rules: [{ component: '_table', verb_mask: 1 }, { component: '_table/*', verb_mask: 1 }],
    grantable: true, derived: false, object_scoped: false,
  },
  {
    id: 'knowledge.create', name_zh: '新增知识', name_en: 'Create knowledge',
    description_zh: '在授权对象范围新增待审核知识。', description_en: 'Create pending knowledge in the granted object scope.',
    category: 'knowledge_write', service_scope: 'one exact source and object', operations: ['knowledge.create'],
    rules: [{ component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.create' }],
    grantable: true, derived: false, object_scoped: true,
  },
  {
    id: 'knowledge.key_namespace', name_zh: '查看全服务自然键冲突元数据', name_en: 'View service-wide natural-key conflict metadata',
    description_zh: '仅查看全服务自然键冲突元数据。', description_en: 'Read service-wide natural-key conflict metadata only.',
    category: 'knowledge_write', service_scope: 'one exact source', operations: ['knowledge namespace metadata'],
    rules: [{ component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.key_namespace' }],
    grantable: true, derived: false, object_scoped: false,
  },
  {
    id: 'schema.locked', name_zh: '查看系统结构', name_en: 'View system structure',
    description_zh: '系统派生权限。', description_en: 'System-derived permission.',
    category: 'structure', service_scope: 'system', operations: ['GET'],
    rules: [{ component: '_system', verb_mask: 1 }], grantable: false, derived: false, object_scoped: false,
  },
];

test('missing or unknown category translations use safe localized text instead of an i18n key', () => {
  const missingTranslation = (key) => key;
  assert.equal(permissionCategoryLabel('knowledge_read', 'zh-CN', missingTranslation), '业务知识读取');
  assert.equal(permissionCategoryLabel('knowledge_publish', 'en-US', missingTranslation), 'Knowledge Review and Publishing');
  assert.equal(permissionCategoryLabel('future_internal_category', 'zh-CN', missingTranslation), '其他业务权限');
  assert.equal(permissionCategoryLabel('future_internal_category', 'en-US', missingTranslation), 'Other Permissions');
});

test('missing rule-reason translations use safe text instead of exposing an i18n key', () => {
  const mapping = classifyRule({ service_name: 'ERP', component: '_system', verb_mask: 1 }, catalog);
  assert.equal(permissionRuleReason(mapping, 'zh-CN', (key) => key), '此目录规则由系统派生或不可授予，因此只能查看。');
  assert.equal(permissionRuleReason(mapping, 'en-US', (key) => key), 'This catalog rule is system-derived or not grantable, so it is view only.');
});

test('registered permission text has localized fallbacks and never leaks a missing value', () => {
  const incomplete = { ...catalog[0], name_zh: '', name_en: '', description_zh: '', description_en: '' };
  assert.equal(permissionName(incomplete, 'zh-CN'), '未识别的业务权限');
  assert.equal(permissionName(incomplete, 'en-US'), 'Unmapped business permission');
  assert.equal(permissionDescription(incomplete, 'zh-CN'), '此权限尚无业务说明。');
  assert.equal(permissionDescription(incomplete, 'en-US'), 'No business description is available for this permission.');
});

test('known object-scoped rules map to the catalog while unknown IDs remain custom', () => {
  const scoped = { service_name: 'ERP', component: '_knowledge/orders', verb_mask: 0, permission_id: 'knowledge.create' };
  const unknown = { service_name: 'ERP', component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.future' };
  assert.equal(classifyRule(scoped, catalog).recognition, 'editable');
  assert.equal(classifyRule(scoped, catalog).permissions[0].id, 'knowledge.create');
  assert.equal(classifyRule(unknown, catalog).recognition, 'custom');
  assert.deepEqual(classifyRule(unknown, catalog).permissions, []);
});

test('read-only mappings cannot be edited and advanced constraints are preserved as read-only', () => {
  const system = { service_name: 'ERP', component: '_system', verb_mask: 1 };
  const filtered = { service_name: 'ERP', component: '_table/*', verb_mask: 1, requestor_mask: 3, filters: [{ name: 'region', operator: '=', value: 'west' }] };
  assert.equal(classifyRule(system, catalog).recognition, 'readonly');
  assert.equal(classifyRule(system, catalog).reasonKey, 'roles.ruleReasonCatalogReadonly');
  assert.equal(classifyRule(filtered, catalog).recognition, 'readonly');
  assert.equal(classifyRule(filtered, catalog).reasonKey, 'roles.ruleReasonAdvancedConstraints');
});

test('matrix rewriting keeps unknown and object-scoped historical rules byte-for-byte', () => {
  const unknown = { service_name: 'ERP', component: '_secret/*', verb_mask: 31, permission_id: 'legacy.future', requestor_mask: 2, filters: [{ name: 'tenant', operator: '=', value: 'A' }], filter_op: 'OR' };
  const scoped = { service_name: 'ERP', component: '_knowledge/orders', verb_mask: 0, permission_id: 'knowledge.create', requestor_mask: 1, filters: [], filter_op: 'AND' };
  const output = rewriteRules([unknown, scoped], [{ id: 1, name: 'ERP' }], catalog, new Set());
  assert.deepEqual(output, [unknown, scoped]);
  assert.equal(permissionCoverage(output, 'ERP', catalog[1]), 'partial');
  assert.equal(permissionCoverage(output, 'ERP', catalog[2]), 'none');
});

test('business permission comparison uses exact source scope and effective mapped rules', () => {
  const global = [{ service_name: '*', component: '_table/*', verb_mask: 1 }];
  const scoped = [{ service_name: 'ERP', component: '_table/*', verb_mask: 1 }];
  assert.equal(permissionCoverage(global, 'ERP', catalog[0]), 'complete');
  assert.equal(permissionCoverage(scoped, 'ERP', catalog[0]), 'complete');
  assert.equal(permissionCoverage(global, 'Warehouse', catalog[0]), 'complete');
  assert.equal(permissionCoverage(scoped, 'Warehouse', catalog[0]), 'none');
});

test('named knowledge permissions require an exact data-source rule', () => {
  const rule = { service_name: '*', component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.create' };
  assert.equal(permissionCoverage([rule], 'ERP', catalog[1]), 'none');
  assert.equal(permissionCoverage([{ ...rule, service_name: 'ERP' }], 'ERP', catalog[1]), 'complete');
});

test('comparison distinguishes different object scopes even when both roles are only partially covered', () => {
  const orders = [{ service_name: 'ERP', component: '_knowledge/orders', verb_mask: 0, permission_id: 'knowledge.create' }];
  const invoices = [{ service_name: 'ERP', component: '_knowledge/invoices', verb_mask: 0, permission_id: 'knowledge.create' }];
  assert.equal(permissionCoverage(orders, 'ERP', catalog[1]), 'partial');
  assert.equal(permissionCoverage(invoices, 'ERP', catalog[1]), 'partial');
  assert.notEqual(permissionScopeSignature(orders, 'ERP', catalog[1]), permissionScopeSignature(invoices, 'ERP', catalog[1]));
});
