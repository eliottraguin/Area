import { createInstance } from 'i18next'
import { en } from './en'
import { fr } from './fr'

export { useCatalogue } from './catalogue'

// Re-exported so that both clients bind to the same copy of i18next.
export { I18nextProvider, useTranslation } from 'react-i18next'

export const languages = ['en', 'fr'] as const
export type Language = (typeof languages)[number]

/** Each language written in itself, for the language switch. */
export const languageNames: Record<Language, string> = { en: 'English', fr: 'Français' }

// Makes t() reject a key that the catalogs do not have.
declare module 'i18next' {
  interface CustomTypeOptions {
    resources: { translation: typeof en }
  }
}

export function isLanguage(value: unknown): value is Language {
  return languages.some((language) => language === value)
}

/**
 * Picks the first supported language of a preference list such as
 * ['fr-CA', 'en'], and English when none is.
 */
export function pickLanguage(preferred: readonly string[]): Language {
  for (const tag of preferred) {
    const language = tag.split('-')[0].toLowerCase()
    if (isLanguage(language)) return language
  }
  return 'en'
}

/** An instance ready at once: the catalogs are part of the bundle. */
export function createI18n(language: Language) {
  const i18n = createInstance()
  void i18n.init({
    lng: language,
    fallbackLng: 'en',
    initAsync: false,
    resources: { en: { translation: en }, fr: { translation: fr } },
    // React already escapes what it renders.
    interpolation: { escapeValue: false },
  })
  return i18n
}
