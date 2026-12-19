import { useMemo, useState } from 'preact/hooks';
import { useI18n } from '../i18n/provider';
import {
  classifyRule,
  matchService,
  permissionCategoryLabel,
  permissionCoverage,
  permissionDescription,
  permissionName,
  permissionRuleOperations,
  permissionScopeSignature,
  ruleSignature,
  rulesForPermission,
} from '../lib/permission-catalog';
import type { CatalogRoleAccess, PermissionDefinition } from '../lib/permission-catalog';
import type { ServiceRecord } from './ConnectionForm';
import { Select } from './ui';

const CUSTOM_CATEGORY = '__custom__';
type ComparisonState = ReturnType<typeof permissionCoverage>;

function accessLabel(state: ComparisonState, permission: PermissionDefinition, t: (key: string) => string): string {
  if (!permission.grantable && !permission.derived) return t('roles.permissionAdminOnly');
  if (state === 'complete') return t('roles.compareAllowed');
  if (state === 'partial') return t('roles.comparePartial');
  return t('roles.compareNotAllowed');
}

function differenceLabel(current: ComparisonState, other: ComparisonState, permission: PermissionDefinition, scopeDiffers: boolean, t: (key: string) => string): string {
  if (!permission.grantable && !permission.derived) return t('roles.compareNotGrantable');
  if (current === other && !scopeDiffers) return t(current === 'complete' ? 'roles.compareBoth' : 'roles.compareSame');
  if (current === other && scopeDiffers) return t('roles.compareScopeDiffers');
  if (current === 'complete' && other === 'none') return t('roles.compareCurrentOnly');
  if (other === 'complete' && current === 'none') return t('roles.compareOtherOnly');
  return t('roles.compareScopeDiffers');
}

function displayRule(rule: CatalogRoleAccess, locale: string, catalog: PermissionDefinition[], t: (key: string) => string) {
  const mapping = classifyRule(rule, catalog);
  const names = mapping.permissions.map((permission) => permissionName(permission, locale));
  const label = mapping.recognition === 'custom' ? t('roles.customRuleName') : names.join(' / ');
  const operations = permissionRuleOperations(rule).join(', ') || t('roles.ruleNoHttpOperations');
  return { mapping, label, operations };
}

