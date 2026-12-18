import { useEffect, useMemo, useState } from 'preact/hooks';
import { CodeBlock, CodeSample } from '../components/CodeBlock';
import { ServiceRecord } from '../components/ConnectionForm';
import { Icon } from '../components/Icon';
import { Modal, confirm, toast } from '../components/Overlay';
import {
  Button,
  ButtonLink,
  EmptyState,
  Field,
  Input,
  Notice,
  PageHeader,
  Panel,
  Select,
  Skeleton,
  Tag,
  Textarea,
  copyText,
  useId,
} from '../components/ui';
import { ApiError, apiFetch, errorMessage } from '../hooks/useApi';
import { formatDate, serverOrigin, shellQuote, timeAgo } from '../lib/format';
import { useI18n } from '../i18n/provider';
import type { TranslationFunction } from '../i18n';

/* ------------------------------------------------------------------ Model */

interface ApiKey {
  id: number;
  label: string;
  description: string;
  key_prefix: string;
  role_id: number;
  role_name?: string;
  is_active: boolean;
  created_at: string;
  last_used?: string | null;
  expires_at?: string | null;
}

interface RoleAccess {
  service_name: string;
  component: string;
  verb_mask: number;
  permission_id?: string;
}

interface Role {
  id: number;
  name: string;
  is_active: boolean;
  access: RoleAccess[] | null;
}

/** Response of POST /api/v1/system/api-key. The plaintext key is only here. */
interface CreatedKey {
  id: number;
  api_key: string;
  key_prefix: string;
  label: string;
  description: string;
  role_id: number;
  expires_at?: string | null;
}

const EXPIRY_OPTIONS = [
  { value: '0', key: 'never' },
  { value: '7', key: 'sevenDays' },
  { value: '30', key: 'thirtyDays' },
  { value: '90', key: 'ninetyDays' },
  { value: '365', key: 'oneYear' },
];

const isExpired = (k: ApiKey) => !!k.expires_at && new Date(k.expires_at).getTime() < Date.now();

/* ---------------------------------------------------- Rule matching (TS)
   Mirrors internal/rbac/rbac.go so the sample request we print is one the
   new key is actually allowed to make. */

const GET = 1;

function matchService(pattern: string, service: string): boolean {
  const p = pattern.trim();
  if (p === '' || p === '*') return true;
  if (p.endsWith('*')) return service.startsWith(p.slice(0, -1));
  return p === service;
}

