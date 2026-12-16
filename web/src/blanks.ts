import type { Schemas } from '@area/api-client'
import type { Option } from './nodeDraft'
import type { FormDraft } from './workflowDraft'

export const nodesOf = ({ trigger, steps, condition }: FormDraft) => [
  trigger,
  ...steps,
  ...(condition.enabled ? [...condition.then, ...condition.otherwise] : []),
]

/** The required values that nothing fills yet. */
export function blanks(draft: FormDraft, choices: Option[]): Schemas['TemplateInput'][] {
  return nodesOf(draft).flatMap((node) =>
    (choices.find((item) => item.choice === node.choice)?.capability.parameters ?? [])
      .filter(({ name, required }) => required && !node.values[name])
      .map(({ name }) => ({ node_id: node.id, name })),
  )
}
