import { useEffect, useState } from 'preact/hooks';
import { CodeBlock, CodeSample } from '../components/CodeBlock';
import { DbLogo } from '../components/DbLogo';
import { Button, ButtonLink, CopyButton, EmptyState, Field, Input, Notice, PageHeader, Panel, Skeleton, Tag, useId } from '../components/ui';
import { apiFetch, errorMessage } from '../hooks/useApi';
import { engineForDriver } from '../lib/drivers';
import { serverOrigin, shellQuote } from '../lib/format';
import { publicMCPEndpoint } from '../lib/mcp-endpoint';
import { useI18n } from '../i18n/provider';

/* Response of GET /api/v1/system/mcp (SystemHandler.MCPInfo). */
interface MCPTool {
  name: string;
  description: string;
  read_only: boolean;
}

interface MCPResource {
  uri: string;
  description: string;
}

interface MCPService {
  name: string;
  driver: string;
  read_only: boolean;
  raw_sql_allowed: boolean;
}

interface MCPTransport {
  type: string;
  description: string;
  command?: string;
  endpoint?: string;
}

interface MCPInfo {
  server_name: string;
  server_version: string;
  mcp_endpoint: string;
  transports: MCPTransport[];
  tools: MCPTool[];
  resources: MCPResource[];
  services: MCPService[];
}

const KEY_PLACEHOLDER = 'YOUR_API_KEY';

const localizedToolDescriptions: Record<string, string> = {
  faucet_search_knowledge: 'mcp.toolDescriptions.searchKnowledge',
  faucet_get_knowledge: 'mcp.toolDescriptions.getKnowledge',
  faucet_list_services: 'mcp.toolDescriptions.listServices',
  faucet_list_tables: 'mcp.toolDescriptions.listTables',
  faucet_search_schema: 'mcp.toolDescriptions.searchSchema',
  faucet_describe_table: 'mcp.toolDescriptions.describeTable',
  faucet_describe_tables: 'mcp.toolDescriptions.describeTables',
  faucet_query: 'mcp.toolDescriptions.query',
  faucet_insert: 'mcp.toolDescriptions.insert',
  faucet_update: 'mcp.toolDescriptions.update',
  faucet_delete: 'mcp.toolDescriptions.delete',
  faucet_raw_sql: 'mcp.toolDescriptions.rawSql',
};

const localizedResourceDescriptions: Record<string, string> = {
  'faucet://services': 'mcp.resourceDescriptions.services',
  'faucet://schema/{service}': 'mcp.resourceDescriptions.schema',
};

/** True when a URL points at this machine, so cloud services can't reach it. */
function isLocalUrl(url: string): boolean {
  try {
    const h = new URL(url).hostname;
    return h === 'localhost' || h === '127.0.0.1' || h === '::1' || h === '[::1]' || h.endsWith('.local');
  } catch {
    return false;
  }
}

function json(value: unknown): string {
  return JSON.stringify(value, null, 2);
}

