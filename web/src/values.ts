import type { Schemas } from '@area/api-client'
import type { NodeDraft, Option } from './nodeDraft'

/** An output of an earlier node, as a later step writes it. */
export type Value = { reference: string; type: Schemas['ValueType'] }

export const outputsOf = (nodes: NodeDraft[], choices: Option[]): Value[] =>
  nodes.flatMap((node) => {
    const option = choices.find((item) => item.choice === node.choice)
    return Object.entries(option?.capability.outputs ?? {}).map(([name, type]) => ({
      reference: `{{ ${node.id}.${name} }}`,
      type,
    }))
  })

/** A text takes any value; the other types only a value of their own kind. */
export const fitting = (values: Value[], type: Schemas['ValueType']) =>
  values.filter(
    (value) =>
      type === 'string' || value.type === type || (type === 'number' && value.type === 'integer'),
  )
