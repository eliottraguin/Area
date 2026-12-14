import { useEffect, useRef, useState } from 'react'
import { useTranslation } from '@area/i18n'
import NodeFields from './NodeFields'
import { nextNode, type NodeDraft, type Option } from './nodeDraft'
import { outputsOf, type Value } from './values'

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

  useEffect(() => {
    if (!wanted) return
    for (const target of wanted) {
      const element = container.current?.querySelector<HTMLElement>(target)
      if (element && !element.matches(':disabled')) return element.focus()
    }
  }, [wanted])

  const select = (id: string) => `[data-step="${id}"] select`
  const action = (id: string, name: string) => `[data-step="${id}"] [data-action="${name}"]`

  function add() {
    const node = nextNode(prefix, nodes)
    onChange([...nodes, node])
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
    setWanted([neighbour ? select(neighbour.id) : '[data-action="add"]'])
  }

  return (
    <fieldset ref={container} className={`branch branch-${prefix}`}>
      <legend>{legend}</legend>
      {nodes.map((node, index) => (
        <div key={node.id} data-step={node.id}>
          <NodeFields
            legend={t('editor.reactionNamed', { id: node.id })}
            choices={choices}
            draft={node}
            onChange={(changed) =>
              onChange(nodes.map((item) => (item.id === node.id ? changed : item)))
            }
            optional={optional}
            values={[...values, ...outputsOf(nodes.slice(0, index), choices)]}
          />
          <button
            type="button"
            className="order"
            data-action="up"
            disabled={index === 0}
            onClick={() => move(index, -1)}
          >
            {t('editor.moveUp', { id: node.id })}
          </button>{' '}
          <button
            type="button"
            className="order"
            data-action="down"
            disabled={index === nodes.length - 1}
            onClick={() => move(index, 1)}
          >
            {t('editor.moveDown', { id: node.id })}
          </button>{' '}
          <button type="button" className="quiet" disabled={nodes.length <= minimum} onClick={() => remove(index)}>
            {t('editor.remove', { id: node.id })}
          </button>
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
