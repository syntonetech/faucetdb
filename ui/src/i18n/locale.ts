export type LocaleChoice = 'system' | 'zh-CN' | 'en-US';
export type SupportedLocale = Exclude<LocaleChoice, 'system'>;

export const LOCALE_STORAGE_KEY = 'faucet_locale';

export function matchBrowserLocale(languages: readonly string[]): SupportedLocale {
  for (const language of languages) {
    const normalized = language.replace(/_/g, '-').toLowerCase();
    const parts = normalized.split('-');
    const isSimplifiedChinese = parts[0] === 'zh' &&
      (parts.length === 1 || parts.includes('hans') || parts.includes('cn') || parts.includes('sg')) &&
      !parts.includes('hant');
    if (isSimplifiedChinese) return 'zh-CN';
    if (parts[0] === 'en') return 'en-US';
  }
  return 'en-US';
}

export function readLocaleChoice(storage: Pick<Storage, 'getItem'> | null, languages: readonly string[]): LocaleChoice {
  try {
    const stored = storage?.getItem(LOCALE_STORAGE_KEY);
    if (stored === 'zh-CN' || stored === 'en-US' || stored === 'system') return stored;
  } catch {
    // Storage may be disabled; use browser language for this page view.
  }
  return 'system';
}

export function resolveLocale(choice: LocaleChoice, languages: readonly string[]): SupportedLocale {
  return choice === 'system' ? matchBrowserLocale(languages) : choice;
}
