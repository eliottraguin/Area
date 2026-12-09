import { useCallback, useEffect, useState } from 'react'
import { StatusBar } from 'expo-status-bar'
import { StatusBar as NativeStatusBar, ScrollView, StyleSheet, Text } from 'react-native'
import { createApiClient, toResult } from '@area/api-client'
import { createI18n, I18nextProvider, useTranslation, type Language } from '@area/i18n'
import { initialLanguage } from './language'
import LanguageSwitch from './LanguageSwitch'
import ServiceList from './ServiceList'
import { useApi } from './useApi'

// The server address will become a user setting (the subject requires it).
const DEFAULT_SERVER = process.env.EXPO_PUBLIC_API_URL ?? 'http://10.0.2.2:8080'

export default function App({
  serverUrl = DEFAULT_SERVER,
  language,
}: {
  serverUrl?: string
  language?: Language
}) {
  const [i18n, setI18n] = useState(() => (language ? createI18n(language) : undefined))

  // Reading the saved choice takes a moment: nothing is drawn before, so the
  // screen never flashes in another language.
  useEffect(() => {
    if (language) return
    let active = true
    void initialLanguage().then((saved) => {
      if (active) setI18n(createI18n(saved))
    })
    return () => {
      active = false
    }
  }, [language])

  if (!i18n) return null
  return (
    <I18nextProvider i18n={i18n}>
      <Home serverUrl={serverUrl} />
    </I18nextProvider>
  )
}

function Home({ serverUrl }: { serverUrl: string }) {
  const { t } = useTranslation()
  const { result } = useApi(
    useCallback(
      (signal: AbortSignal) =>
        toResult(
          createApiClient(serverUrl).GET('/version', { signal }),
          { isValid: (data) => typeof data.version === 'string' },
        ),
      [serverUrl],
    ),
  )

  return (
    <ScrollView contentContainerStyle={styles.container}>
      <Text accessibilityRole="header" style={styles.title}>
        AREA
      </Text>
      <LanguageSwitch />
      <Text accessibilityLiveRegion="polite">
        {!result && t('server.loading')}
        {result && !result.ok && t('server.unreachable')}
        {result?.ok && t('server.version', { version: result.data.version })}
      </Text>
      <ServiceList serverUrl={serverUrl} />
      <StatusBar style="auto" />
    </ScrollView>
  )
}

const styles = StyleSheet.create({
  // The app draws under the system bars: keep the content clear of them.
  container: {
    gap: 12,
    padding: 16,
    paddingTop: (NativeStatusBar.currentHeight ?? 0) + 16,
    paddingBottom: 48,
  },
  title: { fontSize: 24, fontWeight: '600' },
})
