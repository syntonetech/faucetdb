import { useEffect, useMemo, useRef, useState } from 'preact/hooks';
import { CodeBlock } from '../components/CodeBlock';
import { ServiceRecord } from '../components/ConnectionForm';
import { Icon } from '../components/Icon';
import { confirm, toast } from '../components/Overlay';
import {
  Button,
  ButtonLink,
  CopyButton,
  EmptyState,
  IconButton,
  Input,
  Notice,
  PageHeader,
  Panel,
  Segmented,
  Select,
  Skeleton,
  Spinner,
  Tabs,
  Tag,
  useId,
} from '../components/ui';
import { apiFetch, ApiError, errorMessage } from '../hooks/useApi';
import { engineForDriver } from '../lib/drivers';
import { serverOrigin, shellQuote, timeAgo } from '../lib/format';
import { useI18n } from '../i18n/provider';

/* ------------------------------------------------------------------ Types
   Mirrors internal/model/schema.go and internal/contract/types.go. Go nil
   slices arrive as null, so every list is optional. */

interface Column {
  name: string;
  position: number;
  db_type: string;
  json_type?: string;
  nullable: boolean;
  default?: string | null;
  max_length?: number | null;
  is_primary_key: boolean;
  is_auto_increment: boolean;
  is_unique: boolean;
  comment?: string;
}

interface ForeignKey {
  name: string;
  column_name: string;
  referenced_table: string;
  referenced_column: string;
  on_delete?: string;
  on_update?: string;
}

interface Index {
  name: string;
  columns: string[] | null;
  is_unique: boolean;
}

interface TableSchema {
  name: string;
  type: string; // "table" | "view"
  columns: Column[] | null;
  primary_key: string[] | null;
  foreign_keys: ForeignKey[] | null;
  indexes: Index[] | null;
  row_count?: number;
}

interface SchemaResponse {
  tables: TableSchema[] | null;
  views: TableSchema[] | null;
}

interface Contract {
  table_name: string;
  locked_at: string;
  promoted_at?: string | null;
}

interface DriftItem {
  type: 'additive' | 'breaking';
  category: string;
  table_name: string;
  column_name?: string;
  old_value?: string;
  new_value?: string;
  description: string;
}

interface TableDrift {
  table_name: string;
  has_drift: boolean;
  has_breaking: boolean;
  additive_count: number;
  breaking_count: number;
  items: DriftItem[] | null;
}

interface ServiceDrift {
  service_name: string;
  lock_mode: string;
  total_tables: number;
  drifted_tables: number;
  breaking_count: number;
  tables: TableDrift[] | null;
}

type LockMode = 'none' | 'auto' | 'strict';
type Tab = 'columns' | 'data';

const DRIFT_LABEL: Record<string, string> = {
  column_added: 'columnAdded', column_removed: 'columnRemoved', column_renamed: 'columnRenamed',
  type_changed: 'typeChanged', nullable_changed: 'nullabilityChanged', table_removed: 'tableRemoved',
};

const PAGE_SIZE = 25;
/** Identifier shape the record API accepts in ?order= (internal/query/sanitizer.go identifierRegex). */
const SORTABLE = /^[A-Za-z_][A-Za-z0-9_]*$/;
/** SQL keywords the server rejects as identifiers (internal/query/sanitizer.go sqlReservedWords). */
const SQL_RESERVED_WORDS = new Set([
  'SELECT', 'INSERT', 'UPDATE', 'DELETE', 'DROP', 'CREATE', 'ALTER', 'TRUNCATE',
  'EXEC', 'EXECUTE', 'UNION', 'INTO', 'FROM', 'WHERE', 'TABLE', 'DATABASE',
  'GRANT', 'REVOKE', 'INDEX', 'VIEW', 'PROCEDURE', 'FUNCTION', 'TRIGGER', 'SCHEMA',
]);

/** Whether ?order= on this column passes the server's ValidateIdentifier. */
function isSortable(name: string): boolean {
  return name.length <= 128 && SORTABLE.test(name) && !SQL_RESERVED_WORDS.has(name.toUpperCase());
}

const enc = encodeURIComponent;

function asMode(v?: string | null): LockMode {
  return v === 'auto' || v === 'strict' ? v : 'none';
}

/** timeAgo() for mid-sentence use: "just now", "3 min ago" or a date. */
function when(iso: string): string {
  const t = timeAgo(iso);
  return t === 'Just now' ? 'just now' : t;
}

function syncUrl(service: string, table: string | null) {
  const p = new URLSearchParams();
  if (service) p.set('service', service);
  if (table) p.set('table', table);
  const qs = p.toString();
  window.history.replaceState(null, '', `/schema${qs ? `?${qs}` : ''}`);
}

/* ------------------------------------------------------------------- Page */

