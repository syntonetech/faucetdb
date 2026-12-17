import { ComponentChildren } from 'preact';
import { useEffect, useMemo, useRef, useState } from 'preact/hooks';
import { ServiceRecord } from '../components/ConnectionForm';
import { Icon } from '../components/Icon';
import { Drawer, confirm, toast } from '../components/Overlay';
import {
  Button,
  EmptyState,
  Field,
  IconButton,
  Input,
  Notice,
  PageHeader,
  Panel,
  Segmented,
  Select,
  Skeleton,
  StatusDot,
  Switch,
  useId,
} from '../components/ui';
import { ApiError, apiFetch, errorMessage } from '../hooks/useApi';
import { useI18n } from '../i18n/provider';
import type { TranslationFunction } from '../i18n';
import { buildTemplateAccess } from '../lib/role-templates';
import type { PermissionTemplate } from '../lib/role-templates';
import { PermissionMatrix } from '../components/PermissionMatrix';
import type { PermissionDefinition } from '../components/PermissionMatrix';

/* ------------------------------------------------------------------ Model */

// Verb bits, matching internal/model/role.go.
const GET = 1;
const POST = 2;
const PUT = 4;
const PATCH = 8;
const DELETE = 16;
const ALL = GET | POST | PUT | PATCH | DELETE;
const READ_WRITE = GET | POST | PUT | PATCH;

const VERBS: { bit: number; key: string; method: string }[] = [
  { bit: GET, key: 'read', method: 'GET' },
  { bit: POST, key: 'create', method: 'POST' },
  { bit: PUT, key: 'replace', method: 'PUT' },
  { bit: PATCH, key: 'update', method: 'PATCH' },
  { bit: DELETE, key: 'delete', method: 'DELETE' },
];

interface Filter {
  name: string;
  operator: string;
  value: string;
}

interface RoleAccess {
  id?: number;
  service_name: string;
  component: string;
  verb_mask: number;
  requestor_mask?: number;
  filters?: Filter[];
  filter_op?: string;
}

interface Role {
  id: number;
  name: string;
  description: string;
  is_active: boolean;
  access: RoleAccess[] | null;
  created_at?: string;
  updated_at?: string;
  revision: number;
}

interface KeyRecord {
  id: number;
  role_id: number;
  is_active: boolean;
}

type Level = 'read' | 'write' | 'full' | 'custom';
type TemplateKind = PermissionTemplate;

function levelForMask(mask: number): Level {
  if (mask === GET) return 'read';
  if (mask === READ_WRITE) return 'write';
  if (mask === ALL) return 'full';
  return 'custom';
}

const LEVEL_MASK: Record<Exclude<Level, 'custom'>, number> = { read: GET, write: READ_WRITE, full: ALL };

/** What a verb mask allows, in words: "Read", "Read and write", "Read, create and delete". */
function levelWords(mask: number, t: (key: string) => string): string {
  if (mask === GET) return t('roles.read');
  if (mask === READ_WRITE) return t('roles.readWrite');
  if (mask === ALL) return t('roles.fullAccess');
  const words = VERBS.filter((v) => mask & v.bit).map((v) => t(`roles.verb.${v.key}`));
  if (words.length === 0) return t('roles.noAccess');
  return words.length === 1 ? words[0] : `${words.slice(0, -1).join(', ')} ${t('roles.and')} ${words[words.length - 1]}`;
}

const isAll = (p: string) => p.trim() === '' || p.trim() === '*';

function Mono({ children }: { children: ComponentChildren }) {
  return <span class="font-mono text-[12.5px] text-fg">{children}</span>;
}

function databaseWords(service: string, t: (key: string) => string): ComponentChildren {
  if (isAll(service)) return t('roles.allDatabases');
  if (service.endsWith('*')) return <>{t('roles.databasesStartingWith')} <Mono>{service.slice(0, -1)}</Mono></>;
  return <Mono>{service}</Mono>;
}

const trimComponent = (c: string) => c.trim().replace(/^\/+|\/+$/g, '');

/**
 * True when a Tables pattern can never match a request. Request components
 * always start with a collection such as _table or _schema, so a prefix
 * pattern like "prod_*" (no slash, no leading underscore) matches nothing.
 * See MatchComponent in internal/rbac/rbac.go.
 */
function componentMatchesNothing(component: string): boolean {
  const comp = trimComponent(component);
  return !isAll(comp) && !comp.includes('/') && comp.endsWith('*') && !comp.startsWith('_');
}

/** One rule as a sentence: "Read on shop (all tables)", "Full access on orders in shop". */
function ruleSentence(r: RoleAccess, t: (key: string) => string): ComponentChildren {
  const level = levelWords(r.verb_mask, t);
  const comp = trimComponent(r.component);
  if (isAll(comp)) {
    // POST/PUT/DELETE on /_schema create, alter and drop tables.
    const ddl = (r.verb_mask & (POST | PUT | DELETE)) !== 0;
    return <>{level} {t('roles.on')} {databaseWords(r.service_name, t)} ({t('roles.allTables')}{ddl ? `, ${t('roles.includingSchemaChanges')}` : ''})</>;
  }
  if (componentMatchesNothing(comp)) {
    const prefix = comp.slice(0, -1);
    return (
      <>
        {t('roles.matchesNoTableBefore')} <Mono>{comp}</Mono> {t('roles.matchesNoTableMiddle')} <Mono>{prefix}</Mono>{t('roles.matchesNoTableAfter')} <Mono>_table/{comp}</Mono>.
      </>
    );
  }
  if (comp === '_table/*') {
    return <>{level} {t('roles.onRowsEveryTable')} {databaseWords(r.service_name, t)}, {t('roles.noSchemaChanges')}</>;
  }
  if (comp.startsWith('_table/') && comp.endsWith('*') && !comp.slice(7, -1).includes('/')) {
    return (
      <>
        {level} {t('roles.onRowsTablesStarting')} <Mono>{comp.slice(7, -1)}</Mono> {t('roles.in')} {databaseWords(r.service_name, t)}
      </>
    );
  }
  const bare = !comp.includes('/') && !comp.includes('*');
  return (
    <>
      {level} {t('roles.on')} {bare ? <>{t('roles.table')} </> : null}
      <Mono>{comp}</Mono> {t('roles.in')} {databaseWords(r.service_name, t)}
    </>
  );
}

