import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { createI18n, I18nextProvider } from '@area/i18n'
import catalogue from '../../api/fixtures/listServices/200.json'
import { SessionContext, type Session } from './session'
import { choose } from './testSelect'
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

function renderEditor(save: () => Response, address = '/workflows/new') {
  const requests: Request[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      if (request.url.endsWith('/subscriptions')) {
        return Response.json({ subscriptions: [{ service_id: 'gmail', status: 'active' }] })
      }
      if (request.method !== 'POST') return Response.json(catalogue)
      requests.push(request)
      return save()
    }),
  )
  render(
    <I18nextProvider i18n={createI18n('en')}>
      <MemoryRouter initialEntries={[address]}>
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

const type = (label: string | RegExp, value: string) => {
  const control = screen.getByLabelText(label)
  if (control.getAttribute('role') === 'combobox') choose(control, value)
  else fireEvent.change(control, { target: { value } })
}

async function fill() {
  await screen.findByLabelText('Name')
  type('Name', 'Mails to GitHub')
  type('Trigger', 'gmail/message.received')
  type('Reaction 1', 'github/issue.create')
  type('Repository', 'ada/area-triage')
  type('Title', 'A mail')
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
      { title: 'Rejected', status: 422, errors: [{ code: 'not_subscribed', field: 'service_id', node_id: 'step1' }] },
      { status: 422 },
    ),
  )
  await fill()

  expect(
    await screen.findByText('Connect this service before using it in a workflow.'),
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
  type('Reaction 1, if true', 'github/issue.create')
  type('Repository', 'ada/area-triage')
  type('Title', '{{ trigger.subject }}')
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

test('adds, reorders and removes reactions and keeps the focus on them', async () => {
  const requests = renderEditor(() => Response.json({}, { status: 201 }))
  await screen.findByLabelText('Name')
  const button = (name: string) => screen.getByRole('button', { name })
  const select = (id: string) => screen.getByLabelText(`Reaction ${id}`)

  fireEvent.click(button('Add a reaction'))
  expect(document.activeElement).toBe(select('2'))

  type('Name', 'Two reactions')
  type('Trigger', 'gmail/message.received')
  for (const [id, title] of [['1', 'first'], ['2', 'second']]) {
    type(`Reaction ${id}`, 'github/issue.create')
    const step = within(select(id).closest('fieldset')!)
    fireEvent.change(step.getByLabelText('Repository'), { target: { value: 'ada/area' } })
    fireEvent.change(step.getByLabelText('Title'), { target: { value: title } })
  }

  fireEvent.click(button('Move 2 up'))
  // step2 is now first: it cannot go further up.
  expect(document.activeElement).toBe(button('Move 2 down'))
  fireEvent.click(button('Save the workflow'))
  await screen.findByText('the list')
  const sent = await requests[0].json()
  expect(sent.reactions.map((node: { id: string }) => node.id)).toEqual(['step2', 'step1'])
})

test('moves the focus to a neighbour when a reaction is removed', async () => {
  renderEditor(() => Response.json({}, { status: 201 }))
  await screen.findByLabelText('Name')
  fireEvent.click(screen.getByRole('button', { name: 'Add a reaction' }))

  fireEvent.click(screen.getByRole('button', { name: /^Reaction 1/ }))
  fireEvent.click(screen.getByRole('button', { name: 'Remove 1' }))
  expect(document.activeElement).toBe(screen.getByLabelText('Reaction 2'))
  // The last reaction of a workflow without a condition stays.
  expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Remove 2' }).disabled).toBe(true)
})

test('offers only the values of the trigger and of earlier steps', async () => {
  renderEditor(() => Response.json({}, { status: 201 }))
  await screen.findByLabelText('Name')
  type('Trigger', 'gmail/message.received')
  fireEvent.click(screen.getByRole('button', { name: 'Add a reaction' }))
  type('Reaction 1', 'github/issue.create')
  type('Reaction 2', 'github/issue.create')
  const step = (id: string) =>
    within(screen.getByLabelText(`Reaction ${id}`).closest('fieldset')!)
  const fromStep1 = { name: 'Insert Link (Reaction 1) into Title' }

  expect(step('1').queryByRole('button', fromStep1)).toBeNull()
  fireEvent.click(step('2').getByRole('button', { name: 'Insert Mail subject into Title' }))
  fireEvent.click(step('2').getByRole('button', fromStep1))
  expect(step('2').getByLabelText<HTMLInputElement>('Title').value).toBe(
    '{Mail subject} {Link (Reaction 1)}',
  )
})

test('shows each refusal at its field and goes to the first one', async () => {
  renderEditor(() =>
    Response.json(
      {
        title: 'Rejected',
        status: 422,
        errors: [
          { code: 'unknown_reference', field: 'title', node_id: 'step1', reference: '{{ x.y }}' },
          { code: 'too_long', field: 'name' },
        ],
      },
      { status: 422 },
    ),
  )
  await fill()

  expect(
    await screen.findByText('This reference names nothing that exists. ({{ x.y }})'),
  ).toBeDefined()
  expect(screen.getByLabelText('Name').getAttribute('aria-invalid')).toBe('true')
  expect(screen.getByLabelText('Title').getAttribute('aria-invalid')).toBe('true')
  await waitFor(() => expect(document.activeElement).toBe(screen.getByLabelText('Name')))
  expect(screen.getByLabelText<HTMLInputElement>('Title').value).toBe('A mail')
})

const saved = {
  id: '0b8e6a52-3f1d-4a97-b2c4-9e5d7f1a6c38',
  name: 'Bug mails',
  enabled: true,
  trigger: { id: 'mail', service_id: 'gmail', capability_id: 'message.received', parameters: {} },
  reactions: [],
  condition: {
    id: 'is_bug',
    left: '{{ mail.subject }}',
    operator: 'contains',
    right: 'bug',
    then: [
      {
        id: 'issue',
        service_id: 'github',
        capability_id: 'issue.create',
        parameters: { repository: 'ada/area', title: '{{ mail.subject }}' },
      },
    ],
    else: [],
  },
}

function renderSaved(workflow: object) {
  const requests: Request[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      if (new URL(request.url).pathname === '/services') return Response.json(catalogue)
      requests.push(request)
      return Response.json(workflow)
    }),
  )
  render(
    <I18nextProvider i18n={createI18n('en')}>
      <MemoryRouter initialEntries={[`/workflows/${saved.id}`]}>
        <SessionContext value={{ session, expired: false, signIn() {}, signOut() {}, expire() {} }}>
          <Routes>
            <Route path="/workflows/:workflowId" element={<WorkflowEditor apiBaseUrl="http://api.test" />} />
            <Route path="/workflows" element={<p>the list</p>} />
          </Routes>
        </SessionContext>
      </MemoryRouter>
    </I18nextProvider>,
  )
  return requests
}

