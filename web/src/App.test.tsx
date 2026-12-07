import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import App from './App'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function stubFetch(response: Response | Error) {
  vi.stubGlobal(
    'fetch',
    vi.fn((request: Request) => {
      if (response instanceof Error) return Promise.reject(response)
      if (request.url.endsWith('/services')) {
        return Promise.resolve(Response.json({ version: 1, services: [] }))
      }
      return Promise.resolve(response)
    }),
  )
}

test('shows the server version reported by the API', async () => {
  stubFetch(
    Response.json({ version: 'v1.2.3', commit: '9f1731e0c2b5a4b1d7a3e8f6c4d2b0a9e8f7c6d5' }),
  )
  render(<App apiBaseUrl="http://api.test" />)
  expect(await screen.findByText('Server v1.2.3 (9f1731e)')).toBeDefined()
})

test('reports an unreachable server', async () => {
  stubFetch(new TypeError('network down'))
  render(<App apiBaseUrl="http://api.test" />)
  expect(await screen.findByText('The server cannot be reached.')).toBeDefined()
})