export function PermissionComparison({
  services,
  catalog,
  currentAccess,
  currentName,
  otherAccess,
  otherName,
}: {
  services: ServiceRecord[];
  catalog: PermissionDefinition[];
  currentAccess: CatalogRoleAccess[];
  currentName: string;
  otherAccess: CatalogRoleAccess[];
  otherName: string;
}) {
  const { t, locale } = useI18n();
  const [onlyDifferences, setOnlyDifferences] = useState(true);
  const [serviceFilter, setServiceFilter] = useState('');
  const [categoryFilter, setCategoryFilter] = useState('');

  const categories = useMemo(() => [...new Set(catalog.map((permission) => permission.category))], [catalog]);
  const sources = useMemo(() => services
    .map((service) => service.name)
    .filter((service) => !serviceFilter || service === serviceFilter), [services, serviceFilter]);

  const currentRuleMap = useMemo(() => new Map(currentAccess.map((rule) => [ruleSignature(rule), rule])), [currentAccess]);
  const otherRuleMap = useMemo(() => new Map(otherAccess.map((rule) => [ruleSignature(rule), rule])), [otherAccess]);
  const rawDifferences = useMemo(() => {
    const rows: { side: 'current' | 'other'; rule: CatalogRoleAccess }[] = [];
    for (const [signature, rule] of currentRuleMap) if (!otherRuleMap.has(signature)) rows.push({ side: 'current', rule });
    for (const [signature, rule] of otherRuleMap) if (!currentRuleMap.has(signature)) rows.push({ side: 'other', rule });
    return rows.filter(({ rule }) => {
      if (serviceFilter && !matchService(rule.service_name, serviceFilter)) return false;
      if (!categoryFilter) return true;
      const mapping = classifyRule(rule, catalog);
      if (categoryFilter === CUSTOM_CATEGORY) return mapping.recognition === 'custom';
      return mapping.permissions.some((permission) => permission.category === categoryFilter);
    });
  }, [currentRuleMap, otherRuleMap, serviceFilter, categoryFilter, catalog]);

  const serviceOptions = [
    { value: '', label: t('roles.compareAllSources') },
    ...services.map((service) => ({ value: service.name, label: service.label ? `${service.label} (${service.name})` : service.name })),
  ];
  const categoryOptions = [
    { value: '', label: t('roles.compareAllCategories') },
    ...categories.map((category) => ({ value: category, label: permissionCategoryLabel(category, locale, t) })),
    { value: CUSTOM_CATEGORY, label: t('roles.customRulesCategory') },
  ];

  return (
    <section class="rounded-[8px] border border-line p-3" aria-labelledby="role-permission-comparison-title">
      <h3 id="role-permission-comparison-title" class="mb-2 text-sm font-semibold text-fg">{t('roles.compareBusinessPermissions')}</h3>
      <div class="grid gap-2 sm:grid-cols-2">
        <Select aria-label={t('roles.compareFilterSource')} value={serviceFilter} onValue={setServiceFilter} options={serviceOptions} />
        <Select aria-label={t('roles.compareFilterCategory')} value={categoryFilter} onValue={setCategoryFilter} options={categoryOptions} />
      </div>
      <label class="mt-2 inline-flex items-center gap-2 text-sm text-fg">
        <input type="checkbox" checked={onlyDifferences} onChange={(event) => setOnlyDifferences((event.currentTarget as HTMLInputElement).checked)} />
        {t('roles.compareOnlyDifferences')}
      </label>
      {sources.length === 0 && <p class="mt-2 text-sm text-fg-muted">{t('roles.permissionNoDataSources')}</p>}
      <div class="mt-2 flex flex-col gap-2">
        {sources.map((service) => {
          const serviceRecord = services.find((item) => item.name === service);
          const serviceName = serviceRecord?.label ? `${serviceRecord.label} (${service})` : service;
          const groups = categories
            .filter((category) => !categoryFilter || category === categoryFilter)
            .map((category) => ({
              category,
              rows: catalog.filter((permission) => permission.category === category).map((permission) => {
                const current = permissionCoverage(currentAccess, service, permission);
                const other = permissionCoverage(otherAccess, service, permission);
                const scopeDiffers = permissionScopeSignature(currentAccess, service, permission)
                  !== permissionScopeSignature(otherAccess, service, permission);
                return { permission, current, other, scopeDiffers, differs: current !== other || scopeDiffers };
              }).filter((row) => !onlyDifferences || row.differs),
            }))
            .filter((group) => group.rows.length > 0);
          return <details key={service} open class="rounded border border-line">
            <summary class="cursor-pointer px-3 py-2 text-sm font-semibold text-fg">{serviceName}</summary>
            <div class="border-t border-line p-2">
              {groups.length === 0 && <p class="text-sm text-fg-muted">{t('roles.compareNoDifference')}</p>}
              {groups.map((group) => <section key={group.category} class="mb-3 last:mb-0">
                <h4 class="mb-1 text-xs font-semibold uppercase tracking-wide text-fg-muted">{permissionCategoryLabel(group.category, locale, t)}</h4>
                <div class="overflow-x-auto">
                  <table class="w-full border-collapse text-xs">
                    <thead><tr class="border-b border-line text-left text-fg-muted">
                      <th class="px-2 py-1.5">{t('roles.comparePermissionName')}</th>
                      <th class="px-2 py-1.5">{currentName}</th>
                      <th class="px-2 py-1.5">{otherName}</th>
                      <th class="px-2 py-1.5">{t('roles.compareDifference')}</th>
                    </tr></thead>
                    <tbody>{group.rows.map(({ permission, current, other, scopeDiffers }) => {
                      const currentRules = rulesForPermission(currentAccess, service, permission);
                      const otherRules = rulesForPermission(otherAccess, service, permission);
                      return <tr key={permission.id} class="border-b border-line last:border-0 align-top">
                        <th class="px-2 py-2 text-left font-medium text-fg">
                          {permissionName(permission, locale)}
                          <p class="mt-0.5 font-normal text-fg-muted">{permissionDescription(permission, locale)}</p>
                          <details class="mt-1 font-normal">
                            <summary class="cursor-pointer text-brand">{t('roles.compareUnderlyingRules')}</summary>
                            <div class="mt-1 grid gap-2 sm:grid-cols-2">
                              {[{ side: 'current' as const, label: currentName, rules: currentRules }, { side: 'other' as const, label: otherName, rules: otherRules }].map(({ side, label, rules }) => <div key={side}>
                                <strong>{label}</strong>
                                {rules.length === 0 ? <p class="text-fg-muted">{t('roles.compareNoMappedRules')}</p> : rules.map((rule, index) => {
                                  const displayed = displayRule(rule, locale, catalog, t);
                                  return <div key={`${side}-${index}`} class="mt-1 break-all rounded bg-panel-2 p-1.5">
                                    <span>{displayed.label}</span>
                                    <p class="text-fg-muted">{rule.service_name} · {rule.component} · {displayed.operations}</p>
                                    {rule.permission_id && <p class="text-fg-muted">{t('roles.rulePermissionId')}: {rule.permission_id}</p>}
                                  </div>;
                                })}
                              </div>)}
                            </div>
                          </details>
                        </th>
                        <td class="px-2 py-2">{accessLabel(current, permission, t)}</td>
                        <td class="px-2 py-2">{accessLabel(other, permission, t)}</td>
                        <td class="px-2 py-2 font-medium">{differenceLabel(current, other, permission, scopeDiffers, t)}</td>
                      </tr>;
                    })}</tbody>
                  </table>
                </div>
              </section>)}
            </div>
          </details>;
        })}
      </div>
      <details class="mt-3 border-t border-line pt-2">
        <summary class="cursor-pointer text-sm font-medium text-fg">{t('roles.compareRawDifference', { count: rawDifferences.length })}</summary>
        {rawDifferences.length === 0 ? <p class="mt-2 text-xs text-fg-muted">{t('roles.compareNoRawDifference')}</p> : <ul class="mt-2 flex flex-col gap-2">
          {rawDifferences.map(({ side, rule }, index) => {
            const displayed = displayRule(rule, locale, catalog, t);
            const sideName = side === 'current' ? currentName : otherName;
            return <li key={`${side}-${index}`} class="rounded border border-line p-2 text-xs">
              <strong>{sideName} · {displayed.label}</strong>
              <p class="text-fg-muted">{displayed.mapping.permissions.length === 0 ? t('roles.customRulesCategory') : displayed.mapping.permissions.map((permission) => permissionCategoryLabel(permission.category, locale, t)).join(' / ')}</p>
              <p class="text-fg-muted">{displayed.mapping.recognition === 'custom' ? t('roles.ruleUnidentified') : displayed.mapping.recognition === 'readonly' ? t('roles.ruleReadonly') : t('roles.ruleRecognized')}</p>
              <details class="mt-1">
                <summary class="cursor-pointer text-brand">{t('roles.ruleTechnicalDetails')}</summary>
                <p class="mt-1 break-all">{t('roles.ruleDataSource')}: {rule.service_name}</p>
                <p class="break-all">{t('roles.ruleRawPath')}: {rule.component}</p>
                <p>{t('roles.ruleOperations')}: {displayed.operations}</p>
                <p>{t('roles.rulePermissionId')}: {rule.permission_id || '—'}</p>
                <p>{t('roles.ruleRequestor')}: {rule.requestor_mask ?? 1}</p>
                <p>{t('roles.ruleFilterOperator')}: {rule.filter_op || 'AND'}</p>
                {rule.filters?.length ? <p>{t('roles.ruleFilters')}: {JSON.stringify(rule.filters)}</p> : null}
              </details>
            </li>;
          })}
        </ul>}
      </details>
    </section>
  );
}
