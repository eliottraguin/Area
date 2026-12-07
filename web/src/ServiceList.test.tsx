import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
// The response of the server: go test fails if it no longer gives this one.
import catalogue from '../../api/fixtures/listServices/200.json'
import ServiceList from './ServiceList'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function stubFetch(response: Response) {
  vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(response)))
}

test('lists the services and the identifiers of the catalogue', async () => {
  stubFetch(Response.json(catalogue))
  render(<ServiceList apiBaseUrl="http://api.test" />)
  expect(await screen.findByRole('heading', { name: 'GitHub' })).toBeDefined()
  expect(screen.getByRole('heading', { name: 'Gmail' })).toBeDefined()
  expect(screen.getByRole('heading', { name: 'Slack' })).toBeDefined()
  for (const id of [
    'gmail/message.received',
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
  render(<ServiceList apiBaseUrl="http://api.test" />)
  expect(await screen.findByText('No service is available.')).toBeDefined()
})

test('reports an API error', async () => {
  stubFetch(Response.json({ title: 'Internal Server Error', status: 500 }, { status: 500 }))
  render(<ServiceList apiBaseUrl="http://api.test" />)
  expect(await screen.findByRole('alert')).toBeDefined()
})

test('loads the services again on retry', async () => {
  vi.stubGlobal(
    'fetch',
    vi
      .fn()
      .mockRejectedValueOnce(new TypeError('network down'))
      .mockResolvedValueOnce(Response.json(catalogue)),
  )
  render(<ServiceList apiBaseUrl="http://api.test" />)
  fireEvent.click(await screen.findByRole('button', { name: 'Retry' }))
  expect(await screen.findByRole('heading', { name: 'GitHub' })).toBeDefined()
  expect(screen.queryByRole('alert')).toBeNull()
})
