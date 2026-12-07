import { useEffect, useState } from 'react'
import type { ApiResult } from '@area/api-client'

type Request<T> = (signal: AbortSignal) => Promise<ApiResult<T>>

/**
 * Runs an API request and gives its result, undefined while it is pending.
 * `request` must be stable (useCallback): a new one is sent again.
 */
export function useApi<T>(request: Request<T>) {
  const [attempt, setAttempt] = useState(0)
  const [answer, setAnswer] = useState<{
    request: Request<T>
    attempt: number
    result: ApiResult<T>
  }>()

  useEffect(() => {
    const controller = new AbortController()
    request(controller.signal).then(
      (result) => {
        if (!controller.signal.aborted) setAnswer({ request, attempt, result })
      },
      () => {}, // only an aborted request throws
    )
    return () => controller.abort()
  }, [request, attempt])

  // An answer to an earlier request or attempt is not shown.
  const current = answer?.request === request && answer.attempt === attempt
  return {
    result: current ? answer.result : undefined,
    retry: () => setAttempt((previous) => previous + 1),
  }
}
