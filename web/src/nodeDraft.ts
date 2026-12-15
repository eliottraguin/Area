import type { Schemas } from '@area/api-client'

/** A trigger or a reaction being filled in: every value is the text typed. */
export type NodeDraft = {
  /** Kept when steps move: other steps refer to it. */
  id: string
  /** `service/capability`, empty until one is chosen. */
  choice: string
  values: Record<string, string>
}

export const emptyNode = (id: string): NodeDraft => ({ id, choice: '', values: {} })

/** A new step numbered after the ones of its list. */
export function nextNode(prefix: string, nodes: NodeDraft[]) {
  // A workflow saved elsewhere may name its steps otherwise.
  const numbered = new RegExp(`^${prefix}(\\d+)$`)
  const last = Math.max(0, ...nodes.map((node) => Number(numbered.exec(node.id)?.[1] ?? 0)))
  return emptyNode(`${prefix}${last + 1}`)
}

export type Option = {
  choice: string
  /** The service and the choice, as the summary of a step reads them. */
  label: string
  /** The choice alone: the list groups the choices by service. */
  name: string
  service: string
  service_id: string
  capability: Schemas['Capability']
}

export function options(
  services: Schemas['Service'][],
  kind: 'actions' | 'reactions',
  describe: (serviceId: string, capability: Schemas['Capability']) => string,
): Option[] {
  return services.flatMap((service) =>
    service[kind].map((capability) => ({
      choice: `${service.id}/${capability.id}`,
      label: `${service.name}: ${describe(service.id, capability)}`,
      name: describe(service.id, capability),
      service: service.name,
      service_id: service.id,
      capability,
    })),
  )
}

/** The nodes to send; one left without a choice is skipped. */
export const toNodes = (drafts: NodeDraft[], choices: Option[]) =>
  drafts.flatMap((draft) => toNode(draft, choices) ?? [])

/** The node to send, with each value in the type its parameter declares. */
export function toNode(draft: NodeDraft, choices: Option[]): Schemas['Node'] | undefined {
  const option = choices.find((item) => item.choice === draft.choice)
  if (!option) return undefined
  const parameters: Record<string, unknown> = {}
  for (const { name, type } of option.capability.parameters) {
    const value = draft.values[name] ?? ''
    // An optional parameter left empty is not sent.
    if (value === '') continue
    // A reference is sent as typed; the server replaces it at each run.
    if (value.includes('{{')) parameters[name] = value.trim()
    else if (type === 'integer' || type === 'number') parameters[name] = Number(value)
    else if (type === 'boolean') parameters[name] = value === 'true'
    else parameters[name] = value
  }
  return { id: draft.id, service_id: option.service_id, capability_id: option.capability.id, parameters }
}
