import { useRef, useState } from 'react'
import type { ApiResult } from '@area/api-client'
import { describeFormError, type FormProblem } from './formErrors'

/**
 * Sends a form once at a time. `submit` says whether the request worked; a
 * failure leaves what the user typed alone and fills `problem`.
 */
export function useSubmit() {
  const sending = useRef(false)
  const [pending, setPending] = useState(false)
  const [problem, setProblem] = useState<FormProblem>()

  async function submit(request: () => Promise<ApiResult<unknown>>): Promise<boolean> {
    if (sending.current) return false
    sending.current = true
    setPending(true)
    setProblem(undefined)
    try {
      const result = await request()
      if (!result.ok) setProblem(describeFormError(result.error))
      return result.ok
    } finally {
      sending.current = false
      setPending(false)
    }
  }

  return { pending, problem, submit }
}
