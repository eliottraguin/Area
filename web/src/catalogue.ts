import { useCallback } from 'react'
import { createApiClient, toResult, type Schemas } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import { useApi } from './useApi'

/**
 * The server describes its catalogue in English. These give the text in the
 * language of the page, and the server's own for what has no translation yet.
 */
export function useCatalogue() {
  const { t, i18n } = useTranslation()
  const text = (key: string, fallback: string) =>
    i18n.exists(key) ? String(t(key as never)) : fallback
  // A dot would read as one more level of the message catalog.
  const flat = (id: string) => id.replaceAll('.', '_')

  return {
    service: ({ id, description }: Schemas['Service']) =>
      text(`catalogue.services.${id}`, description),
    capability: (serviceId: string, { id, description }: Schemas['Capability']) =>
      text(`catalogue.capabilities.${serviceId}.${flat(id)}`, description),
    parameter: ({ name, description }: Schemas['Parameter']) => ({
      label: text(`catalogue.parameters.${name}.label`, name),
      hint: description && text(`catalogue.parameters.${name}.hint`, description),
    }),
  }
}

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
