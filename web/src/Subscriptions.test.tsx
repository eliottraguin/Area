import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { createI18n, I18nextProvider } from '@area/i18n'
import catalogue from '../../api/fixtures/listServices/200.json'
import ServiceList from './ServiceList'
import { SessionContext, type Session } from './session'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const session: Session = {
  token: 'secret-token',
  expires_at: '2099-01-01T00:00:00Z',
  account: { id: '5f0c9d1e-8a4b-4c2f-9b6e-1d3a7e5f2c10', email: 'ada@example.test' },
}

const subscriptions = (list: object[]) => Response.json({ subscriptions: list })

/** Serves the catalogue and the given answer to the subscription request. */
function stubApi(answer: () => Response | Promise<Response>) {
  const requests: Request[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      requests.push(request)
      return new URL(request.url).pathname === '/subscriptions' ? answer() : Response.json(catalogue)
    }),
  )
  return requests
}

function renderList(expire = vi.fn()) {
  render(
    <I18nextProvider i18n={createI18n('en')}>
      <MemoryRouter>
        <SessionContext value={{ session, expired: false, signIn() {}, signOut() {}, expire }}>
          <ServiceList apiBaseUrl="http://api.test" />
        </SessionContext>
      </MemoryRouter>
    </I18nextProvider>,
  )
  return expire
}

const card = (name: string) => screen.getByRole('heading', { name }).closest('article')!

test('shows, for each service, whether the user connected it', async () => {
  const requests = stubApi(() =>
    subscriptions([
      { service_id: 'github', status: 'active' },
      { service_id: 'slack', status: 'reconnect_required', reason: 'grant_revoked' },
    ]),
  )
  renderList()
  await screen.findByRole('heading', { name: 'GitHub' })

  expect(await within(card('GitHub')).findByText('Connected')).toBeDefined()
  expect(within(card('Slack')).getByText('Reconnection required. The access was revoked at the service.')).toBeDefined()
  expect(within(card('Gmail')).getByText('Not connected')).toBeDefined()
  expect(screen.queryByRole('link', { name: 'Sign in' })).toBeNull()

  const asked = requests.find((request) => new URL(request.url).pathname === '/subscriptions')!
  expect(asked.method).toBe('GET')
  expect(asked.headers.get('Authorization')).toBe('Bearer secret-token')
})

test('says when the connections cannot be loaded and tries again', async () => {
  let attempts = 0
  stubApi(() => (attempts++ === 0 ? Response.json({ title: 'Error', status: 500 }, { status: 500 }) : subscriptions([])))
  renderList()
  expect(await screen.findByText('The connected services cannot be loaded.')).toBeDefined()
  // The catalogue is still shown.
  expect(screen.getByRole('heading', { name: 'GitHub' })).toBeDefined()

  fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
  expect(await within(card('GitHub')).findByText('Not connected')).toBeDefined()
  expect(screen.queryByText('The connected services cannot be loaded.')).toBeNull()
})

test('ends the session when the server refuses its token', async () => {
  stubApi(() => Response.json({ title: 'Unauthorized', status: 401 }, { status: 401 }))
  const expire = renderList()
  await screen.findByRole('heading', { name: 'GitHub' })
  await vi.waitFor(() => expect(expire).toHaveBeenCalledTimes(1))
})

test('shows no connection when the answer is not a list', async () => {
  stubApi(() => Response.json({}))
  renderList()
  expect(await screen.findByText('The connected services cannot be loaded.')).toBeDefined()
  expect(screen.queryByText('Not connected')).toBeNull()
})
