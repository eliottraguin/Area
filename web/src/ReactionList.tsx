import { useContext, useEffect, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { useTranslation } from '@area/i18n'
import { KeptOpen } from './keptOpen'
import NodeFields from './NodeFields'
import ServiceIcon from './ServiceIcon'
import { nextNode, type NodeDraft, type Option } from './nodeDraft'
import { readable, useOutputs, useStepName, type Value } from './values'
import { IssuesContext } from './workflowIssues'
import './reactions.css'

type Props = {
  legend: string
  /** Starts the identifier of each step, such as `step` in `step2`. */
  prefix: string
  choices: Option[]
  nodes: NodeDraft[]
  onChange: (nodes: NodeDraft[]) => void
  /** Steps that cannot be removed. */
  minimum?: number
  /** Steps can be left without a choice. */
  optional?: boolean
  /** What the nodes before this list give. */
  values: Value[]
}

/** Reactions that run one after the other. */
export default function ReactionList({
  legend,
  prefix,
  choices,
  nodes,
  onChange,
  minimum = 0,
  optional,
  values,
}: Props) {
  const { t } = useTranslation()
  const container = useRef<HTMLFieldSetElement>(null)
  // What to focus once the list has changed, best first.
  const [wanted, setWanted] = useState<string[]>()
  // One step is open at a time. A step with something to correct stays open too.
  const [selected, setSelected] = useState<string | undefined>(nodes[0]?.id)
  const [incomplete, setIncomplete] = useState<string[]>([])
  const issues = useContext(IssuesContext)
  const kept = useContext(KeptOpen)
  const outputsOf = useOutputs()
  const stepName = useStepName()
  const before = (index: number) => [
    ...values,
    ...outputsOf(nodes.slice(0, index), choices, { numbered: true }),
  ]
  const isOpen = (id: string) =>
    id === selected || kept.includes(id) || incomplete.includes(id) || issues.some((issue) => issue.node_id === id)

  function choose(id?: string) {
    setSelected(id)
    setIncomplete([])
  }

  function summary({ id, choice, values: typed }: NodeDraft, index: number) {
    const chosen = choices.find((item) => item.choice === choice)?.label
    return [t('editor.reactionNamed', { id: stepName(id) }), chosen, ...Object.values(typed).map((value) => readable(value, before(index)))]
      .filter(Boolean)
      .join(' · ')
  }

  useEffect(() => {
    if (!wanted) return
    for (const target of wanted) {
      const element = container.current?.querySelector<HTMLElement>(target)
      if (element && !element.matches(':disabled')) return element.focus()
    }
  }, [wanted])

  const select = (id: string) => `[data-step="${id}"] [role="combobox"]`
  const action = (id: string, name: string) => `[data-step="${id}"] [data-action="${name}"]`

  function add() {
    const node = nextNode(prefix, nodes)
    onChange([...nodes, node])
    choose(node.id)
    setWanted([select(node.id)])
  }

  function move(index: number, by: -1 | 1) {
    const next = [...nodes]
    const [node] = next.splice(index, 1)
    next.splice(index + by, 0, node)
    onChange(next)
    const [same, other] = by < 0 ? ['up', 'down'] : ['down', 'up']
    setWanted([action(node.id, same), action(node.id, other)])
  }

  function remove(index: number) {
    const next = nodes.filter((_, position) => position !== index)
    onChange(next)
    const neighbour = next[index] ?? next[index - 1]
    choose(neighbour?.id)
    setWanted([neighbour ? select(neighbour.id) : '[data-action="add"]'])
  }

  return (
    <fieldset ref={container} className={`branch branch-${prefix}`}>
      <legend>{legend}</legend>
      {nodes.map((node, index) => (
        <div
          key={node.id}
          data-step={node.id}
          className={isOpen(node.id) ? 'open' : undefined}
          // The browser cannot point at a field it does not show: open the step
          // before it tries.
          onInvalidCapture={() => flushSync(() => setIncomplete((ids) => [...ids, node.id]))}
        >
          {!isOpen(node.id) && (
            <button
              type="button"
              className="summary"
              aria-expanded={false}
              onClick={() => {
                choose(node.id)
                setWanted([select(node.id)])
              }}
            >
              <ServiceIcon id={node.choice.split('/')[0]} />
              {summary(node, index)}
            </button>
          )}
          <div hidden={!isOpen(node.id)}>
            <NodeFields
              legend={t('editor.reactionNamed', { id: stepName(node.id) })}
              choices={choices}
              draft={node}
              onChange={(changed) =>
                onChange(nodes.map((item) => (item.id === node.id ? changed : item)))
              }
              optional={optional}
              values={before(index)}
            />
            <button
              type="button"
              className="order"
              data-action="up"
              disabled={index === 0}
              onClick={() => move(index, -1)}
            >
              {t('editor.moveUp', { id: stepName(node.id) })}
            </button>{' '}
            <button
              type="button"
              className="order"
              data-action="down"
              disabled={index === nodes.length - 1}
              onClick={() => move(index, 1)}
            >
              {t('editor.moveDown', { id: stepName(node.id) })}
            </button>{' '}
            <button type="button" className="quiet" disabled={nodes.length <= minimum} onClick={() => remove(index)}>
              {t('editor.remove', { id: stepName(node.id) })}
            </button>
          </div>
        </div>
      ))}
      <p>
        <button type="button" className="add" data-action="add" onClick={add}>
          {t('editor.addReaction')}
        </button>
      </p>
    </fieldset>
  )
}
