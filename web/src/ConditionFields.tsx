import { useId } from 'react'
import { useTranslation } from '@area/i18n'
import { operators, type ConditionDraft } from './conditionDraft'
import Field from './Field'
import ReactionList from './ReactionList'
import type { Option } from './nodeDraft'

type Props = {
  /** Names of the values the trigger gives. */
  outputs: string[]
  reactions: Option[]
  draft: ConditionDraft
  onChange: (draft: ConditionDraft) => void
}

/** The one optional branch of a workflow. */
export default function ConditionFields({ outputs, reactions, draft, onChange }: Props) {
  const { t } = useTranslation()
  const operatorId = useId()
  const set = (change: Partial<ConditionDraft>) => onChange({ ...draft, ...change })
  const values = outputs.map((output) => `{{ trigger.${output} }}`).join(', ')

  return (
    <>
      <p>
        <label>
          <input
            type="checkbox"
            checked={draft.enabled}
            onChange={(event) => set({ enabled: event.target.checked })}
          />{' '}
          {t('editor.addCondition')}
        </label>
      </p>
      {draft.enabled && (
        <fieldset>
          <legend>{t('editor.condition')}</legend>
          <Field
            label={t('editor.left')}
            hint={values ? t('editor.leftHint', { values }) : undefined}
            required
            value={draft.left}
            onChange={(event) => set({ left: event.target.value })}
          />
          <p>
            <label htmlFor={operatorId}>{t('editor.operator')}</label>
            <br />
            <select
              id={operatorId}
              value={draft.operator}
              onChange={(event) =>
                set({ operator: event.target.value as ConditionDraft['operator'] })
              }
            >
              {operators.map((operator) => (
                <option key={operator} value={operator}>
                  {t(`editor.operators.${operator}`)}
                </option>
              ))}
            </select>
          </p>
          <Field
            label={t('editor.right')}
            required
            value={draft.right}
            onChange={(event) => set({ right: event.target.value })}
          />
          <ReactionList
            legend={t('editor.then')}
            prefix="then"
            choices={reactions}
            nodes={draft.then}
            onChange={(then) => set({ then })}
            minimum={1}
          />
          <ReactionList
            legend={t('editor.otherwise')}
            prefix="else"
            choices={reactions}
            nodes={draft.otherwise}
            onChange={(otherwise) => set({ otherwise })}
          />
        </fieldset>
      )}
    </>
  )
}
