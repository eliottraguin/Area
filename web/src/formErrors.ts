import type { ApiError } from '@area/api-client'

const knownCodes = ['required', 'invalid_email', 'invalid_password', 'invalid_confirmation'] as const

/** The translation keys a failed submission can show. */
export type FieldMessage = `formErrors.${(typeof knownCodes)[number] | 'rejected'}`
export type FormMessage =
  | { key: 'errors.network' | 'errors.invalid' | 'formErrors.rateLimit' | 'formErrors.busy' | 'formErrors.credentials' | 'formErrors.notFound' }
  | { key: 'errors.http'; values: { status: number } }

/** What a failed form submission shows: a message per field, and one for the form. */
export type FormProblem = {
  /** By the name of the rejected field. */
  fields: Record<string, FieldMessage>
  form?: FormMessage
}

const isKnown = (code: string): code is (typeof knownCodes)[number] =>
  (knownCodes as readonly string[]).includes(code)

export function describeFormError(error: ApiError): FormProblem {
  if (error.kind !== 'http') return { fields: {}, form: { key: `errors.${error.kind}` } }
  if (error.status === 422) {
    const fields: Record<string, FieldMessage> = {}
    for (const { code, field } of fieldErrors(error.problem)) {
      fields[field] ??= isKnown(code) ? `formErrors.${code}` : 'formErrors.rejected'
    }
    if (Object.keys(fields).length > 0) return { fields }
  }
  if (error.status === 401) return { fields: {}, form: { key: 'formErrors.credentials' } }
  if (error.status === 404) return { fields: {}, form: { key: 'formErrors.notFound' } }
  if (error.status === 429) return { fields: {}, form: { key: 'formErrors.rateLimit' } }
  if (error.status === 503) return { fields: {}, form: { key: 'formErrors.busy' } }
  return { fields: {}, form: { key: 'errors.http', values: { status: error.status } } }
}

// The 422 problem lists what was rejected; the base type does not describe it.
function fieldErrors(problem: unknown): { code: string; field: string }[] {
  if (typeof problem !== 'object' || problem === null || !('errors' in problem)) return []
  const { errors } = problem
  if (!Array.isArray(errors)) return []
  return errors.filter(
    (item): item is { code: string; field: string } =>
      typeof item?.code === 'string' && typeof item?.field === 'string',
  )
}
