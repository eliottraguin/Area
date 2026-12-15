import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { createI18n, I18nextProvider, type Language } from '@area/i18n'
import catalogue from '../../api/fixtures/listServices/200.json'
import App from './App'
import SessionProvider from './SessionProvider'
import { initialLanguage } from './language'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  localStorage.clear()
})

const version = { version: 'v1.2.3', commit: '9f1731e0c2b5a4b1d7a3e8f6c4d2b0a9e8f7c6d5' }

function stubServices(services: () => Promise<Response>) {
  vi.stubGlobal(
    'fetch',
    vi.fn((request: Request) =>
      request.url.endsWith('/version') ? Promise.resolve(Response.json(version)) : services(),
    ),
  )
}

const answer = (response: Response) => () => Promise.resolve(response.clone())

function renderApp(language: Language = 'en', path = '/services') {
  render(
    <I18nextProvider i18n={createI18n(language)}>
      <MemoryRouter initialEntries={[path]}>
        <SessionProvider apiBaseUrl="http://api.test">
          <App apiBaseUrl="http://api.test" />
        </SessionProvider>
      </MemoryRouter>
    </I18nextProvider>,
  )
}

test('shows the server version on the home page', async () => {
  stubServices(answer(Response.json(catalogue)))
  renderApp('en', '/')
  expect(await screen.findByText('Server v1.2.3 (9f1731e)')).toBeDefined()
})

test('shows the services on their own page', async () => {
  stubServices(answer(Response.json(catalogue)))
  renderApp()
  expect(await screen.findByRole('heading', { name: 'GitHub' })).toBeDefined()
})

test('moves between pages from the navigation', async () => {
  stubServices(answer(Response.json(catalogue)))
  renderApp('en', '/')
  const navigation = screen.getByRole('navigation', { name: 'Main navigation' })
  expect(within(navigation).getByRole('link', { name: 'Home' }).getAttribute('aria-current')).toBe('page')
  fireEvent.click(within(navigation).getByRole('link', { name: 'Services' }))
  expect(await screen.findByRole('heading', { name: 'GitHub' })).toBeDefined()
  expect(within(navigation).getByRole('link', { name: 'Services' }).getAttribute('aria-current')).toBe('page')
})

test('tells when a page does not exist and offers the way back', async () => {
  stubServices(answer(Response.json(catalogue)))
  renderApp('en', '/nowhere')
  expect(screen.getByRole('heading', { name: 'Page not found' })).toBeDefined()
  fireEvent.click(screen.getByRole('link', { name: 'Back to the home page' }))
  expect(await screen.findByText('Server v1.2.3 (9f1731e)')).toBeDefined()
})

test('is translated in French', async () => {
  stubServices(answer(Response.json({ version: 1, services: [] })))
  renderApp('fr')
  expect(await screen.findByText('Aucun service n’est disponible.')).toBeDefined()
  expect(document.documentElement.lang).toBe('fr')
})

test('switches the language and remembers it', async () => {
  stubServices(answer(Response.json({ version: 1, services: [] })))
  renderApp('en')
  fireEvent.change(screen.getByRole('combobox', { name: 'Language' }), { target: { value: 'fr' } })
  expect(await screen.findByText('Aucun service n’est disponible.')).toBeDefined()
  expect(screen.getByRole('combobox', { name: 'Langue' })).toBeDefined()
  expect(document.documentElement.lang).toBe('fr')
  // What the next load of the page starts with.
  expect(initialLanguage()).toBe('fr')
})

test('follows the browser until a language is chosen', () => {
  vi.stubGlobal('navigator', { languages: ['fr-FR'] })
  expect(initialLanguage()).toBe('fr')
  localStorage.setItem('area.language', 'en')
  expect(initialLanguage()).toBe('en')
})

test('presents AREA to a visitor and offers to register or sign in', async () => {
  stubServices(answer(Response.json(catalogue)))
  renderApp('en', '/')
  expect(screen.getByRole('heading', { name: 'Automate your services' })).toBeDefined()
  expect(screen.getByText(/When something happens in one of them/)).toBeDefined()
  const home = screen.getByRole('region', { name: 'Automate your services' })
  expect(within(home).getByRole('link', { name: 'Create an account' }).getAttribute('href')).toBe('/register')
  expect(within(home).getByRole('link', { name: 'Sign in' }).getAttribute('href')).toBe('/login')
  expect(within(home).queryByRole('link', { name: 'Your workflows' })).toBeNull()
})
