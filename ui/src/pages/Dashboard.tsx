import { useEffect, useState } from 'preact/hooks';
import { ServiceRecord } from '../components/ConnectionForm';
import { CodeBlock } from '../components/CodeBlock';
import { DbLogo } from '../components/DbLogo';
import { Icon } from '../components/Icon';
import { ButtonLink, CopyButton, PageHeader, Panel, Skeleton, StatusDot } from '../components/ui';
import { apiFetch } from '../hooks/useApi';
import { describeConnection, engineForDriver } from '../lib/drivers';
import { serverOrigin } from '../lib/format';
import { serviceHealth, useHealth } from '../lib/server';
import { useI18n } from '../i18n/provider';

interface Counts {
  services: ServiceRecord[];
  roles: number;
  keys: { last_used?: string | null }[];
}

export function Dashboard() {
  const { t } = useI18n();
  const [data, setData] = useState<Counts | null>(null);
  const { checks } = useHealth(15_000);

  useEffect(() => {
    (async () => {
      const [s, r, k] = await Promise.allSettled([
        apiFetch('/api/v1/system/service'),
        apiFetch('/api/v1/system/role'),
        apiFetch('/api/v1/system/api-key'),
      ]);
      setData({
        services: s.status === 'fulfilled' ? s.value.resource || [] : [],
        roles: r.status === 'fulfilled' ? (r.value.resource || []).length : 0,
        keys: k.status === 'fulfilled' ? k.value.resource || [] : [],
      });
    })();
  }, []);

  const origin = serverOrigin();
  const first = data?.services[0];

  const steps = data
    ? [
        {
          done: data.services.length > 0,
          titleKey: 'dashboard.steps.connectTitle',
          bodyKey: 'dashboard.steps.connectBody',
          action: <ButtonLink size="sm" variant="primary" href="/services?add=1" icon="plus">{t('dashboard.steps.addDatabase')}</ButtonLink>,
        },
        {
          done: data.roles > 0,
          titleKey: 'dashboard.steps.roleTitle',
          bodyKey: 'dashboard.steps.roleBody',
          action: <ButtonLink size="sm" href="/roles">{t('dashboard.steps.createRole')}</ButtonLink>,
        },
        {
          done: data.keys.length > 0,
          titleKey: 'dashboard.steps.keyTitle',
          bodyKey: 'dashboard.steps.keyBody',
          action: <ButtonLink size="sm" href="/api-keys">{t('dashboard.steps.createKey')}</ButtonLink>,
        },
        {
          done: data.keys.some((k) => !!k.last_used),
          titleKey: 'dashboard.steps.requestTitle',
          bodyKey: 'dashboard.steps.requestBody',
          action: (
            <div class="flex flex-wrap gap-1.5">
              <ButtonLink size="sm" href={first ? `/api-explorer?service=${encodeURIComponent(first.name)}` : '/api-explorer'}>{t('dashboard.steps.openApi')}</ButtonLink>
              <ButtonLink size="sm" variant="ghost" href="/mcp-config">{t('dashboard.steps.connectAgent')}</ButtonLink>
            </div>
          ),
        },
      ]
    : [];
  const doneCount = steps.filter((s) => s.done).length;
  const nextIdx = steps.findIndex((s) => !s.done);

  return (
    <div>
      <PageHeader title={t('navigation.overview')} description={t('dashboard.description')} />

      {data === null ? (
        <div class="flex flex-col gap-3">
          <Skeleton class="h-40 w-full rounded-[10px]" />
          <Skeleton class="h-28 w-full rounded-[10px]" />
        </div>
      ) : (
        <div class="flex flex-col gap-6">
          {nextIdx !== -1 && (
            <Panel title={t('dashboard.getStarted')} description={t('dashboard.progress', { done: doneCount, total: steps.length })}>
              <ol class="divide-y divide-line">
                {steps.map((s, i) => {
                  const isNext = i === nextIdx;
                  return (
                    <li key={s.titleKey} class={`flex flex-wrap items-start gap-x-4 gap-y-2 px-5 py-4 ${s.done ? '' : isNext ? '' : 'opacity-70'}`}>
                      <span
                        class={`mt-0.5 inline-flex items-center justify-center w-6 h-6 rounded-full text-xs font-semibold shrink-0 ${
                          s.done ? 'bg-ok/15 text-ok' : isNext ? 'bg-brand text-white' : 'border border-line-strong text-fg-faint'
                        }`}
                        aria-label={s.done ? t('dashboard.done') : t('dashboard.stepNumber', { count: i + 1 })}
                      >
                        {s.done ? <Icon name="check" size={13} /> : i + 1}
                      </span>
                      <div class="flex-1 min-w-[220px]">
                        <p class={`text-base font-medium ${s.done ? 'text-fg-muted line-through decoration-fg-faint' : 'text-fg'}`}>{t(s.titleKey)}</p>
                        {!s.done && <p class="text-sm text-fg-muted mt-0.5">{t(s.bodyKey)}</p>}
                      </div>
                      {!s.done && isNext && <div class="shrink-0">{s.action}</div>}
                    </li>
                  );
                })}
              </ol>
            </Panel>
          )}

          <div class="grid gap-6 lg:grid-cols-[1fr_360px] items-start">
            <Panel
              class="min-w-0"
              title={t('navigation.services')}
              actions={data.services.length > 0 ? <ButtonLink size="sm" variant="ghost" href="/services">{t('common.manage')}</ButtonLink> : undefined}
            >
              {data.services.length === 0 ? (
                <p class="px-5 py-6 text-sm text-fg-muted">
                  {t('dashboard.emptyBefore')} <a href="/services?add=1" class="link">{t('services.addDatabase')}</a> {t('dashboard.emptyAfter')}
                </p>
              ) : (
                <ul class="divide-y divide-line">
                  {data.services.map((svc) => {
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
                    return (
                      <li key={svc.name} class="flex items-center gap-3 px-5 py-3">
                        <DbLogo driver={svc.driver} size={28} />
                        <div class="min-w-0 flex-1">
                          <a href={`/schema?service=${encodeURIComponent(svc.name)}`} class="text-sm font-medium font-mono text-fg hover:underline">{svc.name}</a>
                          <p class="text-xs text-fg-muted truncate">
                            {engineForDriver(svc.driver).label}
                            {describeConnection(svc.driver, svc.connection) && ` · ${describeConnection(svc.driver, svc.connection)}`}
                          </p>
                        </div>
                        <StatusDot status={health.status} label={t(labelKey)} />
                      </li>
                    );
                  })}
                </ul>
              )}
            </Panel>

            <Panel class="min-w-0" title={t('dashboard.endpoints')} description={t('dashboard.endpointsHelp')}>
              <dl class="divide-y divide-line">
                {[
                  { label: t('dashboard.restApi'), value: `${origin}/api/v1/${first?.name || '{database}'}` },
                  { label: t('dashboard.mcpServer'), value: `${origin}/mcp` },
                  { label: t('dashboard.openapiSpec'), value: `${origin}/openapi.json` },
                ].map((e) => (
                  <div key={e.label} class="px-5 py-3">
                    <dt class="text-xs text-fg-muted">{e.label}</dt>
                    <dd class="flex items-center gap-1 mt-0.5">
                      <code class="flex-1 min-w-0 truncate text-[12.5px] text-fg" title={e.value}>{e.value}</code>
                      <CopyButton text={e.value} />
                    </dd>
                  </div>
                ))}
              </dl>
            </Panel>
          </div>

          {first && (
            <Panel title={t('dashboard.terminalTitle')} description={t('dashboard.terminalHelp', { name: first.name })} bodyClass="p-4">
              <CodeBlock
                samples={[
                  { label: 'curl', code: `curl ${origin}/api/v1/${first.name}/_table \\\n  -H "X-API-Key: YOUR_API_KEY"` },
                  {
                    label: 'JavaScript',
                    code: `const res = await fetch("${origin}/api/v1/${first.name}/_table", {\n  headers: { "X-API-Key": process.env.FAUCET_API_KEY },\n});\nconsole.log(await res.json());`,
                  },
                  {
                    label: 'Python',
                    code: `import os, requests\n\nres = requests.get(\n    "${origin}/api/v1/${first.name}/_table",\n    headers={"X-API-Key": os.environ["FAUCET_API_KEY"]},\n)\nprint(res.json())`,
                  },
                ]}
              />
            </Panel>
          )}
        </div>
      )}
    </div>
  );
}
