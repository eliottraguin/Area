import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Link } from 'react-router'
import { createApiClient, toResult } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import Field from './Field'
import type { FieldMessage } from './formErrors'
import { useSubmit } from './useSubmit'

type Step = 'register' | 'confirm' | 'done'

/**
 * Creating an account takes two steps: the address and password, then the code
 * sent to that address. The password stays in this component's memory so the
 * second step can send it again; it never reaches the URL or the history.
 */
export default function Register({ apiBaseUrl }: { apiBaseUrl: string }) {
  const { t } = useTranslation()
  const [step, setStep] = useState<Step>('register')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const registration = useSubmit()
  const confirmation = useSubmit()
  const { problem, pending } = step === 'register' ? registration : confirmation
  const [sentTo, setSentTo] = useState<string>()

  // A new step is a new form: put the reader at its title.
  const title = useRef<HTMLHeadingElement>(null)
  const first = useRef(true)
  useEffect(() => {
    if (first.current) first.current = false
    else title.current?.focus()
  }, [step])

  const client = createApiClient(apiBaseUrl)
  const message = (key?: FieldMessage) => (key ? t(key) : undefined)

  async function register(event: FormEvent) {
    event.preventDefault()
    const sent = await registration.submit(() =>
      toResult(client.POST('/accounts', { body: { email, password } }), { expectsBody: false }),
    )
    if (sent) {
      setSentTo(email)
      setStep('confirm')
    }
  }

  async function confirm(event: FormEvent) {
    event.preventDefault()
    const confirmed = await confirmation.submit(() =>
      toResult(client.POST('/accounts/confirm', { body: { email, code, password } }), {
        expectsBody: false,
      }),
    )
    if (confirmed) {
      setPassword('')
      setCode('')
      setStep('done')
    }
  }

  if (step === 'done') {
    return (
      <section className="narrow" aria-labelledby="register-title">
        <h2 id="register-title" ref={title} tabIndex={-1}>
          {t('register.title')}
        </h2>
        <p role="status">{t('confirm.done')}</p>
        <p>
          <Link to="/login">{t('confirm.signIn')}</Link>
        </p>
      </section>
    )
  }

  const emailField = (
    <Field
      label={t('register.email')}
      type="email"
      name="email"
      autoComplete="email"
      required
      maxLength={254}
      value={email}
      onChange={(event) => setEmail(event.target.value)}
      error={message(problem?.fields.email)}
    />
  )
  const passwordField = (
    <Field
      label={t('register.password')}
      hint={t('register.passwordHint')}
      type="password"
      name="password"
      autoComplete={step === 'register' ? 'new-password' : 'current-password'}
      required
      minLength={8}
      maxLength={128}
      value={password}
      onChange={(event) => setPassword(event.target.value)}
      error={message(problem?.fields.password)}
    />
  )
  const form = problem?.form
  const formProblem = form && (
    <p role="alert">{form.key === 'errors.http' ? t(form.key, form.values) : t(form.key)}</p>
  )

  if (step === 'confirm') {
    return (
      <section className="narrow" aria-labelledby="register-title">
        <h2 id="register-title" ref={title} tabIndex={-1}>
          {t('confirm.title')}
        </h2>
        <p>{sentTo ? t('confirm.intro', { email: sentTo }) : t('confirm.introNoEmail')}</p>
        <form onSubmit={confirm} aria-busy={pending}>
          {emailField}
          <Field
            label={t('confirm.code')}
            type="text"
            name="code"
            inputMode="numeric"
            autoComplete="one-time-code"
            required
            pattern="[0-9]{6}"
            maxLength={6}
            value={code}
            onChange={(event) => setCode(event.target.value.trim())}
            error={message(problem?.fields.code)}
          />
          {passwordField}
          {formProblem}
          <button type="submit" disabled={pending}>
            {pending ? t('confirm.submitting') : t('confirm.submit')}
          </button>{' '}
          <button type="button" className="quiet" disabled={pending} onClick={() => setStep('register')}>
            {t('confirm.back')}
          </button>
        </form>
      </section>
    )
  }

  return (
    <section className="narrow" aria-labelledby="register-title">
      <h2 id="register-title" ref={title} tabIndex={-1}>
        {t('register.title')}
      </h2>
      <form onSubmit={register} aria-busy={pending}>
        {emailField}
        {passwordField}
        {formProblem}
        <button type="submit" disabled={pending}>
          {pending ? t('register.submitting') : t('register.submit')}
        </button>
      </form>
      <p>
        <button
          type="button"
          className="quiet"
          onClick={() => {
            setSentTo(undefined)
            setStep('confirm')
          }}
        >
          {t('register.haveCode')}
        </button>
      </p>
    </section>
  )
}
