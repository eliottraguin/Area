import { useRef, useState, type ChangeEvent } from 'react'
import { useNavigate } from 'react-router'
import type { Schemas } from '@area/api-client'
import { useTranslation } from '@area/i18n'

/** Opens a file that another user exported, to review it in the editor. */
export default function ImportButton() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const input = useRef<HTMLInputElement>(null)
  const [refused, setRefused] = useState(false)

  async function open(event: ChangeEvent<HTMLInputElement>) {
    const chosen = event.target.files?.[0]
    if (!chosen) return
    const template = parse(await chosen.text())
    // The same file can then be chosen again, after it was corrected.
    event.target.value = ''
    setRefused(!template)
    if (template) navigate('/workflows/import', { state: { template } })
  }

  return (
    <>
      <button type="button" onClick={() => input.current?.click()}>
        {t('templates.import')}
      </button>
      <input
        ref={input}
        type="file"
        accept=".json,application/json"
        aria-label={t('templates.file')}
        hidden
        onChange={open}
      />
      {refused && <span role="alert">{t('templates.notTemplate')}</span>}
    </>
  )
}

/** The content of a file, when the editor can show it. The server checks the rest. */
function parse(text: string): Schemas['WorkflowTemplate'] | undefined {
  const isNode = (node: Schemas['Node']) =>
    typeof node?.id === 'string' && typeof node.parameters === 'object' && node.parameters !== null
  const areNodes = (nodes: Schemas['Node'][]) => Array.isArray(nodes) && nodes.every(isNode)
  try {
    const template = JSON.parse(text) as Schemas['WorkflowTemplate']
    const { name, trigger, reactions, condition } = template.workflow
    const usable =
      typeof name === 'string' &&
      isNode(trigger) &&
      areNodes(reactions) &&
      (!condition || (areNodes(condition.then) && areNodes(condition.else))) &&
      Array.isArray(template.services) &&
      Array.isArray(template.inputs)
    return usable ? template : undefined
  } catch {
    return undefined
  }
}
