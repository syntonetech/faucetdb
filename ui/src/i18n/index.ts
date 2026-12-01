import i18next, { type TFunction } from 'i18next';
import enUS from './locales/en-US.json';
import zhCN from './locales/zh-CN.json';
import { readLocaleChoice, resolveLocale } from './locale';
import type { SupportedLocale } from './locale';
export { LOCALE_STORAGE_KEY, matchBrowserLocale, readLocaleChoice, resolveLocale } from './locale';
export type { LocaleChoice, SupportedLocale } from './locale';

export const i18n = i18next.createInstance();
function browserStorage(): Pick<Storage, 'getItem'> | null {
  try {
    return typeof window === 'undefined' ? null : window.localStorage;
  } catch {
    return null;
  }
}
const initialChoice = readLocaleChoice(browserStorage(), typeof navigator === 'undefined' ? [] : navigator.languages);

void i18n.init({
  lng: resolveLocale(initialChoice, typeof navigator === 'undefined' ? [] : navigator.languages),
  fallbackLng: 'en-US',
  supportedLngs: ['en-US', 'zh-CN'],
  resources: {
    'en-US': { translation: enUS },
    'zh-CN': { translation: zhCN },
  },
  defaultNS: 'translation',
  initAsync: false,
  interpolation: {
    // Preact renders translations as text nodes and escapes markup.
    escapeValue: false,
  },
});

export type TranslationFunction = TFunction;
