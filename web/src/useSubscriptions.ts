import { useCallback, useEffect, useState } from 'react'
import { createApiClient, toResult, type ApiResult, type Schemas } from '@area/api-client'
import { useSession } from './session'
import { useApi } from './useApi'

export type Subscription = Schemas['Subscription']

const nobody: ApiResult<Subscription[]> = { ok: true, data: [] }

/**
 * The services the signed-in user is subscribed to. `result` is undefined
 * while it loads, and when nobody is signed in: then there is nothing to ask.
 * `list` keeps the last answer while the next one loads, so that what the user
 * was doing (an open consent, a confirmation) does not vanish at each refresh.
 * A refused token ends the session.
 */
export function useSubscriptions(apiBaseUrl: string) {
  const { session, expire } = useSession()
  const token = session?.token
  const { result, retry } = useApi(
    useCallback(
      async (signal: AbortSignal): Promise<ApiResult<Subscription[]>> => {
        if (!token) return nobody
        const answer = await toResult(
          createApiClient(apiBaseUrl).GET('/subscriptions', {
            headers: { Authorization: `Bearer ${token}` },
            signal,
          }),
          {
            isValid: (data) =>
              Array.isArray(data.subscriptions) &&
              data.subscriptions.every((item) => typeof item?.service_id === 'string'),
          },
        )
        return answer.ok ? { ok: true, data: answer.data.subscriptions } : answer
      },
      [apiBaseUrl, token],
    ),
  )

  const [known, setKnown] = useState<{ token: string; list: Subscription[] }>()
  if (token && result?.ok && known?.list !== result.data) setKnown({ token, list: result.data })

  const refused = result && !result.ok && result.error.kind === 'http' && result.error.status === 401
  useEffect(() => {
    if (refused) expire()
  }, [refused, expire])

  return {
    signedIn: token !== undefined,
    result: token ? result : undefined,
    list: token && known?.token === token ? known.list : undefined,
    retry,
  }
}
