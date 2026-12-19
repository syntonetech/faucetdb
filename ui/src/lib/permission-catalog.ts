import type { ServiceRecord } from '../components/ConnectionForm';

export interface CatalogRule {
  component: string;
  verb_mask: number;
  permission_id?: string;
}

export interface PermissionDefinition {
  id: string;
  name_zh: string;
  name_en: string;
  description_zh: string;
  description_en: string;
  category: string;
  service_scope: string;
  operations: string[];
  rules: CatalogRule[];
  grantable: boolean;
  derived: boolean;
  object_scoped: boolean;
  mcp_tools?: string[] | null;
  risk?: string;
}

export interface CatalogRoleAccess {
  id?: number;
  role_id?: number;
  service_name: string;
  component: string;
  verb_mask: number;
  permission_id?: string;
  requestor_mask?: number;
  filters?: { name: string; operator: string; value: string }[];
  filter_op?: string;
}

export type PermissionCoverage = 'none' | 'partial' | 'complete';
export type RuleRecognition = 'editable' | 'readonly' | 'custom';

export interface RuleMapping {
  recognition: RuleRecognition;
  permissions: PermissionDefinition[];
  reasonKey?: string;
}

export type Translate = (key: string) => string;

const API_REQUESTOR = 1;

const CATEGORY_KEYS: Record<string, string> = {
  datasource: 'roles.permissionCategory.datasource',
  structure: 'roles.permissionCategory.structure',
  query: 'roles.permissionCategory.query',
  knowledge: 'roles.permissionCategory.knowledge',
  knowledge_read: 'roles.permissionCategory.knowledge_read',
  knowledge_write: 'roles.permissionCategory.knowledge_write',
  knowledge_manage: 'roles.permissionCategory.knowledge_manage',
  knowledge_publish: 'roles.permissionCategory.knowledge_publish',
  write: 'roles.permissionCategory.write',
  admin: 'roles.permissionCategory.admin',
};

const CATEGORY_FALLBACKS: Record<string, { zh: string; en: string }> = {
  datasource: { zh: '数据源信息', en: 'Data Source' },
  structure: { zh: '数据库结构', en: 'Database Schema' },
  query: { zh: '数据库查询', en: 'Database Query' },
  knowledge: { zh: '业务知识', en: 'Business Knowledge' },
  knowledge_read: { zh: '业务知识读取', en: 'Knowledge Reading' },
  knowledge_write: { zh: '业务知识维护', en: 'Knowledge Maintenance' },
  knowledge_manage: { zh: '知识管理', en: 'Knowledge Management' },
  knowledge_publish: { zh: '知识审核发布', en: 'Knowledge Review and Publishing' },
  write: { zh: '数据写入与结构变更', en: 'Data Modification' },
  admin: { zh: '管理配置', en: 'Administration' },
};

const RULE_REASON_FALLBACKS: Record<string, { zh: string; en: string }> = {
  'roles.ruleReasonInvalidMapping': {
    zh: '此 Permission ID 尚未匹配到有效目录路径，已保留原规则并禁止按已识别权限编辑。',
    en: 'This Permission ID does not match a valid catalog path. The stored rule is preserved and cannot be edited as a recognized permission.',
  },
  'roles.ruleReasonCatalogReadonly': {
    zh: '此目录规则由系统派生或不可授予，因此只能查看。',
    en: 'This catalog rule is system-derived or not grantable, so it is view only.',
  },
  'roles.ruleReasonAdvancedConstraints': {
    zh: '此规则带有额外请求方或筛选条件，编辑器会保留这些约束。',
    en: 'This rule has extra requestor or filter constraints. The editor will preserve them.',
  },
};

function isChinese(locale: string): boolean {
  return locale.toLowerCase().startsWith('zh');
}

function safeTranslation(t: Translate, key: string, fallback: string): string {
  const value = t(key);
  return !value || value === key || value.startsWith('roles.') ? fallback : value;
}