export function SchemaExplorer() {
  const { t } = useI18n();
  const initial = useRef(new URLSearchParams(window.location.search));
  const pendingTable = useRef<string | null>(initial.current.get('table'));

  const [services, setServices] = useState<ServiceRecord[] | null>(null);
  const [servicesError, setServicesError] = useState<string | null>(null);
  const [service, setService] = useState('');

  const [tables, setTables] = useState<TableSchema[] | null>(null);
  const [schemaError, setSchemaError] = useState<string | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [selected, setSelected] = useState<string | null>(null);
  const [filter, setFilter] = useState('');
  const [tab, setTab] = useState<Tab>('columns');

  const [contracts, setContracts] = useState<Map<string, Contract>>(new Map());
  const [drift, setDrift] = useState<ServiceDrift | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const serviceRef = useRef('');
  serviceRef.current = service;

  /* Databases */
  useEffect(() => {
    apiFetch('/api/v1/system/service')
      .then((res) => {
        const list: ServiceRecord[] = res.resource || [];
        setServices(list);
        const wanted = initial.current.get('service');
        const pick = list.find((s) => s.name === wanted) || list.find((s) => s.is_active) || list[0];
        if (pick) setService(pick.name);
        if (wanted && pick && pick.name !== wanted) pendingTable.current = null;
      })
      .catch((err) => {
        setServicesError(errorMessage(err));
        setServices([]);
      });
  }, []);

  const svc = services?.find((s) => s.name === service) || null;
  const mode = asMode(svc?.schema_lock);

  /* Tables for the selected database */
  useEffect(() => {
    if (!service) return;
    let alive = true;
    setTables(null);
    setSchemaError(null);
    apiFetch<SchemaResponse>(`/api/v1/${enc(service)}/_schema`)
      .then((res) => {
        if (!alive) return;
        const all = [...(res.tables || []), ...(res.views || [])].sort((a, b) => a.name.localeCompare(b.name));
        setTables(all);
        const want = pendingTable.current ?? selected;
        pendingTable.current = null;
        const next = (want && all.find((t) => t.name === want)?.name) || all[0]?.name || null;
        setSelected(next);
        syncUrl(service, next);
        // Listing the schema can auto-lock tables in auto/strict mode.
        loadContracts(service);
      })
      .catch((err) => {
        if (!alive) return;
        setSchemaError(errorMessage(err));
        setTables([]);
      });
    loadContracts(service);
    return () => {
      alive = false;
    };
  }, [service, reloadKey]);

  async function loadContracts(name = service) {
    if (!name) return;
    const [list, diff] = await Promise.allSettled([
      apiFetch(`/api/v1/system/contract/${enc(name)}`),
      apiFetch<ServiceDrift>(`/api/v1/system/contract/${enc(name)}/diff`),
    ]);
    if (name !== serviceRef.current) return;
    if (list.status === 'fulfilled') {
      setContracts(new Map(((list.value.contracts || []) as Contract[]).map((c) => [c.table_name, c])));
    }
    setDrift(diff.status === 'fulfilled' ? diff.value : null);
  }

  function chooseService(name: string) {
    if (name === service) return;
    setService(name);
    setSelected(null);
    setFilter('');
    setContracts(new Map());
    setDrift(null);
    syncUrl(name, null);
  }

  function chooseTable(name: string) {
    setSelected(name);
    syncUrl(service, name);
  }

  /* Derived */
  const driftByTable = useMemo(() => {
    const m = new Map<string, TableDrift>();
    for (const t of drift?.tables || []) m.set(t.table_name, t);
    return m;
  }, [drift]);

  const visible = useMemo(() => {
    const q = filter.trim().toLowerCase();
    return (tables || []).filter((t) => !q || t.name.toLowerCase().includes(q));
  }, [tables, filter]);

  const tableNames = useMemo(() => new Set((tables || []).map((t) => t.name)), [tables]);
  const current = tables?.find((t) => t.name === selected) || null;
  const lockedCount = (tables || []).filter((t) => contracts.has(t.name)).length;
  const unlockedTables = (tables || []).filter((t) => t.type !== 'view' && !contracts.has(t.name));
  const vanished = (drift?.tables || []).filter((t) => !tableNames.has(t.table_name) && tables !== null);
  const hasViews = (tables || []).some((t) => t.type === 'view');

  /* Contract actions */
  async function setMode(next: LockMode) {
    if (!svc || next === mode) return;
    setBusy('mode');
    try {
      await apiFetch(`/api/v1/system/contract/${enc(service)}/mode`, { method: 'PUT', body: { mode: next } });
      setServices((list) => (list || []).map((s) => (s.name === service ? { ...s, schema_lock: next } : s)));
      const modeKey: Record<LockMode, string> = { none: 'schema.modeOff', auto: 'schema.modeAuto', strict: 'schema.modeStrict' };
      toast(t('schema.modeSet', { mode: t(modeKey[next]).toLowerCase() }));
      await loadContracts();
    } catch (err) {
      toast(errorMessage(err, t('schema.changeLockFailed')), 'bad');
    } finally {
      setBusy(null);
    }
  }

  async function lockTable(name: string) {
    setBusy(`lock:${name}`);
    try {
      await apiFetch(`/api/v1/system/contract/${enc(service)}/${enc(name)}`, { method: 'POST' });
      toast(t('schema.tableLocked', { name }));
      await loadContracts();
    } catch (err) {
      toast(errorMessage(err, t('schema.lockFailed', { name })), 'bad');
    } finally {
      setBusy(null);
    }
  }

  async function unlockTable(name: string) {
    const ok = await confirm({
      title: t('schema.unlockConfirmTitle', { name }),
      body: t('schema.unlockConfirmHelp'),
      confirmLabel: t('schema.unlockTable'),
      danger: true,
    });
    if (!ok) return;
    setBusy(`lock:${name}`);
    try {
      await apiFetch(`/api/v1/system/contract/${enc(service)}/${enc(name)}`, { method: 'DELETE' });
      toast(t('schema.tableUnlocked', { name }));
      await loadContracts();
    } catch (err) {
      toast(errorMessage(err, t('schema.unlockFailed', { name })), 'bad');
    } finally {
      setBusy(null);
    }
  }

  async function promoteTable(name: string) {
    const d = driftByTable.get(name);
    const breaking = d?.breaking_count || 0;
    const ok = await confirm({
      title: t('schema.promoteConfirmTitle', { name }),
      body: (
        <>
          {t('schema.promoteConfirmHelp')}
          {breaking > 0 && <> {t('schema.breakingClients', { count: breaking })}</>}
        </>
      ),
      confirmLabel: t('schema.promoteChanges'),
      danger: breaking > 0,
    });
    if (!ok) return;
    setBusy(`promote:${name}`);
    try {
      await apiFetch(`/api/v1/system/contract/${enc(service)}/${enc(name)}/promote`, { method: 'POST' });
      toast(t('schema.promotedChanges', { name }));
      await loadContracts();
    } catch (err) {
      toast(errorMessage(err, t('schema.promoteFailed', { name })), 'bad');
    } finally {
      setBusy(null);
    }
  }

  async function lockRemaining() {
    setBusy('lock-all');
    try {
      if (contracts.size === 0) {
        // Nothing locked yet: one call snapshots every table.
        const res = await apiFetch(`/api/v1/system/contract/${enc(service)}`, { method: 'POST' });
        toast(t('schema.tablesLocked', { count: res?.locked ?? unlockedTables.length }));
      } else {
        // Lock only the unlocked tables. Locking the whole database again
        // would re-snapshot locked tables and silently accept their drift.
        const queue = unlockedTables.map((t) => t.name);
        let done = 0;
        const failed: string[] = [];
        const worker = async () => {
          for (let name = queue.shift(); name !== undefined; name = queue.shift()) {
            try {
              await apiFetch(`/api/v1/system/contract/${enc(service)}/${enc(name)}`, { method: 'POST' });
              done++;
            } catch {
              failed.push(name);
            }
          }
        };
        await Promise.all([worker(), worker(), worker(), worker()]);
        if (failed.length) toast(t('schema.tablesPartlyLocked', { count: done, failed: failed.join(', ') }), 'bad');
        else toast(t('schema.tablesLocked', { count: done }));
      }
      await loadContracts();
    } catch (err) {
      toast(errorMessage(err, t('schema.lockTablesFailed')), 'bad');
    } finally {
      setBusy(null);
    }
  }

  async function unlockAll() {
    const ok = await confirm({
      title: t('schema.unlockAllConfirmTitle', { name: service }),
      body: t('schema.unlockAllConfirmHelp', { count: contracts.size }),
      confirmLabel: t('schema.unlockAll'),
      danger: true,
    });
    if (!ok) return;
    setBusy('unlock-all');
    try {
      const res = await apiFetch(`/api/v1/system/contract/${enc(service)}`, { method: 'DELETE' });
      toast(t('schema.tablesUnlocked', { count: res?.removed ?? contracts.size }));
      await loadContracts();
    } catch (err) {
      toast(errorMessage(err, t('schema.unlockTablesFailed')), 'bad');
    } finally {
      setBusy(null);
    }
  }

  /* Render */
  const pickerId = useId('db');
  const picker =
    services && services.length > 0 ? (
      <div class="flex items-center gap-2">
        <label for={pickerId} class="text-sm text-fg-muted">{t('schema.database')}</label>
        <Select
          id={pickerId}
          class="w-56 max-w-[60vw]"
          value={service}
          onValue={chooseService}
          options={services.map((s) => ({
            value: s.name,
            label: `${s.name} (${engineForDriver(s.driver).label}${s.is_active ? '' : `, ${t('services.status.paused')}`})`,
          }))}
        />
      </div>
    ) : undefined;

  return (
    <div>
      <PageHeader
        title={t('schema.title')}
        description={t('schema.description')}
        actions={picker}
      />

      {servicesError && (
        <div class="mb-4">
          <Notice tone="bad" title={t('schema.databasesFailed')}>{servicesError}</Notice>
        </div>
      )}

      {services === null ? (
        <div class="grid gap-6 lg:grid-cols-[280px_minmax(0,1fr)]">
          <Skeleton class="h-80 rounded-[10px]" />
          <Skeleton class="h-80 rounded-[10px]" />
        </div>
      ) : services.length === 0 ? (
        !servicesError && (
          <Panel>
            <EmptyState
              icon="database"
              title={t('schema.connectDatabaseTitle')}
              action={<ButtonLink variant="primary" icon="plus" href="/services?add=1">{t('services.addDatabase')}</ButtonLink>}
            >
              {t('schema.connectDatabaseHelp')}
            </EmptyState>
          </Panel>
        )
      ) : (
        <div class="flex flex-col gap-6">
          {schemaError ? (
            <Panel>
              <EmptyState
                icon="alert"
                title={t('schema.readFailed', { name: service })}
                action={
                  <>
                    <Button icon="refresh" onClick={() => setReloadKey((k) => k + 1)}>{t('common.tryAgain')}</Button>
                    <ButtonLink variant="ghost" href="/services">{t('schema.checkConnection')}</ButtonLink>
                  </>
                }
              >
                <p class="font-mono text-sm break-all">{schemaError}</p>
                <p class="mt-2">
                  {svc && !svc.is_active
                    ? t('schema.pausedHelp')
                    : t('schema.readCatalogHelp')}
                </p>
              </EmptyState>
            </Panel>
          ) : (
            <>
              <LockPanel
                mode={mode}
                busy={busy}
                onMode={setMode}
                tableCount={(tables || []).length}
                lockedCount={lockedCount}
                contractCount={contracts.size}
                unlockedTableCount={unlockedTables.length}
                drift={drift}
                vanished={vanished}
                onLockRemaining={lockRemaining}
                onUnlockAll={unlockAll}
                onUnlock={unlockTable}
                loading={tables === null}
              />

              {tables !== null && tables.length === 0 ? (
                <Panel>
                  <EmptyState
                    icon="table"
                    title={t('schema.noTablesTitle', { name: service })}
                    action={
                      <>
                        <ButtonLink href="/services">{t('schema.openDatabases')}</ButtonLink>
                        <Button variant="ghost" icon="refresh" onClick={() => setReloadKey((k) => k + 1)}>{t('common.checkAgain')}</Button>
                      </>
                    }
                  >
                    {t('schema.noReadableTablesBefore')}{svc?.schema ? <> {t('schema.schemaNameBefore')} <span class="font-mono text-fg">{svc.schema}</span> {t('schema.schemaNameAfter')}</> : null}. {t('schema.noReadableTablesAfter')}
                  </EmptyState>
                </Panel>
              ) : (
                <div class="grid gap-6 lg:grid-cols-[280px_minmax(0,1fr)] items-start">
                  <TableList
                    tables={tables}
                    visible={visible}
                    filter={filter}
                    onFilter={setFilter}
                    selected={selected}
                    onSelect={chooseTable}
                    contracts={contracts}
                    driftByTable={driftByTable}
                    noun={hasViews ? t('schema.tablesAndViews') : t('schema.tables')}
                  />
                  {tables === null ? (
                    <Panel bodyClass="p-5 flex flex-col gap-3">
                      <Skeleton class="h-5 w-48" />
                      <Skeleton class="h-4 w-72" />
                      <Skeleton class="h-40 w-full" />
                    </Panel>
                  ) : current ? (
                    <TableDetail
                      key={`${service}/${current.name}`}
                      service={service}
                      table={current}
                      contract={contracts.get(current.name) || null}
                      drift={driftByTable.get(current.name) || null}
                      mode={mode}
                      tab={tab}
                      onTab={setTab}
                      tableNames={tableNames}
                      onSelectTable={chooseTable}
                      busy={busy}
                      onLock={lockTable}
                      onUnlock={unlockTable}
                      onPromote={promoteTable}
                    />
                  ) : (
                    <Panel>
                      <EmptyState icon="table" title={t('schema.pickTable')}>
                        {t('schema.pickTableHelp')}
                      </EmptyState>
                    </Panel>
                  )}
                </div>
              )}
            </>
          )}
        </div>
      )}
    </div>
  );
}

