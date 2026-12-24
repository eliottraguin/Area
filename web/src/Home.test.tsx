import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { createI18n, I18nextProvider } from '@area/i18n'
import catalogue from '../../api/fixtures/listServices/200.json'
import Home from './Home'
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

function renderHome(signedIn: boolean) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      const { pathname } = new URL(request.url)
      if (pathname === '/services') return Response.json(catalogue)
      if (pathname === '/workflows')
        return Response.json({
          workflows: [
            { id: 'a', name: 'One', enabled: true },
            { id: 'b', name: 'Two', enabled: false },
          ],
        })
      if (pathname === '/subscriptions')
        return Response.json({ subscriptions: [{ service_id: 'github', status: 'active' }] })
      return Response.json({ version: 'v1.2.3', commit: '9f1731e0c2b5a4b1d7a3e8f6c4d2b0a9e8f7c6d5' })
    }),
  )
  render(
    <I18nextProvider i18n={createI18n('en')}>
      <MemoryRouter>
        <SessionContext.Provider
          value={{
            session: signedIn ? session : undefined,
            expired: false,
            signIn: () => {},
            signOut: () => {},
            expire: () => {},
          }}
        >
          <Home apiBaseUrl="http://api.test" />
        </SessionContext.Provider>
      </MemoryRouter>
    </I18nextProvider>,
  )
}

test('shows a signed-in user where they stand and where to go', async () => {
  renderHome(true)
  expect(screen.getByRole('link', { name: 'Create a workflow' }).getAttribute('href')).toBe('/workflows/new')
  expect(screen.getByRole('link', { name: 'Connect your services' }).getAttribute('href')).toBe('/services')
  expect(screen.queryByRole('link', { name: 'Create an account' })).toBeNull()
  expect(await screen.findByText('1 / 2')).toBeDefined()
  expect(await screen.findByText('Server v1.2.3 (9f1731e)')).toBeDefined()
  const connected = screen.getByText('Services connected').nextElementSibling
  await waitFor(() => expect(connected?.textContent).toBe('1'))
})

test('presents AREA to a visitor: examples, services and the steps', async () => {
  renderHome(false)
  expect(screen.getByRole('link', { name: 'Create an account' }).getAttribute('href')).toBe('/register')
  expect(screen.queryByRole('heading', { name: 'Your activity' })).toBeNull()
  expect(screen.getAllByRole('link', { name: 'Build this' })).toHaveLength(3)
  expect(screen.getAllByRole('link', { name: 'Build this' })[0].getAttribute('href')).toBe('/register')
  expect(screen.getByRole('heading', { name: 'How it works' })).toBeDefined()
  for (const service of catalogue.services) {
    const name = await screen.findByText(service.name, { selector: 'strong' })
    expect(name.closest('li')?.textContent).toContain(
      `Actions ${service.actions.length} · REActions ${service.reactions.length}`,
    )
  }
  expect(await screen.findByText('Server v1.2.3 (9f1731e)')).toBeDefined()
})