function matchComponent(pattern: string, component: string): boolean {
  const p = pattern.trim().replace(/^\/+|\/+$/g, '');
  const c = component;
  if (p === '' || p === '*' || p === c) return true;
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

interface Sample {
  path: string;
  what: string;
  allowed: boolean;
  placeholder: boolean;
}

/** Pick a first GET request the role permits: list tables, or read one table. */
function sampleRequest(role: Role | undefined, services: ServiceRecord[], t: TranslationFunction): Sample {
  const live = services.filter((s) => s.is_active);
  const pool = live.length ? live : services;
  for (const rule of role?.access || []) {
    if (!(rule.verb_mask & GET)) continue;
    for (const svc of pool) {
      if (!matchService(rule.service_name, svc.name)) continue;
      const base = `/api/v1/${svc.name}`;
      if (matchComponent(rule.component, '_table')) {
        return { path: `${base}/_table`, what: t('apiKeys.sampleListTables', { name: svc.name }), allowed: true, placeholder: false };
      }
      const comp = rule.component.trim().replace(/^\/+|\/+$/g, '');
      const table = !comp.includes('*') && (comp.startsWith('_table/') ? comp.slice(7) : !comp.includes('/') ? comp : '');
      if (table) {
        return {
          path: `${base}/_table/${encodeURIComponent(table)}?limit=5`,
          what: t('apiKeys.sampleReadRows', { table, name: svc.name }),
          allowed: true,
          placeholder: false,
        };
      }
    }
  }
  const first = pool[0];
  if (!first) {
    return { path: '/api/v1/{database}/_table', what: t('apiKeys.sampleChooseDatabase'), allowed: true, placeholder: true };
  }
  return {
    path: `/api/v1/${first.name}/_table`,
    what: t('apiKeys.sampleForbidden', { name: first.name }),
    allowed: false,
    placeholder: false,
  };
}

function snippets(key: string, sample: Sample, t: (key: string) => string): CodeSample[] {
  const origin = serverOrigin();
  const url = `${origin}${sample.path}`;
  return [
    {
      label: 'curl',
      note: sample.what,
      code: `curl ${shellQuote(url)} \\\n  -H "X-API-Key: ${key}"`,
    },
    {
      label: 'JavaScript',
      note: sample.what,
      code: `const res = await fetch(${JSON.stringify(url)}, {\n  headers: { "X-API-Key": ${JSON.stringify(key)} },\n});\nconsole.log(await res.json());`,
    },
    {
      label: 'Claude Code',
      note: t('apiKeys.claudeCodeSnippet'),
      code: `claude mcp add --transport http faucet ${origin}/mcp --header "X-API-Key: ${key}"`,
    },
  ];
}

/* ------------------------------------------------------------------ Page */

export function ApiKeys() {
  const { t } = useI18n();
  const [keys, setKeys] = useState<ApiKey[] | null>(null);
  const [roles, setRoles] = useState<Role[] | null>(null);
  const [services, setServices] = useState<ServiceRecord[]>([]);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [modal, setModal] = useState<{ open: boolean; roleId?: number }>({ open: false });
  const [editingKey, setEditingKey] = useState<ApiKey | null>(null);
  const [showRevoked, setShowRevoked] = useState(false);
  const [flash, setFlash] = useState<number | null>(null);

  useEffect(() => {
    loadKeys();
    loadRoles();
    apiFetch('/api/v1/system/service')
      .then((res) => setServices(res.resource || []))
      .catch(() => setServices([]));

    // Deep link from the roles page: /api-keys?new=1&role=3 opens the form.
    const q = new URLSearchParams(window.location.search);
    if (q.get('new')) {
      const r = Number(q.get('role'));
      setModal({ open: true, roleId: Number.isFinite(r) && r > 0 ? r : undefined });
      window.history.replaceState(null, '', '/api-keys');
    }

    // Keep "last used" current while the page is open.
    const id = window.setInterval(loadKeys, 30_000);
    return () => window.clearInterval(id);
  }, []);

  async function loadKeys() {
    try {
      const res = await apiFetch('/api/v1/system/api-key');
      setKeys(res.resource || []);
      setLoadError(null);
    } catch (err) {
      setLoadError(errorMessage(err));
      setKeys((k) => k || []);
    }
  }

  async function loadRoles() {
    try {
      const res = await apiFetch('/api/v1/system/role');
      setRoles(res.resource || []);
    } catch {
      setRoles([]);
    }
  }

  const roleById = useMemo(() => new Map((roles || []).map((r) => [r.id, r])), [roles]);
  const active = (keys || []).filter((k) => k.is_active);
  const revoked = (keys || []).filter((k) => !k.is_active);
  const visible = showRevoked ? [...active, ...revoked] : active;

  async function revoke(k: ApiKey) {
    const ok = await confirm({
      title: t('apiKeys.revokeConfirmTitle', { name: k.label || k.key_prefix }),
      body: k.last_used
        ? t('apiKeys.revokeConfirmRecentlyUsed', { time: timeAgo(k.last_used).toLowerCase() })
        : t('apiKeys.revokeConfirm'),
      confirmLabel: t('apiKeys.revokeKey'),
      danger: true,
    });
    if (!ok) return;
    try {
      await apiFetch(`/api/v1/system/api-key/${k.id}`, { method: 'DELETE' });
      toast(t('apiKeys.revoked', { name: k.label || k.key_prefix }));
      loadKeys();
    } catch (err) {
      toast(errorMessage(err, t('apiKeys.revokeFailed')), 'bad');
    }
  }

  async function permanentlyDelete(k: ApiKey) {
    const name = k.label || k.key_prefix;
    const ok = await confirm({
      title: t('apiKeys.permanentDeleteConfirmTitle', { name }),
      body: t('apiKeys.permanentDeleteConfirm'),
      confirmLabel: t('apiKeys.permanentlyDeleteKey'),
      danger: true,
    });
    if (!ok) return;
    try {
      await apiFetch(`/api/v1/system/api-key/${k.id}/permanent`, { method: 'DELETE' });
      toast(t('apiKeys.keyPermanentlyDeleted', { name }));
      loadKeys();
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        toast(t('apiKeys.permanentDeleteConflict'), 'bad');
      } else {
        toast(errorMessage(err, t('apiKeys.permanentDeleteFailed')), 'bad');
      }
    }
  }

  const createButton = (
    <Button variant="primary" icon="plus" onClick={() => setModal({ open: true })}>
      {t('apiKeys.createKey')}
    </Button>
  );

  return (
    <div>
      <PageHeader
        title={t('apiKeys.title')}
        description={
          <>
            {t('apiKeys.descriptionBefore')} <span class="code-chip">X-API-Key</span> {t('apiKeys.descriptionAfter')}
          </>
        }
        actions={keys && keys.length > 0 ? createButton : undefined}
      />

      {loadError && <p class="mb-4 text-sm text-bad">{t('apiKeys.loadFailed', { error: loadError })}</p>}

      {keys === null ? (
        <Panel bodyClass="divide-y divide-line">
          {[0, 1].map((i) => (
            <div key={i} class="flex items-center gap-4 px-5 py-4">
              <Skeleton class="w-8 h-8 rounded-[8px]" />
              <div class="flex-1 flex flex-col gap-2">
                <Skeleton class="h-4 w-48" />
                <Skeleton class="h-3 w-72" />
              </div>
            </div>
          ))}
        </Panel>
      ) : keys.length === 0 ? (
        <Panel>
          <EmptyState icon="key" title={t('apiKeys.firstKeyTitle')} action={createButton}>
            {t('apiKeys.firstKeyDescription')}
          </EmptyState>
        </Panel>
      ) : (
        <Panel bodyClass="divide-y divide-line">
          {visible.length === 0 && (
            <div class="px-5 py-6 text-sm text-fg-muted">
              {t('apiKeys.allRevoked')}{' '}
              <button type="button" class="link" onClick={() => setModal({ open: true })}>
                {t('apiKeys.createNewKey')}
              </button>
            </div>
          )}
          {visible.map((k) => {
            const expired = isExpired(k);
            const roleName = k.role_name || roleById.get(k.role_id)?.name;
            const role = roleById.get(k.role_id);
            return (
              <div key={k.id} class={`px-5 py-4 ${flash === k.id ? 'anim-flash' : ''} ${k.is_active ? '' : 'opacity-70'}`}>
                <div class="flex flex-wrap items-start gap-x-4 gap-y-3">
                  <span class="inline-flex items-center justify-center w-8 h-8 rounded-[8px] bg-panel-2 border border-line text-fg-muted shrink-0" aria-hidden="true">
                    <Icon name="key" size={16} />
                  </span>
                  <div class="min-w-0 flex-1 basis-64">
                    <div class="flex flex-wrap items-center gap-x-2.5 gap-y-1">
                      <h2 class="text-base font-semibold text-fg break-all">{k.label || t('apiKeys.unnamed')}</h2>
                      <code class="text-[12.5px] text-fg-muted">{k.key_prefix}…</code>
                      {!k.is_active ? <Tag>{t('apiKeys.revokedStatus')}</Tag> : expired ? <Tag tone="bad">{t('apiKeys.expired')}</Tag> : null}
                      {k.is_active && role && !role.is_active && <Tag tone="warn">{t('apiKeys.roleInactive')}</Tag>}
                    </div>
                    {k.description && <p class="text-sm text-fg-muted mt-1 whitespace-pre-wrap break-words">{k.description}</p>}
                    <dl class="mt-1.5 flex flex-wrap gap-x-6 gap-y-1 text-sm">
                      <div class="flex gap-1.5">
                        <dt class="text-fg-faint">{t('apiKeys.role')}</dt>
                        <dd class="text-fg">
                          {roleName ? (
                            <a class="link" href="/roles">{roleName}</a>
                          ) : (
                            <span class="text-bad">{t('apiKeys.deletedRole')}</span>
                          )}
                        </dd>
                      </div>
                      <div class="flex gap-1.5">
                        <dt class="text-fg-faint">{t('apiKeys.lastUsed')}</dt>
                        <dd class="text-fg-muted" title={k.last_used ? new Date(k.last_used).toLocaleString() : undefined}>
                          {timeAgo(k.last_used)}
                        </dd>
                      </div>
                      <div class="flex gap-1.5">
                        <dt class="text-fg-faint">{expired ? t('apiKeys.expired') : t('apiKeys.expires')}</dt>
                        <dd class={expired ? 'text-bad' : 'text-fg-muted'}>{k.expires_at ? formatDate(k.expires_at) : t('common.never')}</dd>
                      </div>
                      <div class="flex gap-1.5">
                        <dt class="text-fg-faint">{t('apiKeys.created')}</dt>
                        <dd class="text-fg-muted">{formatDate(k.created_at)}</dd>
                      </div>
                    </dl>
                  </div>
                  <div class="flex items-center gap-1.5">
                    <Button size="sm" variant="ghost" icon="pencil" onClick={() => setEditingKey(k)}>
                      {t('common.edit')}
                    </Button>
                    {k.is_active && (
                      <Button size="sm" variant="danger" onClick={() => revoke(k)}>
                        {t('apiKeys.revokeKey')}
                      </Button>
                    )}
                    {!k.is_active && (
                      <Button size="sm" variant="danger" onClick={() => permanentlyDelete(k)}>
                        {t('apiKeys.permanentlyDeleteKey')}
                      </Button>
                    )}
                  </div>
                </div>
              </div>
            );
          })}
          {revoked.length > 0 && (
            <div class="px-5 py-2.5">
              <Button size="sm" variant="ghost" onClick={() => setShowRevoked(!showRevoked)}>
                {showRevoked ? t('apiKeys.hideRevoked') : t('apiKeys.showRevoked', { count: revoked.length })}
              </Button>
            </div>
          )}
        </Panel>
      )}

      <CreateKeyModal
        open={modal.open}
        initialRoleId={modal.roleId}
        roles={roles}
        services={services}
        onClose={() => setModal({ open: false })}
        onCreated={(k) => {
          setFlash(k.id);
          loadKeys();
        }}
      />
      <EditKeyModal
        keyRecord={editingKey}
        roles={roles}
        onClose={() => setEditingKey(null)}
        onSaved={() => {
          setEditingKey(null);
          loadKeys();
        }}
      />
    </div>
  );
}