/* ------------------------------------------------------------- Lock panel */

function LockPanel(props: {
  mode: LockMode;
  busy: string | null;
  onMode: (m: LockMode) => void;
  tableCount: number;
  lockedCount: number;
  contractCount: number;
  unlockedTableCount: number;
  drift: ServiceDrift | null;
  vanished: TableDrift[];
  onLockRemaining: () => void;
  onUnlockAll: () => void;
  onUnlock: (name: string) => void;
  loading: boolean;
}) {
  const { t } = useI18n();
  const { mode, busy, drift, lockedCount, tableCount } = props;
  const drifted = drift?.drifted_tables || 0;
  const breaking = drift?.breaking_count || 0;

  return (
    <Panel>
      <div class="flex flex-wrap items-start justify-between gap-x-6 gap-y-4 px-5 py-4">
        <div class="min-w-0 flex-1 basis-80">
          <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
            <h2 class="text-base font-semibold text-fg">{t('schema.lockTitle')}</h2>
            {!props.loading && (
              <span class="text-sm text-fg-muted">
                {lockedCount === 0 ? t('schema.noTablesLocked') : t('schema.lockedCount', { count: lockedCount, total: tableCount })}
              </span>
            )}
            {drifted > 0 && (
              <Tag tone={breaking > 0 ? 'bad' : 'warn'}>
                {t('schema.changedCount', { count: drifted })}{breaking > 0 ? `, ${t('schema.breakingCount', { count: breaking })}` : ''}
              </Tag>
            )}
          </div>
          <p class="text-sm text-fg-muted mt-1 max-w-[70ch]">
            {t('schema.lockDescription')}
          </p>
        </div>
        <div class="flex flex-col items-start gap-2 basis-80 grow sm:grow-0">
          <div class="flex items-center gap-2">
            <Segmented label={t('schema.lockMode')} value={mode} onChange={props.onMode} options={[
              { value: 'none', label: t('schema.modeOff') }, { value: 'auto', label: t('schema.modeAuto') }, { value: 'strict', label: t('schema.modeStrict') },
            ]} />
            {busy === 'mode' && <Spinner size={14} class="text-fg-muted" />}
          </div>
          <p class="text-sm text-fg-muted max-w-[52ch]" aria-live="polite">
            {t(`schema.modeHelp.${mode}`)}
            {mode === 'none' && props.contractCount === 0 && ` ${t('schema.modeOffEnableHelp')}`}
          </p>
        </div>
      </div>

      {!props.loading && (props.unlockedTableCount > 0 || props.contractCount > 0) && (
        <div class="flex flex-wrap items-center gap-2 px-5 py-3 border-t border-line">
          {props.unlockedTableCount > 0 && (
            <Button size="sm" icon="lock" loading={busy === 'lock-all'} disabled={!!busy && busy !== 'lock-all'} onClick={props.onLockRemaining}>
              {props.contractCount === 0 ? t('schema.lockAllTables') : t('schema.lockRemaining', { count: props.unlockedTableCount })}
            </Button>
          )}
          {props.contractCount > 0 && (
            <Button size="sm" variant="ghost" icon="unlock" loading={busy === 'unlock-all'} disabled={!!busy && busy !== 'unlock-all'} onClick={props.onUnlockAll}>
              {t('schema.unlockAll')}
            </Button>
          )}
        </div>
      )}

      {props.vanished.length > 0 && (
        <div class="px-5 py-3 border-t border-line">
          <Notice tone="bad" title={t('schema.missingLockedTables')}>
            <ul class="mt-1 flex flex-col gap-1.5">
              {props.vanished.map((vanishedTable) => (
                <li key={vanishedTable.table_name} class="flex flex-wrap items-center gap-2">
                  <span class="font-mono text-fg">{vanishedTable.table_name}</span>
                  <span>{t('schema.tableWasRemoved')}</span>
                  <Button size="sm" variant="ghost" onClick={() => props.onUnlock(vanishedTable.table_name)}>{t('schema.unlockTable')}</Button>
                </li>
              ))}
            </ul>
          </Notice>
        </div>
      )}
    </Panel>
  );
}

