import { useEffect, useState } from 'preact/hooks';
import { DatabaseDrawer } from '../components/DatabaseDrawer';
import { EnginePicker, ServiceRecord } from '../components/ConnectionForm';
import { DbLogo } from '../components/DbLogo';
import { Icon } from '../components/Icon';
import { confirm, toast } from '../components/Overlay';
import { Button, ButtonLink, CopyButton, EmptyState, PageHeader, Panel, Skeleton, StatusDot, Tag } from '../components/ui';
import { apiFetch, errorMessage } from '../hooks/useApi';
import { EngineId, describeConnection, engineForDriver } from '../lib/drivers';
import { serverOrigin } from '../lib/format';
import { serviceHealth, useHealth } from '../lib/server';
import { useI18n } from '../i18n/provider';

function connectionDiagnostic(message: string, t: ReturnType<typeof useI18n>['t']): string {
  const savedWarning = 'Service saved but connection failed. Check the connection settings and try again.';
  const updatedWarningPrefix = 'Service updated but reconnection failed: ';
  if (message === savedWarning) return t('services.connectionWarningSaved');
  if (message.startsWith(updatedWarningPrefix)) {
    return t('services.connectionWarningUpdated', { details: message.slice(updatedWarningPrefix.length) });
  }
  return t('services.connectionDiagnostic', { details: message });
}

