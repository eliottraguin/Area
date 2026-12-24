import type { Schemas } from '@area/api-client'
import { emptyCondition, toCondition, type ConditionDraft } from './conditionDraft'
import { emptyNode, toNode, toNodes, type NodeDraft, type Option } from './nodeDraft'

/** A workflow being filled in. */
export type FormDraft = {
  name: string
  trigger: NodeDraft
  steps: NodeDraft[]
  condition: ConditionDraft
}

export const newWorkflow = (): FormDraft => ({
  name: '',
  trigger: emptyNode('trigger'),
  steps: [emptyNode('step1')],
  condition: emptyCondition,
})

/** The request body, or undefined while the trigger or every reaction is missing. */
export function toBody(
  { name, trigger, steps, condition }: FormDraft,
  actions: Option[],
  reactions: Option[],
): Schemas['WorkflowDraft'] | undefined {
  const first = toNode(trigger, actions)
  const chain = toNodes(steps, reactions)
  // With a condition, the workflow may hold all its reactions in the branches.
  if (!first || (chain.length === 0 && !condition.enabled)) return undefined
  const body: Schemas['WorkflowDraft'] = { name, trigger: first, reactions: chain }
  if (condition.enabled) body.condition = toCondition(condition, reactions)
  return body
}

const fromNode = (node: Schemas['Node']): NodeDraft => ({
  id: node.id,
  choice: `${node.service_id}/${node.capability_id}`,
  values: Object.fromEntries(
    Object.entries(node.parameters).map(([name, value]) => [name, String(value)]),
  ),
})

/**
 * A saved workflow as the form holds it. Undefined when the catalogue no longer
 * has one of its steps: saving the form would then drop that step.
 */
export function fromWorkflow(
  workflow: Schemas['WorkflowDraft'],
  actions: Option[],
  reactions: Option[],
): FormDraft | undefined {
  const { condition } = workflow
  const draft: FormDraft = {
    name: workflow.name,
    trigger: fromNode(workflow.trigger),
    steps: workflow.reactions.map(fromNode),
    condition: condition
      ? {
          enabled: true,
          id: condition.id,
          left: condition.left,
          operator: condition.operator,
          right: condition.right,
          then: condition.then.map(fromNode),
          otherwise: condition.else.map(fromNode),
        }
      : emptyCondition,
  }
  const known = (node: NodeDraft, choices: Option[]) =>
    choices.some((item) => item.choice === node.choice)
  const after = condition ? [...draft.condition.then, ...draft.condition.otherwise] : []
  const whole =
    known(draft.trigger, actions) &&
    [...draft.steps, ...after].every((node) => known(node, reactions))
  return whole ? draft : undefined
}
