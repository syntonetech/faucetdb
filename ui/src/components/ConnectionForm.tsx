import { useMemo, useRef, useState } from 'preact/hooks';
import { apiFetch, errorMessage } from '../hooks/useApi';
import {
  API_NAME_PATTERN,
  ConnectionParams,
  ENGINES,
  EngineId,
  describeConnection,
  engineById,
  slugify,
} from '../lib/drivers';
import { DbLogo } from './DbLogo';
import { Icon } from './Icon';
import { Button, Field, Input, Notice, PasswordInput, Segmented, Select, Switch, Textarea, useId } from './ui';
import { useI18n } from '../i18n/provider';
import type { TranslationFunction } from '../i18n';

export interface DbForm {
  engine: EngineId;
  mode: 'fields' | 'dsn';
  name: string;
  /** Once the user edits the API name we stop deriving it from the database. */
  nameEdited: boolean;
  description: string;
  host: string;
  port: string;
  database: string;
  username: string;
  password: string;
  sslMode: string;
  trustCert: boolean;
  path: string;
  account: string;
  warehouse: string;
  role: string;
  authMethod: 'password' | 'keypair';
  privateKeyPath: string;
  dsn: string;
  schema: string;
  readOnly: boolean;
  rawSql: boolean;
  pool: { maxOpenConns: string; maxIdleConns: string; maxLifetimeSeconds: string; maxIdleTimeSeconds: string };
  timeouts: { connectTimeoutSeconds: string; defaultQueryTimeoutSeconds: string; maxQueryTimeoutSeconds: string };
  restoreResourceDefaults: boolean;
  legacyPoolSemantics: boolean;
}

function supportsConnectionTimeout(driver: string): boolean {
  return ['mssql', 'postgres', 'mysql'].includes(driver);
}

export function emptyDbForm(engine: EngineId = 'postgres'): DbForm {
  return {
    engine,
    mode: 'fields',
    name: '',
    nameEdited: false,
    description: '',
    host: engine === 'snowflake' || engine === 'sqlite' ? '' : 'localhost',
    port: '',
    database: '',
    username: '',
    password: '',
    sslMode: '',
    trustCert: false,
    path: '',
    account: '',
    warehouse: '',
    role: '',
    authMethod: 'password',
    privateKeyPath: '',
    dsn: '',
    schema: '',
    readOnly: false,
    rawSql: false,
    pool: { maxOpenConns: '10', maxIdleConns: '2', maxLifetimeSeconds: '300', maxIdleTimeSeconds: '60' },
    timeouts: {
      connectTimeoutSeconds: supportsConnectionTimeout(engineById(engine).driver) ? '10' : '',
      defaultQueryTimeoutSeconds: '30',
      maxQueryTimeoutSeconds: '120',
    },
    restoreResourceDefaults: false,
    legacyPoolSemantics: false,
  };
}

/** Existing service as returned by GET /api/v1/system/service. */
export interface ServiceRecord {
  id: number;
  name: string;
  label?: string;
  description?: string;
  driver: string;
  schema?: string;
  read_only: boolean;
  raw_sql_allowed: boolean;
  pool?: { max_open_conns?: number; max_idle_conns?: number; conn_max_lifetime_seconds?: number; conn_max_idle_time_seconds?: number };
  timeouts?: { connect_timeout_seconds?: number | null; default_query_timeout_seconds?: number; max_query_timeout_seconds?: number };
  pool_config_version?: number;
  is_active: boolean;
  schema_lock?: string;
  private_key_path?: string;
  connection?: ConnectionParams;
  created_at?: string;
  /** Live state from the server's connection registry. */
  status?: 'connected' | 'paused' | 'error' | 'disconnected';
  /** Last connection error, when status is "error". */
  connection_error?: string;
}

export interface DiscoveredDatabase {
  name: string;
  is_system: boolean;
}

