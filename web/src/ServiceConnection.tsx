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
  const [consent, setConsent] = useState<{ url: string; blocked: boolean; renewal: boolean }>()
  const [confirming, setConfirming] = useState(false)
  const status = subscription?.status
  const waitingForConsent = consent && (status !== 'active' || consent.renewal)

  // The user comes back from the other tab: look at what they decided.
  useEffect(() => {
    if (!waitingForConsent) return
    const refresh = () => {
      if (consent.renewal && !consent.blocked) setConsent(undefined)
      onChanged()
    }
    window.addEventListener('focus', refresh)
    return () => window.removeEventListener('focus', refresh)
  }, [consent, waitingForConsent, onChanged])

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
    // Only the click may open a tab, not the answer that comes after it. The
    // tab starts empty and goes to the provider once the server has answered.
    const tab = window.open('about:blank', '_blank')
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
      if (result.ok && 'authorization_url' in result.data) {
        // Consent happens in another tab: the session stays in this one.
        const url = result.data.authorization_url
        setConsent({ url, blocked: !tab, renewal: status === 'active' })
        if (tab) {
          tab.opener = null
          tab.location.href = url
        }
      } else {
        tab?.close()
        if (result.ok) onChanged()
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
      setConsent(undefined)
      setConfirming(false)
      onChanged()
    }
  }

  const failure = problem?.form

  return (
    <div>
      {status === 'active' && !confirming && (
        <>
          <button type="button" disabled={pending} onClick={() => setConfirming(true)}>
            {t('connection.disconnect', { name })}
          </button>{' '}
        </>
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
      {/* Renew consent in place so a declined permission never discards the old grant. */}
      {!confirming && (
        <button type="button" disabled={pending} onClick={connect}>
          {pending
            ? t('connection.working')
            : t(status ? 'connection.reconnect' : 'connection.connect', { name })}
        </button>
      )}
      {waitingForConsent && (
        <p role="status">
          {consent.blocked && (
            <>
              <a
                href={consent.url}
                target="_blank"
                rel="noopener noreferrer"
                onClick={() => setConsent({ ...consent, blocked: false })}
              >
                {t('connection.authorize', { name })}
              </a>{' '}
            </>
          )}
          {t('connection.authorizeHelp')}
        </p>
      )}
      {failure && (
        <p role="alert">{failure.key === 'errors.http' ? t(failure.key, failure.values) : t(failure.key)}</p>
      )}
    </div>
  )
}
