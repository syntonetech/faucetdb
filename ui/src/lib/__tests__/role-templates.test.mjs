import test from 'node:test';
import assert from 'node:assert/strict';
import { buildTemplateAccess } from '../role-templates.ts';

test('read template grants MCP table, schema, and published knowledge reads only on selected services', () => {
  const rules = buildTemplateAccess('read', ['erp', 'hr']);
  assert.deepEqual(rules.map(({ service_name, component, verb_mask }) => [service_name, component, verb_mask]), [
    ['erp', '_table/*', 1], ['erp', '_schema/*', 1], ['erp', '_knowledge', 1], ['erp', '_knowledge/*', 1],
    ['hr', '_table/*', 1], ['hr', '_schema/*', 1], ['hr', '_knowledge', 1], ['hr', '_knowledge/*', 1],
  ]);
});

test('AI SQL template includes schema discovery and raw SQL ALL mask only for selected services', () => {
  const rules = buildTemplateAccess('ai_sql', ['erp']);
  assert.deepEqual(rules.map(({ component, verb_mask }) => [component, verb_mask]), [
    ['_table/*', 1], ['_schema/*', 1], ['_sql', 31],
  ]);
});

test('maintenance permits structured row writes but not DDL or raw SQL', () => {
  const rules = buildTemplateAccess('maintenance', ['erp']);
  assert.deepEqual(rules.map(({ component, verb_mask }) => [component, verb_mask]), [
    ['_table/*', 31], ['_schema/*', 1],
  ]);
});

test('only the read template grants GET-only knowledge access within selected services', () => {
  const rules = buildTemplateAccess('read', ['erp']);
  const knowledgeRules = rules.filter(({ component }) => component.startsWith('_knowledge'));
  assert.deepEqual(knowledgeRules.map(({ service_name, component, verb_mask, requestor_mask }) => [service_name, component, verb_mask, requestor_mask]), [
    ['erp', '_knowledge', 1, 1], ['erp', '_knowledge/*', 1, 1],
  ]);
  for (const template of ['ai_sql', 'maintenance']) {
    assert.equal(buildTemplateAccess(template, ['erp']).some(({ component }) => component.startsWith('_knowledge')), false);
  }
});

test('Knowledge Editor is source-scoped, read-only for database access, and carries named knowledge capabilities', () => {
  const rules = buildTemplateAccess('knowledge_editor', ['erp']);
  assert.deepEqual(rules.filter(({ permission_id }) => !permission_id).map(({ service_name, component, verb_mask }) => [service_name, component, verb_mask]), [
    ['erp', '_table/*', 1], ['erp', '_schema/*', 1], ['erp', '_knowledge', 1], ['erp', '_knowledge/*', 1],
  ]);
  assert.deepEqual(rules.filter(({ permission_id }) => permission_id).map(({ service_name, component, verb_mask, permission_id }) => [service_name, component, verb_mask, permission_id]), [
    ['erp', '_knowledge/*', 0, 'knowledge.read_unpublished'],
    ['erp', '_knowledge/*', 0, 'knowledge.key_namespace'],
    ['erp', '_knowledge/*', 0, 'knowledge.create'],
    ['erp', '_knowledge/*', 0, 'knowledge.update'],
    ['erp', '_knowledge/*', 0, 'knowledge.import'],
    ['erp', '_knowledge/*', 0, 'knowledge.export'],
  ]);
  assert.equal(rules.some(({ component, verb_mask }) => component === '_sql' || component === '_table/*' && (verb_mask & 30) !== 0), false);
});

test('Knowledge Manager adds review, revoke, delete, and audit capabilities without broadening database access', () => {
  const rules = buildTemplateAccess('knowledge_manager', ['erp', 'hr']);
  const capabilities = rules.filter(({ permission_id }) => permission_id).map(({ permission_id }) => permission_id);
  assert.deepEqual(capabilities.slice(0, 6), [
    'knowledge.read_unpublished', 'knowledge.key_namespace', 'knowledge.create', 'knowledge.update', 'knowledge.import', 'knowledge.export',
  ]);
  assert.deepEqual(capabilities.slice(6), [
    'knowledge.publish', 'knowledge.revoke', 'knowledge.delete', 'knowledge.audit',
    'knowledge.read_unpublished', 'knowledge.key_namespace', 'knowledge.create', 'knowledge.update', 'knowledge.import', 'knowledge.export',
    'knowledge.publish', 'knowledge.revoke', 'knowledge.delete', 'knowledge.audit',
  ]);
  assert.equal(rules.every(({ service_name }) => service_name === 'erp' || service_name === 'hr'), true);
  assert.equal(rules.some(({ permission_id, verb_mask }) => !permission_id && (verb_mask & 30) !== 0), false);
  assert.equal(buildTemplateAccess('knowledge_editor', ['*']).length, 0);
});

test('full template applies only to explicit service scope and does not add admin access', () => {
  assert.deepEqual(buildTemplateAccess('full', ['erp']), [
    { service_name: 'erp', component: '*', verb_mask: 31, requestor_mask: 1 },
  ]);
  assert.deepEqual(buildTemplateAccess('full', []), []);
});