/** Pre-fill the form from a saved service (never includes the password). */
export function dbFormFromService(svc: ServiceRecord): DbForm {
  const c = svc.connection || {};
  const engine: EngineId = (ENGINES.find((e) => e.driver === svc.driver)?.id || 'postgres') as EngineId;
  return {
    ...emptyDbForm(engine),
    name: svc.name,
    nameEdited: true,
    description: svc.description || '',
    host: c.host || '',
    port: c.port ? String(c.port) : '',
    database: c.database || '',
    username: c.username || '',
    sslMode: c.ssl_mode || '',
    trustCert: c.options?.TrustServerCertificate === 'true',
    path: c.path || '',
    account: c.account || '',
    warehouse: c.warehouse || '',
    role: c.role || '',
    authMethod: svc.private_key_path ? 'keypair' : 'password',
    privateKeyPath: svc.private_key_path || '',
    schema: svc.driver === 'snowflake' ? c.schema || svc.schema || '' : svc.schema || '',
    readOnly: svc.read_only,
    rawSql: svc.raw_sql_allowed,
    pool: {
      maxOpenConns: String(svc.pool?.max_open_conns ?? 10),
      maxIdleConns: String(svc.pool?.max_idle_conns ?? 2),
      maxLifetimeSeconds: String(svc.pool?.conn_max_lifetime_seconds ?? 300),
      maxIdleTimeSeconds: String(svc.pool?.conn_max_idle_time_seconds ?? 60),
    },
    timeouts: {
      connectTimeoutSeconds: svc.timeouts?.connect_timeout_seconds == null ? (supportsConnectionTimeout(svc.driver) ? '10' : '') : String(svc.timeouts.connect_timeout_seconds),
      defaultQueryTimeoutSeconds: String(svc.timeouts?.default_query_timeout_seconds ?? 30),
      maxQueryTimeoutSeconds: String(svc.timeouts?.max_query_timeout_seconds ?? 120),
    },
    restoreResourceDefaults: false,
    legacyPoolSemantics: svc.pool_config_version === 0 && (svc.pool?.max_open_conns === 0 || svc.pool?.max_idle_conns === 0),
  };
}

export type FormErrors = Partial<Record<'name' | 'host' | 'port' | 'database' | 'path' | 'account' | 'username' | 'dsn' | 'privateKeyPath' | 'maxOpenConns' | 'maxIdleConns' | 'maxLifetimeSeconds' | 'maxIdleTimeSeconds' | 'connectTimeoutSeconds' | 'defaultQueryTimeoutSeconds' | 'maxQueryTimeoutSeconds', string>>;

export function validateDbForm(f: DbForm, editing: boolean, translate?: (key: string) => string, skipPoolValidation = false): FormErrors {
  const e: FormErrors = {};
  const resourceError = (key: string, fallback: string) => translate?.(`database.${key}`) || fallback;
  const engine = engineById(f.engine);
  if (!f.name) e.name = resourceError('requiredApiName', 'Give this database an API name.');
  else if (f.name.length > 48 || !API_NAME_PATTERN.test(f.name) || f.name.toLowerCase() === 'system') e.name = resourceError('invalidApiName', 'Use a non-reserved API name with up to 48 letters, numbers, dashes or underscores.');
  if (f.mode === 'dsn') {
    if (!f.dsn.trim() && !editing) e.dsn = resourceError('requiredConnectionString', 'Paste a connection string.');
  } else if (engine.kind === 'network') {
    if (!f.host.trim()) e.host = resourceError('requiredHost', 'Enter the server host name or IP address.');
    if (f.port && !/^\d+$/.test(f.port)) e.port = resourceError('portMustBeNumber', 'Ports are numbers.');
    else if (f.port && (+f.port < 1 || +f.port > 65535)) e.port = resourceError('invalidPortRange', 'Use a port between 1 and 65535.');
    if (f.engine === 'oracle' && !f.database.trim()) e.database = resourceError('requiredOracleServiceName', 'Oracle needs a service name.');
  } else if (engine.kind === 'file') {
    if (!f.path.trim()) e.path = resourceError('requiredSQLitePath', 'Enter the path to the SQLite file on the Faucet server.');
  } else {
    if (!f.account.trim()) e.account = resourceError('requiredSnowflakeAccount', 'Enter your Snowflake account identifier.');
    if (!f.username.trim()) e.username = resourceError('requiredSnowflakeUser', 'Enter the Snowflake user.');
    if (f.authMethod === 'keypair' && !f.privateKeyPath.trim()) e.privateKeyPath = resourceError('requiredPrivateKeyPath', 'Enter the path to the private key file.');
  }
  const numeric = (value: string) => /^\d+$/.test(value) ? Number(value) : NaN;
  const maxOpen = numeric(f.pool.maxOpenConns);
  const maxIdle = numeric(f.pool.maxIdleConns);
  const lifetime = numeric(f.pool.maxLifetimeSeconds);
  const idleTime = numeric(f.pool.maxIdleTimeSeconds);
  if (!skipPoolValidation) {
    if (!Number.isInteger(maxOpen) || maxOpen < 1 || maxOpen > 1000) e.maxOpenConns = resourceError('invalidMaxOpenConnections', 'Use a whole number from 1 to 1000.');
    if (!Number.isInteger(maxIdle) || maxIdle < 0 || maxIdle > maxOpen) e.maxIdleConns = resourceError('invalidMaxIdleConnections', 'Use a whole number from 0 to the maximum connection count.');
    if (!Number.isInteger(lifetime) || lifetime < 0 || lifetime > 31536000) e.maxLifetimeSeconds = resourceError('invalidConnectionLifetime', 'Use a whole number from 0 to 31536000 seconds.');
    if (!Number.isInteger(idleTime) || idleTime < 0 || idleTime > 31536000) e.maxIdleTimeSeconds = resourceError('invalidConnectionIdleTime', 'Use a whole number from 0 to 31536000 seconds.');
  }
  if (supportsConnectionTimeout(engine.driver)) {
    const connect = numeric(f.timeouts.connectTimeoutSeconds);
    if (!Number.isInteger(connect) || connect < 1 || connect > 300) e.connectTimeoutSeconds = resourceError('invalidConnectionTimeout', 'Use a whole number from 1 to 300 seconds.');
  }
  const query = numeric(f.timeouts.defaultQueryTimeoutSeconds);
  const maxQuery = numeric(f.timeouts.maxQueryTimeoutSeconds);
  if (!Number.isInteger(query) || query < 1 || query > 3600) e.defaultQueryTimeoutSeconds = resourceError('invalidDefaultQueryTimeout', 'Use a whole number from 1 to 3600 seconds.');
  if (!Number.isInteger(maxQuery) || maxQuery < query || maxQuery > 3600) e.maxQueryTimeoutSeconds = resourceError('invalidMaxQueryTimeout', 'Use a whole number from the default timeout to 3600 seconds.');
  return e;
}