export function permissionCategoryLabel(category: string, locale: string, t: Translate): string {
  const key = CATEGORY_KEYS[category];
  const fallback = CATEGORY_FALLBACKS[category];
  const generic = isChinese(locale) ? '其他业务权限' : 'Other Permissions';
  if (!key || !fallback) return generic;
  return safeTranslation(t, key, isChinese(locale) ? fallback.zh : fallback.en);
}

export function permissionName(permission: PermissionDefinition, locale: string): string {
  const value = isChinese(locale) ? permission.name_zh : permission.name_en;
  return value?.trim() || (isChinese(locale) ? '未识别的业务权限' : 'Unmapped business permission');
}

export function permissionDescription(permission: PermissionDefinition, locale: string): string {
  const value = isChinese(locale) ? permission.description_zh : permission.description_en;
  return value?.trim() || (isChinese(locale) ? '此权限尚无业务说明。' : 'No business description is available for this permission.');
}

export function permissionRuleReason(mapping: RuleMapping, locale: string, t: Translate): string | undefined {
  if (!mapping.reasonKey) return undefined;
  const fallback = RULE_REASON_FALLBACKS[mapping.reasonKey];
  if (!fallback) return isChinese(locale) ? '此规则不可编辑，原值会保留。' : 'This rule is read only and its stored value will be preserved.';
  return safeTranslation(t, mapping.reasonKey, isChinese(locale) ? fallback.zh : fallback.en);
}

export function matchService(pattern: string, service: string): boolean {
  const p = pattern.trim();
  return !p || p === '*' || (p.endsWith('*') ? service.startsWith(p.slice(0, -1)) : p === service);
}

function normalizeComponent(value: string): string {
  return value.trim().replace(/^\/+|\/+$/g, '');
}

export function matchComponent(pattern: string, component: string): boolean {
  const p = normalizeComponent(pattern);
  const c = normalizeComponent(component);
  if (!p || p === '*' || p === c) return true;
  if (p.endsWith('*')) {
    const prefix = p.slice(0, -1);
    if (c.startsWith(prefix)) return true;
    return prefix.endsWith('/') && prefix.slice(0, -1) === c;
  }
  if (!p.includes('/')) {
    const i = c.indexOf('/');
    return i >= 0 && c.slice(i + 1) === p;
  }
  return false;
}

function componentWithin(requiredPattern: string, candidate: string): boolean {
  const required = normalizeComponent(requiredPattern);
  const value = normalizeComponent(candidate);
  if (!required.endsWith('*') || value === '*' || value === required) return false;
  const prefix = required.slice(0, -1);
  return value.startsWith(prefix);
}

function knowledgeObjectScope(component: string): boolean {
  const value = normalizeComponent(component);
  return value === '_knowledge' || value.startsWith('_knowledge/');
}

function samePermissionRule(rule: CatalogRoleAccess, mapping: CatalogRule): boolean {
  if (rule.permission_id !== mapping.permission_id || rule.verb_mask !== mapping.verb_mask) return false;
  const ruleComponent = normalizeComponent(rule.component || '*');
  const mappedComponent = normalizeComponent(mapping.component);
  if (ruleComponent === mappedComponent) return true;
  // An object-scoped rule remains the same named capability, but covers less
  // than the service-wide Catalog mapping.
  if (rule.permission_id && mapping.permission_id === rule.permission_id && mappedComponent === '_knowledge/*') {
    return knowledgeObjectScope(ruleComponent);
  }
  return componentWithin(mappedComponent, ruleComponent);
}

function hasAdvancedConstraints(rule: CatalogRoleAccess): boolean {
  return (rule.requestor_mask ?? API_REQUESTOR) !== API_REQUESTOR
    || (rule.filters ?? []).length > 0
    || (rule.filter_op ?? 'AND').toUpperCase() !== 'AND';
}

