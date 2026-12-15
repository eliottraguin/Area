import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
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

const mails = { id: '11111111-1111-4111-8111-111111111111', name: 'Bug mails', enabled: true }
const stars = { id: '22222222-2222-4222-8222-222222222222', name: 'Weekly digest', enabled: false }
const node = (id: string, service_id: string, capability_id: string) => ({
  id,
  service_id,
  capability_id,
  parameters: {},
})
const details: Record<string, unknown> = {
  [mails.id]: {
    ...mails,
    trigger: node('mail', 'gmail', 'message.received'),
    reactions: [node('chat', 'slack', 'message.post')],
  },
  [stars.id]: {
    ...stars,
    trigger: node('star', 'github', 'issue.opened'),
    reactions: [node('chat', 'gmail', 'message.send')],
  },
}

function renderSearch() {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      const id = new URL(request.url).pathname.split('/')[2]
      return Response.json(id ? details[id] : { workflows: [mails, stars] })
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
}

const search = (text: string) =>
  fireEvent.change(screen.getByLabelText('Search a workflow'), { target: { value: text } })
const names = () => screen.queryAllByRole('heading', { level: 3 }).map((item) => item.textContent)

test('searches the workflows by name', async () => {
  renderSearch()
  await screen.findByRole('heading', { name: 'Bug mails' })
  search('digest')
  expect(names()).toEqual(['Weekly digest'])
  search('nothing like it')
  expect(await screen.findByText('No workflow matches.')).toBeDefined()
})

test('searches the workflows by action and by reaction', async () => {
  renderSearch()
  await screen.findByRole('heading', { name: 'Bug mails' })

  search('slack')
  await waitFor(() => expect(names()).toEqual(['Bug mails']))

  search('issue')
  await waitFor(() => expect(names()).toEqual(['Weekly digest']))

  // Gmail is the action of one and the reaction of the other.
  search('gmail')
  await waitFor(() => expect(names()).toEqual(['Bug mails', 'Weekly digest']))
})

test('filters the workflows by enabled or disabled', async () => {
  renderSearch()
  await screen.findByRole('heading', { name: 'Bug mails' })

  fireEvent.change(screen.getByLabelText('Show'), { target: { value: 'enabled' } })
  expect(names()).toEqual(['Bug mails'])
  fireEvent.change(screen.getByLabelText('Show'), { target: { value: 'disabled' } })
  expect(names()).toEqual(['Weekly digest'])
  fireEvent.change(screen.getByLabelText('Show'), { target: { value: 'all' } })
  expect(names()).toHaveLength(2)
})
