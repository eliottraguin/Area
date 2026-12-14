import type { Schemas } from '@area/api-client'
import { useTranslation } from '@area/i18n'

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
