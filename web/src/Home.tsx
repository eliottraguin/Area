import { useCallback } from 'react'
import { Link } from 'react-router'
import { createApiClient, toResult } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import ServiceIcon from './ServiceIcon'
import { useApi } from './useApi'
import { useSession } from './session'
import './home.css'

const services = ['gmail', 'github', 'slack']
const steps = ['connect', 'build', 'run'] as const

/** Tells a visitor what AREA does, and sends a signed-in user to their work. */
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
    <section className="home" aria-labelledby="home-title">
      <h2 id="home-title">{t('home.title')}</h2>
      <p className="lead">{t('home.intro')}</p>
      <p className="logos" aria-hidden="true">
        {services.map((id) => (
          <ServiceIcon key={id} id={id} />
        ))}
      </p>
      <p>{t('home.example')}</p>

      {session ? (
        <>
          <p>{t('home.welcome')}</p>
          <p className="actions">
            <Link className="primary" to="/services">
              {t('home.toServices')}
            </Link>
            <Link className="primary" to="/workflows">
              {t('home.toWorkflows')}
            </Link>
          </p>
        </>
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

      <h3>{t('home.stepsTitle')}</h3>
      <ol>
        {steps.map((step) => (
          <li key={step}>{t(`home.steps.${step}`)}</li>
        ))}
      </ol>

      <p className="box" role="status">
        {!result && t('server.loading')}
        {result && !result.ok && t('server.unreachable')}
        {result?.ok &&
          t('server.version', {
            version: `${result.data.version} (${result.data.commit.slice(0, 7)})`,
          })}
      </p>
    </section>
  )
}