/* ------------------------------------------------------------- Table list */

function TableList(props: {
  tables: TableSchema[] | null;
  visible: TableSchema[];
  filter: string;
  onFilter: (v: string) => void;
  selected: string | null;
  onSelect: (name: string) => void;
  contracts: Map<string, Contract>;
  driftByTable: Map<string, TableDrift>;
  noun: string;
}) {
  const { t } = useI18n();
  const { tables, visible } = props;
  const filterId = useId('tf');

  return (
    <Panel class="min-w-0 lg:sticky lg:top-6" bodyClass="flex flex-col">
      <div class="p-3 border-b border-line">
        <label for={filterId} class="sr-only">{t('schema.filterTables')}</label>
        <div class="relative">
          <Icon name="search" size={15} class="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-fg-faint" />
          <Input
            id={filterId}
            type="search"
            class="pl-8"
            placeholder={t('schema.filterTables')}
            value={props.filter}
            onValue={props.onFilter}
            autoComplete="off"
            spellcheck={false}
          />
        </div>
      </div>

      <div class="max-h-[280px] lg:max-h-[calc(100vh-280px)] overflow-y-auto">
        {tables === null ? (
          <div class="p-3 flex flex-col gap-2">
            {[0, 1, 2, 3, 4, 5].map((i) => (
              <Skeleton key={i} class="h-6 w-full" />
            ))}
          </div>
        ) : visible.length === 0 ? (
          <div class="px-4 py-6 text-sm text-fg-muted">
            {t('schema.noTablesMatch')} <span class="font-mono text-fg">{props.filter}</span>.{' '}
            <button type="button" class="link" onClick={() => props.onFilter('')}>{t('schema.clearFilter')}</button>
          </div>
        ) : (
          <ul class="p-1.5" aria-label={t('schema.tables')}>
            {visible.map((tableRow) => {
              const active = tableRow.name === props.selected;
              const locked = props.contracts.has(tableRow.name);
              const d = props.driftByTable.get(tableRow.name);
              return (
                <li key={tableRow.name}>
                  <button
                    type="button"
                    onClick={() => props.onSelect(tableRow.name)}
                    aria-current={active ? 'true' : undefined}
                    class={`w-full flex items-center gap-2 h-8 px-2.5 rounded-[6px] text-left transition-colors ${
                      active ? 'bg-brand/10 text-fg' : 'text-fg-muted hover:bg-panel-2 hover:text-fg'
                    }`}
                  >
                    <Icon name={tableRow.type === 'view' ? 'eye' : 'table'} size={14} class={active ? 'text-brand-fg' : 'text-fg-faint'} />
                    <span class="flex-1 min-w-0 truncate font-mono text-[13px]" title={tableRow.name}>{tableRow.name}</span>
                    {tableRow.type === 'view' && <span class="text-xs text-fg-faint">{t('schema.view')}</span>}
                    {locked && <Icon name="lock" size={13} class="text-fg-faint" label={t('schema.locked')} />}
                    {locked && <DriftDot drift={d} />}
                  </button>
                </li>
              );
            })}
          </ul>
        )}
      </div>

      {tables && tables.length > 0 && (
        <div class="flex items-center justify-between gap-2 px-4 py-2.5 border-t border-line text-xs text-fg-muted">
          <span>
            {t('schema.visibleTableCount', { count: visible.length, total: tables.length, noun: props.noun })}
          </span>
          {props.contracts.size > 0 && <span>{t('schema.lockedCountOnly', { count: props.contracts.size })}</span>}
        </div>
      )}
    </Panel>
  );
}

