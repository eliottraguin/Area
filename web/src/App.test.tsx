import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { createI18n, I18nextProvider, type Language } from '@area/i18n'
import App from './App'
import { initialLanguage } from './language'

// The contract fixture. A glob, so that the type check of the image build,
// which has no api/ folder, does not need the file.
const [catalogue] = Object.values(
  import.meta.glob('../../api/fixtures/listServices/200.json', { eager: true, import: 'default' }),
)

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

test('lists the services of the contract fixture', async () => {
  stubServices(answer(Response.json(catalogue)))
  renderApp()
  expect(screen.getByText('Loading the services…')).toBeDefined()
  expect(await screen.findByRole('heading', { name: 'GitHub' })).toBeDefined()
  expect(screen.getByText('Create an issue')).toBeDefined()
  expect(await screen.findByText('Server v1.2.3 (9f1731e)')).toBeDefined()
})

test('says when there is no service', async () => {
  stubServices(answer(Response.json({ services: [] })))
  renderApp()
  expect(await screen.findByText('No service is available yet.')).toBeDefined()
})

test('reports an API error and tries again', async () => {
  stubServices(answer(Response.json({ title: 'Unavailable', status: 503 }, { status: 503 })))
  renderApp()
  expect((await screen.findByRole('alert')).textContent).toBe(
    'The server answered with an error (503).',
  )
  stubServices(answer(Response.json(catalogue)))
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
  expect(await screen.findByRole('heading', { name: 'Slack' })).toBeDefined()
})

test('reports an unreachable server', async () => {
  stubServices(() => Promise.reject(new TypeError('network down')))
  renderApp()
  expect((await screen.findByRole('alert')).textContent).toBe('The server cannot be reached.')
})

test('is translated in French', async () => {
  stubServices(answer(Response.json({ services: [] })))
  renderApp('fr')
  expect(await screen.findByText('Aucun service n’est encore disponible.')).toBeDefined()
  expect(document.documentElement.lang).toBe('fr')
})

test('switches the language and remembers it', async () => {
  stubServices(answer(Response.json({ services: [] })))
  renderApp('en')
  fireEvent.change(screen.getByRole('combobox', { name: 'Language' }), { target: { value: 'fr' } })
  expect(await screen.findByText('Aucun service n’est encore disponible.')).toBeDefined()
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
