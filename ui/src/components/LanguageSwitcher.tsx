import { useI18n } from '../i18n/provider';

export function LanguageSwitcher({ compact = false }: { compact?: boolean }) {
  const { choice, setChoice, t } = useI18n();
  return (
    <label class={compact ? 'inline-flex items-center gap-2' : 'flex items-center justify-between gap-3'}>
      <span class={compact ? 'sr-only' : 'text-xs text-fg-muted'}>{t('common.language')}</span>
      <select
        aria-label={t('common.language')}
        value={choice}
        onChange={(event) => setChoice((event.currentTarget as HTMLSelectElement).value as typeof choice)}
        class="h-8 rounded-[6px] border border-line bg-panel px-2 text-xs text-fg focus:outline-none focus:ring-2 focus:ring-accent"
      >
        <option value="system">{t('common.followSystem')}</option>
        <option value="zh-CN">简体中文</option>
        <option value="en-US">English</option>
      </select>
    </label>
  );
}