/** Short summary for a role row. */
function roleSummary(access: RoleAccess[], t: TranslationFunction): ComponentChildren[] {
  if (access.length === 0) return [];
  const sameMask = access.every((r) => r.verb_mask === access[0].verb_mask);
  const allTables = access.every((r) => isAll(r.component));
  const exactDbs = access.every((r) => !isAll(r.service_name) && !r.service_name.endsWith('*'));
  if (access.length > 1 && sameMask && allTables && exactDbs) {
    const names = access.map((r) => r.service_name);
    const level = levelWords(access[0].verb_mask, t);
    if (names.length === 2) {
      return [<>{level} {t('roles.on')} <Mono>{names[0]}</Mono> {t('roles.and')} <Mono>{names[1]}</Mono> ({t('roles.allTables')})</>];
    }
    return [t('roles.databaseSummary', { level, count: names.length })];
  }
  const lines = access.slice(0, 2).map((rule) => ruleSentence(rule, t));
  if (access.length > 2) lines.push(t('roles.moreRules', { count: access.length - 2 }));
  return lines;
}

/* ----------------------------------------------------------- Form state */

const PATTERN = '__pattern__';

interface RuleForm {
  key: number;
  service: string;
  /** Show a free-text name pattern instead of the database picker. */
  servicePattern: boolean;
  /** "" means all tables (stored as "*"). */
  component: string;
  mask: number;
  level: Level;
  // Carried through untouched so editing a role never drops stored data.
  requestor_mask: number;
  filters: Filter[];
  filter_op: string;
}

interface RoleForm {
  name: string;
  description: string;
  is_active: boolean;
  rules: RuleForm[];
}

let ruleSeq = 0;

function newRule(service = '*'): RuleForm {
  return {
    key: ++ruleSeq,
    service,
    servicePattern: false,
    component: '',
    mask: GET,
    level: 'read',
    requestor_mask: 1,
    filters: [],
    filter_op: 'AND',
  };
}

function ruleFromAccess(a: RoleAccess, serviceNames: string[]): RuleForm {
  const service = a.service_name || '*';
  return {
    key: ++ruleSeq,
    service,
    servicePattern: !isAll(service) && service.endsWith('*') && !serviceNames.includes(service),
    component: isAll(a.component) ? '' : a.component,
    mask: a.verb_mask,
    level: levelForMask(a.verb_mask),
    requestor_mask: a.requestor_mask ?? 1,
    filters: a.filters || [],
    filter_op: a.filter_op || 'AND',
  };
}

function ruleToAccess(r: RuleForm): RoleAccess {
  return {
    service_name: r.service.trim() || '*',
    component: r.component.trim() || '*',
    verb_mask: r.mask,
    requestor_mask: r.requestor_mask,
    filters: r.filters,
    filter_op: r.filter_op,
  };
}

const TEMPLATES: { id: TemplateKind; nameKey: string; descriptionKey: string; labelKey: string; hintKey: string }[] = [
  {
    id: 'read',
    labelKey: 'roles.templateReadTitle',
    hintKey: 'roles.templateReadHelp',
    nameKey: 'roles.templateReadName',
    descriptionKey: 'roles.templateReadDescription',
  },
  {
    id: 'ai_sql',
    labelKey: 'roles.templateAISQLTitle',
    hintKey: 'roles.templateAISQLHelp',
    nameKey: 'roles.templateAISQLName',
    descriptionKey: 'roles.templateAISQLDescription',
  },
  {
    id: 'maintenance',
    labelKey: 'roles.templateMaintenanceTitle',
    hintKey: 'roles.templateMaintenanceHelp',
    nameKey: 'roles.templateMaintenanceName',
    descriptionKey: 'roles.templateMaintenanceDescription',
  },
  {
    id: 'full',
    labelKey: 'roles.templateFullTitle',
    hintKey: 'roles.templateFullHelp',
    nameKey: 'roles.templateFullName',
    descriptionKey: 'roles.templateFullDescription',
  },
];

/* ------------------------------------------------------------------ Page */

