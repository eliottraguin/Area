import { useCallback, useEffect, useState } from 'react'
import { Link, useLocation } from 'react-router'
import { createApiClient, toResult, type ApiError, type Schemas } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import Select from './Select'
import { useSession } from './session'
import { useApi } from './useApi'
import { useSubmit } from './useSubmit'
import ImportButton from './ImportButton'
import { matches, useWorkflowTexts, type StatusFilter } from './workflowSearch'

type Workflow = Schemas['WorkflowSummary']

export default function WorkflowList({ apiBaseUrl }: { apiBaseUrl: string }) {
  const { t } = useTranslation()
  const { session } = useSession()
  const imported = (useLocation().state as { imported?: string } | null)?.imported

  return (
    <section aria-labelledby="workflows-title">
      <h2 id="workflows-title">{t('workflows.title')}</h2>
      {session ? (
        <>
          <div className="row">
            <Link className="primary" to="/workflows/new">{t('workflows.create')}</Link>
            <ImportButton />
          </div>
          {imported && <p role="status">{t('templates.done', { name: imported })}</p>}
          <Workflows key={session.token} apiBaseUrl={apiBaseUrl} token={session.token} />
        </>
      ) : (
        <p>
          <Link to="/login">{t('subscriptions.signIn')}</Link> {t('workflows.signInReason')}
        </p>
      )}
    </section>
  )
}

function Workflows({ apiBaseUrl, token }: { apiBaseUrl: string; token: string }) {
  const { t } = useTranslation()
  const { expire } = useSession()
  const { result, retry } = useApi(
    useCallback(
      (signal: AbortSignal) =>
        toResult(
          createApiClient(apiBaseUrl).GET('/workflows', {
            headers: { Authorization: `Bearer ${token}` },
            signal,
          }),
          {
            isValid: (data) =>
              Array.isArray(data.workflows) &&
              data.workflows.every((item) => typeof item?.id === 'string'),
          },
        ),
      [apiBaseUrl, token],
    ),
  )
  // The last list stays on screen while the next one loads, so that the button
  // just pressed does not vanish.
  const [list, setList] = useState<Workflow[]>()
  if (result?.ok && list !== result.data.workflows) setList(result.data.workflows)

  const [query, setQuery] = useState('')
  const [status, setStatus] = useState<StatusFilter>('all')
  const searching = query.trim() !== ''
  const { texts, ready } = useWorkflowTexts(apiBaseUrl, token, list ?? [], searching)
  const shown = list?.filter((workflow) => matches(workflow, query, status, texts))

  const refused = result && !result.ok && result.error.kind === 'http' && result.error.status === 401
  useEffect(() => {
    if (refused) expire()
  }, [refused, expire])

  return (
    <>
      {!result && !list && <p role="status">{t('workflows.loading')}</p>}
      {result && !result.ok && (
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
      )}
      {list?.length === 0 && <p role="status">{t('workflows.empty')}</p>}
      {list && list.length > 0 && (
        <form role="search" className="search" onSubmit={(event) => event.preventDefault()}>
          <p>
            <label htmlFor="workflow-search">{t('workflows.search')}</label>
            <br />
            <input
              id="workflow-search"
              type="search"
              value={query}
              placeholder={t('workflows.searchHint')}
              onChange={(event) => setQuery(event.target.value)}
            />
          </p>
          <p>
            <label htmlFor="workflow-status">{t('workflows.filter')}</label>
            <br />
            <Select
              id="workflow-status"
              value={status}
              onChange={(value) => setStatus(value as StatusFilter)}
              choices={[
                { value: 'all', label: t('workflows.all') },
                { value: 'enabled', label: t('workflows.onlyEnabled') },
                { value: 'disabled', label: t('workflows.onlyDisabled') },
              ]}
            />
          </p>
        </form>
      )}
      {searching && !ready && <p role="status">{t('workflows.searching')}</p>}
      {shown?.length === 0 && list && list.length > 0 && (
        <p role="status">{t('workflows.noMatch')}</p>
      )}
      {shown?.map((workflow) => (
        <WorkflowCard
          key={workflow.id}
          workflow={workflow}
          apiBaseUrl={apiBaseUrl}
          token={token}
          onChanged={retry}
        />
      ))}
    </>
  )
}

type CardProps = {
  workflow: Workflow
  apiBaseUrl: string
  token: string
  onChanged: () => void
}

function WorkflowCard({ workflow, apiBaseUrl, token, onChanged }: CardProps) {
  const { t } = useTranslation()
  const { expire } = useSession()
  const { pending, problem, submit } = useSubmit()
  const [error, setError] = useState<ApiError>()
  const [exportFailed, setExportFailed] = useState(false)
  const { id, name, enabled } = workflow

  async function toggle() {
    const done = await submit(async () => {
      setError(undefined)
      const result = await toResult(
        createApiClient(apiBaseUrl).PATCH('/workflows/{workflow_id}', {
          params: { path: { workflow_id: id } },
          body: { enabled: !enabled },
          headers: { Authorization: `Bearer ${token}` },
        }),
      )
      if (!result.ok) {
        setError(result.error)
        if (result.error.kind === 'http' && result.error.status === 401) expire()
      }
      return result
    })
    if (done) onChanged()
  }

  async function exportFile() {
    setExportFailed(false)
    const result = await toResult(
      createApiClient(apiBaseUrl).GET('/workflows/{workflow_id}/export', {
        params: { path: { workflow_id: id } },
        headers: { Authorization: `Bearer ${token}` },
      }),
    )
    if (result.ok) download(`${name}.area.json`, result.data)
    else {
      setExportFailed(true)
      if (result.error.kind === 'http' && result.error.status === 401) expire()
    }
  }

  const form = problem?.form
  return (
    <article>
      <h3>{name}</h3>
      <p className="state">{enabled ? t('workflows.enabled') : t('workflows.disabled')}</p>
      <p>
        <Link to={`/workflows/${id}`}>{t('workflows.edit', { name })}</Link>
      </p>
      <div className="row">
        <button type="button" disabled={pending} onClick={toggle}>
          {t(enabled ? 'workflows.disable' : 'workflows.enable', { name })}
        </button>
        <button
          type="button"
          className="quiet export"
          aria-label={t('templates.exportName', { name })}
          onClick={exportFile}
        >
          {t('templates.export')}
        </button>
      </div>
      {exportFailed && <p role="alert">{t('templates.exportFailed')}</p>}
      {isNotSubscribed(error) ? (
        <p role="alert">{t('workflows.notSubscribed')}</p>
      ) : (
        problem && (
          <p role="alert">
            {!form
              ? t('errors.http', { status: 422 })
              : form.key === 'errors.http'
                ? t(form.key, form.values)
                : t(form.key)}
          </p>
        )
      )}
    </article>
  )
}

// The 422 problem lists what was rejected; the base type does not describe it.
function isNotSubscribed(error?: ApiError) {
  if (error?.kind !== 'http' || error.status !== 422) return false
  const problem = error.problem as { errors?: { code?: string }[] } | undefined
  return Array.isArray(problem?.errors) && problem.errors.some((item) => item?.code === 'not_subscribed')
}

/** Hands a document to the browser to save. */
function download(filename: string, content: unknown) {
  const url = URL.createObjectURL(
    new Blob([JSON.stringify(content, null, 2)], { type: 'application/json' }),
  )
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.click()
  URL.revokeObjectURL(url)
}