function DriftDot({ drift }: { drift?: TableDrift }) {
  const { t } = useI18n();
  const state = !drift || !drift.has_drift ? 'ok' : drift.has_breaking ? 'bad' : 'warn';
  const label = state === 'ok' ? t('schema.matchesLock') : state === 'bad' ? t('schema.breakingSinceLock') : t('schema.additiveSinceLock');
  const color = state === 'ok' ? 'bg-ok' : state === 'bad' ? 'bg-bad' : 'bg-warn';
  return (
    <span class="inline-flex items-center" title={label}>
      <span class={`w-2 h-2 rounded-full ${color}`} aria-hidden="true" />
      <span class="sr-only">{label}</span>
    </span>
  );
}

/* ----------------------------------------------------------- Table detail */

function TableDetail(props: {
  service: string;
  table: TableSchema;
  contract: Contract | null;
  drift: TableDrift | null;
  mode: LockMode;
  tab: Tab;
  onTab: (t: Tab) => void;
  tableNames: Set<string>;
  onSelectTable: (name: string) => void;
  busy: string | null;
  onLock: (name: string) => void;
  onUnlock: (name: string) => void;
  onPromote: (name: string) => void;
}) {
  const { t } = useI18n();
  const { service, table, contract, drift, busy } = props;
  const columns = table.columns || [];
  const endpoint = `${serverOrigin()}/api/v1/${enc(service)}/_table/${enc(table.name)}`;
  const isView = table.type === 'view';
  const driftItems = drift?.items || [];
  const lockBusy = busy === `lock:${table.name}`;
  const promoteBusy = busy === `promote:${table.name}`;

  const lockedSince = contract
    ? contract.promoted_at && Math.abs(new Date(contract.promoted_at).getTime() - new Date(contract.locked_at).getTime()) > 1000
      ? t('schema.lockedPromotedDate', { locked: when(contract.locked_at), promoted: when(contract.promoted_at) })
      : t('schema.lockedDate', { date: when(contract.locked_at) })
    : null;

  return (
    <section class="min-w-0 bg-panel border border-line rounded-[var(--radius-panel)]">
      <header class="flex flex-wrap items-start justify-between gap-x-4 gap-y-3 px-5 pt-4 pb-3">
        <div class="min-w-0 flex-1 basis-64">
          <div class="flex flex-wrap items-center gap-x-2.5 gap-y-1">
            <h2 class="text-lg font-semibold text-fg font-mono break-all">{table.name}</h2>
            {isView && <Tag>{t('schema.view')}</Tag>}
            {contract && <Tag>{t('schema.locked')}</Tag>}
            {contract && drift?.has_drift && <Tag tone={drift.has_breaking ? 'bad' : 'warn'}>{t('schema.changedSinceLock')}</Tag>}
          </div>
          <p class="text-sm text-fg-muted mt-0.5">
            {t('schema.columnCount', { count: columns.length })}
            {table.row_count != null && <>，{t('schema.aboutRows', { count: table.row_count })}</>}.
            {lockedSince && <> {lockedSince}</>}
          </p>
          <div class="flex items-center gap-1 mt-2 -ml-0.5 min-w-0">
            <code class="text-[12.5px] text-fg-muted truncate" title={endpoint}>{endpoint}</code>
            <CopyButton text={endpoint} label={t('common.copyUrl')} />
          </div>
        </div>
        <div class="flex flex-wrap items-center gap-1.5">
            <ButtonLink size="sm" icon="terminal" href={`/api-explorer?service=${enc(service)}&table=${enc(table.name)}`}>
            {t('schema.queryApiExplorer')}
          </ButtonLink>
          {contract && drift?.has_drift && (
            <Button size="sm" variant="primary" icon="check" loading={promoteBusy} disabled={!!busy && !promoteBusy} onClick={() => props.onPromote(table.name)}>
              {t('schema.promoteChanges')}
            </Button>
          )}
          {contract ? (
            <Button size="sm" variant="ghost" icon="unlock" loading={lockBusy} disabled={!!busy && !lockBusy} onClick={() => props.onUnlock(table.name)}>
              {t('schema.unlock')}
            </Button>
          ) : (
            <Button size="sm" icon="lock" loading={lockBusy} disabled={!!busy && !lockBusy} onClick={() => props.onLock(table.name)}>
              {t('schema.lockTable')}
            </Button>
          )}
        </div>
      </header>

      {contract && drift?.has_drift && driftItems.length > 0 && (
        <div class="px-5 pb-3">
          <Notice
            tone={drift.has_breaking ? 'bad' : 'warn'}
            title={drift.has_breaking ? t('schema.breakingDriftTitle') : t('schema.additiveDriftTitle')}
          >
            <ul class="mt-1 flex flex-col gap-1.5">
              {driftItems.map((item, i) => (
                <li key={i} class="flex flex-wrap items-center gap-2">
                  <Tag tone={item.type === 'breaking' ? 'bad' : 'warn'}>{item.type === 'breaking' ? t('schema.breaking') : t('schema.additive')}</Tag>
                  <span class="text-fg">{item.description}</span>
                </li>
              ))}
            </ul>
            <p class="mt-2">
              {props.mode === 'none' ? t('schema.promoteChangesOffHelp') : t('schema.promoteChangesHelp')}
            </p>
          </Notice>
        </div>
      )}

      <Tabs
        class="px-3"
        value={props.tab}
        onChange={props.onTab}
        tabs={[
          { value: 'columns', label: <>{t('schema.columns')} <span class="text-fg-faint font-normal">{columns.length}</span></> },
          { value: 'data', label: t('schema.data') },
        ]}
      />

      {props.tab === 'columns' ? (
        <ColumnsView table={table} drift={contract ? driftItems : []} tableNames={props.tableNames} onSelectTable={props.onSelectTable} />
      ) : (
        <DataView service={service} table={table} endpoint={endpoint} />
      )}
    </section>
  );
}

