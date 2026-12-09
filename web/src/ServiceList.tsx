import { useCallback } from 'react'
import { createApiClient, toResult, type Schemas } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import { useApi } from './useApi'

export default function ServiceList({ apiBaseUrl }: { apiBaseUrl: string }) {
  const { t } = useTranslation()
  const { result, retry } = useApi(
    useCallback(
      (signal: AbortSignal) =>
        toResult(createApiClient(apiBaseUrl).GET('/services', { signal }), {
          isValid: (data) =>
            Array.isArray(data.services) &&
            data.services.every(
              (service) =>
                service !== null &&
                Array.isArray(service.actions) &&
                Array.isArray(service.reactions),
            ),
        }),
      [apiBaseUrl],
    ),
  )
  const services = result?.ok ? result.data.services : undefined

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
      {services?.length === 0 && <p role="status">{t('services.empty')}</p>}
      {services?.map((service) => (
          <article key={service.id}>
            <h3>{service.name}</h3>
            <p>{service.description}</p>
            <Capabilities title={t('services.actions')} serviceId={service.id} items={service.actions} />
            <Capabilities title={t('services.reactions')} serviceId={service.id} items={service.reactions} />
          </article>
        ))}
    </section>
  )
}

function Capabilities({
  title,
  serviceId,
  items,
}: {
  title: string
  serviceId: string
  items: Schemas['Capability'][]
}) {
  if (items.length === 0) return null
  return (
    <>
      <h4>{title}</h4>
      <ul>
        {items.map((item) => (
          <li key={item.id}>
            {item.description} <code>{`${serviceId}/${item.id}`}</code>
          </li>
        ))}
      </ul>
    </>
  )
}
