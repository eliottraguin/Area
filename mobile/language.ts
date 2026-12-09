import AsyncStorage from '@react-native-async-storage/async-storage'
import { getLocales } from 'expo-localization'
import { isLanguage, pickLanguage, type Language } from '@area/i18n'

// A display preference, not a secret: plain storage is fine.
const key = 'area.language'

/** The language chosen earlier, otherwise the one of the device. */
export async function initialLanguage(): Promise<Language> {
  try {
    const saved = await AsyncStorage.getItem(key)
    if (isLanguage(saved)) return saved
  } catch {
    // An unreadable storage must not keep the app from starting.
  }
  return pickLanguage(getLocales().map((locale) => locale.languageTag))
}

export async function saveLanguage(language: Language) {
  try {
    await AsyncStorage.setItem(key, language)
  } catch {
    // The choice then only lasts until the app is closed.
  }
}
