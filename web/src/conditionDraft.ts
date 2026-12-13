import type { Schemas } from '@area/api-client'
import { emptyNode, toNode, type NodeDraft, type Option } from './nodeDraft'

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
  left: string
  operator: (typeof operators)[number]
  right: string
  then: NodeDraft
  otherwise: NodeDraft
}

export const emptyCondition: ConditionDraft = {
  enabled: false,
  left: '',
  operator: 'contains_word',
  right: '',
  then: emptyNode,
  otherwise: emptyNode,
}

export function toCondition(draft: ConditionDraft, choices: Option[]): Schemas['Condition'] {
  const branch = (id: string, node: NodeDraft) => {
    const built = toNode(id, node, choices)
    return built ? [built] : []
  }
  const { left, operator, right } = draft
  return {
    id: 'check',
    left,
    operator,
    right,
    then: branch('then1', draft.then),
    else: branch('else1', draft.otherwise),
  }
}
