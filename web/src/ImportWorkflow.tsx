import { useEffect } from 'react'
import { Link, Navigate, useLocation } from 'react-router'
import { createApiClient, type Schemas } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import { useCatalogue, useServiceCatalogue } from './catalogue'
import Checklist from './Checklist'
import { KeptOpen } from './keptOpen'
import { options } from './nodeDraft'
import { useSession } from './session'
import { Form } from './WorkflowEditor'
import { fromWorkflow } from './workflowDraft'

type Template = Schemas['WorkflowTemplate']

/** The editor, filled from a file, with what is left to do beside it. */
export default function ImportWorkflow({ apiBaseUrl }: { apiBaseUrl: string }) {
  const { t } = useTranslation()
  const { session } = useSession()
  const location = useLocation()
  const template = (location.state as { template?: Template } | null)?.template

  // The address alone holds no file.
  if (!template) return <Navigate to="/workflows" replace />
  return (
    <section aria-labelledby="editor-title">
      <h2 id="editor-title">{t('templates.title')}</h2>
      {session ? (
        <Review
          key={location.key}
          apiBaseUrl={apiBaseUrl}
          token={session.token}
          template={template}
        />
      ) : (
        <p>
          <Link to="/login">{t('subscriptions.signIn')}</Link> {t('editor.signInReason')}
        </p>
      )}
    </section>
  )
}

type ReviewProps = { apiBaseUrl: string; token: string; template: Template }

function Review({ apiBaseUrl, token, template }: ReviewProps) {
  const { t } = useTranslation()
  const { expire } = useSession()
  const { capability: describe } = useCatalogue()
  const { result, retry } = useServiceCatalogue(apiBaseUrl)
  const refused =
    result && !result.ok && result.error.kind === 'http' && result.error.status === 401
  useEffect(() => {
    if (refused) expire()
  }, [refused, expire])

  if (!result) return <p role="status">{t('services.loading')}</p>
  if (!result.ok) {
    return (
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
    )
  }

  const { services } = result.data
  const actions = options(services, 'actions', describe)
  const reactions = options(services, 'reactions', describe)
  const initial = fromWorkflow(template.workflow, actions, reactions)
  if (!initial) return <p role="alert">{t('editor.unsupported')}</p>
  return (
    // The steps with something to fill are not folded.
    <KeptOpen value={template.inputs.map((input) => input.node_id)}>
      <Form
        apiBaseUrl={apiBaseUrl}
        token={token}
        initial={initial}
        actions={actions}
        reactions={reactions}
        importing={(workflow) =>
          createApiClient(apiBaseUrl).POST('/workflows/import', {
            body: { template, workflow },
            headers: { Authorization: `Bearer ${token}` },
          })
        }
        aside={(draft) => (
          <Checklist
            apiBaseUrl={apiBaseUrl}
            draft={draft}
            inputs={template.inputs}
            services={services}
            choices={[...actions, ...reactions]}
          />
        )}
      />
    </KeptOpen>
  )
}
