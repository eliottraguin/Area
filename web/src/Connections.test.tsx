import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { createI18n, I18nextProvider } from '@area/i18n'
import catalogue from '../../api/fixtures/listServices/200.json'
import ServiceList from './ServiceList'
import { SessionContext, type Session } from './session'

// jsdom opens no tab: by default the browser refuses, and the page shows a link.
beforeEach(() => {
  vi.spyOn(window, 'open').mockReturnValue(null)
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

const session: Session = {
  token: 'secret-token',
  expires_at: '2099-01-01T00:00:00Z',
  account: { id: '5f0c9d1e-8a4b-4c2f-9b6e-1d3a7e5f2c10', email: 'ada@example.test' },
}

type Subscription = { service_id: string; status: 'active' | 'reconnect_required'; reason?: string }
type Sent = { method: string; path: string; authorization: string | null; body?: unknown }

/**
 * A server that remembers the subscriptions. `onPut` answers the subscribe
 * request and may change them; a delete removes the service.
 */
function stubServer(
  subscriptions: Subscription[],
  onPut: (service: string, list: Subscription[]) => Response = () => new Response(null, { status: 500 }),
) {
  const sent: Sent[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      const { pathname } = new URL(request.url)
      if (pathname === '/services') return Response.json(catalogue)
      const body = request.method === 'PUT' ? await request.json() : undefined
      sent.push({ method: request.method, path: pathname, authorization: request.headers.get('Authorization'), body })
      const service = pathname.split('/')[2] ?? ''
      if (request.method === 'GET') return Response.json({ subscriptions })
      if (request.method === 'PUT') return onPut(service, subscriptions)
      subscriptions.splice(0, subscriptions.length, ...subscriptions.filter((item) => item.service_id !== service))
      return new Response(null, { status: 204 })
    }),
  )
  return sent
}

function renderList(path = '/services', expire = vi.fn()) {
  render(
    <I18nextProvider i18n={createI18n('en')}>
      <MemoryRouter initialEntries={[path]}>
        <SessionContext value={{ session, expired: false, signIn() {}, signOut() {}, expire }}>
          <ServiceList apiBaseUrl="http://api.test" />
        </SessionContext>
      </MemoryRouter>
    </I18nextProvider>,
  )
  return expire
}

const card = (name: string) => screen.getByRole('heading', { name }).closest('article')!
const consent = (url: string) => Response.json({ authorization_url: url }, { status: 202 })

/**
 * Comes back to the tab until `check` passes. The page starts listening in an
 * effect, which can run after the consent link shows up: a single focus event
 * could be lost.
 */
const comeBackUntil = (check: () => void) =>
  waitFor(() => {
    fireEvent.focus(window)
    check()
  })

test('opens the consent in a new tab, then shows the service as connected when the user comes back', async () => {
  const subscriptions: Subscription[] = []
  const sent = stubServer(subscriptions, () => consent('https://github.com/login/oauth/authorize?state=x'))
  renderList()
  fireEvent.click(await screen.findByRole('button', { name: 'Connect GitHub' }))

  const link = await screen.findByRole('link', { name: 'Authorize GitHub (opens in a new tab)' })
  expect(link.getAttribute('href')).toBe('https://github.com/login/oauth/authorize?state=x')
  expect(link.getAttribute('target')).toBe('_blank')
  expect(link.getAttribute('rel')).toContain('noopener')
  expect(sent.find((request) => request.method === 'PUT')).toEqual({
    method: 'PUT',
    path: '/subscriptions/github',
    authorization: 'Bearer secret-token',
    body: { return_url: `${window.location.origin}/services` },
  })

  // The user agreed in the other tab, then comes back to this one.
  subscriptions.push({ service_id: 'github', status: 'active' })
  await comeBackUntil(() => expect(within(card('GitHub')).getByText('Connected')).toBeDefined())
  expect(screen.queryByRole('link', { name: /Authorize GitHub/ })).toBeNull()
  expect(screen.getByRole('button', { name: 'Disconnect GitHub' })).toBeDefined()
})

test('opens the consent page in a new tab from the click itself', async () => {
  const tab = { opener: {}, location: { href: '' }, close: vi.fn() }
  const open = vi.spyOn(window, 'open').mockReturnValue(tab as unknown as Window)
  stubServer([], () => consent('https://github.com/login/oauth/authorize?state=x'))
  renderList()
  fireEvent.click(await screen.findByRole('button', { name: 'Connect GitHub' }))
  await waitFor(() => expect(tab.location.href).toBe('https://github.com/login/oauth/authorize?state=x'))
  expect(open).toHaveBeenCalledWith('about:blank', '_blank')
  expect(tab.opener).toBeNull()
  expect(screen.queryByRole('link', { name: /Authorize GitHub/ })).toBeNull()
})

test('closes the empty tab when the service cannot be connected', async () => {
  const tab = { opener: {}, location: { href: '' }, close: vi.fn() }
  vi.spyOn(window, 'open').mockReturnValue(tab as unknown as Window)
  stubServer([], () => new Response(null, { status: 404 }))
  renderList()
  fireEvent.click(await screen.findByRole('button', { name: 'Connect GitHub' }))
  await screen.findByRole('alert')
  expect(tab.close).toHaveBeenCalled()
})

