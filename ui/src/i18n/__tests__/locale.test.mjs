import test from 'node:test';
import assert from 'node:assert/strict';
import { LOCALE_STORAGE_KEY, matchBrowserLocale, readLocaleChoice, resolveLocale } from '../locale.ts';

test('browser language matching handles simplified Chinese, casing, separators and fallback', () => {
  assert.equal(matchBrowserLocale(['zh-CN']), 'zh-CN');
  assert.equal(matchBrowserLocale(['ZH_hans_SG']), 'zh-CN');
  assert.equal(matchBrowserLocale(['zh-Hant-TW']), 'en-US');
  assert.equal(matchBrowserLocale(['fr-FR', 'en-GB']), 'en-US');
  assert.equal(matchBrowserLocale(['fr-FR']), 'en-US');
});

test('explicit saved preference takes precedence over browser language', () => {
  const storage = { getItem: (key) => key === LOCALE_STORAGE_KEY ? 'zh-CN' : null };
  const choice = readLocaleChoice(storage, ['en-US']);
  assert.equal(choice, 'zh-CN');
  assert.equal(resolveLocale(choice, ['en-US']), 'zh-CN');
});

test('invalid or unavailable preference falls back to system choice without throwing', () => {
  assert.equal(readLocaleChoice({ getItem: () => 'xx' }, ['zh-CN']), 'system');
  assert.equal(readLocaleChoice({ getItem: () => { throw new Error('storage denied'); } }, ['zh-CN']), 'system');
  assert.equal(readLocaleChoice(null, ['zh-CN']), 'system');
  assert.equal(resolveLocale('system', ['de-DE']), 'en-US');
});
