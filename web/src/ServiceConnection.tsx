import { useEffect, useState } from 'react'
import { createApiClient, toResult, type Schemas } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import { useSession } from './session'
import { useSubmit } from './useSubmit'
import type { Subscription } from './useSubscriptions'

type Props = {
  service: Schemas['Service']
  subscription?: Subscription
  apiBaseUrl: string
  /** The list of connections is out of date. */
  onChanged: () => void
}

// The provider's page is opened by the user's click, so only a web address will do.
function isWebUrl(value: unknown): value is string {
  if (typeof value !== 'string') return false
  try {
    return ['http:', 'https:'].includes(new URL(value).protocol)
  } catch {
    return false
  }
}

/** Connects, reconnects or disconnects one service for the signed-in user. */
export default function ServiceConnection({ service, subscription, apiBaseUrl, onChanged }: Props) {
  const { t } = useTranslation()
  const { session, expire } = useSession()
  const { pending, problem, submit } = useSubmit()
  const [consentUrl, setConsentUrl] = useState<string>()
  const [confirming, setConfirming] = useState(false)
  const status = subscription?.status
  const waitingForConsent = consentUrl !== undefined && status !== 'active'

  // The user comes back from the other tab: look at what they decided.
  useEffect(() => {
    if (!waitingForConsent) return
    window.addEventListener('focus', onChanged)
    return () => window.removeEventListener('focus', onChanged)
  }, [waitingForConsent, onChanged])

  if (!session) return null
  const client = createApiClient(apiBaseUrl)
  const headers = { Authorization: `Bearer ${session.token}` }
  const path = { service_id: service.id }
  const name = service.name

  // A refused token ends the session; any other failure is shown here.
  const refusedToken = (result: { ok: boolean; error?: { kind: string; status?: number } }) => {
    if (!result.ok && result.error?.kind === 'http' && result.error.status === 401) expire()
  }

  async function connect() {
    await submit(async () => {
      const result = await toResult(
        client.PUT('/subscriptions/{service_id}', {
          params: { path },
          // The server only redirects to the address it was configured with.
          body: { return_url: `${window.location.origin}/services` },
          headers,
        }),
        {
          isValid: (data) =>
            'authorization_url' in data ? isWebUrl(data.authorization_url) : data.status === 'active',
        },
      )
      refusedToken(result)
      if (result.ok) {
        // Consent happens in another tab: this one keeps the session in memory.
        if ('authorization_url' in result.data) setConsentUrl(result.data.authorization_url)
        else onChanged()
      }
      return result
    })
  }

  async function disconnect() {
    const done = await submit(async () => {
      const result = await toResult(
        client.DELETE('/subscriptions/{service_id}', { params: { path }, headers }),
        { expectsBody: false },
      )
      refusedToken(result)
      return result
    })
    if (done) {
      setConfirming(false)
      onChanged()
    }
  }

  const failure = problem?.form

  return (
    <div>
      {status === 'active' && !confirming && (
        <button type="button" disabled={pending} onClick={() => setConfirming(true)}>
          {t('connection.disconnect', { name })}
        </button>
      )}
      {status === 'active' && confirming && (
        <div role="group" aria-label={t('connection.disconnect', { name })}>
          <p>{t('connection.confirmDisconnect', { name })}</p>
          <button type="button" disabled={pending} onClick={disconnect}>
            {pending ? t('connection.working') : t('connection.disconnect', { name })}
          </button>{' '}
          <button type="button" disabled={pending} autoFocus onClick={() => setConfirming(false)}>
            {t('connection.cancel')}
          </button>
        </div>
      )}
      {status !== 'active' && (
        <button type="button" disabled={pending} onClick={connect}>
          {pending
            ? t('connection.working')
            : t(status === 'reconnect_required' ? 'connection.reconnect' : 'connection.connect', { name })}
        </button>
      )}
      {waitingForConsent && (
        <p role="status">
          <a href={consentUrl} target="_blank" rel="noopener noreferrer">
            {t('connection.authorize', { name })}
          </a>{' '}
          {t('connection.authorizeHelp')}
        </p>
      )}
      {failure && (
        <p role="alert">{failure.key === 'errors.http' ? t(failure.key, failure.values) : t(failure.key)}</p>
      )}
    </div>
  )
}
