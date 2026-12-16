import { useState } from 'preact/hooks';
import { Icon, IconName } from './Icon';
import { DOCS_URL, GITHUB_URL, useHealth, useServerInfo } from '../lib/server';
import { ThemeChoice, getTheme, setTheme } from '../lib/theme';
import { LanguageSwitcher } from './LanguageSwitcher';
import { useI18n } from '../i18n/provider';

interface NavItem {
  path: string;
  labelKey: string;
  icon: IconName;
}

const NAV: { heading?: string; items: NavItem[] }[] = [
  { items: [{ path: '/', labelKey: 'navigation.overview', icon: 'home' }] },
  {
    heading: 'navigation.data',
    items: [
      { path: '/services', labelKey: 'navigation.services', icon: 'database' },
      { path: '/schema', labelKey: 'navigation.schema', icon: 'table' },
      { path: '/business-knowledge', labelKey: 'navigation.knowledge', icon: 'book' },
      { path: '/api-explorer', labelKey: 'navigation.apiExplorer', icon: 'terminal' },
    ],
  },
  {
    heading: 'navigation.access',
    items: [
      { path: '/roles', labelKey: 'navigation.roles', icon: 'shield' },
      { path: '/api-keys', labelKey: 'navigation.apiKeys', icon: 'key' },
    ],
  },
  {
    heading: 'navigation.integrations',
    items: [{ path: '/mcp-config', labelKey: 'navigation.mcp', icon: 'sparkle' }],
  },
];

const THEME_NEXT: Record<ThemeChoice, ThemeChoice> = { system: 'dark', dark: 'light', light: 'system' };
const THEME_ICON: Record<ThemeChoice, IconName> = { system: 'monitor', dark: 'moon', light: 'sun' };
const THEME_LABEL: Record<ThemeChoice, string> = { system: 'settings.themeSystem', dark: 'settings.themeDark', light: 'settings.themeLight' };

function isActive(current: string, path: string) {
  const p = current.split('?')[0];
  return path === '/' ? p === '/' : p === path || p.startsWith(path + '/');
}