/** Request body for create, update and connection test endpoints. */
export function dbFormToRequest(f: DbForm) {
  const engine = engineById(f.engine);
  const body: Record<string, unknown> = {
    name: f.name.trim(),
    description: f.description.trim(),
    driver: engine.driver,
    read_only: f.readOnly,
    raw_sql_allowed: f.rawSql,
    pool: {
      max_open_conns: Number(f.pool.maxOpenConns),
      max_idle_conns: Number(f.pool.maxIdleConns),
      conn_max_lifetime_seconds: Number(f.pool.maxLifetimeSeconds),
      conn_max_idle_time_seconds: Number(f.pool.maxIdleTimeSeconds),
    },
    timeouts: {
      ...(supportsConnectionTimeout(engine.driver) ? { connect_timeout_seconds: Number(f.timeouts.connectTimeoutSeconds) } : {}),
      default_query_timeout_seconds: Number(f.timeouts.defaultQueryTimeoutSeconds),
      max_query_timeout_seconds: Number(f.timeouts.maxQueryTimeoutSeconds),
    },
  };
  if (f.schema.trim()) body.schema = f.schema.trim();
  if (engine.kind === 'snowflake' && f.authMethod === 'keypair' && f.privateKeyPath.trim()) {
    body.private_key_path = f.privateKeyPath.trim();
  }
  if (f.mode === 'dsn') {
    if (f.dsn.trim()) body.dsn = f.dsn.trim();
    return body;
  }
  const c: ConnectionParams = {};
  if (engine.kind === 'network') {
    c.host = f.host.trim();
    if (f.port) c.port = parseInt(f.port, 10);
    if (f.database.trim()) c.database = f.database.trim();
    if (f.username.trim()) c.username = f.username.trim();
    if (f.password) c.password = f.password;
    if (f.sslMode) c.ssl_mode = f.sslMode;
    if (f.engine === 'mssql' && f.trustCert) c.options = { TrustServerCertificate: 'true' };
  } else if (engine.kind === 'file') {
    c.path = f.path.trim();
  } else {
    c.account = f.account.trim();
    c.username = f.username.trim();
    if (f.authMethod === 'password' && f.password) c.password = f.password;
    if (f.database.trim()) c.database = f.database.trim();
    if (f.schema.trim()) c.schema = f.schema.trim();
    if (f.warehouse.trim()) c.warehouse = f.warehouse.trim();
    if (f.role.trim()) c.role = f.role.trim();
  }
  body.connection = c;
  return body;
}

