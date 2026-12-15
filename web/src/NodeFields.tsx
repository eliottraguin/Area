import { useId } from 'react'
import { useTranslation } from '@area/i18n'
import { useCatalogue } from './catalogue'
import Field from './Field'
import InsertValue from './InsertValue'
import IssueList from './IssueList'
import ServiceIcon from './ServiceIcon'
import type { NodeDraft, Option } from './nodeDraft'
import { fitting, readable, referenced, type Value } from './values'
import { useIssues } from './workflowIssues'

// A value of an earlier step, under its readable name.
const reference = String.raw`\{.*\}`
const numberOrReference = {
  integer: String.raw`-?\d+|` + reference,
  number: String.raw`-?\d+(\.\d+)?|` + reference,
}

type Props = {
  legend: string
  choices: Option[]
  draft: NodeDraft
  onChange: (draft: NodeDraft) => void
  /** The node can be left out. */
  optional?: boolean
  /** What earlier nodes give. */
  values?: Value[]
}

/** Chooses an action or a REAction, then asks for the parameters it declares. */
export default function NodeFields({ legend, choices, draft, onChange, optional, values = [] }: Props) {
  const { t } = useTranslation()
  const id = useId()
  const issues = useIssues(draft.id)
  const translate = useCatalogue()
  const option = choices.find((item) => item.choice === draft.choice)
  const set = (name: string, value: string) =>
    onChange({ ...draft, values: { ...draft.values, [name]: value } })

  return (
    <fieldset className="step">
      <legend>
        {option && <ServiceIcon id={option.service_id} />}
        {legend}
      </legend>
      <IssueList
        messages={issues.others(option?.capability.parameters.map(({ name }) => name) ?? [])}
      />
      <p>
        <label htmlFor={id}>{legend}</label>
        <br />
        <select
          id={id}
          required={!optional}
          value={draft.choice}
          // Another capability has other parameters.
          onChange={(event) => onChange({ ...draft, choice: event.target.value, values: {} })}
        >
          <option value="">{t(optional ? 'editor.none' : 'editor.choose')}</option>
          {choices.map((item) => (
            <option key={item.choice} value={item.choice}>
              {item.label}
            </option>
          ))}
        </select>
      </p>
      {option?.capability.parameters.map((parameter) => {
        const { name, type, required } = parameter
        const { label: title, hint } = translate.parameter(parameter)
        const label = required ? title : t('editor.optional', { name: title })
        const value = draft.values[name] ?? ''
        const key = `${draft.choice}/${name}`
        const usable = fitting(values, type)
        if (type === 'boolean') {
          return (
            <p key={key}>
              <label>
                {label}{' '}
                <select
                  required={required}
                  value={value}
                  aria-invalid={issues.of(name) ? true : undefined}
                  onChange={(e) => set(name, e.target.value)}
                >
                  <option value="">{t('editor.choose')}</option>
                  <option value="true">{t('editor.yes')}</option>
                  <option value="false">{t('editor.no')}</option>
                  {usable.map(({ reference, label }) => (
                    <option key={reference} value={reference}>
                      {label}
                    </option>
                  ))}
                </select>
              </label>
              {issues.of(name) && <small role="alert"> {issues.of(name)}</small>}
            </p>
          )
        }
        return (
          <div key={key}>
            <Field
              label={label}
              hint={hint}
              error={issues.of(name)}
              // Not a number input: it could not hold a reference.
              type="text"
              inputMode={type === 'string' ? undefined : 'decimal'}
              pattern={type === 'string' ? undefined : numberOrReference[type]}
              required={required}
              value={readable(value, values)}
              onChange={(event) => set(name, referenced(event.target.value, values))}
            />
            <InsertValue
              field={label}
              values={usable}
              // A text can hold several values; a number is only one.
              onInsert={(reference) =>
                set(name, type === 'string' && value ? `${value} ${reference}` : reference)
              }
            />
          </div>
        )
      })}
    </fieldset>
  )
}
