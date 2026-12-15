import type { Schemas } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import type { NodeDraft, Option } from './nodeDraft'

/** An output of an earlier node: what is saved, and the name the user reads. */
export type Value = { reference: string; type: Schemas['ValueType']; label: string }

/**
 * The name of a step as the page shows it: `step1` reads "1", `then1` "1, if true".
 * The identifier itself is what is saved, and what references name; it stays as it is.
 */
export function useStepName() {
  const { t } = useTranslation()
  return (id: string) => {
    const found = /^(step|then|else)(\d+)$/.exec(id)
    return found ? String(t(`editor.stepNames.${found[1] as 'step'}`, { number: found[2] })) : id
  }
}

/**
 * Lists what nodes give. The name of a reaction's value says which step it comes
 * from, so that two steps of the same kind stay apart.
 */
export function useOutputs() {
  const { t, i18n } = useTranslation()
  const stepName = useStepName()

  return (nodes: NodeDraft[], choices: Option[], { numbered }: { numbered: boolean }): Value[] =>
    nodes.flatMap((node) => {
      const option = choices.find((item) => item.choice === node.choice)
      return Object.entries(option?.capability.outputs ?? {}).map(([output, type]) => {
        const key = `catalogue.outputs.${option?.service_id}.${output}`
        const name = i18n.exists(key) ? String(t(key as never)) : output
        return {
          reference: `{{ ${node.id}.${output} }}`,
          type,
          label: numbered ? `${name} (${t('editor.reactionNamed', { id: stepName(node.id) })})` : name,
        }
      })
    })
}

/** A text takes any value; the other types only a value of their own kind. */
export const fitting = (values: Value[], type: Schemas['ValueType']) =>
  values.filter(
    (value) =>
      type === 'string' || value.type === type || (type === 'number' && value.type === 'integer'),
  )

const spaceless = (text: string) => text.replaceAll(/\s/g, '')

/** `{{ trigger.body }}` as the user reads it: `{Mail body}`. */
export const readable = (text: string, values: Value[]) =>
  text.replaceAll(/\{\{[^{}]*\}\}/g, (found) => {
    const value = values.find((item) => spaceless(item.reference) === spaceless(found))
    return value ? `{${value.label}}` : found
  })

/** The reverse of `readable`, for what the user typed. */
export const referenced = (text: string, values: Value[]) =>
  text.replaceAll(
    /(?<!\{)\{([^{}]+)\}(?!\})/g,
    (found, label) => values.find((item) => item.label === label)?.reference ?? found,
  )
