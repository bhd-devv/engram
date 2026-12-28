/**
 * Supported language codes
 */
export type SupportedLocale =
  | 'zh-CN'
  | 'zh-TW'
  | 'en'
  | 'ja'
  | 'ko'
  | 'es'
  | 'fr'
  | 'de'
  | 'pt-BR'
  | 'ru'
  | 'uk';

/**
 * Every shipped language, in the order the language switcher shows them.
 *
 * Adding a language = add `locales/<code>.ts`, import it in `index.ts`, register it in the catalog
 * map and append the code here. The label comes from `language.<code>` in every catalog.
 */
export const SUPPORTED_LOCALES: readonly SupportedLocale[] = [
  'zh-CN',
  'zh-TW',
  'en',
  'ja',
  'ko',
  'es',
  'fr',
  'de',
  'pt-BR',
  'ru',
  'uk',
] as const;

/**
 * The languages this deployment offers: the pickers list only these and language detection resolves only to these.
 * The other catalogs stay shipped, so merging a new upstream release does not conflict in them. Keep this list in
 * step with supportedCodes in internal/i18n/i18n.go.
 */
export const OFFERED_LOCALES: readonly SupportedLocale[] = ['en', 'uk', 'ru'] as const;

export const DEFAULT_LOCALE: SupportedLocale = 'en';

/**
 * The language answered when the browser states a preference no shipped catalog covers. The site default is reserved
 * for visitors who state no preference at all.
 */
export const FALLBACK_LOCALE: SupportedLocale = 'en';

/**
 * Language pack catalog structure definition
 */
export type LocaleCatalog = Record<string, string>;
