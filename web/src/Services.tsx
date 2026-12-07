import { useCallback } from 'react'
import { createApiClient, toResult, type Schemas } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import { useApi } from './useApi'

export default function Services({ apiBaseUrl }: { apiBaseUrl: string }) {
  const { t } = useTranslation()
  const { result, retry } = useApi(
    useCallback(
      (signal: AbortSignal) => toResult(createApiClient(apiBaseUrl).GET('/services', { signal })),
      [apiBaseUrl],
    ),
  )

  return (
    <section aria-labelledby="services-title">
      <h2 id="services-title">{t('services.title')}</h2>
      {!result && <p role="status">{t('services.loading')}</p>}
      {result && !result.ok && (
        <>
          <p role="alert">
            {result.error.kind === 'http'
              ? t('errors.http', { status: result.error.status })
              : t(`errors.${result.error.kind}`)}
          </p>
          <button type="button" onClick={retry}>
            {t('services.retry')}
          </button>
        </>
      )}
      {result?.ok && result.data.services.length === 0 && (
        <p role="status">{t('services.empty')}</p>
      )}
      {result?.ok &&
        result.data.services.map((service) => (
          <article key={service.id}>
            <h3>{service.name}</h3>
            <p>{service.description}</p>
            <Capabilities title={t('services.actions')} capabilities={service.actions} />
            <Capabilities title={t('services.reactions')} capabilities={service.reactions} />
          </article>
        ))}
    </section>
  )
}

function Capabilities({
  title,
  capabilities,
}: {
  title: string
  capabilities: Schemas['Capability'][]
}) {
  const { t } = useTranslation()
  return (
    <>
      <h4>{title}</h4>
      {capabilities.length === 0 ? (
        <p>{t('services.none')}</p>
      ) : (
        <ul>
          {capabilities.map((capability) => (
            <li key={capability.id}>{capability.description}</li>
          ))}
        </ul>
      )}
    </>
  )
}
