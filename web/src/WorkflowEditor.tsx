import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type FormEvent,
  type ReactNode,
} from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import {
  createApiClient,
  toResult,
  type ApiError,
  type ApiResult,
  type Schemas,
} from '@area/api-client'
import { useTranslation } from '@area/i18n'
import { useCatalogue, useServiceCatalogue } from './catalogue'
import { blanks } from './blanks'
import Checklist from './Checklist'
import ConditionFields from './ConditionFields'
import { examples, fromExample, type Example } from './examples'
import Field from './Field'
import IssueList from './IssueList'
import NodeFields from './NodeFields'
import { options, type Option } from './nodeDraft'
import ReactionList from './ReactionList'
import { useSession } from './session'
import { useApi } from './useApi'
import { useSubmit } from './useSubmit'
import { useOutputs } from './values'
import { fromWorkflow, newWorkflow, toBody, type FormDraft } from './workflowDraft'
import { IssuesContext, issuesOf, useIssues } from './workflowIssues'

/** Creates a workflow, or edits the one named in the address. */
export default function WorkflowEditor({ apiBaseUrl }: { apiBaseUrl: string }) {
  const { t } = useTranslation()
  const { session } = useSession()
  const { workflowId } = useParams()
  // A new workflow can start from an example of the home page.
  const [search] = useSearchParams()
  const example = workflowId
    ? undefined
    : examples.find((item) => item.id === search.get('example'))

  return (
    <section aria-labelledby="editor-title">
      <h2 id="editor-title">{t(workflowId ? 'editor.editTitle' : 'editor.title')}</h2>
      {session ? (
        <Editor
          key={workflowId ?? example?.id ?? ''}
          apiBaseUrl={apiBaseUrl}
          token={session.token}
          workflowId={workflowId}
          example={example}
        />
      ) : (
        <p>
          <Link to="/login">{t('subscriptions.signIn')}</Link> {t('editor.signInReason')}
        </p>
      )}
    </section>
  )
}

type EditorProps = { apiBaseUrl: string; token: string; workflowId?: string }

/** Loads the catalogue, and the workflow to edit, before showing the form. */
function Editor({ apiBaseUrl, token, workflowId, example }: EditorProps & { example?: Example }) {
  const { t } = useTranslation()
  const { expire } = useSession()
  const { capability: describe } = useCatalogue()
  const catalogue = useServiceCatalogue(apiBaseUrl)
  const saved = useApi(
    useCallback(
      async (signal: AbortSignal): Promise<ApiResult<Schemas['Workflow'] | null>> => {
        if (!workflowId) return { ok: true, data: null }
        return toResult(
          createApiClient(apiBaseUrl).GET('/workflows/{workflow_id}', {
            params: { path: { workflow_id: workflowId } },
            headers: { Authorization: `Bearer ${token}` },
            signal,
          }),
          {
            isValid: (data) =>
              typeof data.name === 'string' &&
              typeof data.trigger?.parameters === 'object' &&
              Array.isArray(data.reactions),
          },
        )
      },
      [apiBaseUrl, token, workflowId],
    ),
  )
  const failed = [catalogue.result, saved.result].find((result) => result && !result.ok)
  const refused =
    failed && !failed.ok && failed.error.kind === 'http' && failed.error.status === 401
  useEffect(() => {
    if (refused) expire()
  }, [refused, expire])

  if (failed && !failed.ok) {
    return (
      <>
        <p role="alert">
          {failed.error.kind === 'http'
            ? t('errors.http', { status: failed.error.status })
            : t(`errors.${failed.error.kind}`)}
        </p>
        <button
          type="button"
          onClick={() => {
            catalogue.retry()
            saved.retry()
          }}
        >
          {t('services.retry')}
        </button>
      </>
    )
  }
  if (!catalogue.result?.ok || !saved.result?.ok) {
    return <p role="status">{t(workflowId ? 'workflows.loading' : 'services.loading')}</p>
  }

  const actions = options(catalogue.result.data.services, 'actions', describe)
  const reactions = options(catalogue.result.data.services, 'reactions', describe)
  const workflow = saved.result.data
  const suggested =
    example &&
    fromExample(example, t(`home.examples.${example.id}.title`), actions, reactions)
  const initial = workflow
    ? fromWorkflow(workflow, actions, reactions)
    : (suggested ?? newWorkflow())
  if (!initial) return <p role="alert">{t('editor.unsupported')}</p>
  const { services } = catalogue.result.data
  const choices = [...actions, ...reactions]
  return (
    <Form
      apiBaseUrl={apiBaseUrl}
      token={token}
      workflowId={workflowId}
      initial={initial}
      actions={actions}
      reactions={reactions}
      // An example leaves things to do, shown as for an imported workflow.
      aside={
        suggested &&
        ((draft) => (
          <Checklist
            apiBaseUrl={apiBaseUrl}
            draft={draft}
            inputs={blanks(suggested, choices)}
            services={services}
            choices={choices}
          />
        ))
      }
    />
  )
}