test('keeps the consent link while the list is reloaded', async () => {
  stubServer([], () => consent('https://github.com/login/oauth/authorize'))
  renderList()
  fireEvent.click(await screen.findByRole('button', { name: 'Connect GitHub' }))
  await screen.findByRole('link', { name: /Authorize GitHub/ })
  await comeBackUntil(() => expect(vi.mocked(fetch).mock.calls.length).toBeGreaterThanOrEqual(4))
  expect(screen.getByRole('link', { name: /Authorize GitHub/ })).toBeDefined()
})

test('connects at once a service that needs no consent', async () => {
  const subscriptions: Subscription[] = []
  stubServer(subscriptions, (service, list) => {
    list.push({ service_id: service, status: 'active' })
    return Response.json({ service_id: service, status: 'active' })
  })
  renderList()
  fireEvent.click(await screen.findByRole('button', { name: 'Connect Slack' }))
  expect(await within(card('Slack')).findByText('Connected')).toBeDefined()
  expect(screen.queryByRole('link', { name: /Authorize/ })).toBeNull()
})

test('offers to reconnect a service whose access is gone', async () => {
  stubServer([{ service_id: 'slack', status: 'reconnect_required', reason: 'grant_revoked' }], () =>
    consent('https://slack.com/oauth'),
  )
  renderList()
  fireEvent.click(await screen.findByRole('button', { name: 'Reconnect Slack' }))
  expect(await screen.findByRole('link', { name: 'Authorize Slack (opens in a new tab)' })).toBeDefined()
})

test('asks before disconnecting, and the user can change their mind', async () => {
  const sent = stubServer([{ service_id: 'github', status: 'active' }])
  renderList()
  fireEvent.click(await screen.findByRole('button', { name: 'Disconnect GitHub' }))
  expect(screen.getByText('Disconnect GitHub? The workflows that use it will stop running.')).toBeDefined()

  fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(screen.queryByText(/will stop running/)).toBeNull()
  expect(sent.some((request) => request.method === 'DELETE')).toBe(false)
})

test('disconnects a service once confirmed', async () => {
  const sent = stubServer([{ service_id: 'github', status: 'active' }])
  renderList()
  fireEvent.click(await screen.findByRole('button', { name: 'Disconnect GitHub' }))
  const group = screen.getByRole('group', { name: 'Disconnect GitHub' })
  fireEvent.click(within(group).getByRole('button', { name: 'Disconnect GitHub' }))

  expect(await within(card('GitHub')).findByText('Not connected')).toBeDefined()
  expect(screen.getByRole('button', { name: 'Connect GitHub' })).toBeDefined()
  expect(sent.find((request) => request.method === 'DELETE')).toMatchObject({
    path: '/subscriptions/github',
    authorization: 'Bearer secret-token',
  })
})

test('says when the service cannot be connected and lets the user try again', async () => {
  stubServer([], () => Response.json({ title: 'Not Found', status: 404 }, { status: 404 }))
  renderList()
  fireEvent.click(await screen.findByRole('button', { name: 'Connect Slack' }))
  expect((await screen.findByRole('alert')).textContent).toBe('This service cannot be connected.')
  expect((screen.getByRole('button', { name: 'Connect Slack' }) as HTMLButtonElement).disabled).toBe(false)
})

test('refuses a consent address that is not a web address', async () => {
  stubServer([], () => consent('javascript:alert(1)'))
  renderList()
  fireEvent.click(await screen.findByRole('button', { name: 'Connect GitHub' }))
  expect((await screen.findByRole('alert')).textContent).toBe(
    'The answer cannot be read. Check the server address.',
  )
  expect(screen.queryByRole('link', { name: /Authorize/ })).toBeNull()
})

test('ends the session when the server refuses the token of a connection', async () => {
  stubServer([], () => Response.json({ title: 'Unauthorized', status: 401 }, { status: 401 }))
  const expire = renderList()
  fireEvent.click(await screen.findByRole('button', { name: 'Connect GitHub' }))
  await waitFor(() => expect(expire).toHaveBeenCalled())
})

test.each([
  ['connected', 'Access granted. Go back to the tab where you started; you can close this one.'],
  ['insufficient_scope', 'Some permissions are missing. Return to Services and grant all requested permissions to connect.'],
  ['denied', 'Access was not granted, so nothing was connected.'],
  ['reconnect_required', 'The service did not give a lasting access. Try connecting it again.'],
])('tells the user what happened when the provider sends them back (%s)', async (outcome, message) => {
  stubServer([])
  renderList(`/services?oauth=${outcome}`)
  expect(await screen.findByText(message)).toBeDefined()
})

test('ignores an outcome it does not know', async () => {
  stubServer([])
  renderList('/services?oauth=whatever')
  await screen.findByRole('heading', { name: 'GitHub' })
  expect(screen.queryByText(/Access/)).toBeNull()
})

test('renews an active Gmail grant without disconnecting the mailbox', async () => {
  const sent = stubServer([{ service_id: 'gmail', status: 'active' }], () =>
    consent('https://accounts.google.com/authorize'),
  )
  renderList()
  fireEvent.click(await screen.findByRole('button', { name: 'Reconnect Gmail' }))
  const link = await screen.findByRole('link', { name: 'Authorize Gmail (opens in a new tab)' })
  expect(link.getAttribute('href')).toBe('https://accounts.google.com/authorize')
  expect(sent.filter(({ method }) => method !== 'GET').map(({ method }) => method)).toEqual(['PUT'])
  expect(within(card('Gmail')).getByText('Connected')).toBeDefined()
})