export function Services() {
  const { t } = useI18n();
  const [services, setServices] = useState<ServiceRecord[] | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [drawer, setDrawer] = useState<{ open: boolean; editing?: ServiceRecord | null; engine?: EngineId }>({ open: false });
  const [testing, setTesting] = useState<string | null>(null);
  const [rowResult, setRowResult] = useState<Record<string, { ok: boolean; message: string }>>({});
  const [flash, setFlash] = useState<string | null>(null);
  const { checks, refresh: refreshHealth } = useHealth(15_000);

  useEffect(() => {
    load();
    // Deep link from the overview: /services?add=1 opens the drawer.
    if (new URLSearchParams(window.location.search).get('add')) {
      setDrawer({ open: true });
      window.history.replaceState(null, '', '/services');
    }
  }, []);

  async function load() {
    try {
      const res = await apiFetch('/api/v1/system/service');
      setServices(res.resource || []);
      setLoadError(null);
    } catch (err) {
      setLoadError(errorMessage(err));
      setServices([]);
    }
  }

  function setResult(name: string, result?: { ok: boolean; message: string }) {
    setRowResult((r) => {
      const { [name]: _, ...rest } = r;
      return result ? { ...rest, [name]: result } : rest;
    });
  }

  async function test(name: string) {
    setTesting(name);
    try {
      const res = await apiFetch(`/api/v1/system/service/${encodeURIComponent(name)}/test`);
      setResult(name, {
        ok: true,
        message: res.message && res.message !== 'Connection successful' ? connectionDiagnostic(res.message, t) : t('services.testSucceeded'),
      });
      load();
      refreshHealth();
    } catch (err) {
      setResult(name, { ok: false, message: errorMessage(err, t('database.connectionStatus.error')) });
    } finally {
      setTesting(null);
    }
  }

  /** Close the service's connection pool and open a fresh one. */
  async function reconnect(name: string) {
    setTesting(name);
    try {
      await apiFetch(`/api/v1/system/service/${encodeURIComponent(name)}/reconnect`, { method: 'POST' });
      const message = t('services.reconnected', { name });
      setResult(name, { ok: true, message });
      toast(message);
    } catch (err) {
      setResult(name, { ok: false, message: errorMessage(err, t('services.reconnectFailed')) });
    } finally {
      setTesting(null);
      load();
      refreshHealth();
    }
  }

  async function remove(svc: ServiceRecord) {
    const ok = await confirm({
      title: t('services.removeConfirmTitle', { name: svc.name }),
      body: (
        <>
          {t('services.removeConfirmBefore')} <span class="font-mono text-fg">/api/v1/{svc.name}</span> {t('services.removeConfirmAfter')}
        </>
      ),
      confirmLabel: t('services.removeDatabase'),
      danger: true,
    });
    if (!ok) return;
    try {
      await apiFetch(`/api/v1/system/service/${encodeURIComponent(svc.name)}`, { method: 'DELETE' });
      toast(t('services.removed', { name: svc.name }));
      load();
    } catch (err) {
      toast(errorMessage(err, t('services.removeFailed')), 'bad');
    }
  }

  async function setActive(svc: ServiceRecord, active: boolean) {
    try {
      const res = await apiFetch(`/api/v1/system/service/${encodeURIComponent(svc.name)}`, {
        method: 'PUT',
        body: { is_active: active },
      });
      if (active && res.connection_warning) {
        setResult(svc.name, { ok: false, message: connectionDiagnostic(res.connection_warning, t) });
        toast(t('services.resumeFailedToConnect', { name: svc.name }), 'bad');
      } else {
        setResult(svc.name);
        toast(t(active ? 'services.resumed' : 'services.paused', { name: svc.name }));
      }
      load();
      refreshHealth();
    } catch (err) {
      toast(errorMessage(err), 'bad');
    }
  }

  function onSaved(svc: ServiceRecord, warning?: string) {
    const wasEditing = !!drawer.editing;
    setDrawer({ open: false });
    setFlash(svc.name);
    setRowResult((r) => {
      const { [svc.name]: _, ...rest } = r;
      return warning ? { ...rest, [svc.name]: { ok: false, message: connectionDiagnostic(warning, t) } } : rest;
    });
    if (warning) toast(t('services.savedNotConnected', { name: svc.name }), 'bad');
    else toast(t(wasEditing ? 'services.savedChanges' : 'services.added', { name: svc.name }));
    load();
    refreshHealth();
  }

  function status(svc: ServiceRecord) {
    const check = checks[svc.name];
    const health = serviceHealth(svc, check);
    const labelKey =
      health.status === 'idle'
        ? 'services.status.paused'
        : health.status === 'ok'
          ? 'services.status.connected'
          : health.status === 'bad' && (svc.status === 'error' || check === 'error: not connected')
            ? 'services.status.notConnected'
            : health.status === 'bad'
              ? 'services.status.unreachable'
              : 'services.status.notConnected';
    return <StatusDot status={health.status} label={t(labelKey)} />;
  }

  const addButton = (
    <Button variant="primary" icon="plus" onClick={() => setDrawer({ open: true })}>
      {t('services.addDatabase')}
    </Button>
  );

  return (
    <div>
      <PageHeader
        title={t('navigation.services')}
        description={t('services.description')}
        actions={services ? addButton : undefined}
      />

      {loadError && <p class="mb-4 text-sm text-bad">{t('services.loadFailed')}: {loadError}</p>}

      {services === null ? (
        <Panel bodyClass="divide-y divide-line">
          {[0, 1].map((i) => (
            <div key={i} class="flex items-center gap-4 px-5 py-4">
              <Skeleton class="w-9 h-9 rounded-[8px]" />
              <div class="flex-1 flex flex-col gap-2">
                <Skeleton class="h-4 w-40" />
                <Skeleton class="h-3 w-64" />
              </div>
            </div>
          ))}
        </Panel>
      ) : services.length === 0 ? (
        <Panel>
          <EmptyState icon="database" title={t('services.emptyTitle')}>
            {t('services.emptyDescription')}
          </EmptyState>
          <div class="px-6 pb-8 sm:px-10 -mt-2">
            <EnginePicker value={'' as EngineId} onChange={(engine) => setDrawer({ open: true, engine })} />
          </div>
        </Panel>
      ) : (
        <Panel bodyClass="divide-y divide-line">
          {services.map((svc) => {
            const engine = engineForDriver(svc.driver);
            const where = describeConnection(svc.driver, svc.connection);
            const endpoint = `${serverOrigin()}/api/v1/${svc.name}`;
            const result =
              rowResult[svc.name] ||
              (svc.is_active && svc.status === 'error' && svc.connection_error ? { ok: false, message: connectionDiagnostic(svc.connection_error, t) } : undefined);
            const unhealthy = svc.is_active && serviceHealth(svc, checks[svc.name]).status === 'bad';
            return (
              <div key={svc.name} class={`px-5 py-4 ${flash === svc.name ? 'anim-flash' : ''}`}>
                <div class="flex flex-wrap items-start gap-x-4 gap-y-3">
                  <DbLogo driver={svc.driver} size={36} />
                  <div class="min-w-0 flex-1 basis-60">
                    <div class="flex flex-wrap items-center gap-x-2.5 gap-y-1">
                      <h2 class="text-base font-semibold text-fg font-mono">{svc.name}</h2>
                      {status(svc)}
                      {svc.read_only && <Tag>{t('database.readOnly')}</Tag>}
                      {svc.raw_sql_allowed && <Tag tone="warn">{t('services.rawSqlOn')}</Tag>}
                    </div>
                    <p class="text-sm text-fg-muted mt-0.5 truncate">
                      {engine.label}
                      {where && <><span>{t('services.locationPrefix')}</span> <span class="font-mono">{where}</span></>}
                    </p>
                    {svc.description && <p class="text-sm text-fg-muted mt-1 whitespace-pre-wrap break-words">{svc.description}</p>}
                    <div class="flex items-center gap-1 mt-2 -ml-0.5">
                      <code class="text-[12.5px] text-fg-muted truncate">{endpoint}</code>
                      <CopyButton text={endpoint} label={t('services.copyUrl')} />
                    </div>
                  </div>
                  <div class="flex flex-wrap items-center gap-1.5">
                    <ButtonLink size="sm" variant="secondary" icon="table" href={`/schema?service=${encodeURIComponent(svc.name)}`}>{t('services.browse')}</ButtonLink>
                    <ButtonLink size="sm" variant="secondary" icon="terminal" href={`/api-explorer?service=${encodeURIComponent(svc.name)}`}>{t('services.tryApi')}</ButtonLink>
                    {!svc.is_active ? (
                      <Button size="sm" variant="secondary" icon="play" onClick={() => setActive(svc, true)}>{t('services.resume')}</Button>
                    ) : unhealthy ? (
                      <Button size="sm" variant="secondary" icon="refresh" loading={testing === svc.name} onClick={() => reconnect(svc.name)}>{t('services.reconnect')}</Button>
                    ) : (
                      <Button size="sm" variant="ghost" icon="bolt" loading={testing === svc.name} onClick={() => test(svc.name)}>{t('services.test')}</Button>
                    )}
                    <Button size="sm" variant="ghost" icon="pencil" onClick={() => setDrawer({ open: true, editing: svc })}>{t('common.edit')}</Button>
                    <RowMenu
                      items={[
                        ...(svc.is_active
                          ? [
                              unhealthy
                                ? { labelKey: 'services.test', onClick: () => test(svc.name) }
                                : { labelKey: 'services.reconnect', onClick: () => reconnect(svc.name) },
                              { labelKey: 'services.pauseApi', onClick: () => setActive(svc, false) },
                            ]
                          : [
                              { labelKey: 'services.test', onClick: () => test(svc.name) },
                              { labelKey: 'services.resumeApi', onClick: () => setActive(svc, true) },
                            ]),
                        { labelKey: 'common.remove', danger: true, onClick: () => remove(svc) },
                      ]}
                    />
                  </div>
                </div>
                {result && (
                  <p class={`mt-3 ml-[52px] text-sm ${result.ok ? 'text-ok' : 'text-bad'} break-words`} role="status">
                    <Icon name={result.ok ? 'check' : 'alert'} size={14} class="inline -mt-0.5 mr-1.5" />
                    {result.message}
                  </p>
                )}
              </div>
            );
          })}
        </Panel>
      )}

      <DatabaseDrawer
        open={drawer.open}
        editing={drawer.editing}
        initialEngine={drawer.engine}
        onClose={() => setDrawer({ open: false })}
        onSaved={onSaved}
      />
    </div>
  );
}

