import { createContext, type ComponentChildren } from 'preact';
import { useContext, useEffect, useMemo, useState } from 'preact/hooks';
import { i18n, LOCALE_STORAGE_KEY, readLocaleChoice, resolveLocale, type LocaleChoice, type SupportedLocale, type TranslationFunction } from './index';

interface I18nContextValue {
  choice: LocaleChoice;
  locale: SupportedLocale;
  t: TranslationFunction;
  setChoice: (choice: LocaleChoice) => void;
}

const I18nContext = createContext<I18nContextValue | null>(null);

function browserLanguages(): readonly string[] {
  return typeof navigator === 'undefined' ? [] : navigator.languages;
}

function persistChoice(choice: LocaleChoice) {
  try {
    window.localStorage.setItem(LOCALE_STORAGE_KEY, choice);
  } catch {
    // The current page can still use the selected language without storage.
  }
}

function browserStorage(): Pick<Storage, 'getItem'> | null {
  try {
    return typeof window === 'undefined' ? null : window.localStorage;
  } catch {
    return null;
  }
}

export function I18nProvider({ children }: { children: ComponentChildren }) {
  const [choice, setChoiceState] = useState<LocaleChoice>(() => readLocaleChoice(browserStorage(), browserLanguages()));
  const [locale, setLocale] = useState<SupportedLocale>(() => resolveLocale(choice, browserLanguages()));

  useEffect(() => {
    const updateLocale = (next: SupportedLocale) => {
      void i18n.changeLanguage(next).then(() => setLocale(next));
    };
    const onLanguageChanged = () => {
      if (choice === 'system') {
        const next = resolveLocale('system', browserLanguages());
        if (next !== locale) updateLocale(next);
      }
    };
    window.addEventListener('languagechange', onLanguageChanged);
    return () => window.removeEventListener('languagechange', onLanguageChanged);
  }, [choice, locale]);

  useEffect(() => {
    document.documentElement.lang = locale;
  }, [locale]);

  const setChoice = (next: LocaleChoice) => {
    setChoiceState(next);
    persistChoice(next);
    const resolved = resolveLocale(next, browserLanguages());
    void i18n.changeLanguage(resolved).then(() => setLocale(resolved));
  };

  const value = useMemo<I18nContextValue>(() => ({ choice, locale, t: i18n.t.bind(i18n), setChoice }), [choice, locale]);
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18nContextValue {
  const value = useContext(I18nContext);
  if (!value) throw new Error('useI18n must be used within I18nProvider');
  return value;
}
