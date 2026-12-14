import type { Schemas } from '@area/api-client'
import { emptyNode, toNodes, type NodeDraft, type Option } from './nodeDraft'

export const operators = [
  'equals',
  'not_equals',
  'contains',
  'contains_word',
  'greater_than',
  'less_than',
] as const

export type ConditionDraft = {
  enabled: boolean
  id: string
  left: string
  operator: (typeof operators)[number]
  right: string
  then: NodeDraft[]
  otherwise: NodeDraft[]
}

export const emptyCondition: ConditionDraft = {
  enabled: false,
  id: 'check',
  left: '',
  operator: 'contains_word',
  right: '',
  then: [emptyNode('then1')],
  otherwise: [],
}

export function toCondition(draft: ConditionDraft, choices: Option[]): Schemas['Condition'] {
  const { left, operator, right } = draft
  return {
    id: draft.id,
    left,
    operator,
    right,
    then: toNodes(draft.then, choices),
    else: toNodes(draft.otherwise, choices),
  }
}