/** Every client snippet, built from the endpoint and the key to show. */
function clientSamples(url: string, origin: string, key: string, t: (key: string) => string): CodeSample[] {
  const header = `X-API-Key: ${key}`;
  // mcp-remote refuses plain http to anything but localhost unless told otherwise.
  const remoteArgs = ['-y', 'mcp-remote', url, '--header', `X-API-Key:${key}`];
  if (url.startsWith('http://') && !isLocalUrl(url)) remoteArgs.push('--allow-http');
  const local = isLocalUrl(url);

  return [
    {
      label: 'Claude Code',
      note: (
        <>
          {t('mcp.claudeCodeHelpBefore')} <code class="code-chip">--scope user</code> {t('mcp.claudeCodeHelpMiddle')}{' '}
          <code class="code-chip">--scope project</code> {t('mcp.claudeCodeHelpAfter')} <code class="code-chip">.mcp.json</code>.
        </>
      ),
      code: `claude mcp add --transport http faucet ${url} \\\n  --header ${shellQuote(header)}`,
    },
    {
      label: 'Cursor',
      note: (
        <>
          {t('mcp.cursorHelpBefore')} <code class="code-chip">~/.cursor/mcp.json</code> {t('mcp.cursorHelpMiddle')} <code class="code-chip">.cursor/mcp.json</code> {t('mcp.cursorHelpAfter')}
        </>
      ),
      code: json({ mcpServers: { faucet: { url, headers: { 'X-API-Key': key } } } }),
    },
    {
      label: 'VS Code',
      note: (
        <>
          {t('mcp.vscodeHelpBefore')} <code class="code-chip">.vscode/mcp.json</code> {t('mcp.vscodeHelpAfter')}
        </>
      ),
      code: json({ servers: { faucet: { type: 'http', url, headers: { 'X-API-Key': key } } } }),
    },
    {
      label: 'Windsurf',
      note: (
        <>
          {t('mcp.windsurfHelpBefore')} <code class="code-chip">~/.codeium/windsurf/mcp_config.json</code>{t('mcp.windsurfHelpAfter')}
        </>
      ),
      code: json({ mcpServers: { faucet: { serverUrl: url, headers: { 'X-API-Key': key } } } }),
    },
    {
      label: 'Claude Desktop',
      note: (
        <>
          <p>
            {t('mcp.claudeDesktopHelpBefore')} <code class="code-chip">mcp-remote</code> {t('mcp.claudeDesktopHelpAfter')}
          </p>
          <ul class="mt-1.5 flex flex-col gap-0.5">
            <li>{t('mcp.macOS')}: <code class="code-chip">~/Library/Application Support/Claude/claude_desktop_config.json</code></li>
            <li>{t('mcp.windows')}: <code class="code-chip">%APPDATA%\Claude\claude_desktop_config.json</code></li>
          </ul>
          <p class="mt-1.5">{t('mcp.claudeDesktopRestart')}</p>
        </>
      ),
      code: json({ mcpServers: { faucet: { command: 'npx', args: remoteArgs } } }),
    },
    {
      label: t('mcp.sameMachineLabel'),
      note: (
        <>
          <p>
            {t('mcp.sameMachineBefore')} <code class="code-chip">faucet</code> {t('mcp.sameMachineMiddle')}{' '}
            <code class="code-chip">faucet mcp</code> {t('mcp.sameMachineAfter')} (<code class="code-chip">~/.faucet</code> {t('mcp.sameMachineDefault')} <code class="code-chip">"--data-dir", "/path"</code> {t('mcp.sameMachineArgs')}).
          </p>
          <p class="mt-1.5">
            {t('mcp.stdioWarningBefore')} <code class="code-chip">faucet</code> {t('mcp.stdioWarningAfter')} {' '}
            <code class="code-chip">claude mcp add faucet -- faucet mcp</code>
          </p>
        </>
      ),
      code: json({ mcpServers: { faucet: { command: 'faucet', args: ['mcp'] } } }),
    },
    {
      label: 'ChatGPT',
      note: (
        <>
          <p>
            {t('mcp.chatgptIntro')}
          </p>
          <ul class="mt-1.5 flex flex-col gap-1 list-disc pl-5">
            <li>
              {t('mcp.customGptBefore')} <code class="code-chip">{origin}/openapi.json</code>{t('mcp.customGptAfter')} <code class="code-chip">X-API-Key</code>.
            </li>
            <li>{t('mcp.developersHelpBefore')} <code class="code-chip">tools</code> {t('mcp.developersHelpAfter')}</li>
          </ul>
          {local ? (
            <p class="mt-1.5 text-warn">
              {t('mcp.localUrlWarning')}
            </p>
          ) : (
            <p class="mt-1.5">{t('mcp.publicUrlHelp')}</p>
          )}
        </>
      ),
      code: json({ type: 'mcp', server_label: 'faucet', server_url: url, headers: { 'X-API-Key': key }, require_approval: 'never' }),
    },
    {
      label: t('mcp.curlLabel'),
      note: t('mcp.curlTestHelp'),
      code:
        `curl -sS -X POST ${url} \\\n` +
        `  -H 'Content-Type: application/json' \\\n` +
        `  -H 'Accept: application/json, text/event-stream' \\\n` +
        `  -H ${shellQuote(header)} \\\n` +
        `  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"curl","version":"1.0"}}}'`,
    },
  ];
}

