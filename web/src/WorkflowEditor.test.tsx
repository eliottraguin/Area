import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { createI18n, I18nextProvider } from '@area/i18n'
import catalogue from '../../api/fixtures/listServices/200.json'
import { SessionContext, type Session } from './session'
import WorkflowEditor from './WorkflowEditor'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const session: Session = {
  token: 'secret-token',
  expires_at: '2099-01-01T00:00:00Z',
  account: { id: '5f0c9d1e-8a4b-4c2f-9b6e-1d3a7e5f2c10', email: 'ada@example.test' },
}

function renderEditor(save: () => Response) {
  const requests: Request[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      if (request.method !== 'POST') return Response.json(catalogue)
      requests.push(request)
      return save()
    }),
  )
  render(
    <I18nextProvider i18n={createI18n('en')}>
      <MemoryRouter initialEntries={['/workflows/new']}>
        <SessionContext value={{ session, expired: false, signIn() {}, signOut() {}, expire() {} }}>
          <Routes>
            <Route path="/workflows/new" element={<WorkflowEditor apiBaseUrl="http://api.test" />} />
            <Route path="/workflows" element={<p>the list</p>} />
          </Routes>
        </SessionContext>
      </MemoryRouter>
    </I18nextProvider>,
  )
  return requests
}

const type = (label: string | RegExp, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } })

async function fill() {
  await screen.findByLabelText('Name')
  type('Name', 'Mails to GitHub')
  type('Trigger', 'gmail/message.received')
  type('Reaction', 'github/issue.create')
  type('repository', 'ada/area-triage')
  type('title', 'A mail')
  fireEvent.click(screen.getByRole('button', { name: 'Save the workflow' }))
}

test('creates a workflow from the catalogue', async () => {
  const requests = renderEditor(() => Response.json({}, { status: 201 }))
  await fill()

  expect(await screen.findByText('the list')).toBeDefined()
  expect(await requests[0].json()).toEqual({
    name: 'Mails to GitHub',
    trigger: { id: 'trigger', service_id: 'gmail', capability_id: 'message.received', parameters: {} },
    reactions: [
      {
        id: 'step1',
        service_id: 'github',
        capability_id: 'issue.create',
        parameters: { repository: 'ada/area-triage', title: 'A mail' },
      },
    ],
  })
})

test('keeps what was typed when the server refuses the workflow', async () => {
  renderEditor(() =>
    Response.json(
      { title: 'Rejected', status: 422, errors: [{ code: 'not_subscribed', field: 'service_id' }] },
      { status: 422 },
    ),
  )
  await fill()

  expect(
    await screen.findByText('Connect the services this workflow uses before enabling it.'),
  ).toBeDefined()
  expect(screen.getByLabelText<HTMLInputElement>('Name').value).toBe('Mails to GitHub')
})

test('puts a reaction behind a condition', async () => {
  const requests = renderEditor(() => Response.json({}, { status: 201 }))
  await screen.findByLabelText('Name')
  type('Name', 'Bug mails')
  type('Trigger', 'gmail/message.received')
  fireEvent.click(screen.getByLabelText('Add a condition'))
  type(/^Value to test/, '{{ trigger.subject }}')
  type('Compared with', 'bug')
  type('Reaction if true', 'github/issue.create')
  type('repository', 'ada/area-triage')
  type('title', '{{ trigger.subject }}')
  fireEvent.click(screen.getByRole('button', { name: 'Save the workflow' }))

  await screen.findByText('the list')
  const sent = await requests[0].json()
  expect(sent.reactions).toEqual([])
  expect(sent.condition).toEqual({
    id: 'check',
    left: '{{ trigger.subject }}',
    operator: 'contains_word',
    right: 'bug',
    then: [
      {
        id: 'then1',
        service_id: 'github',
        capability_id: 'issue.create',
        parameters: { repository: 'ada/area-triage', title: '{{ trigger.subject }}' },
      },
    ],
    else: [],
  })
})