export function Roles() {
  const { t } = useI18n();
  const [roles, setRoles] = useState<Role[] | null>(null);
  const [keys, setKeys] = useState<KeyRecord[]>([]);
  const [services, setServices] = useState<ServiceRecord[]>([]);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [editor, setEditor] = useState<{ open: boolean; role?: Role | null; copyFrom?: Role; template?: TemplateKind }>({ open: false });
  const [flash, setFlash] = useState<number | null>(null);
  const [catalog, setCatalog] = useState<PermissionDefinition[]>([]);
  const [catalogError, setCatalogError] = useState<string | null>(null);

  useEffect(() => {
    load();
    apiFetch('/api/v1/system/service')
      .then((res) => setServices(res.resource || []))
      .catch(() => setServices([]));
    apiFetch<{ resource: PermissionDefinition[] }>('/api/v1/system/permission-catalog')
      .then((res) => { setCatalog(res.resource || []); setCatalogError(null); })
      .catch((err) => setCatalogError(errorMessage(err)));
  }, []);

  async function load() {
    const [r, k] = await Promise.allSettled([apiFetch('/api/v1/system/role'), apiFetch('/api/v1/system/api-key')]);
    if (r.status === 'fulfilled') {
      setRoles(r.value.resource || []);
      setLoadError(null);
    } else {
      setRoles((prev) => prev || []);
      setLoadError(errorMessage(r.reason));
    }
    if (k.status === 'fulfilled') setKeys(k.value.resource || []);
  }

  const keyCounts = useMemo(() => {
    const m = new Map<number, { active: number; total: number }>();
    for (const k of keys) {
      const c = m.get(k.role_id) || { active: 0, total: 0 };
      c.total++;
      if (k.is_active) c.active++;
      m.set(k.role_id, c);
    }
    return m;
  }, [keys]);

  function configureTemplate(template: TemplateKind) {
    setEditor({ open: true, template });
  }

  function copyRole(role: Role) {
    setEditor({ open: true, copyFrom: role });
  }

  async function deactivate(role: Role) {
    const ok = await confirm({
      title: t('roles.deactivateConfirmTitle', { name: role.name }),
      body: t('roles.deactivateConfirmBody'),
      confirmLabel: t('roles.deactivateRole'),
      danger: true,
    });
    if (!ok) return;
    try {
      await apiFetch(`/api/v1/system/role/${role.id}`, { method: 'PUT', body: { is_active: false } });
      toast(t('roles.deactivated', { name: role.name }));
      load();
    } catch (err) {
      toast(errorMessage(err, t('roles.deactivateFailed')), 'bad');
    }
  }

  async function remove(role: Role) {
    const totalKeys = keyCounts.get(role.id)?.total || 0;
    if (role.is_active) {
      await deactivate(role);
      return;
    }
    if (totalKeys > 0) {
      await confirm({
        title: t('roles.keysMustBeRemovedTitle', { name: role.name }),
        body: t('roles.keysMustBeRemovedBody', { count: totalKeys }),
        confirmLabel: t('common.done'),
      });
      return;
    }
    const ok = await confirm({
      title: t('roles.permanentDeleteConfirmTitle', { name: role.name }),
      body: t('roles.permanentDeleteConfirmBody'),
      confirmLabel: t('roles.permanentDeleteAction'),
      danger: true,
    });
    if (!ok) return;
    try {
      await apiFetch(`/api/v1/system/role/${role.id}`, { method: 'DELETE' });
      toast(t('roles.permanentlyDeleted', { name: role.name }));
      load();
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        toast(t('roles.permanentDeleteConflict'), 'bad');
      } else {
        toast(errorMessage(err, t('roles.permanentDeleteFailed')), 'bad');
      }
    }
  }

  function onSaved(role: Role, created: boolean) {
    setEditor({ open: false });
    setFlash(role.id);
    toast(created ? t('roles.created', { name: role.name }) : t('roles.changesSaved', { name: role.name }));
    load();
  }

  const createButton = (
    <Button variant="primary" icon="plus" onClick={() => setEditor({ open: true })}>
      {t('roles.createRole')}
    </Button>
  );

  return (
    <div>
      <PageHeader
        title={t('navigation.roles')}
        description={t('roles.description')}
        actions={roles && roles.length > 0 ? createButton : undefined}
      />

      {loadError && <p class="mb-4 text-sm text-bad">{t('roles.loadFailed', { error: loadError })}</p>}

      {roles === null ? (
        <Panel bodyClass="divide-y divide-line">
          {[0, 1].map((i) => (
            <div key={i} class="flex items-center gap-4 px-5 py-4">
              <Skeleton class="w-8 h-8 rounded-[8px]" />
              <div class="flex-1 flex flex-col gap-2">
                <Skeleton class="h-4 w-40" />
                <Skeleton class="h-3 w-72" />
              </div>
            </div>
          ))}
        </Panel>
      ) : roles.length === 0 ? (
        <Panel>
          <EmptyState icon="shield" title={t('roles.firstRoleTitle')}>
            {t('roles.firstRoleHelp')}
          </EmptyState>
          <div class="px-6 pb-8 sm:px-10 -mt-2 flex flex-col gap-2 max-w-[640px]">
            {TEMPLATES.map((template) => (
              <div key={template.nameKey} class="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3 rounded-[8px] border border-line">
                <div class="flex-1 min-w-[220px]">
                  <p class="text-base font-medium text-fg">{t(template.labelKey)}</p>
                  <p class="text-sm text-fg-muted">{t(template.hintKey)}</p>
                </div>
                <Button size="sm" variant="secondary" aria-label={t('roles.configureTemplate', { name: t(template.labelKey) })} onClick={() => configureTemplate(template.id)}>
                  {t('roles.configureTemplateAction')}
                </Button>
              </div>
            ))}
            <div class="mt-2">
              <Button variant="primary" icon="plus" onClick={() => setEditor({ open: true })}>
                {t('roles.createCustomRole')}
              </Button>
            </div>
          </div>
        </Panel>
      ) : (
        <Panel bodyClass="divide-y divide-line">
          {roles.map((role) => {
            const access = role.access || [];
            const counts = keyCounts.get(role.id);
            const active = counts?.active || 0;
            const summary = roleSummary(access, t);
            return (
              <div key={role.id} class={`px-5 py-4 ${flash === role.id ? 'anim-flash' : ''}`}>
                <div class="flex flex-wrap items-start gap-x-4 gap-y-3">
                  <span class="inline-flex items-center justify-center w-8 h-8 rounded-[8px] bg-panel-2 border border-line text-fg-muted shrink-0" aria-hidden="true">
                    <Icon name="shield" size={16} />
                  </span>
                  <div class="min-w-0 flex-1 basis-60">
                    <div class="flex flex-wrap items-center gap-x-2.5 gap-y-1">
                      <h2 class="text-base font-semibold text-fg break-all">{role.name}</h2>
                      {role.is_active ? <StatusDot status="ok" label={t('roles.active')} /> : <StatusDot status="idle" label={t('roles.inactiveStatus')} />}
                    </div>
                    {role.description && <p class="text-sm text-fg-muted mt-0.5">{role.description}</p>}
                    <div class="mt-2 flex flex-col gap-0.5 text-sm text-fg-muted">
                      {summary.length === 0 ? (
                        <p class="text-warn">
                          <Icon name="alert" size={14} class="inline -mt-0.5 mr-1.5" />
                          {t('roles.noRulesSummary')}
                        </p>
                      ) : (
                        summary.map((line, i) => <p key={i}>{line}</p>)
                      )}
                    </div>
                    <p class="mt-2 text-sm text-fg-muted">
                      {(!counts || counts.total === 0) ? (
                        <>
                          {t('roles.noActiveKeys')} {' '}
                          <a class="link" href={`/api-keys?new=1&role=${role.id}`}>
                            {t('roles.createKeyWithRole')}
                          </a>
                        </>
                      ) : (
                        <a class="link" href="/api-keys">
                          {t('roles.keyCount', { active, total: counts.total })}
                        </a>
                      )}
                    </p>
                  </div>
                  <div class="flex items-center gap-1.5">
                    <Button size="sm" variant="ghost" icon="pencil" onClick={() => setEditor({ open: true, role })}>
                      {t('common.edit')}
                    </Button>
                    <Button size="sm" variant="ghost" onClick={() => copyRole(role)}>
                      {t('roles.copyRole')}
                    </Button>
                    {role.is_active ? (
                      <Button size="sm" variant="ghost" onClick={() => deactivate(role)}>{t('roles.deactivateRole')}</Button>
                    ) : (
                      <IconButton icon="trash" label={t('roles.permanentDeleteConfirmTitle', { name: role.name })} onClick={() => remove(role)} class="hover:!text-bad" />
                    )}
                  </div>
                </div>
              </div>
            );
          })}
        </Panel>
      )}

      <RoleEditor
        open={editor.open}
        role={editor.role || null}
        copyFrom={editor.copyFrom || null}
        initialTemplate={editor.template}
        roles={roles || []}
        services={services}
        keyCounts={keyCounts}
        catalog={catalog}
        catalogError={catalogError}
        onClose={() => setEditor({ open: false })}
        onSaved={onSaved}
      />
    </div>
  );
}

