import { useCallback, useEffect } from 'react'
import { createApiClient, toResult } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import LanguageSwitch from './LanguageSwitch'
import ServiceList from './ServiceList'
import { useApi } from './useApi'

export default function App({ apiBaseUrl = '/api' }: { apiBaseUrl?: string }) {
  const { t, i18n } = useTranslation()
  const { result } = useApi(
    useCallback(
      (signal: AbortSignal) =>
        toResult(
          createApiClient(apiBaseUrl).GET('/version', { signal }),
          { isValid: (data) => typeof data.commit === 'string' },
        ),
      [apiBaseUrl],
    ),
  )

  // Screen readers pick their voice from the language of the page.
  useEffect(() => {
    document.documentElement.lang = i18n.language
  }, [i18n.language])

  return (
    <main>
      <h1>AREA</h1>
      <LanguageSwitch />
      <p role="status">
        {!result && t('server.loading')}
        {result && !result.ok && t('server.unreachable')}
        {result?.ok &&
          t('server.version', {
            version: `${result.data.version} (${result.data.commit.slice(0, 7)})`,
          })}
      </p>
      <ServiceList apiBaseUrl={apiBaseUrl} />
    </main>
  )
}
