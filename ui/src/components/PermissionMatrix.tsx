import { useMemo, useState } from 'preact/hooks';
import type { ServiceRecord } from './ConnectionForm';
import { Input } from './ui';
import { useI18n } from '../i18n/provider';

export interface CatalogRule {
  component: string;
  verb_mask: number;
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
  mcp_tools?: string[] | null;
  risk?: string;
}

export interface CatalogRoleAccess {
  id?: number;
  role_id?: number;
  service_name: string;
  component: string;
  verb_mask: number;
  requestor_mask?: number;
  filters?: { name: string; operator: string; value: string }[];
  filter_op?: string;
}

const API_REQUESTOR = 1;
const VERBS = [
  { bit: 1, name: 'GET' },
  { bit: 2, name: 'POST' },
  { bit: 4, name: 'PUT' },
  { bit: 8, name: 'PATCH' },
  { bit: 16, name: 'DELETE' },
];

function verbNames(mask: number): string {
  return VERBS.filter((verb) => mask & verb.bit).map((verb) => verb.name).join(', ') || String(mask);
}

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

function permissionCoverage(access: CatalogRoleAccess[], service: string, permission: PermissionDefinition): 'none' | 'partial' | 'complete' {
  if (permission.derived) return access.some((rule) => matchService(rule.service_name, service) && (rule.verb_mask & 31) !== 0) ? 'complete' : 'none';
  if (permission.rules.length === 0) return 'none';
  let covered = 0;
  for (const required of permission.rules) {
    // Each RBAC decision checks one HTTP verb at a time, so separate rules
    // with the same service/component combine to cover the mapped operations.
    const mask = access.filter((rule) => matchService(rule.service_name, service) && matchComponent(rule.component, required.component))
      .reduce((combined, rule) => combined | rule.verb_mask, 0);
    if ((mask & required.verb_mask) === required.verb_mask) covered++;
    else if ((mask & required.verb_mask) !== 0) covered += 0.5;
  }
  if (covered === permission.rules.length) return 'complete';
  return covered > 0 ? 'partial' : 'none';
}

function grants(access: CatalogRoleAccess[], service: string, permission: PermissionDefinition): boolean {
  return permissionCoverage(access, service, permission) === 'complete';
}

function isExactCatalogRule(rule: CatalogRoleAccess, services: ServiceRecord[], catalog: PermissionDefinition[]): boolean {
  if (!services.some((service) => service.name === rule.service_name)) return false;
  if ((rule.requestor_mask ?? API_REQUESTOR) !== API_REQUESTOR || (rule.filters || []).length > 0 || (rule.filter_op || 'AND') !== 'AND') return false;
  return catalog.some((permission) => permission.grantable && permission.rules.some((mapping) =>
    mapping.component === rule.component && mapping.verb_mask === rule.verb_mask,
  ));
}

function rewriteRules(access: CatalogRoleAccess[], services: ServiceRecord[], catalog: PermissionDefinition[], selected: Set<string>): CatalogRoleAccess[] {
  const output = access.filter((rule) => !isExactCatalogRule(rule, services, catalog));
  const seen = new Set<string>();
  for (const service of services) {
    for (const permission of catalog) {
      if (!permission.grantable || !selected.has(`${service.name}\0${permission.id}`)) continue;
      for (const rule of permission.rules) {
        const signature = `${service.name}\0${rule.component}\0${rule.verb_mask}`;
        if (seen.has(signature)) continue;
        seen.add(signature);
        output.push({
          service_name: service.name,
          component: rule.component,
          verb_mask: rule.verb_mask,
          requestor_mask: API_REQUESTOR,
          filters: [],
          filter_op: 'AND',
        });
      }
    }
  }
  return output;
}

function permissionName(permission: PermissionDefinition, locale: string): string {
  return locale === 'zh-CN' ? permission.name_zh : permission.name_en;
}