export function mapRuleToCatalog(rule: CatalogRoleAccess, catalog: PermissionDefinition[]): PermissionDefinition[] {
  return catalog.filter((permission) => permission.rules.some((mapping) => samePermissionRule(rule, mapping)));
}

export function classifyRule(rule: CatalogRoleAccess, catalog: PermissionDefinition[]): RuleMapping {
  const permissions = mapRuleToCatalog(rule, catalog);
  if (permissions.length === 0) {
    const knownID = rule.permission_id ? catalog.find((permission) => permission.id === rule.permission_id) : undefined;
    if (knownID) return { recognition: 'readonly', permissions: [knownID], reasonKey: 'roles.ruleReasonInvalidMapping' };
    return { recognition: 'custom', permissions: [] };
  }
  if (permissions.some((permission) => !permission.grantable || permission.derived)) {
    return { recognition: 'readonly', permissions, reasonKey: 'roles.ruleReasonCatalogReadonly' };
  }
  if (hasAdvancedConstraints(rule)) {
    return { recognition: 'readonly', permissions, reasonKey: 'roles.ruleReasonAdvancedConstraints' };
  }
  // Rules with multiple meanings remain safely editable through the existing
  // role editor; the change impact preview shows every affected permission.
  return { recognition: 'editable', permissions };
}

function isKnowledgeNamespace(permission: PermissionDefinition): boolean {
  return permission.id === 'knowledge.key_namespace';
}

function ruleCoversRequired(rule: CatalogRoleAccess, required: CatalogRule, service: string): boolean {
  if (required.permission_id) {
    // Knowledge capabilities require an exact data-source binding. The
    // namespace capability additionally requires its exact service-wide path.
    if (rule.permission_id !== required.permission_id || rule.verb_mask !== 0 || rule.service_name !== service) return false;
    if (rule.component === required.component) return true;
    return false;
  }
  return !rule.permission_id
    && (rule.verb_mask & required.verb_mask) === required.verb_mask
    && matchService(rule.service_name, service)
    && matchComponent(rule.component, required.component);
}

export function permissionCoverage(access: CatalogRoleAccess[], service: string, permission: PermissionDefinition): PermissionCoverage {
  if (permission.derived) {
    return access.some((rule) => matchService(rule.service_name, service) && (rule.verb_mask & 31) !== 0) ? 'complete' : 'none';
  }
  if (permission.rules.length === 0) return 'none';
  let covered = 0;
  let partial = false;
  for (const required of permission.rules) {
    const complete = access.some((rule) => ruleCoversRequired(rule, required, service));
    if (complete) {
      covered++;
      continue;
    }
    const scoped = access.some((rule) => {
      if (required.permission_id) {
        return !isKnowledgeNamespace(permission)
          && rule.permission_id === required.permission_id
          && rule.verb_mask === 0
          && rule.service_name === service
          && knowledgeObjectScope(rule.component);
      }
      return !rule.permission_id
        && (rule.verb_mask & required.verb_mask) !== 0
        && matchService(rule.service_name, service)
        && componentWithin(required.component, rule.component);
    });
    const overlapping = !required.permission_id && access.some((rule) => !rule.permission_id
      && (rule.verb_mask & required.verb_mask) !== 0
      && matchService(rule.service_name, service)
      && matchComponent(rule.component, required.component));
    if (scoped || overlapping) partial = true;
  }
  if (covered === permission.rules.length) return 'complete';
  return covered > 0 || partial ? 'partial' : 'none';
}

export function grants(access: CatalogRoleAccess[], service: string, permission: PermissionDefinition): boolean {
  return permissionCoverage(access, service, permission) === 'complete';
}

