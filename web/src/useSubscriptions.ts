import { useCallback, useEffect } from 'react'
import { createApiClient, toResult, type ApiResult, type Schemas } from '@area/api-client'
import { useSession } from './session'
import { useApi } from './useApi'

export type Subscription = Schemas['Subscription']

const nobody: ApiResult<Subscription[]> = { ok: true, data: [] }

/**
 * The services the signed-in user is subscribed to. The result is undefined
 * while it loads, and when nobody is signed in: then there is nothing to ask.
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

  const refused = result && !result.ok && result.error.kind === 'http' && result.error.status === 401
  useEffect(() => {
    if (refused) expire()
  }, [refused, expire])

  return { signedIn: token !== undefined, result: token ? result : undefined, retry }
}