export function PermissionMatrix({ services, catalog, access, onChange }: {
  services: ServiceRecord[];
  catalog: PermissionDefinition[];
  access: CatalogRoleAccess[];
  onChange: (rules: CatalogRoleAccess[]) => void;
}) {
  const { t, locale } = useI18n();
  const [serviceSearch, setServiceSearch] = useState('');
  const [permissionSearch, setPermissionSearch] = useState('');
  const serviceNeedle = serviceSearch.trim().toLocaleLowerCase();
  const permissionNeedle = permissionSearch.trim().toLocaleLowerCase();
  const visibleServices = useMemo(() => services.filter((service) =>
    `${service.name} ${service.label || ''}`.toLocaleLowerCase().includes(serviceNeedle),
  ), [services, serviceNeedle]);
  const categories = useMemo(() => {
    const grouped = new Map<string, PermissionDefinition[]>();
    for (const permission of catalog) {
      const name = permissionName(permission, locale);
      if (permissionNeedle && !`${name} ${permission.description_zh} ${permission.description_en} ${permission.id}`.toLocaleLowerCase().includes(permissionNeedle)) continue;
      grouped.set(permission.category, [...(grouped.get(permission.category) || []), permission]);
    }
    return [...grouped.entries()];
  }, [catalog, locale, permissionNeedle]);
  const customRules = access.filter((rule) => !isExactCatalogRule(rule, services, catalog));

  function toggle(serviceName: string, permission: PermissionDefinition) {
    const key = `${serviceName}\0${permission.id}`;
    const selected = new Set<string>();
    for (const service of services) {
      for (const item of catalog) {
        if (item.grantable && grants(access, service.name, item)) selected.add(`${service.name}\0${item.id}`);
      }
    }
    const enabled = selected.has(key);
    if (enabled) selected.delete(key);
    else selected.add(key);
    const updated = rewriteRules(access, services, catalog, selected);
    // A broad or custom rule, or another catalog permission with a shared
    // prerequisite, may continue to grant this capability after this toggle.
    // Leave such edits to the visible raw-rule editor instead of claiming the
    // checkbox removed rights that are still in force.
    if (enabled && grants(updated, serviceName, permission)) return;
    onChange(updated);
  }

  return (
    <section class="flex flex-col gap-3" aria-labelledby="permission-matrix-title">
      <div>
        <h3 id="permission-matrix-title" class="text-base font-semibold text-fg">{t('roles.permissionMatrix')}</h3>
        <p class="text-sm text-fg-muted mt-0.5">{t('roles.permissionMatrixHelp')}</p>
      </div>
      <div class="grid gap-2 sm:grid-cols-2">
        <Input value={serviceSearch} onValue={setServiceSearch} placeholder={t('roles.filterDataSources')} aria-label={t('roles.filterDataSources')} />
        <Input value={permissionSearch} onValue={setPermissionSearch} placeholder={t('roles.searchPermissions')} aria-label={t('roles.searchPermissions')} />
      </div>
      {categories.map(([category, items]) => (
        <details key={category} class="rounded-[8px] border border-line bg-panel-2/30">
          <summary class="cursor-pointer px-3 py-2 text-sm font-semibold text-fg select-none">
            {t(`roles.permissionCategory.${category}`)} <span class="font-normal text-fg-muted">({items.length})</span>
          </summary>
          <div class="overflow-x-auto border-t border-line">
            <table class="w-full border-collapse text-xs">
              <thead>
                <tr class="text-left text-fg-muted">
                  <th class="sticky left-0 bg-panel-2 px-3 py-2 font-medium">{t('roles.permissionDataSource')}</th>
                  {items.map((permission) => (
                    <th key={permission.id} class="min-w-28 border-l border-line px-2 py-2 align-top font-medium">
                      <div>{permissionName(permission, locale)}</div>
                      <details class="mt-1 font-normal">
                        <summary class="cursor-pointer text-brand">{t('roles.permissionDetails')}</summary>
                        <div class="absolute z-20 mt-1 max-w-sm rounded border border-line-strong bg-panel p-3 text-xs text-fg shadow-lg">
                          <p>{locale === 'zh-CN' ? permission.description_zh : permission.description_en}</p>
                          {permission.operations.length > 0 && <p class="mt-1 text-fg-muted">{t('roles.permissionOperations')}: {permission.operations.join(', ')}</p>}
                          {permission.rules.length > 0 && <div class="mt-1"><p class="text-fg-muted">{t('roles.permissionRawRules')}:</p>{permission.rules.map((rule) => <code key={`${rule.component}-${rule.verb_mask}`} class="block font-mono">{rule.component} · {verbNames(rule.verb_mask)}</code>)}</div>}
                          {(permission.mcp_tools ?? []).length > 0 && <p class="mt-1 text-fg-muted">{t('roles.permissionMCPTools')}: {(permission.mcp_tools ?? []).join(', ')}</p>}
                          {permission.risk === 'high' && <p class="mt-1 text-warn">{t('roles.permissionHighRisk')}</p>}
                        </div>
                      </details>
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {visibleServices.map((service) => (
                  <tr key={service.id} class="border-t border-line text-fg">
                    <th scope="row" class="sticky left-0 bg-panel px-3 py-2 text-left font-mono font-normal">
                      {service.label ? <><span>{service.label}</span><span class="ml-1 text-fg-faint">({service.name})</span></> : service.name}
                    </th>
                    {items.map((permission) => {
                      const coverage = permissionCoverage(access, service.name, permission);
                      const enabled = coverage === 'complete';
                      const next = new Set<string>();
                      for (const candidateService of services) for (const item of catalog) {
                        if (item.grantable && grants(access, candidateService.name, item)) next.add(`${candidateService.name}\0${item.id}`);
                      }
                      if (enabled) next.delete(`${service.name}\0${permission.id}`);
                      else next.add(`${service.name}\0${permission.id}`);
                      const wouldRemain = enabled && grants(rewriteRules(access, services, catalog, next), service.name, permission);
                      const locked = !permission.grantable || (permission.derived ? true : wouldRemain);
                      const label = permission.derived
                        ? (enabled ? t('roles.permissionDerivedYes') : t('roles.permissionDerivedNo'))
                        : !permission.grantable
                          ? t('roles.permissionAdminOnly')
                          : enabled ? t('roles.permissionGranted') : coverage === 'partial' ? t('roles.permissionPartial') : t('roles.permissionNotGranted');
                      return (
                        <td key={permission.id} class="border-l border-line px-2 py-1.5 text-center">
                          {permission.derived || !permission.grantable ? (
                            <span aria-label={label}>{permission.derived ? (enabled ? `↗ ${label}` : `— ${label}`) : `🔒 ${label}`}</span>
                          ) : (
                            <button type="button" disabled={locked} aria-pressed={enabled} aria-label={`${service.name}: ${permissionName(permission, locale)} — ${label}${wouldRemain ? `; ${t('roles.permissionCoveredByCustom')}` : ''}`} title={wouldRemain ? t('roles.permissionCoveredByCustom') : label} onClick={() => toggle(service.name, permission)} class="inline-flex min-w-14 justify-center rounded border border-line px-2 py-1 text-fg hover:bg-panel-2 disabled:cursor-not-allowed disabled:opacity-60">
                              {enabled ? '✓' : coverage === 'partial' ? '◐' : '—'} <span class="ml-1">{label}</span>
                            </button>
                          )}
                        </td>
                      );
                    })}
                  </tr>
                ))}
              </tbody>
            </table>
            {visibleServices.length === 0 && <p class="px-3 py-3 text-sm text-fg-muted">{t('roles.permissionNoDataSources')}</p>}
          </div>
        </details>
      ))}
      {categories.length === 0 && <p class="text-sm text-fg-muted">{t('roles.permissionNoMatches')}</p>}
      <p class="text-xs text-fg-muted">{t('roles.permissionCustomNotice')}</p>
      {customRules.length > 0 && <details class="rounded-[8px] border border-line px-3 py-2">
        <summary class="cursor-pointer text-sm font-medium text-fg">{t('roles.permissionCustomRules', { count: customRules.length })}</summary>
        <ul class="mt-2 flex flex-col gap-1">
          {customRules.map((rule, index) => <li key={`custom-${index}`}><code class="break-all font-mono text-xs text-fg-muted">{rule.service_name} / {rule.component} · {verbNames(rule.verb_mask)}</code></li>)}
        </ul>
      </details>}
    </section>
  );
}
