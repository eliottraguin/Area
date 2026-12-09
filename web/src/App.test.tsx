import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { createI18n, I18nextProvider, type Language } from '@area/i18n'
import catalogue from '../../api/fixtures/listServices/200.json'
import App from './App'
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

const answer = (response: Response) => () => Promise.resolve(response)

function renderApp(language: Language = 'en') {
  render(
    <I18nextProvider i18n={createI18n(language)}>
      <App apiBaseUrl="http://api.test" />
    </I18nextProvider>,
  )
}

test('shows the server version and the services', async () => {
  stubServices(answer(Response.json(catalogue)))
  renderApp()
  expect(await screen.findByRole('heading', { name: 'GitHub' })).toBeDefined()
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
