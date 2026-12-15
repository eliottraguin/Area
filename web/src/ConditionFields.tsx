import { useId } from 'react'
import { useTranslation } from '@area/i18n'
import { operators, type ConditionDraft } from './conditionDraft'
import Field from './Field'
import InsertValue from './InsertValue'
import IssueList from './IssueList'
import ReactionList from './ReactionList'
import type { Option } from './nodeDraft'
import { readable, referenced, type Value } from './values'
import { useIssues } from './workflowIssues'

type Props = {
  /** What the trigger and the reactions before the condition give. */
  values: Value[]
  reactions: Option[]
  draft: ConditionDraft
  onChange: (draft: ConditionDraft) => void
}

/** The one optional branch of a workflow. */
export default function ConditionFields({ values, reactions, draft, onChange }: Props) {
  const { t } = useTranslation()
  const operatorId = useId()
  const issues = useIssues(draft.id)
  const set = (change: Partial<ConditionDraft>) => onChange({ ...draft, ...change })
  const append = (text: string, reference: string) => (text ? `${text} ${reference}` : reference)

  return (
    <>
      <p>
        <label className="add">
          <input
            type="checkbox"
            checked={draft.enabled}
            onChange={(event) => set({ enabled: event.target.checked })}
          />{' '}
          {t('editor.addCondition')}
        </label>
      </p>
      {draft.enabled && (
        <>
          <div className="connector" aria-hidden="true" />
          <fieldset className="condition">
          <legend>{t('editor.condition')}</legend>
          <IssueList messages={issues.others(['left', 'right'])} />
          <Field
            label={t('editor.left')}
            error={issues.of('left')}
            required
            value={readable(draft.left, values)}
            onChange={(event) => set({ left: referenced(event.target.value, values) })}
          />
          <InsertValue
            field={t('editor.left')}
            values={values}
            onInsert={(reference) => set({ left: append(draft.left, reference) })}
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
            error={issues.of('right')}
            required
            value={readable(draft.right, values)}
            onChange={(event) => set({ right: referenced(event.target.value, values) })}
          />
          <InsertValue
            field={t('editor.right')}
            values={values}
            onInsert={(reference) => set({ right: append(draft.right, reference) })}
          />
          </fieldset>
          <div className="fork" aria-hidden="true" />
          <div className="branches">
          <ReactionList
            legend={t('editor.then')}
            prefix="then"
            choices={reactions}
            nodes={draft.then}
            onChange={(then) => set({ then })}
            minimum={1}
            values={values}
          />
          <ReactionList
            legend={t('editor.otherwise')}
            prefix="else"
            choices={reactions}
            nodes={draft.otherwise}
            onChange={(otherwise) => set({ otherwise })}
            values={values}
          />
          </div>
        </>
      )}
    </>
  )
}