/* ------------------------------------------------------------ Create key */

function CreateKeyModal({ open, initialRoleId, roles, services, onClose, onCreated }: {
  open: boolean;
  initialRoleId?: number;
  roles: Role[] | null;
  services: ServiceRecord[];
  onClose: () => void;
  onCreated: (k: CreatedKey) => void;
}) {
  const { t } = useI18n();
  const [label, setLabel] = useState('');
  const [description, setDescription] = useState('');
  const [roleId, setRoleId] = useState('');
  const [expiry, setExpiry] = useState('0');
  const [labelError, setLabelError] = useState<string | null>(null);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [created, setCreated] = useState<CreatedKey | null>(null);
  const [copied, setCopied] = useState(false);
  const labelId = useId('key-label');
  const roleSel = useId('key-role');
  const expId = useId('key-exp');
  const keyId = useId('key-value');
  const descriptionId = useId('key-description');

  const list = roles || [];
  const selectedRole = list.find((r) => String(r.id) === roleId);

  useEffect(() => {
    if (!open) return;
    setLabel('');
    setDescription('');
    setExpiry('0');
    setLabelError(null);
    setSaveError(null);
    setCreated(null);
    setCopied(false);
  }, [open]);

  // Pick the requested role, or the first active one, once roles are known.
  useEffect(() => {
    if (!open || !roles) return;
    const wanted = initialRoleId && roles.find((r) => r.id === initialRoleId);
    const pick = wanted || roles.find((r) => r.is_active) || roles[0];
    setRoleId(pick ? String(pick.id) : '');
  }, [open, roles, initialRoleId]);

  async function create() {
    if (!label.trim()) {
      setLabelError(t('apiKeys.createLabelRequired'));
      return;
    }
    setLabelError(null);
    setSaving(true);
    setSaveError(null);
    try {
      const body: { label: string; description: string; role_id: number; expires_at?: string } = { label: label.trim(), description: description.trim(), role_id: Number(roleId) };
      const days = Number(expiry);
      if (days > 0) body.expires_at = new Date(Date.now() + days * 86_400_000).toISOString();
      const res = await apiFetch<CreatedKey>('/api/v1/system/api-key', { method: 'POST', body });
      setCreated(res);
      toast(t('apiKeys.keyCreated', { name: res.label }));
      onCreated(res);
    } catch (err) {
      setSaveError(errorMessage(err, t('apiKeys.createFailed')));
    } finally {
      setSaving(false);
    }
  }

  async function close() {
    if (created && !copied) {
      const ok = await confirm({
        title: t('apiKeys.closeWithoutCopyTitle'),
        body: t('apiKeys.closeWithoutCopyBody'),
        confirmLabel: t('apiKeys.closeWithoutCopyConfirm'),
        danger: true,
      });
      if (!ok) return;
    }
    onClose();
  }

  /* After creation: show the key once, with ready-to-run snippets. */
  if (created) {
    const role = list.find((r) => r.id === created.role_id);
    const sample = sampleRequest(role, services, t);
    return (
      <Modal
        open={open}
        onClose={close}
        title={t('apiKeys.copyNewKeyTitle')}
        width="max-w-2xl"
        footer={
          <Button variant="primary" onClick={close}>
            {t('common.done')}
          </Button>
        }
      >
        <div class="flex flex-col gap-4">
          <Notice tone="warn" title={t('apiKeys.onlyShownOnce')}>
            {t('apiKeys.storeKeySafely')}
          </Notice>

          <div class="flex flex-col gap-1.5">
            <label for={keyId} class="text-sm font-medium text-fg">
              {t('apiKeys.apiKey')}
            </label>
            <div class="flex flex-col sm:flex-row gap-2">
              <input
                id={keyId}
                readOnly
                value={created.api_key}
                onFocus={(e) => (e.target as HTMLInputElement).select()}
                class="flex-1 min-w-0 h-10 px-3 rounded-[var(--radius-control)] bg-panel-2 border border-line-strong font-mono text-[13px] text-fg focus:outline-none focus:border-brand focus:ring-2 focus:ring-brand/25"
                spellcheck={false}
              />
              <Button
                variant="primary"
                icon={copied ? 'check' : 'copy'}
                class="h-10"
                onClick={async () => {
                  if (await copyText(created.api_key)) {
                    setCopied(true);
                    toast(t('apiKeys.keyCopied'));
                  }
                }}
              >
              {copied ? t('common.copied') : t('apiKeys.copyKey')}
              </Button>
            </div>
            <p class="text-xs text-fg-muted">
              {t('apiKeys.keyRole', { role: role ? role.name : t('common.unknown') })}
              {created.expires_at ? t('apiKeys.expiryDate', { date: formatDate(created.expires_at) }) : t('apiKeys.neverExpires')}
            </p>
          </div>

          <div class="flex flex-col gap-2">
            <h3 class="text-base font-semibold text-fg">{t('apiKeys.tryIt')}</h3>
            {/* Copying a snippet also copies the key, so count it. */}
            <div
              onClickCapture={(e) => {
                const btn = (e.target as HTMLElement).closest('button');
                if (btn && btn.getAttribute('role') !== 'tab') setCopied(true);
              }}
            >
              <CodeBlock samples={snippets(created.api_key, sample, t)} />
            </div>
            {!sample.allowed && <Notice tone="info">{t('apiKeys.roleNeedsReadBefore')} <a class="link" href="/roles">{t('navigation.roles')}</a> {t('apiKeys.roleNeedsReadAfter')}</Notice>}
            <p class="text-sm text-fg-muted">
              {t('apiKeys.mcpHelpBefore')} <a class="link" href="/mcp-config">{t('navigation.mcp')}</a> {t('apiKeys.mcpHelpAfter')}
            </p>
          </div>
        </div>
      </Modal>
    );
  }

  /* No roles yet: a key can't be created without one. */
  if (roles && roles.length === 0) {
    return (
      <Modal
        open={open}
        onClose={onClose}
        title={t('apiKeys.createRoleFirst')}
        footer={
          <>
            <Button variant="ghost" onClick={onClose}>
              {t('common.cancel')}
            </Button>
            <ButtonLink variant="primary" href="/roles">
              {t('apiKeys.goToRoles')}
            </ButtonLink>
          </>
        }
      >
        <p class="text-base text-fg-muted">
          {t('apiKeys.createRoleHelp')}
        </p>
      </Modal>
    );
  }

  return (
    <Modal
      open={open}
      onClose={onClose}
      title={t('apiKeys.createTitle')}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" loading={saving} disabled={!roleId} onClick={create}>
            {t('apiKeys.createKey')}
          </Button>
        </>
      }
    >
      <form
        class="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (roleId) create();
        }}
      >
        {saveError && <Notice tone="bad" title={t('apiKeys.createFailed')}>{saveError}</Notice>}
        <Field label={t('apiKeys.name')} htmlFor={labelId} error={labelError} hint={t('apiKeys.nameHelp')}>
          <Input id={labelId} value={label} onValue={setLabel} placeholder="billing-service" invalid={!!labelError} autoComplete="off" maxLength={120} />
        </Field>
        <Field label={t('apiKeys.descriptionField')} htmlFor={descriptionId} hint={t('apiKeys.descriptionHelp')}>
          <Textarea id={descriptionId} value={description} onValue={setDescription} placeholder={t('apiKeys.descriptionPlaceholder')} rows={3} maxLength={500} />
        </Field>
        <Field
          label={t('apiKeys.role')}
          htmlFor={roleSel}
          hint={
            selectedRole && !selectedRole.is_active ? (
              <span class="text-warn">{t('apiKeys.inactiveRoleHelp')}</span>
            ) : (
              <>
                {t('apiKeys.roleHelp')} <a class="link" href="/roles">{t('common.manage')}</a>
              </>
            )
          }
        >
          {roles === null ? (
            <Skeleton class="h-9 w-full" />
          ) : (
            <Select id={roleSel} value={roleId} onValue={setRoleId} options={list.map((r) => ({ value: String(r.id), label: r.is_active ? r.name : t('apiKeys.inactiveRoleOption', { name: r.name }) }))} />
          )}
        </Field>
        <Field label={t('apiKeys.expires')} htmlFor={expId}>
          <Select id={expId} value={expiry} onValue={setExpiry} options={EXPIRY_OPTIONS.map((o) => ({ value: o.value, label: t(`apiKeys.expiry.${o.key}`) }))} />
        </Field>
        <button type="submit" class="hidden" tabIndex={-1} aria-hidden="true" />
      </form>
    </Modal>
  );
}

