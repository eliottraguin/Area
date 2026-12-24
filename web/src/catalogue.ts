import { useCallback } from 'react'
import { createApiClient, toResult } from '@area/api-client'
import { useApi } from './useApi'

/** What the server offers to build a workflow with. */
export function useServiceCatalogue(apiBaseUrl: string) {
  return useApi(
    useCallback(
      (signal: AbortSignal) =>
        toResult(createApiClient(apiBaseUrl).GET('/services', { signal }), {
          isValid: (data) =>
            Array.isArray(data.services) &&
            data.services.every((service) =>
              [service?.actions, service?.reactions].every(
                (list) =>
                  Array.isArray(list) && list.every((item) => Array.isArray(item?.parameters)),
              ),
            ),
        }),
      [apiBaseUrl],
    ),
  )
}