function uniqueName(base: string, roles: Role[]): string {
  const taken = new Set(roles.map((r) => r.name.toLowerCase()));
  if (!taken.has(base.toLowerCase())) return base;
  for (let i = 2; ; i++) {
    const n = `${base} ${i}`;
    if (!taken.has(n.toLowerCase())) return n;
  }
}

/* ---------------------------------------------------------------- Editor */

function RoleEditor({ open, role, copyFrom, roles, services, keyCounts, catalog, catalogError, initialTemplate, onClose, onSaved }: {
  open: boolean;
  role: Role | null;
  copyFrom: Role | null;
  roles: Role[];
  services: ServiceRecord[];
  keyCounts: Map<number, { active: number; total: number }>;
  catalog: PermissionDefinition[];
  catalogError: string | null;
  initialTemplate?: TemplateKind;
  onClose: () => void;
  onSaved: (role: Role, created: boolean) => void;
}) {
  const { t } = useI18n();
  const serviceNames = useMemo(() => services.map((s) => s.name), [services]);
  const [form, setForm] = useState<RoleForm>({ name: '', description: '', is_active: true, rules: [] });
  const [errors, setErrors] = useState<{ name?: string; rules?: string }>({});
  const [saveError, setSaveError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [tables, setTables] = useState<Record<string, string[] | 'loading' | 'error'>>({});
  const [templateKind, setTemplateKind] = useState<TemplateKind>('read');
  const [templateAllServices, setTemplateAllServices] = useState(false);
  const [templateServices, setTemplateServices] = useState<string[]>([]);
  const [templateSearch, setTemplateSearch] = useState('');
  const [templateError, setTemplateError] = useState<string | null>(null);
  const [compareRoleId, setCompareRoleId] = useState('');
  const nameId = useId('role-name');
  const descId = useId('role-desc');
  const tableReq = useRef(new Set<string>());

  useEffect(() => {
    if (!open) return;
    setErrors({});
    setSaveError(null);
    setTemplateKind(initialTemplate || 'read');
    setTemplateAllServices(false);
    setTemplateServices(services.length === 1 ? [services[0].name] : []);
    setTemplateSearch('');
    setTemplateError(null);
    setCompareRoleId('');
    const sourceRole = role || copyFrom;
    if (sourceRole) {
      setForm({
        name: copyFrom && !role ? uniqueName(`${copyFrom.name} ${t('roles.copySuffix')}`, roles) : sourceRole.name,
        description: sourceRole.description || '',
        is_active: role ? role.is_active : sourceRole.is_active,
        rules: (sourceRole.access || []).map((a) => ruleFromAccess(a, serviceNames)),
      });
    } else {
      setForm({ name: '', description: '', is_active: true, rules: [newRule(serviceNames.length === 1 ? serviceNames[0] : '*')] });
    }
  }, [open, role, copyFrom, initialTemplate]);

  // Fetch table names for each concrete database used in a rule, once.
  useEffect(() => {
    if (!open) return;
    for (const r of form.rules) {
      const s = r.service.trim();
      if (r.servicePattern || isAll(s) || !serviceNames.includes(s) || tableReq.current.has(s)) continue;
      tableReq.current.add(s);
      setTables((t) => ({ ...t, [s]: 'loading' }));
      apiFetch(`/api/v1/${encodeURIComponent(s)}/_table`)
        .then((res) => setTables((t) => ({ ...t, [s]: (res.resource || []).map((x: { name: string }) => x.name) })))
        .catch(() => {
          tableReq.current.delete(s);
          setTables((t) => ({ ...t, [s]: 'error' }));
        });
    }
  }, [open, form.rules, serviceNames]);

  function patchRule(key: number, patch: Partial<RuleForm>) {
    setForm((f) => ({ ...f, rules: f.rules.map((r) => (r.key === key ? { ...r, ...patch } : r)) }));
  }

  async function applyTemplate() {
    const scope = templateAllServices ? ['*'] : templateServices;
    if (scope.length === 0) {
      setTemplateError(t('roles.templateChooseDatabase'));
      return;
    }
    if (form.rules.length > 0) {
      const accepted = await confirm({ title: t('roles.templateReplaceTitle'), body: t('roles.templateReplaceHelp'), confirmLabel: t('roles.applyTemplateAction'), danger: true });
      if (!accepted) return;
    }
    const definition = TEMPLATES.find((item) => item.id === templateKind)!;
    setForm((current) => ({
      ...current,
      name: current.name || uniqueName(t(definition.nameKey), roles),
      description: current.description || t(definition.descriptionKey),
      rules: buildTemplateAccess(templateKind, scope).map((access) => ruleFromAccess(access, serviceNames)),
    }));
    setErrors({});
    setTemplateError(null);
  }

  function validate(): boolean {
    const e: { name?: string; rules?: string } = {};
    const name = form.name.trim();
    if (!name) e.name = t('roles.nameRequired');
    else if (roles.some((r) => r.id !== role?.id && r.name.toLowerCase() === name.toLowerCase())) e.name = t('roles.nameTaken', { name });
    if (form.rules.some((r) => r.mask === 0)) e.rules = t('roles.ruleNeedsPermission');
    else if (form.rules.some((r) => r.servicePattern && !r.service.trim())) e.rules = t('roles.databasePatternRequired');
    setErrors(e);
    return !e.name && !e.rules;
  }

  const currentAccess = role?.access || [];
  const proposedAccess = form.rules.map(ruleToAccess);
  const ruleKey = (rule: RoleAccess) => JSON.stringify({
    service_name: rule.service_name,
    component: rule.component,
    verb_mask: rule.verb_mask,
    requestor_mask: rule.requestor_mask ?? 1,
    filters: rule.filters || [],
    filter_op: rule.filter_op || 'AND',
  });
  const currentKeys = new Set(currentAccess.map(ruleKey));
  const proposedKeys = new Set(proposedAccess.map(ruleKey));
  const addedRules = proposedAccess.filter((rule) => !currentKeys.has(ruleKey(rule)));
  const removedRules = currentAccess.filter((rule) => !proposedKeys.has(ruleKey(rule)));
  const activeStateChanged = !!role && role.is_active !== form.is_active;
  const rightsExpanded = addedRules.length > 0 || (!!role && !role.is_active && form.is_active);
  const rightsReduced = removedRules.length > 0 || (!!role && role.is_active && !form.is_active);
  const changedRules = [...addedRules, ...removedRules, ...(activeStateChanged ? currentAccess : [])];
  const affectedServices = [...new Set(changedRules.map((rule) => rule.service_name))];
  const affectedTools = [...new Set(catalog.flatMap((permission) => {
    const tools = permission.mcp_tools ?? [];
    if (tools.length === 0) return [];
    const mapped = permission.rules.some((rule) => changedRules.some((changed) =>
      changed.component === '*' || changed.component === rule.component ||
      (rule.component.endsWith('*') && changed.component.startsWith(rule.component.slice(0, -1))) ||
      (changed.component.endsWith('*') && rule.component.startsWith(changed.component.slice(0, -1))),
    ));
    return mapped ? tools : [];
  }))];
  const associatedKeyCount = role ? keyCounts.get(role.id)?.total || 0 : 0;
  const comparisonRole = roles.find((item) => String(item.id) === compareRoleId);
  const comparisonRules = comparisonRole?.access || [];
  const comparisonKeys = new Set(comparisonRules.map(ruleKey));
  const compareAdded = proposedAccess.filter((rule) => !comparisonKeys.has(ruleKey(rule)));
  const compareRemoved = comparisonRules.filter((rule) => !proposedKeys.has(ruleKey(rule)));

  function describeRule(rule: RoleAccess) {
    const verbs = VERBS.filter((verb) => rule.verb_mask & verb.bit).map((verb) => verb.method).join(',');
    return `${rule.service_name} / ${rule.component} · ${verbs || rule.verb_mask}`;
  }

  async function save() {
    if (!validate()) return;
    if (role && (changedRules.length > 0 || activeStateChanged)) {
      const direction = rightsExpanded && rightsReduced
        ? t('roles.permissionChangeMixed')
        : rightsExpanded
          ? t('roles.permissionExpansion')
          : t('roles.permissionReduction');
      const accepted = await confirm({
        title: t('roles.permissionChangeConfirmTitle'),
        body: `${t('roles.permissionChangeConfirmBody', {
          added: addedRules.length,
          removed: removedRules.length,
          keys: associatedKeyCount,
          sources: affectedServices.join(', ') || t('roles.impactNone'),
        })} ${direction}`,
        confirmLabel: t('roles.permissionChangeConfirmAction'),
        danger: rightsExpanded,
      });
      if (!accepted) return;
    }
    setSaving(true);
    setSaveError(null);
    const access = form.rules.map(ruleToAccess);
    const name = form.name.trim();
    try {
      let saved: Role;
      if (role) {
        saved = await apiFetch<Role>(`/api/v1/system/role/${role.id}`, {
          method: 'PUT',
          body: { name, description: form.description.trim(), is_active: form.is_active, access, revision: role.revision },
        });
      } else {
        saved = await apiFetch<Role>('/api/v1/system/role', {
          method: 'POST',
          body: { name, description: form.description.trim(), access },
        });
        // The create endpoint always makes roles active.
        if (!form.is_active) {
          saved = await apiFetch<Role>(`/api/v1/system/role/${saved.id}`, { method: 'PUT', body: { is_active: false } });
        }
      }
      onSaved(saved, !role);
    } catch (err) {
      const msg = err instanceof ApiError && err.status === 409 ? t('roles.staleRole') : errorMessage(err, t('roles.saveFailed'));
      setSaveError(/unique/i.test(msg) ? t('roles.nameTaken', { name }) : msg);
    } finally {
      setSaving(false);
    }
  }

  const clearedDescription = !!role && !!role.description && !form.description.trim();

  return (
    <Drawer
      open={open}
      onClose={onClose}
      title={role ? t('roles.editTitle', { name: role.name }) : copyFrom ? t('roles.copyTitle', { name: copyFrom.name }) : t('roles.createRole')}
      description={t('roles.editorDescription')}
      width="max-w-[680px]"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" loading={saving} onClick={save}>
            {role ? t('common.save') : t('roles.createRole')}
          </Button>
        </>
      }
    >
      <form
        class="flex flex-col gap-5"
        onSubmit={(e) => {
          e.preventDefault();
          save();
        }}
      >
        {saveError && <Notice tone="bad" title={t('roles.saveFailedTitle')}>{saveError}</Notice>}

        <div class="grid gap-4 sm:grid-cols-2">
          <Field label={t('roles.name')} htmlFor={nameId} error={errors.name}>
            <Input id={nameId} value={form.name} onValue={(v) => setForm({ ...form, name: v })} placeholder={t('roles.namePlaceholder')} invalid={!!errors.name} autoComplete="off" />
          </Field>
          <Field label={t('roles.descriptionField')} htmlFor={descId} optional hint={clearedDescription ? t('roles.descriptionKept') : undefined}>
            <Input id={descId} value={form.description} onValue={(v) => setForm({ ...form, description: v })} placeholder={t('roles.descriptionPlaceholder')} />
          </Field>
        </div>

        <Switch
          checked={form.is_active}
          onChange={(v) => setForm({ ...form, is_active: v })}
          label={t('roles.active')}
          description={t('roles.activeHelp')}
        />
        {role && role.is_active !== form.is_active && <Notice tone="warn">{t('roles.statusImpactChange')}</Notice>}

        {copyFrom && !role && <Notice tone="info">{t('roles.copyHelp')}</Notice>}

        {role && <section class="rounded-[8px] border border-line bg-panel-2/30 p-3 text-sm" aria-live="polite">
          <h3 class="font-semibold text-fg">{t('roles.impactTitle')}</h3>
          <p class="mt-1 text-fg-muted">{t('roles.impactKeyCount', { count: associatedKeyCount })}</p>
          <p class="mt-1 text-fg-muted">{t('roles.impactRuleCounts', { added: addedRules.length, removed: removedRules.length })}</p>
          <p class="mt-1 text-fg-muted">{t('roles.impactSources', { sources: affectedServices.join(', ') || t('roles.impactNone') })}</p>
          <p class="mt-1 text-fg-muted">{t('roles.impactMCP', { tools: affectedTools.join(', ') || t('roles.impactNone') })}</p>
          {changedRules.length > 0 && <div class="mt-2 grid gap-2 sm:grid-cols-2">
            <div><p class="font-medium text-ok">{t('roles.impactAdded')}</p>{addedRules.map((rule, index) => <code key={`a${index}`} class="block break-all text-xs text-fg-muted">{describeRule(rule)}</code>)}</div>
            <div><p class="font-medium text-warn">{t('roles.impactRemoved')}</p>{removedRules.map((rule, index) => <code key={`r${index}`} class="block break-all text-xs text-fg-muted">{describeRule(rule)}</code>)}</div>
          </div>}
        </section>}

        <section class="flex flex-col gap-3 rounded-[8px] border border-line bg-panel-2/40 p-4" aria-labelledby={`${nameId}-template`}>
          <div>
            <h3 id={`${nameId}-template`} class="text-base font-semibold text-fg">{t('roles.templatesTitle')}</h3>
            <p class="text-sm text-fg-muted mt-0.5">{t('roles.templatesHelp')}</p>
          </div>
          <Field label={t('roles.templateChoice')}>
            <Select value={templateKind} onValue={(v) => setTemplateKind(v as TemplateKind)} options={TEMPLATES.map((item) => ({ value: item.id, label: t(item.labelKey) }))} />
          </Field>
          <label class="flex items-start gap-2 text-sm text-fg">
            <input type="checkbox" class="mt-1 accent-brand" checked={templateAllServices} onChange={(e) => setTemplateAllServices((e.target as HTMLInputElement).checked)} />
            <span>{t('roles.templateAllDatabases')}<span class="block text-xs text-fg-muted">{t('roles.templateAllDatabasesHelp')}</span></span>
          </label>
          {!templateAllServices && <div class="flex flex-col gap-2">
            <Input value={templateSearch} onValue={setTemplateSearch} placeholder={t('roles.templateSearchDatabases')} aria-label={t('roles.templateSearchDatabases')} />
            <div class="max-h-36 overflow-auto flex flex-col gap-1 rounded-[6px] border border-line p-2">
              {services.filter((service) => service.name.toLowerCase().includes(templateSearch.toLowerCase())).map((service) => (
                <label key={service.id} class="flex items-center gap-2 py-1 text-sm text-fg">
                  <input type="checkbox" class="accent-brand" checked={templateServices.includes(service.name)} onChange={(e) => setTemplateServices((current) => (e.currentTarget.checked ? [...current, service.name] : current.filter((name) => name !== service.name)))} />
                  <span class="font-mono">{service.name}</span>
                  {!service.is_active && <span class="text-xs text-fg-muted">{t('services.status.paused')}</span>}
                </label>
              ))}
              {services.length === 0 && <p class="text-xs text-fg-muted">{t('roles.templateNoDatabases')}</p>}
            </div>
          </div>}
          {templateKind === 'ai_sql' && <Notice tone="warn">{t('roles.templateAISQLRisk')}</Notice>}
          {templateKind === 'full' && <Notice tone="warn">{t('roles.templateFullRisk')}</Notice>}
          {templateError && <p class="text-sm text-bad" role="alert">{templateError}</p>}
          <div><Button size="sm" variant="secondary" onClick={applyTemplate}>{t('roles.applyTemplateAction')}</Button></div>
        </section>

        {catalogError ? <Notice tone="warn" title={t('roles.permissionCatalogUnavailable')}>{catalogError} {t('roles.permissionCatalogFallback')}</Notice> : catalog.length > 0 ? (
          <PermissionMatrix
            services={services}
            catalog={catalog}
            access={form.rules.map(ruleToAccess)}
            onChange={(rules) => setForm((current) => ({ ...current, rules: rules.map((rule) => ruleFromAccess(rule, serviceNames)) }))}
          />
        ) : <p class="text-xs text-fg-muted">{t('roles.permissionCatalogLoading')}</p>}

        {roles.length > 1 && <section class="rounded-[8px] border border-line p-3">
          <Field label={t('roles.compareRole')}>
            <Select value={compareRoleId} onValue={setCompareRoleId} options={[{ value: '', label: t('roles.compareChoose') }, ...roles.filter((item) => item.id !== role?.id).map((item) => ({ value: String(item.id), label: item.name }))]} />
          </Field>
          {comparisonRole && <div class="mt-2 grid gap-2 sm:grid-cols-2 text-xs">
            <div><p class="font-medium text-ok">{t('roles.compareOnlyThis', { name: role?.name || form.name || t('roles.createRole') })} ({compareAdded.length})</p>{compareAdded.map((rule, index) => <code key={`ca${index}`} class="block break-all text-fg-muted">{describeRule(rule)}</code>)}</div>
            <div><p class="font-medium text-warn">{t('roles.compareOnlyOther', { name: comparisonRole.name })} ({compareRemoved.length})</p>{compareRemoved.map((rule, index) => <code key={`cr${index}`} class="block break-all text-fg-muted">{describeRule(rule)}</code>)}</div>
          </div>}
        </section>}

        <details class="pt-4 border-t border-line" open={!!catalogError}>
        <summary class="cursor-pointer py-2 text-sm font-semibold text-fg">{t('roles.rawRuleDetails', { count: form.rules.length })}</summary>
        <section class="flex flex-col gap-3 pt-2" aria-labelledby={`${nameId}-rules`}>
          <div class="flex items-start justify-between gap-4">
            <div>
              <h3 id={`${nameId}-rules`} class="text-base font-semibold text-fg">{t('roles.accessRules')}</h3>
              <p class="text-sm text-fg-muted mt-0.5">{t('roles.accessRulesHelp')}</p>
            </div>
            <Button size="sm" variant="secondary" icon="plus" onClick={() => setForm({ ...form, rules: [...form.rules, newRule()] })}>
              {t('roles.addRule')}
            </Button>
          </div>

          {errors.rules && <p class="text-sm text-bad" role="alert">{errors.rules}</p>}

          {form.rules.length === 0 ? (
            <div class="px-4 py-5 rounded-[8px] border border-dashed border-line-strong text-sm text-fg-muted">
              {t('roles.noRulesYet')} {' '}
              <button type="button" class="link" onClick={() => setForm({ ...form, rules: [newRule()] })}>
                {t('roles.addRule')}
              </button>
            </div>
          ) : (
            form.rules.map((r, i) => (
              <RuleEditor
                key={r.key}
                index={i}
                rule={r}
                services={services}
                tables={!r.servicePattern && !isAll(r.service) ? tables[r.service.trim()] : undefined}
                onChange={(patch) => patchRule(r.key, patch)}
                onRemove={() => setForm({ ...form, rules: form.rules.filter((x) => x.key !== r.key) })}
              />
            ))
          )}

          <PatternHelp />
        </section>
        </details>

        <details class="pt-3 border-t border-line">
          <summary class="cursor-pointer text-sm font-semibold text-fg">{t('roles.previewTitle')}</summary>
          <Preview form={form} t={t} />
        </details>

        {/* Lets Enter in a text field submit the form. */}
        <button type="submit" class="hidden" tabIndex={-1} aria-hidden="true" />
      </form>
    </Drawer>
  );
}