/** "Where is it" summary for the flow line while the form is being filled. */
export function dbFormSource(f: DbForm): string {
  const engine = engineById(f.engine);
  if (f.mode === 'dsn') return f.dsn ? 'connection string' : '';
  if (engine.kind === 'file') return f.path.trim().split(/[\\/]/).pop() || '';
  return describeConnection(engine.driver, {
    host: f.host,
    port: f.port ? +f.port : engine.defaultPort,
    database: f.database,
    path: f.path,
    account: f.account,
    schema: f.schema,
  });
}

export interface ProbeResult {
  ok: boolean;
  message: string;
  tableCount?: number;
  latencyMs?: number;
  /** Serialized request the result belongs to, to detect stale results. */
  key: string;
}

/** Try the settings without saving. `existingName` reuses a stored password. */
export async function probeConnection(f: DbForm, t: TranslationFunction, existingName?: string): Promise<ProbeResult> {
  const body = dbFormToRequest(f);
  const key = JSON.stringify(body);
  // Only an edit may reuse a saved service's credentials; a new database
  // that happens to share a saved name must not.
  if (existingName) body.name = existingName;
  else delete body.name;
  try {
    const res = await apiFetch('/api/v1/system/connection/test', { method: 'POST', body });
    const n = res.table_count ?? 0;
    return {
      ok: true,
      key,
      tableCount: n,
      latencyMs: res.latency_ms,
      message: n === 0
        ? t('database.probe.connectedNoTables')
        : n === 1
          ? t('database.probe.connectedOneTable')
          : t('database.probe.connectedManyTables', { count: n }),
    };
  } catch (err) {
    return { ok: false, key, message: errorMessage(err, t('database.connectFailed')) };
  }
}

export function probeKey(f: DbForm): string {
  // Only connection settings count: renaming the API or toggling read-only
  // doesn't invalidate a successful test.
  const { name: _name, read_only: _ro, raw_sql_allowed: _raw, ...conn } = dbFormToRequest(f);
  return JSON.stringify(conn);
}

/* -------------------------------------------------------------- Component */

export function EnginePicker({ value, onChange }: { value: EngineId; onChange: (e: EngineId) => void }) {
  const { t } = useI18n();
  return (
    <div role="radiogroup" aria-label={t('database.databaseType')} class="grid grid-cols-2 sm:grid-cols-4 gap-2">
      {ENGINES.map((e) => {
        const selected = value === e.id;
        return (
          <button
            key={e.id}
            type="button"
            role="radio"
            aria-checked={selected}
            onClick={() => onChange(e.id)}
            class={`flex items-center gap-2.5 h-12 px-2.5 rounded-[8px] border text-left text-sm font-medium transition-colors ${
              selected ? 'border-brand bg-brand/8 text-fg ring-1 ring-brand' : 'border-line bg-panel text-fg-muted hover:text-fg hover:border-line-strong'
            }`}
          >
            <DbLogo engine={e.id} size={28} />
            <span class="truncate">{e.label}</span>
          </button>
        );
      })}
    </div>
  );
}

