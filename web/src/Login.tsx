import { useState, type FormEvent } from 'react'
import { Link, Navigate } from 'react-router'
import { createApiClient, toResult } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import Field from './Field'
import { useSession } from './session'
import { useSubmit } from './useSubmit'

/** `returnTo` is the page the user was on before the sign-in. */
export default function Login({ apiBaseUrl, returnTo }: { apiBaseUrl: string; returnTo: string }) {
  const { t } = useTranslation()
  const { session, expired, signIn } = useSession()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const { pending, problem, submit } = useSubmit()

  // Nothing to do here once signed in.
  if (session) return <Navigate to={returnTo} replace />

  async function signInWithForm(event: FormEvent) {
    event.preventDefault()
    await submit(async () => {
      const result = await toResult(
        createApiClient(apiBaseUrl).POST('/sessions', { body: { email, password } }),
        {
          isValid: (data) =>
            typeof data.token === 'string' &&
            typeof data.expires_at === 'string' &&
            typeof data.account?.email === 'string',
        },
      )
      if (result.ok) signIn(result.data)
      return result
    })
  }

  const form = problem?.form
  return (
    <section className="narrow" aria-labelledby="login-title">
      <h2 id="login-title">{t('login.title')}</h2>
      {expired && <p role="status">{t('login.expired')}</p>}
      <form onSubmit={signInWithForm} aria-busy={pending}>
        <Field
          label={t('login.email')}
          type="email"
          name="email"
          autoComplete="email"
          required
          maxLength={254}
          value={email}
          onChange={(event) => setEmail(event.target.value)}
        />
        <Field
          label={t('login.password')}
          type="password"
          name="password"
          autoComplete="current-password"
          required
          maxLength={128}
          value={password}
          onChange={(event) => setPassword(event.target.value)}
        />
        {form && <p role="alert">{form.key === 'errors.http' ? t(form.key, form.values) : t(form.key)}</p>}
        <button type="submit" disabled={pending}>
          {pending ? t('login.submitting') : t('login.submit')}
        </button>
      </form>
      <p>
        {t('login.noAccount')} <Link to="/register">{t('nav.register')}</Link>
      </p>
    </section>
  )
}
