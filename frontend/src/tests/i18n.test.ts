import { describe, it, expect } from 'vitest';
import {
  resolveLocale,
  formatMessage,
  setLocale,
  localeStore,
  getLocale,
  OFFERED_LOCALES,
} from '../lib/i18n';

describe('i18n language resolution and formatting', () => {
  it('resolves locale following the documented priority hierarchy', () => {
    // Priority 1: a URL param overrides every later source
    expect(
      resolveLocale({
        urlParam: 'en',
        userSetting: 'zh-CN',
        navigatorLang: 'zh-CN',
      })
    ).toBe('en');

    // Priority 2: with no URL param, the signed-in user's own setting applies
    expect(
      resolveLocale({
        urlParam: null,
        userSetting: 'en',
        navigatorLang: 'zh-CN',
      })
    ).toBe('en');

    // Priority 3: no URL param and no user setting — follow the browser's Accept-Language/navigatorLang
    expect(
      resolveLocale({
        urlParam: null,
        userSetting: null,
        navigatorLang: 'en-US',
      })
    ).toBe('en');

    expect(
      resolveLocale({
        urlParam: null,
        userSetting: null,
        navigatorLang: 'ru-RU',
      })
    ).toBe('ru');

    // A browser language no catalog covers is answered in the fallback language, not the site default
    expect(
      resolveLocale({
        urlParam: null,
        userSetting: null,
        navigatorLang: 'it-IT',
      })
    ).toBe('en');

    // No stated preference at all — fall back to the site default (en)
    expect(resolveLocale({ urlParam: null, userSetting: null, navigatorLang: null })).toBe('en');
  });

  it('offers English, Ukrainian and Russian only', () => {
    expect([...OFFERED_LOCALES]).toEqual(['en', 'uk', 'ru']);

    const resolved = (navigatorLang: string) =>
      resolveLocale({ urlParam: null, userSetting: null, navigatorLang });

    // Any region of an offered language keeps that language.
    expect(resolved('en-GB')).toBe('en');
    expect(resolved('ru-RU')).toBe('ru');
    expect(resolved('uk-UA')).toBe('uk');
    // A language that is shipped but not offered, or not shipped at all, is answered in English.
    for (const lang of ['zh-CN', 'zh-Hant', 'pt-PT', 'fr-CA', 'de-AT', 'es-419', 'ja-JP', 'ko-KR', 'it-IT']) {
      expect(resolved(lang)).toBe('en');
    }
    // It is skipped in the URL and in the account setting too, so the next source decides.
    expect(resolveLocale({ urlParam: 'zh-CN', userSetting: 'ru', navigatorLang: 'en-US' })).toBe('ru');
    expect(resolveLocale({ urlParam: null, userSetting: 'de', navigatorLang: 'ru-RU' })).toBe('ru');
  });

  it('formats messages with parameter interpolation and fallback', () => {
    expect(formatMessage('zh-CN', 'app.name')).toBe('Engram');
    expect(formatMessage('en', 'nav.today')).toBe('Today');

    // Param substitution
    const custom = formatMessage('zh-CN', 'decks.select_deck', { name: 'Kanji' });
    expect(custom).toBe('选择卡组 Kanji');

    // An unknown key falls through unchanged
    expect(formatMessage('zh-CN', 'nonexistent.key')).toBe('nonexistent.key');
  });

  it('inserts a parameter literally instead of expanding replacement patterns', () => {
    // `String.replace` interprets these in a *string* replacement, so a deck name or tag carrying
    // them would corrupt the sentence: `$&` re-inserts the match, `$'` appends the rest of the text,
    // `` $` `` prepends the text before the match, and `$$` becomes one `$`.
    const cases = ['A$&B', "$'", '$`', 'A$$B'];
    for (const name of cases) {
      expect(formatMessage('zh-CN', 'decks.select_deck', { name })).toBe(`选择卡组 ${name}`);
    }
  });

  it('applies the locale plural rule to count-driven messages', () => {
    // English distinguishes one from other; the base key is the plural form and
    // a `.one` variant supplies the singular. Chinese has no singular form, so
    // both counts keep the base text.
    expect(formatMessage('en', 'decks.count', { count: 1 })).toBe('1 deck');
    expect(formatMessage('en', 'decks.count', { count: 2 })).toBe('2 decks');
    expect(formatMessage('en', 'stats.streak.days', { days: '1', count: 1 })).toBe('1 day');
    expect(formatMessage('en', 'stats.streak.days', { days: '2', count: 2 })).toBe('2 days');
    expect(formatMessage('en', 'notetype.empty.cleanup.count', { count: 1 })).toBe('1 empty card');
    expect(formatMessage('en', 'notetype.empty.cleanup.count', { count: 2 })).toBe('2 empty cards');
    expect(formatMessage('en', 'deck.tag_review.notes', { count: 1 })).toBe('1 card');
    expect(formatMessage('en', 'deck.tag_review.notes', { count: 2 })).toBe('2 cards');
    expect(formatMessage('zh-CN', 'decks.count', { count: 1 })).toBe('1 个卡组');
    expect(formatMessage('zh-CN', 'decks.count', { count: 2 })).toBe('2 个卡组');
  });

  it('updates reactive localeStore correctly', () => {
    let observed: string | undefined;
    const unsub = localeStore.subscribe((val) => {
      observed = val;
    });

    setLocale('en');
    expect(getLocale()).toBe('en');
    expect(observed).toBe('en');

    setLocale('zh-CN');
    expect(getLocale()).toBe('zh-CN');
    expect(observed).toBe('zh-CN');

    unsub();
  });
});