test('reopens a saved workflow and saves it with its structure', async () => {
  const requests = renderSaved(saved)
  expect((await screen.findByLabelText<HTMLInputElement>('Name')).value).toBe('Bug mails')
  type('Repository', 'ada/other')
  fireEvent.click(screen.getByRole('button', { name: 'Save the workflow' }))
  await screen.findByText('the list')

  const sent = requests.find((request) => request.method === 'PUT')!
  expect(new URL(sent.url).pathname).toBe(`/workflows/${saved.id}`)
  const { id: _id, enabled: _enabled, ...expected } = structuredClone(saved)
  expected.condition.then[0].parameters.repository = 'ada/other'
  expect(await sent.json()).toEqual(expected)
})

test('does not edit a workflow whose step left the catalogue', async () => {
  renderSaved({ ...saved, trigger: { ...saved.trigger, capability_id: 'gone' } })
  expect(await screen.findByText(/no longer offers/)).toBeDefined()
  expect(screen.queryByRole('button', { name: 'Save the workflow' })).toBeNull()
})

test('folds the other reactions, and opens one the browser finds incomplete', async () => {
  const requests = renderEditor(() => Response.json({}, { status: 201 }))
  await screen.findByLabelText('Name')
  type('Name', 'Two reactions')
  type('Trigger', 'gmail/message.received')
  type('Reaction 1', 'github/issue.create')
  fireEvent.click(screen.getByRole('button', { name: 'Add a reaction' }))

  // step1 is now a single line naming what it does.
  expect(screen.getByRole('button', { name: /^Reaction 1 · GitHub/ })).toBeDefined()
  expect(screen.queryByRole('textbox', { name: 'Repository' })).toBeNull()

  // Its required fields are empty: saving opens it instead of failing silently.
  fireEvent.click(screen.getByRole('button', { name: 'Save the workflow' }))
  expect(screen.getByRole('textbox', { name: 'Repository' })).toBeDefined()
  expect(requests).toHaveLength(0)
})

test('saves the reference behind a readable name that was typed', async () => {
  const requests = renderEditor(() => Response.json({}, { status: 201 }))
  await screen.findByLabelText('Name')
  type('Name', 'Mails')
  type('Trigger', 'gmail/message.received')
  type('Reaction 1', 'github/issue.create')
  type('Repository', 'ada/area')
  type('Title', 'New: {Mail subject} {unknown}')
  expect(screen.getByLabelText<HTMLInputElement>('Title').value).toBe('New: {Mail subject} {unknown}')
  fireEvent.click(screen.getByRole('button', { name: 'Save the workflow' }))

  await screen.findByText('the list')
  const sent = await requests[0].json()
  expect(sent.reactions[0].parameters.title).toBe('New: {{ trigger.subject }} {unknown}')
})

