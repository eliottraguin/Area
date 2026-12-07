import { isLanguage, pickLanguage, type Language } from '@area/i18n'

// A display preference, not a secret: local storage is fine.
const key = 'area.language'

/** The language chosen earlier, otherwise the one of the browser. */
export function initialLanguage(): Language {
  try {
    const saved = localStorage.getItem(key)
    if (isLanguage(saved)) return saved
  } catch {
    // Storage can be blocked by the browser settings.
  }
  return pickLanguage(navigator.languages)
}

export function saveLanguage(language: Language) {
  try {
    localStorage.setItem(key, language)
  } catch {
    // The choice then only lasts until the page is reloaded.
  }
}