export function isExactCatalogRule(rule: CatalogRoleAccess, services: ServiceRecord[], catalog: PermissionDefinition[]): boolean {
  if (!services.some((service) => service.name === rule.service_name)) return false;
  if ((rule.requestor_mask ?? API_REQUESTOR) !== API_REQUESTOR || (rule.filters || []).length > 0 || (rule.filter_op || 'AND').toUpperCase() !== 'AND') return false;
  return catalog.some((permission) => permission.grantable && !permission.derived && permission.rules.some((mapping) =>
    normalizeComponent(mapping.component) === normalizeComponent(rule.component)
      && mapping.verb_mask === rule.verb_mask
      && mapping.permission_id === rule.permission_id,
  ));
}

export function rewriteRules(access: CatalogRoleAccess[], services: ServiceRecord[], catalog: PermissionDefinition[], selected: Set<string>): CatalogRoleAccess[] {
  const output = access.filter((rule) => !isExactCatalogRule(rule, services, catalog));
  const seen = new Set<string>();
  for (const service of services) {
    for (const permission of catalog) {
      if (!permission.grantable || !selected.has(`${service.name}\0${permission.id}`)) continue;
      for (const rule of permission.rules) {
        const signature = `${service.name}\0${rule.component}\0${rule.verb_mask}\0${rule.permission_id || ''}`;
        if (seen.has(signature)) continue;
        seen.add(signature);
        output.push({
          service_name: service.name,
          component: rule.component,
          verb_mask: rule.verb_mask,
          ...(rule.permission_id ? { permission_id: rule.permission_id } : {}),
          requestor_mask: API_REQUESTOR,
          filters: [],
          filter_op: 'AND',
        });
      }
    }
  }
  return output;
}

export function ruleSignature(rule: CatalogRoleAccess): string {
  const filters = [...(rule.filters ?? [])].map((filter) => ({ ...filter })).sort((a, b) => JSON.stringify(a).localeCompare(JSON.stringify(b)));
  return JSON.stringify({
    service_name: rule.service_name,
    component: rule.component,
    verb_mask: rule.verb_mask,
    permission_id: rule.permission_id || '',
    requestor_mask: rule.requestor_mask ?? API_REQUESTOR,
    filters,
    filter_op: (rule.filter_op || 'AND').toUpperCase(),
  });
}

export function rulesForPermission(access: CatalogRoleAccess[], service: string, permission: PermissionDefinition): CatalogRoleAccess[] {
  if (permission.derived) return access.filter((rule) => matchService(rule.service_name, service) && (rule.verb_mask & 31) !== 0);
  return access.filter((rule) => permission.rules.some((required) => {
    if (required.permission_id) {
      return ruleCoversRequired(rule, required, service)
        || (!isKnowledgeNamespace(permission)
          && rule.permission_id === required.permission_id
          && rule.verb_mask === 0
          && rule.service_name === service
          && knowledgeObjectScope(rule.component));
    }
    return matchService(rule.service_name, service)
      && !rule.permission_id
      && (rule.verb_mask & required.verb_mask) !== 0
      && (matchComponent(rule.component, required.component) || componentWithin(required.component, rule.component));
  }));
}

export function permissionScopeSignature(access: CatalogRoleAccess[], service: string, permission: PermissionDefinition): string {
  const relevantVerbMask = permission.rules.reduce((mask, rule) => mask | rule.verb_mask, 0);
  const scopes = rulesForPermission(access, service, permission).map((rule) => JSON.stringify({
    service_name: rule.service_name,
    component: normalizeComponent(rule.component || '*'),
    permission_id: rule.permission_id || '',
    verb_mask: rule.permission_id ? 0 : rule.verb_mask & relevantVerbMask,
  }));
  return JSON.stringify([...new Set(scopes)].sort());
}

export function permissionRuleOperations(rule: CatalogRoleAccess): string[] {
  const verbs = [
    { bit: 1, method: 'GET' }, { bit: 2, method: 'POST' }, { bit: 4, method: 'PUT' },
    { bit: 8, method: 'PATCH' }, { bit: 16, method: 'DELETE' },
  ];
  if (rule.permission_id) return [];
  return verbs.filter((verb) => (rule.verb_mask & verb.bit) !== 0).map((verb) => verb.method);
}