test('starts from the example of the home page', async () => {
  const requests = renderEditor(
    () => Response.json({}, { status: 201 }),
    '/workflows/new?example=mailIssue',
  )
  await screen.findByLabelText('Name')

  // Only the repository, which is the user's own, is left to fill.
  const box = (name: RegExp) =>
    within(screen.getByRole('complementary')).getByRole('checkbox', { name }) as HTMLInputElement
  await vi.waitFor(() => expect(box(/Connect Gmail/).checked).toBe(true))
  expect(box(/Connect GitHub/).checked).toBe(false)
  expect(box(/Repository/).checked).toBe(false)
  type('Repository', 'ada/area-triage')
  expect(box(/Repository/).checked).toBe(true)
  fireEvent.click(screen.getByRole('button', { name: 'Save the workflow' }))

  expect(await screen.findByText('the list')).toBeDefined()
  expect(await requests[0].json()).toEqual({
    name: 'Mails become tickets',
    trigger: { id: 'trigger', service_id: 'gmail', capability_id: 'message.received', parameters: {} },
    reactions: [
      {
        id: 'step1',
        service_id: 'github',
        capability_id: 'issue.create',
        parameters: {
          repository: 'ada/area-triage',
          title: '{{ trigger.subject }}',
          body: '{{ trigger.body }}',
        },
      },
    ],
  })
})

test('starts empty for an unknown example', async () => {
  renderEditor(() => Response.json({}), '/workflows/new?example=nothing')

  expect(((await screen.findByLabelText('Name')) as HTMLInputElement).value).toBe('')
})

test('replies to the triggering Gmail message with the GitHub issue link', async () => {
  const requests = renderEditor(() => Response.json({}, { status: 201 }))
  await screen.findByLabelText('Name')
  type('Name', 'Acknowledge report')
  type('Trigger', 'gmail/message.received')
  type('Reaction 1', 'github/issue.create')
  type('Repository', 'team/triage')
  type('Title', '{{ trigger.subject }}')
  fireEvent.click(screen.getByRole('button', { name: 'Add a reaction' }))
  type('Reaction 2', 'gmail/mail.response')
  const reply = within(screen.getByLabelText('Reaction 2').closest('fieldset')!)
  expect(reply.queryByLabelText('Recipient')).toBeNull()
  expect(reply.queryByLabelText('Subject')).toBeNull()
  fireEvent.click(reply.getByRole('button', { name: 'Insert Mail identifier into Original mail identifier' }))
  type('Text', 'Follow the issue')
  fireEvent.click(reply.getByRole('button', { name: 'Insert Link (Reaction 1) into Text' }))
  fireEvent.click(screen.getByRole('button', { name: 'Save the workflow' }))

  await screen.findByText('the list')
  expect((await requests[0].json()).reactions[1]).toEqual({
    id: 'step2',
    service_id: 'gmail',
    capability_id: 'mail.response',
    parameters: { message_id: '{{ trigger.message_id }}', body: 'Follow the issue {{ step1.url }}' },
  })
})

test('acknowledges a Slack message in the triggering channel', async () => {
  const requests = renderEditor(() => Response.json({}, { status: 201 }))
  await screen.findByLabelText('Name')
  type('Name', 'Acknowledge Slack reports')
  type('Trigger', 'slack/message.posted')
  type('Channel', 'C123')
  type('Reaction 1', 'slack/message.post')
  const reply = within(screen.getByLabelText('Reaction 1').closest('fieldset')!)
  fireEvent.click(reply.getByRole('button', { name: 'Insert Channel into Channel' }))
  for (const field of ['Author', 'Message identifier', 'Text']) {
    fireEvent.click(reply.getByRole('button', { name: `Insert ${field} into Message` }))
  }
  fireEvent.click(screen.getByRole('button', { name: 'Save the workflow' }))

  await screen.findByText('the list')
  const sent = await requests[0].json()
  expect(sent.trigger).toEqual({
    id: 'trigger',
    service_id: 'slack',
    capability_id: 'message.posted',
    parameters: { channel: 'C123' },
  })
  expect(sent.reactions[0].parameters).toEqual({
    channel: '{{ trigger.channel }}',
    message: '{{ trigger.user }} {{ trigger.message_id }} {{ trigger.text }}',
  })
})

test('highlights only the invalid Slack trigger channel and keeps the reply', async () => {
  renderEditor(() =>
    Response.json(
      {
        title: 'Workflow validation failed',
        status: 422,
        errors: [{ code: 'invalid_format', field: 'channel', node_id: 'trigger' }],
      },
      { status: 422 },
    ),
  )
  await screen.findByLabelText('Name')
  type('Name', 'Report acknowledgements')
  type('Trigger', 'slack/message.posted')
  type('Channel', '#reports')
  type('Reaction 1', 'slack/message.post')
  const reply = within(screen.getByLabelText('Reaction 1').closest('fieldset')!)
  fireEvent.click(reply.getByRole('button', { name: 'Insert Channel into Channel' }))
  type('Message', 'Received')
  fireEvent.click(screen.getByRole('button', { name: 'Save the workflow' }))

  await screen.findByText('Check the format shown for this field.')
  const [source, destination] = screen.getAllByLabelText<HTMLInputElement>('Channel')
  expect(source.getAttribute('aria-invalid')).toBe('true')
  expect(source.value).toBe('#reports')
  expect(destination.getAttribute('aria-invalid')).not.toBe('true')
  expect(destination.value).toBe('{Channel}')
  expect(screen.getByLabelText<HTMLInputElement>('Message').value).toBe('Received')
})
