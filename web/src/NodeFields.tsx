import { useId } from 'react'
import { useTranslation } from '@area/i18n'
import Field from './Field'
import type { NodeDraft, Option } from './nodeDraft'

type Props = {
  legend: string
  choices: Option[]
  draft: NodeDraft
  onChange: (draft: NodeDraft) => void
  /** The node can be left out. */
  optional?: boolean
}

/** Chooses an action or a REAction, then asks for the parameters it declares. */
export default function NodeFields({ legend, choices, draft, onChange, optional }: Props) {
  const { t } = useTranslation()
  const id = useId()
  const option = choices.find((item) => item.choice === draft.choice)
  const set = (name: string, value: string) =>
    onChange({ ...draft, values: { ...draft.values, [name]: value } })

  return (
    <fieldset>
      <legend>{legend}</legend>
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
        const { name, type, required, description } = parameter
        const label = required ? name : t('editor.optional', { name })
        const value = draft.values[name] ?? ''
        const key = `${draft.choice}/${name}`
        if (type === 'boolean') {
          return (
            <p key={key}>
              <label>
                {label}{' '}
                <select required={required} value={value} onChange={(e) => set(name, e.target.value)}>
                  <option value="">{t('editor.choose')}</option>
                  <option value="true">{t('editor.yes')}</option>
                  <option value="false">{t('editor.no')}</option>
                </select>
              </label>
            </p>
          )
        }
        return (
          <Field
            key={key}
            label={label}
            hint={description}
            type={type === 'string' ? 'text' : 'number'}
            step={type === 'integer' ? 1 : 'any'}
            required={required}
            value={value}
            onChange={(event) => set(name, event.target.value)}
          />
        )
      })}
    </fieldset>
  )
}
