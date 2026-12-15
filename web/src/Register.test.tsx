import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { createI18n, I18nextProvider } from '@area/i18n'
import Confirm from './Confirm'
import Register from './Register'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

type Call = { path: string; body: unknown }

/** Answers each API request in turn and keeps what was sent. */
function stubApi(...answers: (Response | Promise<Response>)[]) {
  const calls: Call[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      calls.push({ path: new URL(request.url).pathname, body: await request.json() })
      return answers[calls.length - 1] ?? new Response(null, { status: 500 })
    }),
  )
  return calls
}

const problem = (status: number, errors?: { code: string; field: string }[]) =>
  Response.json({ title: 'Problem', status, errors }, { status, headers: { 'Content-Type': 'application/problem+json' } })

function renderRegister(start = '/register') {
  render(
    <I18nextProvider i18n={createI18n('en')}>
      <MemoryRouter initialEntries={[start]}>
        <Routes>
          <Route path="/register" element={<Register apiBaseUrl="http://api.test" />} />
          <Route path="/confirm" element={<Confirm apiBaseUrl="http://api.test" />} />
        </Routes>
      </MemoryRouter>
    </I18nextProvider>,
  )
}

function type(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

function fillRegistration() {
  type('Email address', 'ada@example.test')
  type('Password', 'correct horse battery')
}

test('registers, then confirms on its own page with the code and the password', async () => {
  const calls = stubApi(new Response(null, { status: 202 }), new Response(null, { status: 204 }))
  renderRegister()
  fillRegistration()
  fireEvent.click(screen.getByRole('button', { name: 'Create the account' }))

  // The code is asked on its own page, which knows the address and not the password.
  expect(await screen.findByRole('heading', { name: 'Confirm your account' })).toBeDefined()
  expect(screen.getByText(/ada@example\.test/)).toBeDefined()
  expect((screen.getByLabelText('Email address') as HTMLInputElement).value).toBe('ada@example.test')
  expect((screen.getByLabelText('Password') as HTMLInputElement).value).toBe('')

  type('Confirmation code', '038451')
  type('Password', 'correct horse battery')
  fireEvent.click(screen.getByRole('button', { name: 'Confirm the account' }))

  expect(await screen.findByText('Your account is confirmed.')).toBeDefined()
  // The focus moves in an effect, which can run after the text shows up.
  await waitFor(() => expect(document.activeElement?.textContent).toBe('Confirm your account'))
  expect(screen.getByRole('link', { name: 'Sign in' }).getAttribute('href')).toBe('/login')
  expect(calls).toEqual([
    { path: '/accounts', body: { email: 'ada@example.test', password: 'correct horse battery' } },
    {
      path: '/accounts/confirm',
      body: { email: 'ada@example.test', code: '038451', password: 'correct horse battery' },
    },
  ])
})

test('shows what the server rejects and keeps what was typed', async () => {
  stubApi(problem(422, [{ code: 'invalid_email', field: 'email' }]))
  renderRegister()
  fillRegistration()
  fireEvent.click(screen.getByRole('button', { name: 'Create the account' }))

  const error = await screen.findByText('Enter a valid email address.')
  const email = screen.getByLabelText('Email address') as HTMLInputElement
  expect(email.getAttribute('aria-invalid')).toBe('true')
  expect(email.getAttribute('aria-describedby')).toContain(error.id)
  expect(email.value).toBe('ada@example.test')
  expect((screen.getByLabelText('Password') as HTMLInputElement).value).toBe('correct horse battery')
})

test('sends a registration only once while it is pending', async () => {
  let answer: (response: Response) => void = () => {}
  const calls = stubApi(new Promise((resolve) => (answer = resolve)))
  renderRegister()
  fillRegistration()
  const form = screen.getByRole('button', { name: 'Create the account' }).closest('form')!
  fireEvent.submit(form)
  fireEvent.submit(form)
  const button = await screen.findByRole('button', { name: 'Creating the account…' })
  expect((button as HTMLButtonElement).disabled).toBe(true)
  answer(new Response(null, { status: 202 }))
  await screen.findByRole('heading', { name: 'Confirm your account' })
  expect(calls).toHaveLength(1)
})

test('tells the user to wait after too many attempts', async () => {
  stubApi(problem(429))
  renderRegister()
  fillRegistration()
  fireEvent.click(screen.getByRole('button', { name: 'Create the account' }))
  expect((await screen.findByRole('alert')).textContent).toBe('Too many attempts. Wait a minute, then try again.')
})

test('explains a wrong confirmation code and lets the user retry', async () => {
  stubApi(
    new Response(null, { status: 202 }),
    problem(422, [{ code: 'invalid_confirmation', field: 'code' }]),
    new Response(null, { status: 204 }),
  )
  renderRegister()
  fillRegistration()
  fireEvent.click(screen.getByRole('button', { name: 'Create the account' }))
  await screen.findByRole('heading', { name: 'Confirm your account' })

  type('Confirmation code', '111111')
  type('Password', 'correct horse battery')
  fireEvent.click(screen.getByRole('button', { name: 'Confirm the account' }))
  expect(await screen.findByText(/The code is wrong or has expired/)).toBeDefined()
  expect((screen.getByLabelText('Confirmation code') as HTMLInputElement).value).toBe('111111')

  type('Confirmation code', '038451')
  fireEvent.click(screen.getByRole('button', { name: 'Confirm the account' }))
  await waitFor(() => expect(screen.getByText('Your account is confirmed.')).toBeDefined())
})

test('lets a user who already has a code go straight to the confirmation', async () => {
  renderRegister()
  fireEvent.click(screen.getByRole('link', { name: 'I already have a confirmation code' }))
  expect(await screen.findByRole('heading', { name: 'Confirm your account' })).toBeDefined()
  expect(screen.getByText(/Enter the six-digit code received by email/)).toBeDefined()
})

test('opens the confirmation page directly, and goes back to the registration', async () => {
  renderRegister('/confirm')
  expect(screen.getByRole('heading', { name: 'Confirm your account' })).toBeDefined()
  expect((screen.getByLabelText('Email address') as HTMLInputElement).value).toBe('')
  fireEvent.click(screen.getByRole('link', { name: 'Back' }))
  expect(await screen.findByRole('heading', { name: 'Create an account' })).toBeDefined()
})

test('reports an unreachable server', async () => {
  vi.stubGlobal('fetch', vi.fn(() => Promise.reject(new TypeError('Failed to fetch'))))
  renderRegister()
  fillRegistration()
  fireEvent.click(screen.getByRole('button', { name: 'Create the account' }))
  expect((await screen.findByRole('alert')).textContent).toBe('The server cannot be reached.')
})