export function ConnectionForm({ form, onChange, errors, editing = false, showAdvanced = true, onDiscoverDatabases, discoveredDatabases = [], discoveringDatabases = false, discoveryError }: {
  form: DbForm;
  onChange: (f: DbForm) => void;
  errors: FormErrors;
  editing?: boolean;
  showAdvanced?: boolean;
  onDiscoverDatabases?: () => void;
  discoveredDatabases?: DiscoveredDatabase[];
  discoveringDatabases?: boolean;
  discoveryError?: string | null;
}) {
  const { t } = useI18n();
  const engine = engineById(form.engine);
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [pastedHint, setPastedHint] = useState(false);
  const ids = {
    name: useId('name'), description: useId('description'), host: useId('host'), port: useId('port'), db: useId('db'), user: useId('user'), pass: useId('pass'),
    ssl: useId('ssl'), path: useId('path'), account: useId('acct'), wh: useId('wh'), role: useId('role'), schema: useId('schema'),
    key: useId('key'), dsn: useId('dsn'),
    maxOpen: useId('max-open'), maxIdle: useId('max-idle'), lifetime: useId('lifetime'), idleTime: useId('idle-time'),
    connectTimeout: useId('connect-timeout'), defaultQueryTimeout: useId('default-query-timeout'), maxQueryTimeout: useId('max-query-timeout'),
  };
  const formRef = useRef(form);
  formRef.current = form;

  /** Update fields; keep the API name in sync with the database name until edited. */
  const set = (patch: Partial<DbForm>) => {
    const next = { ...formRef.current, ...patch };
    if ('pool' in patch || 'timeouts' in patch) next.restoreResourceDefaults = false;
    if (!next.nameEdited && !editing) {
      const source = engine.kind === 'file' ? next.path : next.database;
      next.name = slugify(source || '');
    }
    onChange(next);
  };

  const pickEngine = (id: EngineId) => {
    const fresh = emptyDbForm(id);
    // Keep what carries over between engines.
    onChange({
      ...fresh,
      name: form.name,
      nameEdited: form.nameEdited,
      description: form.description,
      host: engineById(id).kind === 'network' ? form.host || fresh.host : '',
      database: engineById(id).kind === 'file' ? '' : form.database,
      username: form.username,
      password: form.password,
      readOnly: form.readOnly,
      rawSql: form.rawSql,
    });
  };

  // Pasting a full URL into Host is common; switch to connection-string mode.
  const onHost = (v: string) => {
    if (/:\/\/|@tcp\(/.test(v)) {
      set({ mode: 'dsn', dsn: v.trim(), host: '' });
      setPastedHint(true);
      return;
    }
    set({ host: v });
  };

  const passwordHint = editing ? t('database.keepSavedPassword') : t('database.passwordEscapingHelp');

  return (
    <div class="flex flex-col gap-6">
      {!editing ? (
        <section class="flex flex-col gap-2.5">
          <h3 class="text-sm font-medium text-fg">{t('database.databaseType')}</h3>
          <EnginePicker value={form.engine} onChange={pickEngine} />
          {form.engine === 'mariadb' && (
            <p class="text-xs text-fg-muted">{t('database.mariaDbDriverNote')}</p>
          )}
        </section>
      ) : (
        <div class="flex items-center gap-3">
          <DbLogo engine={form.engine} size={32} />
          <div>
            <p class="text-sm font-medium text-fg">{engine.label}</p>
            <p class="text-xs text-fg-muted">{t('database.engineCannotChange')}</p>
          </div>
        </div>
      )}

      <section class="flex flex-col gap-4">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <h3 class="text-sm font-medium text-fg">{t('database.connection')}</h3>
          {engine.kind !== 'file' && (
            <Segmented
              label={t('database.connectionEntry')}
              value={form.mode}
              onChange={(mode) => {
                setPastedHint(false);
                set({ mode });
              }}
              options={[
                { value: 'fields', label: t('database.fieldsMode') },
                { value: 'dsn', label: t('database.connectionString') },
              ]}
            />
          )}
        </div>

        {form.mode === 'dsn' && engine.kind !== 'file' ? (
          <Field
            label={t('database.connectionString')}
            htmlFor={ids.dsn}
            error={errors.dsn}
            hint={
              pastedHint ? (
                <span>{t('database.connectionStringDetected')}</span>
              ) : editing ? (
                t('database.keepSavedConnection')
              ) : (
                <span>{t('database.example')} <span class="font-mono">{engine.dsnExample}</span></span>
              )
            }
          >
            <Textarea
              id={ids.dsn}
              mono
              rows={3}
              value={form.dsn}
              onValue={(dsn) => set({ dsn })}
              placeholder={editing ? t('database.savedConnectionKept') : engine.dsnExample}
              spellcheck={false}
              autocomplete="off"
            />
          </Field>
        ) : engine.kind === 'network' ? (
          <>
            <div class="grid grid-cols-[1fr_7rem] gap-3">
              <Field label={t('database.host')} htmlFor={ids.host} error={errors.host}>
                <Input id={ids.host} value={form.host} onValue={onHost} placeholder="db.example.com" invalid={!!errors.host} autocomplete="off" spellcheck={false} />
              </Field>
              <Field label={t('database.port')} htmlFor={ids.port} error={errors.port}>
                <Input id={ids.port} value={form.port} onValue={(port) => set({ port })} placeholder={String(engine.defaultPort)} inputMode="numeric" invalid={!!errors.port} />
              </Field>
            </div>
            <Field label={t(engine.databaseLabelKey)} htmlFor={ids.db} error={errors.database} optional={form.engine !== 'oracle'}>
              <div class="flex flex-col gap-2">
                <div class="flex gap-2">
                  <Input id={ids.db} class="flex-1 min-w-0" list={discoveredDatabases.length ? `${ids.db}-discovered` : undefined} value={form.database} onValue={(database) => set({ database })} placeholder={engine.databasePlaceholder} invalid={!!errors.database} autocomplete="off" spellcheck={false} />
                  {(form.engine === 'mssql' || form.engine === 'postgres') && form.mode === 'fields' && onDiscoverDatabases && (
                    <Button type="button" variant="secondary" loading={discoveringDatabases} disabled={discoveringDatabases} onClick={onDiscoverDatabases} class="shrink-0">
                      {t('database.discoverDatabases')}
                    </Button>
                  )}
                </div>
                {discoveredDatabases.length > 0 && <datalist id={`${ids.db}-discovered`}>{discoveredDatabases.map((db) => <option key={db.name} value={db.name} label={db.is_system ? t('database.systemDatabase') : t('database.businessDatabase')} />)}</datalist>}
                {discoveryError && <Notice tone="bad">{discoveryError}</Notice>}
                {discoveredDatabases.length > 0 && <p class="text-xs text-fg-muted">{t('database.discoveredDatabaseHint')}</p>}
              </div>
            </Field>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <Field label={t('database.username')} htmlFor={ids.user}>
                <Input id={ids.user} value={form.username} onValue={(username) => set({ username })} placeholder={engine.userPlaceholder} autocomplete="off" spellcheck={false} />
              </Field>
              <Field label={t('database.password')} htmlFor={ids.pass} hint={passwordHint}>
                <PasswordInput id={ids.pass} value={form.password} onValue={(password) => set({ password })} placeholder={editing ? t('database.unchanged') : ''} autocomplete="new-password" />
              </Field>
            </div>
            {engine.tls && (
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 items-start">
                <Field label={t(engine.tls.labelKey)} htmlFor={ids.ssl} hint={t(engine.tls.hintKey)}>
                  <Select id={ids.ssl} value={form.sslMode} onValue={(sslMode) => set({ sslMode })} options={engine.tls.options.map((option) => ({ ...option, label: t(option.labelKey) }))} />
                </Field>
                {form.engine === 'mssql' && (
                  <div class="sm:pt-6">
                    <Switch
                      checked={form.trustCert}
                      onChange={(trustCert) => set({ trustCert })}
                      label={t('database.trustServerCertificate')}
                      description={t('database.selfSignedCertificateHelp')}
                    />
                  </div>
                )}
              </div>
            )}
          </>
        ) : engine.kind === 'file' ? (
          <Field
            label={t('database.filePath')}
            htmlFor={ids.path}
            error={errors.path}
            hint={t('database.filePathHelp')}
          >
            <Input id={ids.path} mono value={form.path} onValue={(path) => set({ path })} placeholder="/data/app.db" invalid={!!errors.path} spellcheck={false} />
          </Field>
        ) : (
          <>
            <Field label={t('database.accountIdentifier')} htmlFor={ids.account} error={errors.account} hint={<span>{t('database.accountIdentifierShape')} <span class="font-mono">orgname-accountname</span>. {t('database.accountIdentifierLocation')}</span>}>
              <Input id={ids.account} mono value={form.account} onValue={(account) => set({ account })} placeholder="myorg-myaccount" invalid={!!errors.account} spellcheck={false} />
            </Field>
            <Field label={t('database.username')} htmlFor={ids.user} error={errors.username}>
              <Input id={ids.user} value={form.username} onValue={(username) => set({ username })} placeholder={engine.userPlaceholder} invalid={!!errors.username} spellcheck={false} />
            </Field>
            <div class="flex flex-col gap-3">
              <Segmented
                label={t('database.authentication')}
                value={form.authMethod}
                onChange={(authMethod) => set({ authMethod })}
                options={[
                  { value: 'password', label: t('database.password') },
                  { value: 'keypair', label: t('database.keyPair') },
                ]}
              />
              {form.authMethod === 'password' ? (
                <Field label={t('database.password')} htmlFor={ids.pass} hint={passwordHint}>
                  <PasswordInput id={ids.pass} value={form.password} onValue={(password) => set({ password })} placeholder={editing ? t('database.unchanged') : ''} autocomplete="new-password" />
                </Field>
              ) : (
                <Field label={t('database.privateKeyFile')} htmlFor={ids.key} error={errors.privateKeyPath} hint={t('database.privateKeyHelp')}>
                  <Input id={ids.key} mono value={form.privateKeyPath} onValue={(privateKeyPath) => set({ privateKeyPath })} placeholder="/secrets/rsa_key.p8" invalid={!!errors.privateKeyPath} spellcheck={false} />
                </Field>
              )}
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <Field label={t('database.database')} htmlFor={ids.db}>
                <Input id={ids.db} value={form.database} onValue={(database) => set({ database })} placeholder="ANALYTICS" spellcheck={false} />
              </Field>
              <Field label={t('database.schema')} htmlFor={ids.schema}>
                <Input id={ids.schema} value={form.schema} onValue={(schema) => set({ schema })} placeholder="PUBLIC" spellcheck={false} />
              </Field>
              <Field label={t('database.warehouse')} htmlFor={ids.wh}>
                <Input id={ids.wh} value={form.warehouse} onValue={(warehouse) => set({ warehouse })} placeholder="COMPUTE_WH" spellcheck={false} />
              </Field>
              <Field label={t('database.role')} htmlFor={ids.role} optional>
                <Input id={ids.role} value={form.role} onValue={(role) => set({ role })} placeholder="FAUCET_READER" spellcheck={false} />
              </Field>
            </div>
          </>
        )}
      </section>

      <section class="flex flex-col gap-4">
        <Field
          label={t('database.apiName')}
          htmlFor={ids.name}
          error={errors.name}
          hint={
            editing ? (
              <span>{t('database.apiNameRenameHelp')} <span class="font-mono">/api/v1/{form.name}/</span>.</span>
            ) : (
              <span>{t('database.apiNameUrlHelp')} <span class="font-mono text-fg">/api/v1/{form.name || 'name'}/_table/…</span></span>
            )
          }
        >
          <Input
            id={ids.name}
            mono
            value={form.name}
            onValue={(name) => onChange({ ...form, name, nameEdited: name !== '' })}
            placeholder="shop"
            invalid={!!errors.name}
            spellcheck={false}
            autocomplete="off"
          />
        </Field>
        <Field label={t('database.descriptionField')} htmlFor={ids.description} hint={t('database.descriptionHelp')}>
          <Textarea
            id={ids.description}
            value={form.description}
            onValue={(description) => set({ description })}
            placeholder={t('database.descriptionPlaceholder')}
            rows={3}
            maxLength={500}
          />
        </Field>
      </section>

      {showAdvanced && (
        <section class="border-t border-line pt-4">
          <button
            type="button"
            class="flex items-center gap-1.5 text-sm font-medium text-fg-muted hover:text-fg"
            aria-expanded={advancedOpen}
            onClick={() => setAdvancedOpen(!advancedOpen)}
          >
            <Icon name={advancedOpen ? 'chevronDown' : 'chevronRight'} size={14} />
            {t('database.accessSchemaOptions')}
          </button>
          {advancedOpen && (
            <div class="flex flex-col gap-4 mt-4">
              <Switch
                checked={form.readOnly}
                onChange={(readOnly) => set({ readOnly })}
                label={t('database.readOnly')}
                description={t('database.readOnlyHelp')}
              />
              <Switch
                checked={form.rawSql}
                onChange={(rawSql) => set({ rawSql })}
                label={t('database.allowRawSQL')}
                description={t('database.allowRawSQLHelp')}
              />
              {engine.kind !== 'snowflake' && (
                <Field label={t('database.schema')} htmlFor={ids.schema} optional hint={engine.defaultSchema ? t('database.defaultSchema', { schema: engine.defaultSchema }) : t('database.defaultToDatabase')}>
                  <Input id={ids.schema} value={form.schema} onValue={(schema) => set({ schema })} placeholder={engine.defaultSchema || ''} spellcheck={false} />
                </Field>
              )}
              <div class="border-t border-line pt-4 flex flex-col gap-3">
                <div>
                  <h4 class="text-sm font-medium text-fg">{t('database.connectionPool')}</h4>
                  <p class="text-xs text-fg-muted mt-1">{t('database.connectionPoolHelp')}</p>
                </div>
                {form.legacyPoolSemantics && <Notice tone="warn">{t('database.legacyPoolZeroSemantics')}</Notice>}
                <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <Field label={t('database.maxOpenConnections')} htmlFor={ids.maxOpen} error={errors.maxOpenConns} hint={t('database.maxOpenConnectionsHelp')}>
                    <Input id={ids.maxOpen} type="number" min="1" max="1000" step="1" inputMode="numeric" value={form.pool.maxOpenConns} onValue={(value) => set({ pool: { ...form.pool, maxOpenConns: value } })} invalid={!!errors.maxOpenConns} />
                  </Field>
                  <Field label={t('database.maxIdleConnections')} htmlFor={ids.maxIdle} error={errors.maxIdleConns} hint={t('database.maxIdleConnectionsHelp')}>
                    <Input id={ids.maxIdle} type="number" min="0" max="1000" step="1" inputMode="numeric" value={form.pool.maxIdleConns} onValue={(value) => set({ pool: { ...form.pool, maxIdleConns: value } })} invalid={!!errors.maxIdleConns} />
                  </Field>
                  <Field label={t('database.connectionMaxLifetime')} htmlFor={ids.lifetime} error={errors.maxLifetimeSeconds} hint={t('database.connectionMaxLifetimeHelp')}>
                    <Input id={ids.lifetime} type="number" min="0" max="31536000" step="1" inputMode="numeric" value={form.pool.maxLifetimeSeconds} onValue={(value) => set({ pool: { ...form.pool, maxLifetimeSeconds: value } })} invalid={!!errors.maxLifetimeSeconds} />
                  </Field>
                  <Field label={t('database.connectionMaxIdleTime')} htmlFor={ids.idleTime} error={errors.maxIdleTimeSeconds} hint={t('database.connectionMaxIdleTimeHelp')}>
                    <Input id={ids.idleTime} type="number" min="0" max="31536000" step="1" inputMode="numeric" value={form.pool.maxIdleTimeSeconds} onValue={(value) => set({ pool: { ...form.pool, maxIdleTimeSeconds: value } })} invalid={!!errors.maxIdleTimeSeconds} />
                  </Field>
                </div>
              </div>
              <div class="border-t border-line pt-4 flex flex-col gap-3">
                <div>
                  <h4 class="text-sm font-medium text-fg">{t('database.timeoutSettings')}</h4>
                  <p class="text-xs text-fg-muted mt-1">{t('database.timeoutSettingsHelp')}</p>
                </div>
                <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  {['mssql', 'postgres', 'mysql'].includes(engine.driver) && (
                    <Field label={t('database.connectionTimeout')} htmlFor={ids.connectTimeout} error={errors.connectTimeoutSeconds} hint={t('database.connectionTimeoutHelp')}>
                      <Input id={ids.connectTimeout} type="number" min="1" max="300" step="1" inputMode="numeric" value={form.timeouts.connectTimeoutSeconds} onValue={(value) => set({ timeouts: { ...form.timeouts, connectTimeoutSeconds: value } })} invalid={!!errors.connectTimeoutSeconds} />
                    </Field>
                  )}
                  <Field label={t('database.defaultQueryTimeout')} htmlFor={ids.defaultQueryTimeout} error={errors.defaultQueryTimeoutSeconds} hint={t('database.defaultQueryTimeoutHelp')}>
                    <Input id={ids.defaultQueryTimeout} type="number" min="1" max="3600" step="1" inputMode="numeric" value={form.timeouts.defaultQueryTimeoutSeconds} onValue={(value) => set({ timeouts: { ...form.timeouts, defaultQueryTimeoutSeconds: value } })} invalid={!!errors.defaultQueryTimeoutSeconds} />
                  </Field>
                  <Field label={t('database.maxQueryTimeout')} htmlFor={ids.maxQueryTimeout} error={errors.maxQueryTimeoutSeconds} hint={t('database.maxQueryTimeoutHelp')}>
                    <Input id={ids.maxQueryTimeout} type="number" min="1" max="3600" step="1" inputMode="numeric" value={form.timeouts.maxQueryTimeoutSeconds} onValue={(value) => set({ timeouts: { ...form.timeouts, maxQueryTimeoutSeconds: value } })} invalid={!!errors.maxQueryTimeoutSeconds} />
                  </Field>
                </div>
              </div>
              <div class="flex flex-wrap items-center justify-between gap-3 border-t border-line pt-4">
                <p class="text-xs text-fg-muted">{t('database.httpTimeoutNote')}</p>
                <Button type="button" variant="secondary" size="sm" onClick={() => onChange({ ...form, pool: { maxOpenConns: '10', maxIdleConns: '2', maxLifetimeSeconds: '300', maxIdleTimeSeconds: '60' }, timeouts: { connectTimeoutSeconds: ['mssql', 'postgres', 'mysql'].includes(engine.driver) ? '10' : '', defaultQueryTimeoutSeconds: '30', maxQueryTimeoutSeconds: '120' }, restoreResourceDefaults: true, legacyPoolSemantics: false })}>{t('database.restoreResourceDefaults')}</Button>
              </div>
            </div>
          )}
        </section>
      )}
    </div>
  );
}

/** Memoized request key so callers can tell whether a test result is stale. */
export function useProbeKey(form: DbForm) {
  return useMemo(() => probeKey(form), [form]);
}
