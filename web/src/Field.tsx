import { useId, type InputHTMLAttributes } from 'react'

type FieldProps = InputHTMLAttributes<HTMLInputElement> & {
  label: string
  /** Already translated. */
  hint?: string
  error?: string
}

/** A labelled input whose hint and error are read with it by a screen reader. */
export default function Field({ label, hint, error, ...input }: FieldProps) {
  const id = useId()
  const hintId = `${id}-hint`
  const errorId = `${id}-error`
  const describedBy = [hint && hintId, error && errorId].filter(Boolean).join(' ')
  return (
    <p>
      <label htmlFor={id}>{label}</label>
      <br />
      <input
        {...input}
        id={id}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy || undefined}
      />
      {hint && <small id={hintId}> {hint}</small>}
      {error && (
        <small id={errorId} role="alert">
          {' '}
          {error}
        </small>
      )}
    </p>
  )
}
