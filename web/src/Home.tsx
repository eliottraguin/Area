import { useCallback } from 'react'
import { Link } from 'react-router'
import { createApiClient, toResult } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import ServiceIcon from './ServiceIcon'
import { useApi } from './useApi'
import { useSession } from './session'
import { useSubscriptions } from './useSubscriptions'
import './home.css'

const steps = ['connect', 'build', 'run'] as const
const examples = [
  { id: 'mailIssue', from: 'gmail', to: 'github' },
  { id: 'issueMessage', from: 'github', to: 'slack' },
  { id: 'mailMessage', from: 'gmail', to: 'slack' },
] as const

/** Tells a visitor what AREA does, and shows a signed-in user where they stand. */
export default function Home({ apiBaseUrl }: { apiBaseUrl: string }) {
  const { t } = useTranslation()
  const { session } = useSession()
  const { result } = useApi(
    useCallback(
      (signal: AbortSignal) =>
        toResult(createApiClient(apiBaseUrl).GET('/version', { signal }), {
          isValid: (data) => typeof data.commit === 'string',
        }),
      [apiBaseUrl],
    ),
  )

  return (
    <div className="home">
      <section className="hero" aria-labelledby="home-title">
        <div>
          <h2 id="home-title">{t('home.title')}</h2>
          <p className="lead">{t('home.intro')}</p>
        </div>
        <figure className="flow">
          <div className="flow-card" aria-hidden="true">
            <p className="flow-kind">{t('home.trigger')}</p>
            <p>
              <ServiceIcon id="gmail" />
              {t('home.mailReceived')}
            </p>
          </div>
          <div className="connector" aria-hidden="true" />
          <div className="flow-card" aria-hidden="true">
            <p className="flow-kind">{t('home.reaction')}</p>
            <p>
              <ServiceIcon id="slack" />
              {t('home.messagePost')}
            </p>
          </div>
          <figcaption>{t('home.exampleCaption')}</figcaption>
        </figure>
      </section>

      <div className="start">
        {session ? (
          <p className="actions">
            <Link className="primary" to="/workflows/new">
              {t('home.newWorkflow')}
            </Link>
            <Link to="/workflows">{t('home.toWorkflows')}</Link>
          </p>
        ) : (
          <>
            <p>{t('home.visitor')}</p>
            <p className="actions">
              <Link className="primary" to="/register">
                {t('nav.register')}
              </Link>
              <Link to="/login">{t('nav.login')}</Link>
            </p>
          </>
        )}
      </div>

      {session && <Dashboard apiBaseUrl={apiBaseUrl} token={session.token} />}

      <section aria-labelledby="examples-title">
        <h3 id="examples-title">{t('home.examplesTitle')}</h3>
        <div className="cards">
          {examples.map(({ id, from, to }) => (
            <article key={id}>
              <p className="chain" aria-hidden="true">
                <ServiceIcon id={from} />
                <span>→</span>
                <ServiceIcon id={to} />
              </p>
              <h4>{t(`home.examples.${id}.title`)}</h4>
              <p>{t(`home.examples.${id}.text`)}</p>
              <Link to={session ? '/workflows/new' : '/register'}>{t('home.tryExample')}</Link>
            </article>
          ))}
        </div>
      </section>

      <Catalogue apiBaseUrl={apiBaseUrl} />

      <section aria-labelledby="steps-title">
        <h3 id="steps-title">{t('home.stepsTitle')}</h3>
        <ol className="steps">
          {steps.map((step) => (
            <li key={step}>{t(`home.steps.${step}`)}</li>
          ))}
        </ol>
      </section>

      <p className="box" role="status">
        {!result && t('server.loading')}
        {result && !result.ok && t('server.unreachable')}
        {result?.ok &&
          t('server.version', {
            version: `${result.data.version} (${result.data.commit.slice(0, 7)})`,
          })}
      </p>
    </div>
  )
}

/** The services of the server, with what each offers. Nothing when they cannot be read. */
function Catalogue({ apiBaseUrl }: { apiBaseUrl: string }) {
  const { t } = useTranslation()
  const { result } = useApi(
    useCallback(
      (signal: AbortSignal) =>
        toResult(createApiClient(apiBaseUrl).GET('/services', { signal }), {
          isValid: (data) => Array.isArray(data.services),
        }),
      [apiBaseUrl],
    ),
  )
  if (!result?.ok || result.data.services.length === 0) return null
  return (
    <section aria-labelledby="catalogue-title">
      <h3 id="catalogue-title">{t('home.servicesTitle')}</h3>
      <ul className="logos">
        {result.data.services.map((service) => (
          <li key={service.id}>
            <ServiceIcon id={service.id} />
            <strong>{service.name}</strong>
            <span>
              {t('services.actions')} {service.actions.length} · {t('services.reactions')}{' '}
              {service.reactions.length}
            </span>
          </li>
        ))}
      </ul>
    </section>
  )
}

/** How many workflows run and services are connected, for the signed-in user. */
function Dashboard({ apiBaseUrl, token }: { apiBaseUrl: string; token: string }) {
  const { t } = useTranslation()
  const { expire } = useSession()
  const workflows = useApi(
    useCallback(
      async (signal: AbortSignal) => {
        const answer = await toResult(
          createApiClient(apiBaseUrl).GET('/workflows', {
            headers: { Authorization: `Bearer ${token}` },
            signal,
          }),
          { isValid: (data) => Array.isArray(data.workflows) },
        )
        if (!answer.ok && answer.error.kind === 'http' && answer.error.status === 401) expire()
        return answer
      },
      [apiBaseUrl, token, expire],
    ),
  ).result
  const subscriptions = useSubscriptions(apiBaseUrl).list

  const enabled = workflows?.ok ? workflows.data.workflows.filter((item) => item.enabled).length : undefined
  const total = workflows?.ok ? workflows.data.workflows.length : undefined
  const connected = subscriptions?.filter((item) => item.status === 'active').length

  return (
    <section aria-labelledby="dashboard-title">
      <h3 id="dashboard-title">{t('home.dashboardTitle')}</h3>
      <dl className="stats">
        <div>
          <dt>{t('home.activeWorkflows')}</dt>
          <dd>{enabled === undefined ? '–' : `${enabled} / ${total}`}</dd>
          <Link to="/workflows">{t('home.toWorkflows')}</Link>
        </div>
        <div>
          <dt>{t('home.connectedServices')}</dt>
          <dd>{connected ?? '–'}</dd>
          <Link to="/services">{t('home.toServices')}</Link>
        </div>
      </dl>
    </section>
  )
}