/* --------------------------------------------------------------- Columns */

function ColumnsView({ table, drift, tableNames, onSelectTable }: {
  table: TableSchema;
  drift: DriftItem[];
  tableNames: Set<string>;
  onSelectTable: (name: string) => void;
}) {
  const { t } = useI18n();
  const columns = [...(table.columns || [])].sort((a, b) => (a.position || 0) - (b.position || 0));
  const pk = new Set(table.primary_key || []);
  const fks = new Map<string, ForeignKey[]>();
  for (const fk of table.foreign_keys || []) fks.set(fk.column_name, [...(fks.get(fk.column_name) || []), fk]);
  const driftByCol = new Map<string, DriftItem[]>();
  for (const d of drift) if (d.column_name) driftByCol.set(d.column_name, [...(driftByCol.get(d.column_name) || []), d]);
  const indexes = table.indexes || [];

  if (columns.length === 0) {
    return <p class="px-5 py-6 text-sm text-fg-muted">{t('schema.noReadableColumns', { type: table.type === 'view' ? t('schema.view') : t('schema.table') })}</p>;
  }

  return (
    <div>
      <div class="overflow-x-auto">
        <table class="w-full text-sm">
          <thead>
            <tr class="border-b border-line text-left text-fg-muted">
              <th scope="col" class="px-5 py-2.5 font-medium">{t('schema.column')}</th>
              <th scope="col" class="px-3 py-2.5 font-medium">{t('schema.type')}</th>
              <th scope="col" class="px-3 py-2.5 font-medium">{t('schema.nullable')}</th>
              <th scope="col" class="px-3 py-2.5 font-medium">{t('schema.default')}</th>
              <th scope="col" class="px-3 pr-5 py-2.5 font-medium">{t('schema.keysAndNotes')}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-line">
            {columns.map((col) => {
              const isPk = col.is_primary_key || pk.has(col.name);
              const colFks = fks.get(col.name) || [];
              const colDrift = driftByCol.get(col.name) || [];
              return (
                <tr key={col.name} class="align-top hover:bg-panel-2/50">
                  <td class="px-5 py-2.5">
                    <span class="font-mono text-[13px] text-fg break-all">{col.name}</span>
                    {col.comment && <p class="text-xs text-fg-muted mt-0.5 max-w-[40ch]">{col.comment}</p>}
                  </td>
                  <td class="px-3 py-2.5 font-mono text-[12.5px] text-fg-muted whitespace-nowrap">{col.db_type}</td>
                  <td class="px-3 py-2.5 whitespace-nowrap">{col.nullable ? <span class="text-fg-muted">{t('schema.yes')}</span> : <span class="text-fg">{t('schema.no')}</span>}</td>
                  <td class="px-3 py-2.5">
                    {col.default != null && col.default !== '' ? (
                      <span class="font-mono text-[12.5px] text-fg-muted break-all line-clamp-2" title={col.default}>{col.default}</span>
                    ) : (
                      <span class="text-fg-faint" aria-label={t('schema.none')}>-</span>
                    )}
                  </td>
                  <td class="px-3 pr-5 py-2">
                    <div class="flex flex-wrap items-center gap-1.5">
                      {isPk && <Tag tone="brand">{t('schema.primaryKey')}</Tag>}
                      {col.is_auto_increment && <Tag>{t('schema.autoIncrement')}</Tag>}
                      {col.is_unique && !isPk && <Tag>{t('schema.unique')}</Tag>}
                      {colFks.map((fk) => {
                        const target = `${fk.referenced_table}.${fk.referenced_column}`;
                        return tableNames.has(fk.referenced_table) ? (
                          <button
                            key={fk.name || target}
                            type="button"
                            onClick={() => onSelectTable(fk.referenced_table)}
                            title={t('schema.openTable', { name: fk.referenced_table })}
                            class="inline-flex items-center gap-1 h-5 px-1.5 rounded text-xs font-medium border border-brand/20 bg-brand/10 text-brand-fg hover:bg-brand/20 transition-colors"
                          >
                            <Icon name="link" size={12} />
                            {t('schema.references')} <span class="font-mono">{target}</span>
                          </button>
                        ) : (
                          <Tag key={fk.name || target}>
                            {t('schema.references')} <span class="font-mono ml-1">{target}</span>
                          </Tag>
                        );
                      })}
                      {colDrift.map((d, i) => (
                        <span key={i} title={d.description}>
                          <Tag tone={d.type === 'breaking' ? 'bad' : 'warn'}>{t(`schema.drift.${DRIFT_LABEL[d.category] || 'changedSinceLock'}`)}</Tag>
                        </span>
                      ))}
                    </div>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>

      {indexes.length > 0 && (
        <div class="border-t border-line">
          <h3 class="px-5 pt-3 pb-1 text-sm font-medium text-fg">{t('schema.indexes')}</h3>
          <ul class="pb-2">
            {indexes.map((ix) => (
              <li key={ix.name} class="flex flex-wrap items-center gap-x-3 gap-y-1 px-5 py-1.5 text-sm">
                <span class="font-mono text-[13px] text-fg break-all">{ix.name}</span>
                <span class="font-mono text-[12.5px] text-fg-muted break-all">{(ix.columns || []).join(', ')}</span>
                {ix.is_unique && <Tag>{t('schema.unique')}</Tag>}
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}

/* ------------------------------------------------------------------ Data */

type Row = Record<string, unknown>;
interface Sort {
  col: string;
  dir: 'asc' | 'desc';
}

function DataView({ service, table, endpoint }: { service: string; table: TableSchema; endpoint: string }) {
  const { t } = useI18n();
  const [rows, setRows] = useState<Row[] | null>(null);
  const [total, setTotal] = useState<number | null>(null);
  const [lastPageFull, setLastPageFull] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [sort, setSort] = useState<Sort | null>(null);
  const seq = useRef(0);

  // A single-column primary key gives stable pages when nothing else is sorted.
  const pkCols = table.primary_key?.length ? table.primary_key : (table.columns || []).filter((c) => c.is_primary_key).map((c) => c.name);
  const defaultOrder = pkCols.length === 1 && isSortable(pkCols[0]) ? `${pkCols[0]} ASC` : '';

  function orderFor(s: Sort | null) {
    return s ? `${s.col} ${s.dir.toUpperCase()}` : defaultOrder;
  }

  async function load(offset: number, s: Sort | null, append: boolean) {
    const id = ++seq.current;
    setLoading(true);
    setError(null);
    const fetchPage = (order: string) => {
      const p = new URLSearchParams({ limit: String(PAGE_SIZE), offset: String(offset), include_count: 'true' });
      if (order) p.set('order', order);
      return apiFetch(`/api/v1/${enc(service)}/_table/${enc(table.name)}?${p}`);
    };
    try {
      let res;
      try {
        res = await fetchPage(orderFor(s));
      } catch (err) {
        // The default primary-key order can be rejected (e.g. a reserved
        // word); fall back to the database's natural order.
        if (!s && defaultOrder && err instanceof ApiError && err.status === 400) res = await fetchPage('');
        else throw err;
      }
      if (id !== seq.current) return;
      const page: Row[] = res?.resource || [];
      setRows((prev) => (append && prev ? [...prev, ...page] : page));
      setTotal(typeof res?.meta?.total === 'number' ? res.meta.total : null);
      setLastPageFull(page.length === PAGE_SIZE);
    } catch (err) {
      if (id !== seq.current) return;
      setError(errorMessage(err, t('schema.rowsLoadFailed')));
      if (!append) setRows([]);
    } finally {
      if (id === seq.current) setLoading(false);
    }
  }

  useEffect(() => {
    load(0, null, false);
  }, []);

  function toggleSort(col: string) {
    const next: Sort | null = !sort || sort.col !== col ? { col, dir: 'asc' } : sort.dir === 'asc' ? { col, dir: 'desc' } : null;
    setSort(next);
    load(0, next, false);
  }

  const columnNames = useMemo(() => {
    const names = [...(table.columns || [])].sort((a, b) => (a.position || 0) - (b.position || 0)).map((c) => c.name);
    const seen = new Set(names);
    for (const r of rows || []) {
      for (const k of Object.keys(r)) {
        if (!seen.has(k)) {
          seen.add(k);
          names.push(k);
        }
      }
    }
    return names;
  }, [table, rows]);

  const count = rows?.length || 0;
  const hasMore = total != null ? count < total : lastPageFull;
  const order = orderFor(sort);
  const curl = `curl -H "X-API-Key: $FAUCET_API_KEY" \\\n  ${shellQuote(`${endpoint}?limit=${PAGE_SIZE}${order ? `&order=${enc(order)}` : ''}`)}`;

  if (rows === null) {
    return (
      <div class="px-5 py-8 flex items-center gap-2 text-sm text-fg-muted" role="status">
        <Spinner size={14} /> {t('schema.loadingRows')}
      </div>
    );
  }

  return (
    <div>
      {error && (
        <div class="px-5 pt-4">
          <Notice tone="bad" title={t('schema.rowsLoadFailed')}>
            <p class="font-mono text-xs break-all">{error}</p>
            <p class="mt-1">{t('schema.rowsRetryHelp')}</p>
          </Notice>
        </div>
      )}

      {count === 0 && !error ? (
        <p class="px-5 py-6 text-sm text-fg-muted">
          {table.type === 'view' ? t('schema.viewNoRows') : t('schema.tableEmpty')}
        </p>
      ) : count > 0 ? (
        <div class="overflow-x-auto max-h-[60vh] overflow-y-auto">
          <table class="min-w-full text-sm">
            <thead class="sticky top-0 bg-panel z-[1]">
              <tr class="border-b border-line text-left">
                {columnNames.map((name) => {
                  const sortable = isSortable(name);
                  const active = sort?.col === name;
                  return (
                    <th
                      key={name}
                      scope="col"
                      aria-sort={active ? (sort!.dir === 'asc' ? 'ascending' : 'descending') : undefined}
                      class="px-3 first:pl-5 py-2 font-medium whitespace-nowrap"
                    >
                      {sortable ? (
                        <button
                          type="button"
                          onClick={() => toggleSort(name)}
                          title={t('schema.sortBy', { name })}
                          class={`inline-flex items-center gap-1 font-mono text-[12.5px] hover:text-fg ${active ? 'text-fg' : 'text-fg-muted'}`}
                        >
                          {name}
                          {active && <Icon name="chevronDown" size={12} class={sort!.dir === 'asc' ? 'rotate-180' : ''} />}
                        </button>
                      ) : (
                        <span class="font-mono text-[12.5px] text-fg-muted">{name}</span>
                      )}
                    </th>
                  );
                })}
              </tr>
            </thead>
            <tbody class="divide-y divide-line">
              {rows.map((row, i) => (
                <tr key={i} class="hover:bg-panel-2/50">
                  {columnNames.map((name) => (
                    <Cell key={name} value={row[name]} />
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}

      <div class="flex flex-wrap items-center gap-x-3 gap-y-2 px-5 py-3 border-t border-line">
        <span class="text-sm text-fg-muted" aria-live="polite">
          {total != null ? t('schema.showingCount', { count, total }) : t('schema.showingRows', { count })}
        </span>
        <span class="flex-1" />
        {hasMore && (
          <Button size="sm" loading={loading && count > 0} onClick={() => load(count, sort, true)}>
            {t('schema.loadMore', { count: PAGE_SIZE })}
          </Button>
        )}
        <IconButton icon="refresh" label={t('schema.reloadRows')} onClick={() => load(0, sort, false)} />
      </div>

      <div class="px-5 pb-5 pt-1">
        <p class="text-sm text-fg-muted mb-2">
          {t('schema.apiDataHelpBefore')} <span class="font-mono">FAUCET_API_KEY</span> {t('schema.apiDataHelpMiddle')} <a href="/api-keys" class="link">{t('navigation.apiKeys')}</a> {t('schema.apiDataHelpAfter')}
        </p>
        <CodeBlock title="curl" code={curl} />
      </div>
    </div>
  );
}

function Cell({ value }: { value: unknown }) {
  if (value === null || value === undefined) {
    return <td class="px-3 first:pl-5 py-1.5 font-mono text-[12.5px] text-fg-faint italic whitespace-nowrap">null</td>;
  }
  const text = typeof value === 'object' ? JSON.stringify(value) : String(value);
  const long = text.length > 40;
  return (
    <td class="px-3 first:pl-5 py-1.5 font-mono text-[12.5px] text-fg whitespace-nowrap">
      <span class="block max-w-[280px] truncate" title={long ? text : undefined}>{text}</span>
    </td>
  );
}
