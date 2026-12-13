import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { createI18n, I18nextProvider } from '@area/i18n'
import { SessionContext, type Session } from './session'
import WorkflowList from './WorkflowList'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const session: Session = {
  token: 'secret-token',
  expires_at: '2099-01-01T00:00:00Z',
  account: { id: '5f0c9d1e-8a4b-4c2f-9b6e-1d3a7e5f2c10', email: 'ada@example.test' },
}

const workflow = { id: '0b8e6a52-3f1d-4a97-b2c4-9e5d7f1a6c38', name: 'Bug mails', enabled: false }

function renderList(patch: () => Response) {
  const requests: Request[] = []
  let enabled = false
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      requests.push(request.clone())
      if (request.method !== 'PATCH') return Response.json({ workflows: [{ ...workflow, enabled }] })
      const answer = patch()
      if (answer.ok) enabled = true
      return answer
    }),
  )
  render(
    <I18nextProvider i18n={createI18n('en')}>
      <MemoryRouter>
        <SessionContext value={{ session, expired: false, signIn() {}, signOut() {}, expire() {} }}>
          <WorkflowList apiBaseUrl="http://api.test" />
        </SessionContext>
      </MemoryRouter>
    </I18nextProvider>,
  )
  return requests
}

test('lists the workflows and enables one', async () => {
  const requests = renderList(() => Response.json({ ...workflow, enabled: true }))

  fireEvent.click(await screen.findByRole('button', { name: 'Enable Bug mails' }))
  expect(await screen.findByRole('button', { name: 'Disable Bug mails' })).toBeDefined()

  const sent = requests.find((request) => request.method === 'PATCH')!
  expect(new URL(sent.url).pathname).toBe(`/workflows/${workflow.id}`)
  expect(sent.headers.get('Authorization')).toBe('Bearer secret-token')
  expect(await sent.json()).toEqual({ enabled: true })
})

test('asks to connect the services when enabling is refused', async () => {
  renderList(() =>
    Response.json(
      { title: 'Rejected', status: 422, errors: [{ code: 'not_subscribed', field: 'service_id' }] },
      { status: 422 },
    ),
  )

  fireEvent.click(await screen.findByRole('button', { name: 'Enable Bug mails' }))
  expect(
    await screen.findByText('Connect the services this workflow uses before enabling it.'),
  ).toBeDefined()
  expect(screen.getByText('Disabled')).toBeDefined()
})
