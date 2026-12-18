import { Link } from 'react-router'
import type { Schemas } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import { nodesOf } from './blanks'
import { useCatalogue } from './catalogue'
import type { Option } from './nodeDraft'
import { useSubscriptions } from './useSubscriptions'
import { useStepName } from './values'
import type { FormDraft } from './workflowDraft'

type Props = {
  apiBaseUrl: string
  draft: FormDraft
  /** What was left to fill when the form opened. */
  inputs: Schemas['TemplateInput'][]
  services: Schemas['Service'][]
  choices: Option[]
}

/** A box for each service to connect and each value to fill. */
export default function Checklist({ apiBaseUrl, draft, inputs, services, choices }: Props) {
  const { t } = useTranslation()
  const { parameter } = useCatalogue()
  const stepName = useStepName()
  const subscriptions = useSubscriptions(apiBaseUrl).list
  const nodes = nodesOf(draft)
  const chosen = (choice?: string) => choices.find((item) => item.choice === choice)

  const connected = [...new Set(nodes.flatMap((node) => chosen(node.choice)?.service_id ?? []))].map(
    (id) => ({
      id,
      name: services.find((service) => service.id === id)?.name ?? id,
      done:
        subscriptions?.some((item) => item.service_id === id && item.status === 'active') ?? false,
    }),
  )
  // A step that was removed, or changed to another one, asks for nothing more.
  const filled = inputs.flatMap(({ node_id, name }) => {
    const node = nodes.find((item) => item.id === node_id)
    const found = chosen(node?.choice)?.capability.parameters.find((item) => item.name === name)
    if (!node || !found) return []
    const step =
      node === draft.trigger
        ? t('editor.trigger')
        : t('editor.reactionNamed', { id: stepName(node.id) })
    return [
      {
        id: `${node_id}.${name}`,
        label: t('templates.field', { label: parameter(found).label, step }),
        done: (node.values[name] ?? '').trim() !== '',
      },
    ]
  })

  return (
    <aside className="checklist" aria-labelledby="checklist-title">
      <h3 id="checklist-title">{t('templates.checklist')}</h3>
      <ul>
        {connected.map(({ id, name, done }) => (
          <li key={id}>
            <Box done={done} label={t('templates.connect', { service: name })} />
            {!done && subscriptions && <Link to="/services">{t('home.toServices')}</Link>}
          </li>
        ))}
        {filled.map(({ id, label, done }) => (
          <li key={id}>
            <Box done={done} label={label} />
          </li>
        ))}
      </ul>
    </aside>
  )
}

/** Ticked by what the user does elsewhere, never by a click on it. */
function Box({ done, label }: { done: boolean; label: string }) {
  return (
    <label className={done ? 'done' : undefined}>
      <input type="checkbox" checked={done} readOnly tabIndex={-1} /> {label}
    </label>
  )
}
