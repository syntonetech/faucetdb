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

test('full template applies only to explicit service scope and does not add admin access', () => {
  assert.deepEqual(buildTemplateAccess('full', ['erp']), [
    { service_name: 'erp', component: '*', verb_mask: 31, requestor_mask: 1 },
  ]);
  assert.deepEqual(buildTemplateAccess('full', []), []);
});