export function MCP() {
  const { t } = useI18n();
  const [info, setInfo] = useState<MCPInfo | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [apiKey, setApiKey] = useState('');
  const keyId = useId('mcp-key');

  useEffect(() => {
    load();
  }, []);

  async function load() {
    setLoading(true);
    try {
      setInfo(await apiFetch<MCPInfo>('/api/v1/system/mcp'));
      setError(null);
    } catch (err) {
      setError(errorMessage(err, t('mcp.loadFailed')));
    } finally {
      setLoading(false);
    }
  }

  const origin = serverOrigin();
  // This page is rendered in the browser that will use the endpoint. Its
  // origin is authoritative for the public scheme and host, even when a
  // reverse proxy does not forward trusted external request metadata.
  const url = publicMCPEndpoint(origin);
  const key = apiKey.trim() || KEY_PLACEHOLDER;
  const samples = clientSamples(url, origin, key, t);

  return (
    <div>
      <PageHeader
        title={t('mcp.title')}
        description={t('mcp.description')}
      />

      {error && (
        <div class="mb-6">
          <Notice tone="bad" title={t('mcp.toolsFailed')}>
            <p>{error}</p>
            <Button size="sm" class="mt-2" icon="refresh" onClick={load} loading={loading}>
              {t('common.tryAgain')}
            </Button>
          </Notice>
        </div>
      )}

      <div class="flex flex-col gap-6">
        <Panel title={t('mcp.endpoint')} description={t('mcp.endpointHelp')}>
          <div class="px-5 py-4 flex flex-col gap-4">
            <div class="flex flex-wrap items-center gap-2 rounded-[8px] border border-line bg-panel-2 pl-3 pr-1.5 py-1.5">
              <code class="flex-1 min-w-0 break-all text-[13px] text-fg">{url}</code>
              <CopyButton text={url} label={t('common.copyUrl')} variant="secondary" />
            </div>
            <div class="text-sm text-fg-muted flex flex-col gap-1.5 max-w-[72ch]">
              <p>
                {t('mcp.authHelpBefore')} <code class="code-chip">X-API-Key</code> {t('mcp.authHelpAfter')}
              </p>
              <p>
                {t('mcp.adminTokenWarningBefore')} (<code class="code-chip">Authorization: Bearer</code>) {t('mcp.adminTokenWarningAfter')}
              </p>
            </div>
          </div>
          <div class="px-5 py-4 border-t border-line">
            <Field
              label={t('mcp.apiKeyLabel')}
              htmlFor={keyId}
              optional
              hint={
                <>
                  {t('mcp.apiKeyHintBefore')} <a href="/api-keys" class="link">{t('mcp.createKeyLink')}</a>.
                </>
              }
            >
              <Input
                id={keyId}
                mono
                value={apiKey}
                onValue={setApiKey}
                placeholder={KEY_PLACEHOLDER}
                autoComplete="off"
                spellcheck={false}
                class="max-w-md"
              />
            </Field>
          </div>
        </Panel>

        <Panel title={t('mcp.connectClient')} description={t('mcp.connectClientHelp')} bodyClass="p-4">
          <CodeBlock samples={samples} />
        </Panel>

        <div class="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,420px)] items-start">
          <Panel
            class="min-w-0"
            title={t('mcp.tools')}
            description={t('mcp.toolsHelp')}
          >
            {loading && !info ? (
              <RowsSkeleton rows={4} />
            ) : (
              <ul class="divide-y divide-line">
                {(info?.tools || []).map((tool) => (
                  <li key={tool.name} class="flex flex-wrap items-start gap-x-3 gap-y-1 px-5 py-3">
                    <div class="min-w-0 flex-1 basis-56">
                      <p class="font-mono text-[13px] text-fg break-all">{tool.name}</p>
                      <p class="text-sm text-fg-muted mt-0.5">{localizedToolDescriptions[tool.name] ? t(localizedToolDescriptions[tool.name]) : tool.description}</p>
                    </div>
                    {tool.read_only ? <Tag>{t('mcp.read')}</Tag> : <Tag tone="warn">{t('mcp.writesData')}</Tag>}
                  </li>
                ))}
              </ul>
            )}
          </Panel>

          <div class="flex flex-col gap-6 min-w-0">
            <Panel
              title={t('mcp.databasesExposed')}
              description={t('mcp.databasesHelp')}
              actions={info && info.services.length > 0 ? <ButtonLink size="sm" variant="ghost" href="/services">{t('common.change')}</ButtonLink> : undefined}
            >
              {loading && !info ? (
                <RowsSkeleton rows={2} />
              ) : !info || info.services.length === 0 ? (
                <EmptyState
                  icon="database"
                  title={t('mcp.noDatabases')}
                  action={<ButtonLink variant="primary" icon="plus" href="/services?add=1">{t('services.addDatabase')}</ButtonLink>}
                >
                  {t('mcp.noDatabasesHelp')}
                </EmptyState>
              ) : (
                <ul class="divide-y divide-line">
                  {info.services.map((s) => (
                    <li key={s.name} class="flex items-center gap-3 px-5 py-3">
                      <DbLogo driver={s.driver} size={28} />
                      <div class="min-w-0 flex-1">
                        <p class="font-mono text-[13px] font-medium text-fg truncate">{s.name}</p>
                        <p class="text-xs text-fg-muted">
                          {engineForDriver(s.driver).label}, {t('mcp.rawSql')} {s.raw_sql_allowed ? t('common.on') : t('common.off')}
                        </p>
                      </div>
                      {s.read_only ? <Tag>{t('database.readOnly')}</Tag> : <Tag tone="brand">{t('mcp.readWrite')}</Tag>}
                    </li>
                  ))}
                </ul>
              )}
            </Panel>

            <Panel title={t('mcp.resources')} description={t('mcp.resourcesHelp')}>
              {loading && !info ? (
                <RowsSkeleton rows={2} />
              ) : (
                <ul class="divide-y divide-line">
                  {(info?.resources || []).map((r) => (
                    <li key={r.uri} class="px-5 py-3">
                      <p class="font-mono text-[13px] text-fg break-all">{r.uri}</p>
                      <p class="text-sm text-fg-muted mt-0.5">{localizedResourceDescriptions[r.uri] ? t(localizedResourceDescriptions[r.uri]) : r.description}</p>
                    </li>
                  ))}
                </ul>
              )}
            </Panel>

            {info?.server_version && (
              <p class="text-xs text-fg-faint px-1">
                {info.server_name}, {t('mcp.version')} <span class="font-mono">{info.server_version}</span>
              </p>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}

function RowsSkeleton({ rows }: { rows: number }) {
  return (
    <div class="divide-y divide-line">
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} class="px-5 py-3.5 flex flex-col gap-2">
          <Skeleton class="h-3.5 w-40" />
          <Skeleton class="h-3 w-64 max-w-full" />
        </div>
      ))}
    </div>
  );
}
