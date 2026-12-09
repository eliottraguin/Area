import type { components } from './schema.gen'

export type Problem = components['schemas']['Problem']

/** Why a request gave no data. Clients turn each kind into their own message. */
export type ApiError =
  /** No answer: server down, wrong address or no connection. */
  | { kind: 'network' }
  /** The server answered with an error status. */
  | { kind: 'http'; status: number; problem?: Problem }
  /** The answer cannot be read, often because the address is not the API's. */
  | { kind: 'invalid' }

export type ApiResult<T> = { ok: true; data: T } | { ok: false; error: ApiError }

/**
 * Turns a request of the API client into a result that never throws, except
 * when the caller aborted it. The types are not checked at run time: `isValid`
 * rejects a success that lacks what the caller reads.
 *
 * A 204 without a body is a success. Any other success without a body, such as
 * the 202 of the registration, is one only with `{ empty: true }`; otherwise it
 * is reported as invalid, because a wrong address often answers with nothing.
 *
 *   const result = await toResult(client.GET('/services', { signal }))
 */
export async function toResult<T>(
  request: Promise<{ data?: T; error?: unknown; response: Response }>,
  isValid: (data: T) => boolean = () => true,
  options: { empty?: boolean } = {},
): Promise<ApiResult<T>> {
  try {
    const { data, error, response } = await request
    if (!response.ok) {
      const problem = isProblem(error) ? error : undefined
      return { ok: false, error: { kind: 'http', status: response.status, problem } }
    }
    if (data === undefined && (response.status === 204 || options.empty)) {
      // The answer has no body by design: there is nothing to read or check.
      return { ok: true, data: undefined as T }
    }
    if (data === undefined || data === null || !isValid(data)) {
      return { ok: false, error: { kind: 'invalid' } }
    }
    return { ok: true, data }
  } catch (cause) {
    if (cause instanceof Error && cause.name === 'AbortError') throw cause
    // A success whose body is not JSON fails while being parsed.
    const kind = cause instanceof SyntaxError ? 'invalid' : 'network'
    return { ok: false, error: { kind } }
  }
}

// A proxy in front of the API can answer an error with plain text or HTML.
function isProblem(value: unknown): value is Problem {
  return (
    typeof value === 'object' &&
    value !== null &&
    'title' in value &&
    typeof value.title === 'string' &&
    'status' in value &&
    typeof value.status === 'number'
  )
}