export function Sidebar({ currentPath, isOpen, onClose, onLogout }: {
  currentPath: string; isOpen: boolean; onClose: () => void; onLogout: () => void;
}) {
  const info = useServerInfo();
  const { health, checks } = useHealth();
  const { t } = useI18n();
  const [theme, setThemeState] = useState<ThemeChoice>(getTheme());
  const email = localStorage.getItem('faucet_admin_email');

  const down = Object.entries(checks).filter(([, v]) => v !== 'ok').map(([k]) => k);
  const healthText = health === 'down' ? t('navigation.serverUnreachable')
    : health === 'degraded' ? t('navigation.databasesUnreachable', { count: down.length })
      : health === 'ok' ? t('navigation.allSystemsNormal')
        : t('common.loading');
  const healthColor = health === 'ok' ? 'bg-ok' : health === 'unknown' ? 'bg-fg-faint' : health === 'degraded' ? 'bg-warn' : 'bg-bad';

  return (
    <aside
      class={`fixed lg:sticky top-0 inset-y-0 left-0 z-40 w-[240px] h-screen shrink-0 flex flex-col bg-panel border-r border-line
        transition-transform duration-200 ease-out ${isOpen ? 'translate-x-0' : '-translate-x-full lg:translate-x-0'}`}
      aria-label={t('navigation.main')}
    >
      <div class="flex items-center gap-2.5 px-4 h-14 shrink-0">
        <img src="/faucet-icon.svg" alt="" width="24" height="24" />
        <span class="text-lg font-semibold tracking-[-0.01em] text-fg">Faucet</span>
        <button type="button" onClick={onClose} class="ml-auto lg:hidden p-1.5 rounded text-fg-muted hover:text-fg" aria-label={t('navigation.closeMenu')}>
          <Icon name="x" size={18} />
        </button>
      </div>

      <nav class="flex-1 overflow-y-auto px-2.5 pb-4">
        {NAV.map((group, gi) => (
          <div key={gi} class={gi > 0 ? 'mt-5' : 'mt-1'}>
            {group.heading && <p class="px-2.5 mb-1 text-xs font-medium text-fg-faint">{t(group.heading)}</p>}
            <ul class="flex flex-col gap-0.5">
              {group.items.map((item) => {
                const active = isActive(currentPath, item.path);
                return (
                  <li key={item.path}>
                    <a
                      href={item.path}
                      aria-current={active ? 'page' : undefined}
                      class={`flex items-center gap-2.5 h-8 px-2.5 rounded-[6px] text-[13.5px] transition-colors ${
                        active ? 'bg-brand/10 text-fg font-medium' : 'text-fg-muted hover:text-fg hover:bg-panel-2'
                      }`}
                    >
                      <Icon name={item.icon} size={16} class={active ? 'text-brand-fg' : ''} />
                      {t(item.labelKey)}
                    </a>
                  </li>
                );
              })}
            </ul>
          </div>
        ))}
      </nav>

      <div class="border-t border-line px-2.5 py-2.5 flex flex-col gap-0.5">
        <a href="/services" class="flex items-center gap-2.5 h-8 px-2.5 rounded-[6px] text-sm text-fg-muted hover:text-fg hover:bg-panel-2" title={down.length ? t('navigation.unreachableServices', { services: down.join(', ') }) : undefined}>
          <span class={`w-2 h-2 rounded-full ${healthColor}`} aria-hidden="true" />
          <span class="truncate">{healthText}</span>
        </a>
        <a href="/settings" aria-current={isActive(currentPath, '/settings') ? 'page' : undefined}
          class={`flex items-center gap-2.5 h-8 px-2.5 rounded-[6px] text-sm ${isActive(currentPath, '/settings') ? 'bg-brand/10 text-fg font-medium' : 'text-fg-muted hover:text-fg hover:bg-panel-2'}`}>
          <Icon name="settings" size={16} />
          {t('navigation.settings')}
        </a>
        <a href={DOCS_URL} target="_blank" rel="noopener noreferrer" class="flex items-center gap-2.5 h-8 px-2.5 rounded-[6px] text-sm text-fg-muted hover:text-fg hover:bg-panel-2">
          <Icon name="book" size={16} />
          {t('navigation.documentation')}
          <Icon name="external" size={12} class="ml-auto opacity-60" />
        </a>
        <div class="flex items-center gap-1 mt-1.5 pt-2.5 border-t border-line px-1">
          <div class="min-w-0 flex-1 px-1.5">
            <p class="text-xs text-fg truncate" title={email || undefined}>{email || t('navigation.admin')}</p>
            <a href={`${GITHUB_URL}/releases`} target="_blank" rel="noopener noreferrer" class="text-xs text-fg-faint hover:text-fg-muted font-mono">
              {info?.version || ''}
            </a>
          </div>
          <a href={GITHUB_URL} target="_blank" rel="noopener noreferrer" class="inline-flex items-center justify-center w-8 h-8 rounded-[6px] text-fg-muted hover:text-fg hover:bg-panel-2" title={t('navigation.faucetGitHub')} aria-label={t('navigation.faucetGitHub')}>
            <Icon name="github" size={16} />
          </a>
          <button
            type="button"
            class="inline-flex items-center justify-center w-8 h-8 rounded-[6px] text-fg-muted hover:text-fg hover:bg-panel-2"
            title={t(THEME_LABEL[theme])}
            aria-label={t(THEME_LABEL[theme])}
            onClick={() => {
              const next = THEME_NEXT[theme];
              setTheme(next);
              setThemeState(next);
            }}
          >
            <Icon name={THEME_ICON[theme]} size={16} />
          </button>
          <button type="button" onClick={onLogout} class="inline-flex items-center justify-center w-8 h-8 rounded-[6px] text-fg-muted hover:text-fg hover:bg-panel-2" title={t('navigation.signOut')} aria-label={t('navigation.signOut')}>
            <Icon name="logout" size={16} />
          </button>
        </div>
        <div class="mt-1 px-1.5"><LanguageSwitcher /></div>
      </div>
    </aside>
  );
}
