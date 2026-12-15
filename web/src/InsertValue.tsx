import { useTranslation } from '@area/i18n'
import type { Value } from './values'

type Props = {
  /** The label of the field that receives the value. */
  field: string
  values: Value[]
  onInsert: (reference: string) => void
}

/** Buttons rather than a list: arrowing through a list would insert values. */
export default function InsertValue({ field, values, onInsert }: Props) {
  const { t } = useTranslation()
  if (values.length === 0) return null
  return (
    <details>
      <summary>{t('editor.insertInto', { field })}</summary>
      {values.map(({ reference, label }) => (
        <button
          key={reference}
          type="button"
          className="value"
          aria-label={t('editor.insert', { reference: label, field })}
          onClick={() => onInsert(reference)}
        >
          {label}
        </button>
      ))}
    </details>
  )
}
