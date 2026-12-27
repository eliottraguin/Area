import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
// The response of the server: go test fails if it no longer gives this one.
import catalogue from '../../api/fixtures/listServices/200.json'
import { MemoryRouter } from 'react-router'
import { createI18n, I18nextProvider } from '@area/i18n'
import ServiceList from './ServiceList'
import { SessionContext } from './session'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function stubFetch(response: Response) {
  vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(response)))
}

function renderList() {
  render(
    <I18nextProvider i18n={createI18n('en')}>
      <MemoryRouter>
        <SessionContext
          value={{ expired: false, signIn() {}, signOut() {}, expire() {} }}
        >
          <ServiceList apiBaseUrl="http://api.test" />
        </SessionContext>
      </MemoryRouter>
    </I18nextProvider>,
  )
}

test('lists the services and the identifiers of the catalogue', async () => {
  stubFetch(Response.json(catalogue))
  renderList()
  expect(await screen.findByRole('heading', { name: 'GitHub' })).toBeDefined()
  expect(screen.getByRole('heading', { name: 'Gmail' })).toBeDefined()
  expect(screen.getByRole('heading', { name: 'Slack' })).toBeDefined()
  for (const id of [
    'gmail/message.received',
    'gmail/mail.send',
    'gmail/mail.response',
    'github/issue.opened',
    'github/issue.create',
    'github/issue.comment',
    'slack/message.posted',
    'slack/message.post',
  ]) {
    expect(screen.getByText(id)).toBeDefined()
  }
})

test('says when no service is available', async () => {
  stubFetch(Response.json({ version: 1, services: [] }))
  renderList()
  expect(await screen.findByText('No service is available.')).toBeDefined()
})

test('reports an API error', async () => {
  stubFetch(Response.json({ title: 'Internal Server Error', status: 500 }, { status: 500 }))
  renderList()
  expect((await screen.findByRole('alert')).textContent).toBe(
    'The server answered with an error (500).',
  )
})

test('reports an answer without a catalogue', async () => {
  stubFetch(Response.json({}))
  renderList()
  expect(await screen.findByRole('alert')).toBeDefined()
  expect(screen.getByRole('button', { name: 'Retry' })).toBeDefined()
})

test('loads the services again on retry', async () => {
  vi.stubGlobal(
    'fetch',
    vi
      .fn()
      .mockRejectedValueOnce(new TypeError('network down'))
      .mockResolvedValueOnce(Response.json(catalogue)),
  )
  renderList()
  fireEvent.click(await screen.findByRole('button', { name: 'Retry' }))
  expect(await screen.findByRole('heading', { name: 'GitHub' })).toBeDefined()
  expect(screen.queryByRole('alert')).toBeNull()
})

test('asks a visitor to sign in instead of showing connections', async () => {
  stubFetch(Response.json(catalogue))
  renderList()
  await screen.findByRole('heading', { name: 'GitHub' })
  expect(screen.getByRole('link', { name: 'Sign in' }).getAttribute('href')).toBe('/login')
  expect(screen.queryByText('Not connected')).toBeNull()
  expect(fetch).toHaveBeenCalledTimes(1)
})