type FormProps = EditorProps & {
  initial: FormDraft
  actions: Option[]
  reactions: Option[]
  /** The form holds a file to import, sent this way and not as a new workflow. */
  importing?: (workflow: Schemas['WorkflowDraft']) => Parameters<typeof toResult>[0]
  /** What is left to do, beside the form. Its empty fields then stand out. */
  aside?: (draft: FormDraft) => ReactNode
}

export function Form({
  apiBaseUrl,
  token,
  workflowId,
  initial,
  actions,
  reactions,
  importing,
  aside,
}: FormProps) {
  const { t } = useTranslation()
  const { expire } = useSession()
  const navigate = useNavigate()
  const { pending, problem, submit } = useSubmit()
  const [error, setError] = useState<ApiError>()
  const [draft, setDraft] = useState(initial)
  const { name, trigger, steps, condition } = draft
  const set = (change: Partial<FormDraft>) => setDraft((current) => ({ ...current, ...change }))
  const issues = issuesOf(error)
  const outputsOf = useOutputs()
  const fromTrigger = outputsOf([trigger], actions, { numbered: false })
  const form = useRef<HTMLFormElement>(null)
  // A refused save brings the reader to the first thing to correct.
  useEffect(() => {
    if (issuesOf(error).length === 0) return
    form.current?.querySelector<HTMLElement>('[aria-invalid="true"], [data-issue]')?.focus()
  }, [error])

  async function save(event: FormEvent) {
    event.preventDefault()
    const body = toBody(draft, actions, reactions)
    if (!body) return
    const saved = await submit(async () => {
      setError(undefined)
      const client = createApiClient(apiBaseUrl)
      const headers = { Authorization: `Bearer ${token}` }
      const result = await toResult(
        importing
          ? importing(body)
          : workflowId
          ? client.PUT('/workflows/{workflow_id}', {
              params: { path: { workflow_id: workflowId } },
              body,
              headers,
            })
          : client.POST('/workflows', { body, headers }),
      )
      if (!result.ok) {
        setError(result.error)
        if (result.error.kind === 'http' && result.error.status === 401) expire()
      }
      return result
    })
    if (saved) navigate('/workflows', { state: importing && { imported: body.name } })
  }

  const content = (
    <IssuesContext value={issues}>
      <form
        className={aside ? 'editor guided' : 'editor'}
        ref={form}
        onSubmit={save}
        aria-busy={pending}
      >
        <WorkflowName value={name} onChange={(name) => set({ name })} />
        <NodeFields legend={t('editor.trigger')} choices={actions} draft={trigger} onChange={(trigger) => set({ trigger })} />
        <div className="connector" aria-hidden="true" />
        <ReactionList
          legend={t('editor.reactions')}
          prefix="step"
          choices={reactions}
          nodes={steps}
          onChange={(steps) => set({ steps })}
          // With a condition, its branches may hold all the reactions.
          minimum={condition.enabled ? 0 : 1}
          optional={condition.enabled}
          values={fromTrigger}
        />
        <ConditionFields
          values={[...fromTrigger, ...outputsOf(steps, reactions, { numbered: true })]}
          reactions={reactions}
          draft={condition}
          onChange={(condition) => set({ condition })}
        />
        {problem && <p role="alert">{failure()}</p>}
        <button type="submit" disabled={pending}>
          {pending ? t('editor.saving') : t(importing ? 'templates.save' : 'editor.save')}
        </button>
      </form>
    </IssuesContext>
  )

  if (!aside) return content
  return (
    <div className="review">
      {content}
      {aside(draft)}
    </div>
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
