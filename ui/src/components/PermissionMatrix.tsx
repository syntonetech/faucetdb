import { useMemo, useState } from 'preact/hooks';
import type { ServiceRecord } from './ConnectionForm';
import { Input } from './ui';
import { useI18n } from '../i18n/provider';
import {
  classifyRule,
  grants,
  isExactCatalogRule,
  permissionCategoryLabel,
  permissionCoverage,
  permissionDescription,
  permissionName,
  permissionRuleReason,
  permissionRuleOperations,
  rewriteRules,
} from '../lib/permission-catalog';
import type { CatalogRule, CatalogRoleAccess, PermissionDefinition } from '../lib/permission-catalog';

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

function describeCatalogRule(rule: CatalogRule): string {
  return rule.permission_id
    ? `${rule.component} · permission_id=${rule.permission_id}`
    : `${rule.component} · ${verbNames(rule.verb_mask)}`;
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
            {permissionCategoryLabel(category, locale, t)} <span class="font-normal text-fg-muted">({items.length})</span>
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
                          <p>{permissionDescription(permission, locale)}</p>
                          {permission.operations.length > 0 && <p class="mt-1 text-fg-muted">{t('roles.permissionOperations')}: {permission.operations.join(', ')}</p>}
                          {permission.rules.length > 0 && <div class="mt-1"><p class="text-fg-muted">{t('roles.permissionRawRules')}:</p>{permission.rules.map((rule) => <code key={`${rule.component}-${rule.verb_mask}-${rule.permission_id || ''}`} class="block font-mono">{describeCatalogRule(rule)}</code>)}</div>}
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
        <ul class="mt-2 flex flex-col gap-2">
          {customRules.map((rule, index) => {
            const mapping = classifyRule(rule, catalog);
            const reason = permissionRuleReason(mapping, locale, t);
            const recognizedNames = mapping.permissions.map((permission) => permissionName(permission, locale));
            const recognizedDescription = mapping.permissions.map((permission) => permissionDescription(permission, locale)).join(' ');
            return <li key={`custom-${index}`} class="rounded border border-line p-2 text-xs">
              <div class="flex flex-wrap items-center gap-2">
                <strong class="text-fg">{mapping.recognition === 'custom' ? t('roles.customRuleName') : recognizedNames.join(' / ')}</strong>
                <span class="rounded bg-panel px-1.5 py-0.5">{mapping.permissions.length === 0 ? t('roles.customRulesCategory') : mapping.permissions.map((permission) => permissionCategoryLabel(permission.category, locale, t)).join(' / ')}</span>
                <span class="rounded bg-panel-2 px-1.5 py-0.5">{t(mapping.recognition === 'custom' ? 'roles.ruleUnidentified' : mapping.recognition === 'readonly' ? 'roles.ruleReadonly' : 'roles.ruleRecognized')}</span>
              </div>
              <p class="mt-1 text-fg-muted">{mapping.recognition === 'custom' ? t('roles.customRuleDescription') : recognizedDescription}</p>
              {reason && <p class="mt-1 text-warn">{reason}</p>}
              <details class="mt-1">
                <summary class="cursor-pointer text-brand">{t('roles.ruleTechnicalDetails')}</summary>
                <dl class="mt-1 grid grid-cols-[auto_1fr] gap-x-2 gap-y-1 break-all">
                  <dt>{t('roles.ruleDataSource')}</dt><dd>{rule.service_name}</dd>
                  <dt>{t('roles.ruleRawPath')}</dt><dd><code>{rule.component}</code></dd>
                  <dt>{t('roles.ruleOperations')}</dt><dd>{permissionRuleOperations(rule).join(', ') || t('roles.ruleNoHttpOperations')}</dd>
                  <dt>Permission ID</dt><dd>{rule.permission_id || '—'}</dd>
                  <dt>{t('roles.ruleEditable')}</dt><dd>{mapping.recognition === 'editable' ? t('roles.ruleYes') : t('roles.ruleNo')}</dd>
                  <dt>{t('roles.ruleIdentified')}</dt><dd>{mapping.recognition === 'custom' ? t('roles.ruleNo') : t('roles.ruleYes')}</dd>
                </dl>
              </details>
            </li>;
          })}
        </ul>
      </details>}
    </section>
  );
}
