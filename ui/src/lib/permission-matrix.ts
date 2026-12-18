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

const API_REQUESTOR = 1;

function matchService(pattern: string, service: string): boolean {
  const p = pattern.trim();
  return !p || p === '*' || (p.endsWith('*') ? service.startsWith(p.slice(0, -1)) : p === service);
}

function matchComponent(pattern: string, component: string): boolean {
  const p = pattern.trim().replace(/^\/+|\/+$/g, '');
  if (!p || p === '*' || p === component) return true;
  if (p.endsWith('*')) {
    const prefix = p.slice(0, -1);
    if (component.startsWith(prefix)) return true;
    return prefix.endsWith('/') && prefix.slice(0, -1) === component;
  }
  if (!p.includes('/')) {
    const i = component.indexOf('/');
    return i >= 0 && component.slice(i + 1) === p;
  }
  return false;
}

export function permissionCoverage(access: CatalogRoleAccess[], service: string, permission: PermissionDefinition): 'none' | 'partial' | 'complete' {
  if (permission.derived) return access.some((rule) => matchService(rule.service_name, service) && (rule.verb_mask & 31) !== 0) ? 'complete' : 'none';
  if (permission.rules.length === 0) return 'none';
  let covered = 0;
  for (const required of permission.rules) {
    if (required.permission_id) {
      const granted = access.some((rule) => matchService(rule.service_name, service)
        && rule.permission_id === required.permission_id
        && rule.component === required.component
        && rule.verb_mask === required.verb_mask);
      if (granted) covered++;
      else if (access.some((rule) => matchService(rule.service_name, service)
        && rule.permission_id === required.permission_id
        && rule.verb_mask === required.verb_mask
        && rule.component !== required.component
        && (rule.component === '_knowledge' || rule.component.startsWith('_knowledge/')))) covered += 0.5;
      continue;
    }
    // Generic HTTP grants do not imply a named knowledge capability.
    const mask = access.filter((rule) => !rule.permission_id && matchService(rule.service_name, service) && matchComponent(rule.component, required.component))
      .reduce((combined, rule) => combined | rule.verb_mask, 0);
    if ((mask & required.verb_mask) === required.verb_mask) covered++;
    else if ((mask & required.verb_mask) !== 0) covered += 0.5;
  }
  if (covered === permission.rules.length) return 'complete';
  return covered > 0 ? 'partial' : 'none';
}

export function grants(access: CatalogRoleAccess[], service: string, permission: PermissionDefinition): boolean {
  return permissionCoverage(access, service, permission) === 'complete';
}

export function isExactCatalogRule(rule: CatalogRoleAccess, services: ServiceRecord[], catalog: PermissionDefinition[]): boolean {
  if (!services.some((service) => service.name === rule.service_name)) return false;
  if ((rule.requestor_mask ?? API_REQUESTOR) !== API_REQUESTOR || (rule.filters || []).length > 0 || (rule.filter_op || 'AND') !== 'AND') return false;
  return catalog.some((permission) => permission.grantable && permission.rules.some((mapping) =>
    mapping.component === rule.component && mapping.verb_mask === rule.verb_mask && mapping.permission_id === rule.permission_id,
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
