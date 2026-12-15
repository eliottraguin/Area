import { useCallback } from 'react'
import { Link, useSearchParams } from 'react-router'
import { createApiClient, toResult, type Schemas } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import { useCatalogue } from './catalogue'
import ServiceConnection from './ServiceConnection'
import ServiceIcon from './ServiceIcon'
import { useApi } from './useApi'
import { useSubscriptions, type Subscription } from './useSubscriptions'

export default function ServiceList({ apiBaseUrl }: { apiBaseUrl: string }) {
  const { t } = useTranslation()
  const translate = useCatalogue()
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
  const subscriptions = useSubscriptions(apiBaseUrl)
  const subscribed = subscriptions.list

  return (
    <section aria-labelledby="services-title">
      <h2 id="services-title">{t('services.title')}</h2>
      <OAuthNotice />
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
      {!subscriptions.signedIn && (
        <p>
          <Link to="/login">{t('subscriptions.signIn')}</Link> {t('subscriptions.signInReason')}
        </p>
      )}
      {subscriptions.result && !subscriptions.result.ok && (
        <>
          <p role="alert">{t('subscriptions.failed')}</p>
          <button type="button" onClick={subscriptions.retry}>
            {t('services.retry')}
          </button>
        </>
      )}
      {services?.length === 0 && <p role="status">{t('services.empty')}</p>}
      {services?.map((service) => (
          <article key={service.id}>
            <h3>
              <ServiceIcon id={service.id} />
              {service.name}
            </h3>
            <p>{translate.service(service)}</p>
            {subscribed && (
              <>
                <p className="state">
                  <ConnectionState subscription={subscribed.find((item) => item.service_id === service.id)} />
                </p>
                <ServiceConnection
                  service={service}
                  subscription={subscribed.find((item) => item.service_id === service.id)}
                  apiBaseUrl={apiBaseUrl}
                  onChanged={subscriptions.retry}
                />
              </>
            )}
            <Capabilities title={t('services.actions')} serviceId={service.id} items={service.actions} />
            <Capabilities title={t('services.reactions')} serviceId={service.id} items={service.reactions} />
          </article>
        ))}
    </section>
  )
}

const outcomes = ['connected', 'denied', 'reconnect_required'] as const

/**
 * The provider sends the user back here, in the tab that opened the consent,
 * with the outcome in the address. That tab has no session (it lives in the
 * memory of the first one), so it only tells the user where to go on.
 */
function OAuthNotice() {
  const { t } = useTranslation()
  const [params] = useSearchParams()
  const outcome = outcomes.find((value) => value === params.get('oauth'))
  return outcome && <p role="status">{t(`oauth.${outcome}`)}</p>
}

function ConnectionState({ subscription }: { subscription?: Subscription }) {
  const { t } = useTranslation()
  if (!subscription) return t('subscriptions.notConnected')
  if (subscription.status === 'active') return t('subscriptions.active')
  return (
    <>
      {t('subscriptions.reconnectRequired')}
      {subscription.reason && ` ${t(`subscriptions.reasons.${subscription.reason}`)}`}
    </>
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
  const { capability } = useCatalogue()
  if (items.length === 0) return null
  return (
    <>
      <h4>{title}</h4>
      <ul>
        {items.map((item) => (
          <li key={item.id}>
            <span className="capability">{capability(serviceId, item)}</span>
            <code>{`${serviceId}/${item.id}`}</code>
          </li>
        ))}
      </ul>
    </>
  )
}