function RuleEditor({ index, rule, services, tables, onChange, onRemove }: {
  index: number;
  rule: RuleForm;
  services: ServiceRecord[];
  tables?: string[] | 'loading' | 'error';
  onChange: (patch: Partial<RuleForm>) => void;
  onRemove: () => void;
}) {
  const { t } = useI18n();
  const dbId = useId('rule-db');
  const patId = useId('rule-pat');
  const tblId = useId('rule-tbl');
  const listId = useId('rule-tables');
  const names = services.map((s) => s.name);
  const svc = rule.service.trim();

  const dbOptions = [
    { value: '*', label: t('roles.allDatabases') },
    ...services.map((s) => ({ value: s.name, label: s.is_active ? s.name : `${s.name} (${t('services.status.paused')})` })),
  ];
  if (!rule.servicePattern && !isAll(svc) && !names.includes(svc)) {
    dbOptions.push({ value: svc, label: `${svc} (${t('roles.notConnected')})` });
  }
  dbOptions.push({ value: PATTERN, label: t('roles.namePattern') });

  const tableList = Array.isArray(tables) ? tables : [];
  const tableHint =
    rule.component.trim() === '_knowledge' || rule.component.trim().startsWith('_knowledge/')
      ? t('roles.knowledgeHint')
      : tables === 'loading'
      ? t('roles.loadingTables')
      : tables === 'error'
        ? t('roles.tablesLoadFailed')
        : rule.component.trim() === ''
          ? t('roles.allTablesHint')
          : componentMatchesNothing(rule.component)
            ? t('roles.tablePatternNoMatch', { prefix: rule.component.trim().slice(0, -1), pattern: rule.component.trim() })
            : rule.component.trim().includes('/') || rule.component.includes('*')
            ? t('roles.patternHint')
            : t('roles.tableAccessHint', { table: rule.component.trim() });

  return (
    <fieldset class="rounded-[8px] border border-line bg-panel-2/40 p-4 flex flex-col gap-4 min-w-0">
      <legend class="sr-only">{t('roles.ruleNumber', { count: index + 1 })}</legend>
      <div class="grid gap-3 sm:grid-cols-2">
        <div class="flex flex-col gap-2 min-w-0">
          <Field label={t('roles.database')} htmlFor={dbId}>
            <Select
              id={dbId}
              value={rule.servicePattern ? PATTERN : isAll(svc) ? '*' : svc}
              options={dbOptions}
              onValue={(v) =>
                v === PATTERN
                  ? onChange({ servicePattern: true, service: isAll(svc) ? '' : svc.endsWith('*') ? svc : `${svc}*` })
                  : onChange({ servicePattern: false, service: v, component: v === svc ? rule.component : '' })
              }
            />
          </Field>
          {rule.servicePattern && (
            <Field label={t('roles.databasePattern')} htmlFor={patId} hint={t('roles.databasePatternHelp')}>
              <Input id={patId} mono value={rule.service} onValue={(v) => onChange({ service: v })} placeholder="prod_*" autoComplete="off" spellcheck={false} />
            </Field>
          )}
        </div>
        <Field label={t('roles.tables')} htmlFor={tblId} hint={tableHint}>
          <div class="flex gap-1.5">
            <Input
              id={tblId}
              mono
              list={tableList.length ? listId : undefined}
              value={rule.component}
              onValue={(v) => onChange({ component: v === '*' ? '' : v })}
              placeholder={t('roles.allTables')}
              autoComplete="off"
              spellcheck={false}
            />
            {rule.component.trim() !== '' && (
              <Button size="md" variant="ghost" onClick={() => onChange({ component: '' })} class="shrink-0">
                {t('roles.allTables')}
              </Button>
            )}
          </div>
          {tableList.length > 0 && (
            <datalist id={listId}>
              {tableList.map((t) => (
                <option key={t} value={t} />
              ))}
            </datalist>
          )}
        </Field>
      </div>

      <div class="flex flex-col gap-2">
        <span class="text-sm font-medium text-fg" id={`${dbId}-lvl`}>
          {t('roles.access')}
        </span>
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="max-w-full overflow-x-auto">
            <Segmented<Level>
              label={t('roles.accessForRule', { count: index + 1 })}
              value={rule.level}
              onChange={(level) => onChange(level === 'custom' ? { level } : { level, mask: LEVEL_MASK[level] })}
              options={[
                { value: 'read', label: t('roles.readOnly') },
                { value: 'write', label: t('roles.readWrite') },
                { value: 'full', label: t('roles.full') },
                { value: 'custom', label: t('roles.custom') },
              ]}
            />
          </div>
          <Button size="sm" variant="ghost" icon="trash" onClick={onRemove} aria-label={t('roles.removeRule', { count: index + 1 })} class="hover:!text-bad">
            {t('common.remove')}
          </Button>
        </div>
        {rule.level === 'custom' ? (
          <div class="flex flex-wrap gap-x-5 gap-y-2 pt-1" role="group" aria-label={`Permissions for rule ${index + 1}`}>
            {VERBS.map((v) => (
              <label key={v.bit} class="inline-flex items-center gap-2 text-sm text-fg cursor-pointer">
                <input
                  type="checkbox"
                  class="w-4 h-4 accent-brand cursor-pointer"
                  checked={(rule.mask & v.bit) !== 0}
                  onChange={(e) => onChange({ mask: (e.target as HTMLInputElement).checked ? rule.mask | v.bit : rule.mask & ~v.bit })}
                />
                {t(`roles.verb.${v.key}`)}
                <span class="font-mono text-[11px] text-fg-faint">{v.method}</span>
              </label>
            ))}
          </div>
        ) : (
          <p class="text-xs text-fg-muted">
            {rule.level === 'read' && t('roles.levelReadHelp')}
            {rule.level === 'write' && t('roles.levelWriteHelp')}
            {rule.level === 'full' && t('roles.levelFullHelp')}
            {rule.level !== 'read' && rule.component.trim() === '' && (
              <> {rule.level === 'full' ? t('roles.fullSchemaHelp') : t('roles.writeSchemaHelp')} <span class="code-chip">_table/*</span> {t('roles.rowsOnly')}</>
            )}
          </p>
        )}
      </div>
    </fieldset>
  );
}

function PatternHelp() {
  const { t } = useI18n();
  return (
    <details class="text-sm text-fg-muted">
      <summary class="cursor-pointer select-none text-fg-muted hover:text-fg w-fit">{t('roles.matchingHelpTitle')}</summary>
      <dl class="mt-2 grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 pl-1">
        <dt><span class="code-chip">*</span> {t('roles.orEmpty')}</dt>
        <dd>{t('roles.matchAllHelp')}</dd>
        <dt><span class="code-chip">orders</span></dt>
        <dd>{t('roles.exactTableHelp')}</dd>
        <dt><span class="code-chip">_table/orders</span></dt>
        <dd>{t('roles.rowsOnlyHelp')}</dd>
        <dt><span class="code-chip">_table/*</span></dt>
        <dd>{t('roles.rowsAllTablesHelp')}</dd>
        <dt><span class="code-chip">_table/prod_*</span></dt>
        <dd>{t('roles.tablePrefixHelp')}</dd>
        <dt><span class="code-chip">prod_*</span></dt>
        <dd>{t('roles.databasePrefixHelpBefore')} <span class="code-chip">_table/prod_*</span> {t('roles.databasePrefixHelpAfter')}</dd>
      </dl>
      <p class="mt-2">{t('roles.listTablesHelpBefore')} <span class="code-chip">_table/*</span>.</p>
    </details>
  );
}

function Preview({ form, t }: { form: RoleForm; t: TranslationFunction }) {
  const access = form.rules.map(ruleToAccess);
  if (access.length === 0) {
    return (
      <div class="mt-2">
        <Notice tone="warn">{t('roles.noAccessPreview')}</Notice>
      </div>
    );
  }
  return (
    <div class="mt-2 flex flex-col gap-2">
      {!form.is_active && <Notice tone="warn">{t('roles.inactivePreview')}</Notice>}
      <ul class="flex flex-col gap-1 text-sm text-fg-muted">
        {access.map((a, i) => (
          <li key={i} class="flex gap-2">
            <Icon name={a.verb_mask === 0 || componentMatchesNothing(a.component) ? 'alert' : 'check'} size={14} class={`mt-[3px] shrink-0 ${a.verb_mask === 0 || componentMatchesNothing(a.component) ? 'text-warn' : 'text-ok'}`} />
            <span>{ruleSentence(a, t)}</span>
          </li>
        ))}
      </ul>
      <p class="text-xs text-fg-faint">{t('roles.readOnlyDatabaseWarning')}</p>
    </div>
  );
}