/** Small overflow menu for less common row actions. */
function RowMenu({ items }: { items: { labelKey: string; onClick: () => void; danger?: boolean }[] }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  useEffect(() => {
    if (!open) return;
    const close = () => setOpen(false);
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false);
    window.addEventListener('click', close);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('click', close);
      window.removeEventListener('keydown', onKey);
    };
  }, [open]);
  return (
    <div class="relative">
      <button
        type="button"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={t('services.moreActions')}
        title={t('services.moreActions')}
        onClick={(e) => {
          e.stopPropagation();
          setOpen(!open);
        }}
        class="inline-flex items-center justify-center w-7 h-7 rounded-[6px] text-fg-muted hover:text-fg hover:bg-panel-2"
      >
        <svg width="16" height="16" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
          <circle cx="5" cy="12" r="1.6" />
          <circle cx="12" cy="12" r="1.6" />
          <circle cx="19" cy="12" r="1.6" />
        </svg>
      </button>
      {open && (
        <div role="menu" class="absolute right-0 top-8 z-20 min-w-[160px] py-1 rounded-[8px] bg-panel shadow-[var(--shadow-float)] anim-pop">
          {items.map((it) => (
            <button
              key={it.labelKey}
              type="button"
              role="menuitem"
              onClick={() => {
                setOpen(false);
                it.onClick();
              }}
              class={`w-full text-left px-3 h-8 text-sm hover:bg-panel-2 ${it.danger ? 'text-bad' : 'text-fg'}`}
            >
              {t(it.labelKey)}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
