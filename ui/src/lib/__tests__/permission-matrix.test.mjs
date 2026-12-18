import test from 'node:test';
import assert from 'node:assert/strict';
import { grants, isExactCatalogRule, permissionCoverage, rewriteRules } from '../permission-matrix.ts';

const createPermission = {
  id: 'knowledge.create',
  name_zh: '新增知识',
  name_en: 'Create knowledge',
  description_zh: '',
  description_en: '',
  category: 'knowledge',
  service_scope: 'one exact data source',
  operations: ['knowledge.create'],
  rules: [{ component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.create' }],
  grantable: true,
  derived: false,
  object_scoped: true,
};

const keyNamespacePermission = {
  ...createPermission,
  id: 'knowledge.key_namespace',
  name_en: 'View service-wide natural-key conflict metadata',
  object_scoped: false,
  rules: [{ component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.key_namespace' }],
};

const services = [{ id: 1, name: 'erp' }];

test('generic wildcard rules do not imply a dedicated knowledge permission', () => {
  const access = [{ service_name: 'erp', component: '*', verb_mask: 31 }];
  assert.equal(permissionCoverage(access, 'erp', createPermission), 'none');
});

test('matrix coverage requires the exact permission ID and marker rule', () => {
  const access = [{ service_name: 'erp', component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.create' }];
  assert.equal(permissionCoverage(access, 'erp', createPermission), 'complete');
  assert.equal(isExactCatalogRule(access[0], services, [createPermission]), true);
  assert.equal(permissionCoverage([{ ...access[0], permission_id: 'knowledge.update' }], 'erp', createPermission), 'none');
});

test('object-scoped capability grants are shown as partial service coverage', () => {
  const definition = { ...createPermission, id: 'knowledge.update', rules: [{ component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.update' }] };
  const access = [{ service_name: 'sales', component: '_knowledge/orders', verb_mask: 0, permission_id: 'knowledge.update' }];
  assert.equal(permissionCoverage(access, 'sales', definition), 'partial');
  assert.equal(grants(access, 'sales', definition), false);
});

test('key namespace coverage is service-wide and emits only its dedicated permission rule', () => {
  const serviceRule = { service_name: 'erp', component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.key_namespace' };
  const objectRule = { ...serviceRule, component: '_knowledge/orders' };
  assert.equal(permissionCoverage([serviceRule], 'erp', keyNamespacePermission), 'complete');
  assert.equal(permissionCoverage([objectRule], 'erp', keyNamespacePermission), 'partial');
  assert.deepEqual(rewriteRules([], services, [keyNamespacePermission], new Set(['erp\0knowledge.key_namespace'])), [
    { service_name: 'erp', component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.key_namespace', requestor_mask: 1, filters: [], filter_op: 'AND' },
  ]);
});

test('matrix rewrite preserves unidentified rules and emits permission IDs without collapsing capabilities', () => {
  const updatePermission = {
    ...createPermission,
    id: 'knowledge.update',
    rules: [{ component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.update' }],
  };
  const knownGrant = { service_name: 'erp', component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.create', requestor_mask: 1, filters: [], filter_op: 'AND' };
  const legacyRule = { service_name: 'erp', component: '_knowledge/*', verb_mask: 8 };
  const unknownPermission = { service_name: 'erp', component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.future' };
  const rewritten = rewriteRules([knownGrant, legacyRule, unknownPermission], services, [createPermission, updatePermission], new Set(['erp\0knowledge.update']));

  assert.deepEqual(rewritten, [
    legacyRule,
    unknownPermission,
    { service_name: 'erp', component: '_knowledge/*', verb_mask: 0, permission_id: 'knowledge.update', requestor_mask: 1, filters: [], filter_op: 'AND' },
  ]);
});
