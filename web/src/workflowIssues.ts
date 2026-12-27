import { createContext, useContext } from 'react'
import type { ApiError } from '@area/api-client'
import { useTranslation } from '@area/i18n'

const codes = [
  'required',
  'too_long',
  'invalid_id',
  'invalid_character',
  'duplicate_id',
  'empty_workflow',
  'empty_branches',
  'unknown_service',
  'unknown_capability',
  'wrong_capability_kind',
  'unknown_parameter',
  'unknown_field',
  'invalid_type',
  'invalid_format',
  'invalid_operator',
  'invalid_reference',
  'unknown_reference',
  'forward_reference',
  'unreachable_output',
  'not_subscribed',
  'trigger_unavailable',
  'invalid_template',
  'unsupported_version',
  'checksum_mismatch',
] as const

/** One reason the server refused a workflow. */
export type Issue = { code: string; field: string; node_id?: string; reference?: string }

// The 422 problem lists what was rejected; the base type does not describe it.
export function issuesOf(error?: ApiError): Issue[] {
  if (error?.kind !== 'http' || error.status !== 422) return []
  const problem = error.problem as { errors?: unknown } | undefined
  if (!Array.isArray(problem?.errors)) return []
  return problem.errors.filter(
    (item): item is Issue => typeof item?.code === 'string' && typeof item?.field === 'string',
  )
}

export const IssuesContext = createContext<Issue[]>([])

/**
 * The refusals of one node, or of the workflow itself without `nodeId`.
 * `of` gives the message of one field; `others` those no field shows.
 */
export function useIssues(nodeId?: string) {
  const { t } = useTranslation()
  const issues = useContext(IssuesContext).filter((issue) => issue.node_id === nodeId)

  const message = ({ code, reference }: Issue) => {
    const known = codes.find((item) => item === code)
    const text = known ? t(`editor.errors.${known}`) : t('editor.rejected')
    return reference ? `${text} (${reference})` : text
  }
  return {
    of(field: string) {
      const found = issues.filter((issue) => issue.field === field)
      return found.length > 0 ? found.map(message).join(' ') : undefined
    },
    others(shown: string[]) {
      return [...new Set(issues.filter((issue) => !shown.includes(issue.field)).map(message))]
    },
  }
}
