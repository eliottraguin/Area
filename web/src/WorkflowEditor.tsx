import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router'
import { createApiClient, toResult, type ApiError, type Schemas } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import ConditionFields from './ConditionFields'
import { emptyCondition, toCondition } from './conditionDraft'
import Field from './Field'
import IssueList from './IssueList'
import NodeFields from './NodeFields'
import { emptyNode, options, toNode, toNodes } from './nodeDraft'
import ReactionList from './ReactionList'
import { useSession } from './session'
import { useApi } from './useApi'
import { useSubmit } from './useSubmit'
import { outputsOf } from './values'
import { IssuesContext, issuesOf, useIssues } from './workflowIssues'

export default function WorkflowEditor({ apiBaseUrl }: { apiBaseUrl: string }) {
  const { t } = useTranslation()
  const { session } = useSession()
  const { result, retry } = useApi(
    useCallback(
      (signal: AbortSignal) =>
        toResult(createApiClient(apiBaseUrl).GET('/services', { signal }), {
          isValid: (data) =>
            Array.isArray(data.services) &&
            data.services.every((service) =>
              [service?.actions, service?.reactions].every(
                (list) =>
                  Array.isArray(list) && list.every((item) => Array.isArray(item?.parameters)),
              ),
            ),
        }),
      [apiBaseUrl],
    ),
  )

  return (
    <section aria-labelledby="editor-title">
      <h2 id="editor-title">{t('editor.title')}</h2>
      {!session ? (
        <p>
          <Link to="/login">{t('subscriptions.signIn')}</Link> {t('editor.signInReason')}
        </p>
      ) : !result ? (
        <p role="status">{t('services.loading')}</p>
      ) : !result.ok ? (
        <>
          <p role="alert">
            {result.error.kind === 'http'
              ? t('errors.http', { status: result.error.status })
              : t(`errors.${result.error.kind}`)}
          </p>
          <button type="button" onClick={retry}>
            {t('services.retry')}
          </button>
        </>
      ) : (
        <Form apiBaseUrl={apiBaseUrl} token={session.token} services={result.data.services} />
      )}
    </section>
  )
}

type FormProps = { apiBaseUrl: string; token: string; services: Schemas['Service'][] }

function Form({ apiBaseUrl, token, services }: FormProps) {
  const { t } = useTranslation()
  const { expire } = useSession()
  const navigate = useNavigate()
  const { pending, problem, submit } = useSubmit()
  const [error, setError] = useState<ApiError>()
  const [name, setName] = useState('')
  const [trigger, setTrigger] = useState(() => emptyNode('trigger'))
  const [steps, setSteps] = useState(() => [emptyNode('step1')])
  const [condition, setCondition] = useState(emptyCondition)
  const issues = issuesOf(error)
  const form = useRef<HTMLFormElement>(null)
  // A refused save brings the reader to the first thing to correct.
  useEffect(() => {
    if (issuesOf(error).length === 0) return
    form.current?.querySelector<HTMLElement>('[aria-invalid="true"], [data-issue]')?.focus()
  }, [error])
  const actions = options(services, 'actions')
  const reactions = options(services, 'reactions')

  async function save(event: FormEvent) {
    event.preventDefault()
    const first = toNode(trigger, actions)
    const chain = toNodes(steps, reactions)
    // With a condition, the workflow may hold all its reactions in the branches.
    if (!first || (chain.length === 0 && !condition.enabled)) return
    const body: Schemas['WorkflowDraft'] = { name, trigger: first, reactions: chain }
    if (condition.enabled) body.condition = toCondition(condition, reactions)
    const saved = await submit(async () => {
      setError(undefined)
      const result = await toResult(
        createApiClient(apiBaseUrl).POST('/workflows', {
          body,
          headers: { Authorization: `Bearer ${token}` },
        }),
      )
      if (!result.ok) {
        setError(result.error)
        if (result.error.kind === 'http' && result.error.status === 401) expire()
      }
      return result
    })
    if (saved) navigate('/workflows')
  }

  return (
    <IssuesContext value={issues}>
      <form ref={form} onSubmit={save} aria-busy={pending}>
        <WorkflowName value={name} onChange={setName} />
        <NodeFields legend={t('editor.trigger')} choices={actions} draft={trigger} onChange={setTrigger} />
        <ReactionList
          legend={t('editor.reactions')}
          prefix="step"
          choices={reactions}
          nodes={steps}
          onChange={setSteps}
          // With a condition, its branches may hold all the reactions.
          minimum={condition.enabled ? 0 : 1}
          optional={condition.enabled}
          values={outputsOf([trigger], actions)}
        />
        <ConditionFields
          values={[...outputsOf([trigger], actions), ...outputsOf(steps, reactions)]}
          reactions={reactions}
          draft={condition}
          onChange={setCondition}
        />
        {problem && <p role="alert">{failure()}</p>}
        <button type="submit" disabled={pending}>
          {pending ? t('editor.saving') : t('editor.save')}
        </button>
      </form>
    </IssuesContext>
  )

  function failure() {
    if (issues.length > 0) return t('editor.rejected')
    const problemForm = problem?.form
    if (!problemForm) return t('editor.rejected')
    return problemForm.key === 'errors.http'
      ? t(problemForm.key, problemForm.values)
      : t(problemForm.key)
  }
}

/** The name, and the refusals that concern the workflow as a whole. */
function WorkflowName({ value, onChange }: { value: string; onChange: (name: string) => void }) {
  const { t } = useTranslation()
  const issues = useIssues()
  return (
    <>
      <IssueList messages={issues.others(['name'])} />
      <Field
        label={t('editor.name')}
        error={issues.of('name')}
        required
        maxLength={100}
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
    </>
  )
}