function EditKeyModal({ keyRecord, roles, onClose, onSaved }: {
  keyRecord: ApiKey | null;
  roles: Role[] | null;
  onClose: () => void;
  onSaved: () => void;
}) {
  const { t } = useI18n();
  const [label, setLabel] = useState('');
  const [description, setDescription] = useState('');
  const [roleId, setRoleId] = useState('');
  const [labelError, setLabelError] = useState<string | null>(null);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const labelId = useId('edit-key-label');
  const descriptionId = useId('edit-key-description');
  const roleIdInput = useId('edit-key-role');

  useEffect(() => {
    if (!keyRecord) return;
    setLabel(keyRecord.label || '');
    setDescription(keyRecord.description || '');
    setRoleId(String(keyRecord.role_id));
    setLabelError(null);
    setSaveError(null);
  }, [keyRecord?.id]);

  async function save() {
    if (!keyRecord) return;
    if (!label.trim()) {
      setLabelError(t('apiKeys.nameRequired'));
      return;
    }
    const nextRoleId = Number(roleId);
    if (!Number.isFinite(nextRoleId) || nextRoleId <= 0) {
      setSaveError(t('apiKeys.roleRequired'));
      return;
    }
    const changedRole = nextRoleId !== keyRecord.role_id;
    if (changedRole) {
      const oldName = roles?.find((role) => role.id === keyRecord.role_id)?.name || String(keyRecord.role_id);
      const newName = roles?.find((role) => role.id === nextRoleId)?.name || String(nextRoleId);
      const accepted = await confirm({
        title: t('apiKeys.roleChangeConfirmTitle'),
        body: t('apiKeys.roleChangeConfirmBody', { before: oldName, after: newName }),
        confirmLabel: t('apiKeys.roleChangeConfirmAction'),
        danger: true,
      });
      if (!accepted) return;
    }
    setLabelError(null);
    setSaving(true);
    setSaveError(null);
    try {
      await apiFetch<ApiKey>(`/api/v1/system/api-key/${keyRecord.id}`, {
        method: 'PUT',
        body: changedRole
          ? { label: label.trim(), description: description.trim(), role_id: nextRoleId, expected_role_id: keyRecord.role_id }
          : { label: label.trim(), description: description.trim() },
      });
      toast(t('apiKeys.updated', { name: label.trim() }));
      onSaved();
    } catch (err) {
      setSaveError(err instanceof ApiError && err.status === 409 ? t('apiKeys.roleChangeConflict') : errorMessage(err, t('apiKeys.updateFailed')));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Modal
      open={!!keyRecord}
      onClose={onClose}
      title={t('apiKeys.editTitle')}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>{t('common.cancel')}</Button>
          <Button variant="primary" loading={saving} onClick={save}>{t('common.save')}</Button>
        </>
      }
    >
      <form class="flex flex-col gap-4" onSubmit={(e) => { e.preventDefault(); save(); }}>
        {saveError && <Notice tone="bad" title={t('apiKeys.updateFailed')}>{saveError}</Notice>}
        <Field label={t('apiKeys.name')} htmlFor={labelId} error={labelError} hint={t('apiKeys.nameHelp')}>
          <Input id={labelId} value={label} onValue={setLabel} maxLength={120} autoComplete="off" invalid={!!labelError} />
        </Field>
        <Field label={t('apiKeys.descriptionField')} htmlFor={descriptionId} hint={t('apiKeys.descriptionHelp')}>
          <Textarea id={descriptionId} value={description} onValue={setDescription} placeholder={t('apiKeys.descriptionPlaceholder')} rows={3} maxLength={500} />
        </Field>
        <Field label={t('apiKeys.role')} htmlFor={roleIdInput} hint={t('apiKeys.roleChangeHelp')}>
          {roles === null ? <Skeleton class="h-9 w-full" /> : <Select
            id={roleIdInput}
            value={roleId}
            onValue={setRoleId}
            options={(roles || []).map((role) => ({ value: String(role.id), label: role.is_active ? role.name : t('apiKeys.inactiveRoleOption', { name: role.name }) }))}
          />}
        </Field>
        {keyRecord && !keyRecord.is_active && <Notice tone="warn">{t('apiKeys.revokedRoleEditHelp')}</Notice>}
      </form>
    </Modal>
  );
}
