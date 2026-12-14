import { useCallback } from 'react'
import { createApiClient, toResult } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import { useApi } from './useApi'

export default function Home({ apiBaseUrl }: { apiBaseUrl: string }) {
  const { t } = useTranslation()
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

  return (
    <section className="narrow" aria-labelledby="home-title">
      <h2 id="home-title">{t('home.title')}</h2>
      <p className="box" role="status">
        {!result && t('server.loading')}
        {result && !result.ok && t('server.unreachable')}
        {result?.ok &&
          t('server.version', {
            version: `${result.data.version} (${result.data.commit.slice(0, 7)})`,
          })}
      </p>
    </section>
  )
}
