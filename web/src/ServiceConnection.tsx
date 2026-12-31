import { useEffect, useState, type FormEvent } from 'react'
import { createApiClient, toResult, type Schemas } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import Field from './Field'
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
  // Undefined while the key form is closed. The key is forgotten with it.
  const [apiKey, setApiKey] = useState<string>()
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

  // A service without consent page is active as soon as the server answers.
  async function subscribe(body: Schemas['SubscriptionRequest']) {
    const done = await submit(async () => {
      const result = await toResult(
        client.PUT('/subscriptions/{service_id}', { params: { path }, body, headers }),
        { isValid: (data) => 'status' in data && data.status === 'active' },
      )
      refusedToken(result)
      return result
    })
    if (done) {
      setApiKey(undefined)
      onChanged()
    }
  }

  function saveKey(event: FormEvent) {
    event.preventDefault()
    void subscribe({ api_key: (apiKey ?? '').trim() })
  }

  function start() {
    if (service.connection === 'api_key') setApiKey('')
    else if (service.connection === 'none') void subscribe({})
    else void connect()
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
  const keyError = problem?.fields.api_key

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
      {!confirming && apiKey === undefined && !(service.connection === 'none' && status === 'active') && (
        <button type="button" disabled={pending} onClick={start}>
          {pending
            ? t('connection.working')
            : t(status ? 'connection.reconnect' : 'connection.connect', { name })}
        </button>
      )}
      {apiKey !== undefined && (
        <form onSubmit={saveKey} aria-busy={pending}>
          <Field
            label={t('connection.apiKey', { name })}
            hint={t('connection.apiKeyHint')}
            type="password"
            name="api_key"
            autoComplete="off"
            autoFocus
            required
            maxLength={512}
            value={apiKey}
            onChange={(event) => setApiKey(event.target.value)}
            error={keyError && t(keyError)}
          />
          <button type="submit" disabled={pending}>
            {pending ? t('connection.working') : t('connection.saveKey')}
          </button>{' '}
          <button type="button" disabled={pending} onClick={() => setApiKey(undefined)}>
            {t('connection.cancel')}
          </button>
        </form>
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
