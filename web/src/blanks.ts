import type { FormDraft } from './workflowDraft'

export const nodesOf = ({ trigger, steps, condition }: FormDraft) => [
  trigger,
  ...steps,
  ...(condition.enabled ? [...condition.then, ...condition.otherwise] : []),
]
