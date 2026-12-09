import createClient from 'openapi-fetch'
import type { components, paths } from './schema.gen'

export { toResult, type ApiError, type ApiResult, type Problem, type ToResultOptions } from './result'
export type { components, paths }
export type Schemas = components['schemas']

/**
 * Creates a client for the AREA API. Paths, parameters and bodies are typed
 * from api/openapi.yaml, so a contract change breaks the clients' type check
 * instead of their users.
 */
export function createApiClient(baseUrl: string, fetchImpl?: typeof fetch) {
  return createClient<paths>({ baseUrl, fetch: fetchImpl })
}

export type ApiClient = ReturnType<typeof createApiClient>
