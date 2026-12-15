import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { createI18n, I18nextProvider } from '@area/i18n'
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
    vi.fn(async () => Response.json({ version: 'v1.2.3', commit: '9f1731e0c2b5a4b1d7a3e8f6c4d2b0a9e8f7c6d5' })),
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

test('links a signed-in user to their services and workflows', async () => {
  renderHome(true)
  expect(screen.getByRole('link', { name: 'Connect your services' }).getAttribute('href')).toBe('/services')
  expect(screen.getByRole('link', { name: 'Your workflows' }).getAttribute('href')).toBe('/workflows')
  expect(screen.queryByRole('link', { name: 'Create an account' })).toBeNull()
  expect(await screen.findByText('Server v1.2.3 (9f1731e)')).toBeDefined()
})

test('explains how AREA works to a visitor', async () => {
  renderHome(false)
  expect(screen.getByRole('heading', { name: 'How it works' })).toBeDefined()
  expect(screen.getAllByRole('listitem')).toHaveLength(3)
  expect(screen.queryByRole('link', { name: 'Your workflows' })).toBeNull()
  expect(await screen.findByText('Server v1.2.3 (9f1731e)')).toBeDefined()
})
