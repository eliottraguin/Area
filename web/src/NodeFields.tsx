import { useId } from 'react'
import { useTranslation } from '@area/i18n'
import { useCatalogue } from './catalogue'
import Field from './Field'
import InsertValue from './InsertValue'
import IssueList from './IssueList'
import Select from './Select'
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

/** The choices of each service together, in the order the server lists them. */
function groupByService(choices: Option[]) {
  const groups = new Map<string, Option[]>()
  for (const item of choices) groups.set(item.service, [...(groups.get(item.service) ?? []), item])
  return [...groups].map(([service, items]) => ({ service, items }))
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
        <Select
          id={id}
          required={!optional}
          value={draft.choice}
          // Another capability has other parameters.
          onChange={(choice) => onChange({ ...draft, choice, values: {} })}
          choices={[{ value: '', label: t(optional ? 'editor.none' : 'editor.choose') }]}
          groups={groupByService(choices).map(({ service, items }) => ({
            label: service,
            choices: items.map((item) => ({ value: item.choice, label: item.name })),
          }))}
        />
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
              <label htmlFor={key}>{label}</label>{' '}
              <Select
                id={key}
                required={required}
                value={value}
                invalid={issues.of(name) !== undefined}
                onChange={(next) => set(name, next)}
                choices={[
                  { value: '', label: t('editor.choose') },
                  { value: 'true', label: t('editor.yes') },
                  { value: 'false', label: t('editor.no') },
                  ...usable.map(({ reference, label }) => ({ value: reference, label })),
                ]}
              />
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
