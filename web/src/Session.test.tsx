import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { createI18n, I18nextProvider } from '@area/i18n'
import App from './App'
import SessionProvider from './SessionProvider'

beforeEach(() => {
  vi.stubGlobal('localStorage', window.localStorage)
})

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  localStorage.clear()
  sessionStorage.clear()
})

type Call = { method: string; path: string; authorization: string | null; body?: unknown }

const session = (expiresAt: string) => ({
  token: 'secret-token',
  expires_at: expiresAt,
  account: { id: '5f0c9d1e-8a4b-4c2f-9b6e-1d3a7e5f2c10', email: 'ada@example.test' },
})
const inOneDay = () => new Date(Date.now() + 24 * 3600 * 1000).toISOString()
const unauthorized = () =>
  Response.json({ title: 'Unauthorized', status: 401 }, { status: 401, headers: { 'Content-Type': 'application/problem+json' } })

/** Answers the sign-in and sign-out requests with `signIn`, and keeps every request. */
function stubApi(signIn: () => Response) {
  const calls: Call[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      const { pathname } = new URL(request.url)
      const call: Call = {
        method: request.method,
        path: pathname,
        authorization: request.headers.get('Authorization'),
      }
      if (request.method === 'POST') call.body = await request.json()
      calls.push(call)
      if (pathname === '/sessions' && request.method === 'POST') return signIn()
      if (pathname === '/sessions/current') return new Response(null, { status: 204 })
      return Response.json({ version: 1, services: [] })
    }),
  )
  return calls
}

function renderApp(path = '/login') {
  render(
    <I18nextProvider i18n={createI18n('en')}>
      <MemoryRouter initialEntries={[path]}>
        <SessionProvider apiBaseUrl="http://api.test">
          <App apiBaseUrl="http://api.test" />
        </SessionProvider>
      </MemoryRouter>
    </I18nextProvider>,
  )
}

const navigation = () => within(screen.getByRole('navigation', { name: 'Main navigation' }))

function fillAndSubmit() {
  fireEvent.change(screen.getByLabelText('Email address'), { target: { value: 'ada@example.test' } })
  fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'correct horse battery' } })
  fireEvent.click(screen.getByRole('button', { name: 'Sign in' }))
}

test('signs in, shows who is connected and goes to the home page', async () => {
  const calls = stubApi(() => Response.json(session(inOneDay()), { status: 201 }))
  renderApp()
  fillAndSubmit()

  expect(await screen.findByText('Signed in as ada@example.test')).toBeDefined()
  expect(await screen.findByRole('heading', { name: 'Automate your services' })).toBeDefined()
  expect(navigation().queryByRole('link', { name: 'Sign in' })).toBeNull()
  expect(calls[0]).toMatchObject({
    method: 'POST',
    path: '/sessions',
    body: { email: 'ada@example.test', password: 'correct horse battery' },
  })
})

test('takes the user back to the page they were on before signing in', async () => {
  stubApi(() => Response.json(session(inOneDay()), { status: 201 }))
  renderApp('/workflows')
  fireEvent.click(navigation().getByRole('link', { name: 'Sign in' }))
  fillAndSubmit()
  expect(await screen.findByRole('heading', { name: 'Workflows' })).toBeDefined()
  expect(screen.queryByRole('heading', { name: 'Sign in' })).toBeNull()
})

test('keeps the session over a reload, in this tab only', async () => {
  stubApi(() => Response.json(session(inOneDay()), { status: 201 }))
  renderApp()
  fillAndSubmit()
  await screen.findByText('Signed in as ada@example.test')
  // Never in the local storage, which every tab shares and which is kept for good.
  expect(JSON.stringify({ ...localStorage })).not.toContain('secret-token')

  cleanup()
  renderApp('/')
  expect(await screen.findByText('Signed in as ada@example.test')).toBeDefined()
})

test('forgets the session when the user signs out', async () => {
  stubApi(() => Response.json(session(inOneDay()), { status: 201 }))
  renderApp()
  fillAndSubmit()
  await screen.findByText('Signed in as ada@example.test')
  fireEvent.click(screen.getByRole('button', { name: 'Sign out' }))
  expect(JSON.stringify({ ...sessionStorage })).not.toContain('secret-token')

  cleanup()
  renderApp('/')
  expect(screen.queryByText('Signed in as ada@example.test')).toBeNull()
})

test('does not restore a session that has run out', async () => {
  sessionStorage.setItem(
    'area.session:http://api.test',
    JSON.stringify(session(new Date(Date.now() - 1000).toISOString())),
  )
  stubApi(() => new Response(null, { status: 500 }))
  renderApp('/')
  expect(screen.queryByText('Signed in as ada@example.test')).toBeNull()
})

test('says the credentials are wrong without saying which one, and keeps the input', async () => {
  stubApi(unauthorized)
  renderApp()
  fillAndSubmit()
  expect((await screen.findByRole('alert')).textContent).toBe(
    'The email address or the password is wrong, or the account is not confirmed yet.',
  )
  expect((screen.getByLabelText('Email address') as HTMLInputElement).value).toBe('ada@example.test')
  expect(screen.queryByText(/Signed in as/)).toBeNull()
})

test('signs out and revokes the session with its token', async () => {
  const calls = stubApi(() => Response.json(session(inOneDay()), { status: 201 }))
  renderApp()
  fillAndSubmit()
  fireEvent.click(await screen.findByRole('button', { name: 'Sign out' }))

  expect(screen.queryByText(/Signed in as/)).toBeNull()
  expect(navigation().getByRole('link', { name: 'Sign in' })).toBeDefined()
  expect(calls.find((call) => call.method === 'DELETE')).toMatchObject({
    method: 'DELETE',
    path: '/sessions/current',
    authorization: 'Bearer secret-token',
  })
})

test('signs out even when the server cannot be reached', async () => {
  stubApi(() => Response.json(session(inOneDay()), { status: 201 }))
  renderApp()
  fillAndSubmit()
  const button = await screen.findByRole('button', { name: 'Sign out' })
  vi.stubGlobal('fetch', vi.fn(() => Promise.reject(new TypeError('Failed to fetch'))))
  fireEvent.click(button)
  expect(screen.queryByText(/Signed in as/)).toBeNull()
})

test('ends the session when it expires and says so on the login page', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date'] })
  stubApi(() => Response.json(session(new Date(Date.now() + 60_000).toISOString()), { status: 201 }))
  renderApp()
  fillAndSubmit()
  await act(() => vi.advanceTimersByTimeAsync(10))
  expect(screen.getByText('Signed in as ada@example.test')).toBeDefined()

  await act(() => vi.advanceTimersByTimeAsync(60_000))
  expect(screen.queryByText(/Signed in as/)).toBeNull()
  fireEvent.click(navigation().getByRole('link', { name: 'Sign in' }))
  expect(screen.getByText('Your session has expired. Sign in again.')).toBeDefined()
})

test('does not offer the login page to someone who is signed in', async () => {
  stubApi(() => Response.json(session(inOneDay()), { status: 201 }))
  renderApp()
  fillAndSubmit()
  await screen.findByText('Signed in as ada@example.test')
  expect(screen.queryByRole('heading', { name: 'Sign in' })).toBeNull()
})
