import { emptyNode, type Option } from './nodeDraft'
import { newWorkflow, type FormDraft } from './workflowDraft'

/**
 * The workflows the home page suggests. What names the user's own account,
 * such as a repository or a channel, is left for them to fill.
 */
export const examples = [
  {
    id: 'mailIssue',
    from: 'gmail',
    to: 'github',
    trigger: 'gmail/message.received',
    reaction: 'github/issue.create',
    values: { title: '{{ trigger.subject }}', body: '{{ trigger.body }}' },
  },
  {
    id: 'issueMessage',
    from: 'github',
    to: 'slack',
    trigger: 'github/issue.opened',
    reaction: 'slack/message.post',
    values: { message: '{{ trigger.title }} {{ trigger.url }}' },
  },
  {
    id: 'mailMessage',
    from: 'gmail',
    to: 'slack',
    trigger: 'gmail/message.received',
    reaction: 'slack/message.post',
    values: { message: '{{ trigger.subject }}' },
  },
] as const

export type Example = (typeof examples)[number]

/**
 * The form filled in with an example. Undefined when the server no longer
 * offers one of its steps.
 */
export function fromExample(
  example: Example,
  name: string,
  actions: Option[],
  reactions: Option[],
): FormDraft | undefined {
  const offered = (choice: string, options: Option[]) =>
    options.some((option) => option.choice === choice)
  if (!offered(example.trigger, actions) || !offered(example.reaction, reactions)) return undefined
  return {
    ...newWorkflow(),
    name,
    trigger: { ...emptyNode('trigger'), choice: example.trigger },
    steps: [{ ...emptyNode('step1'), choice: example.reaction, values: { ...example.values } }],
  }
}
