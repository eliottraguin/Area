import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { createI18n, I18nextProvider } from '@area/i18n'
import catalogue from '../../api/fixtures/listServices/200.json'
import ImportButton from './ImportButton'
import ImportWorkflow from './ImportWorkflow'
import { SessionContext, type Session } from './session'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const session: Session = {
  token: 'secret-token',
  expires_at: '2099-01-01T00:00:00Z',
  account: { id: '5f0c9d1e-8a4b-4c2f-9b6e-1d3a7e5f2c10', email: 'ada@example.test' },
}

const template = {
  format: 'area.workflow-template',
  version: 1,
  services: ['gmail', 'slack'],
  inputs: [{ node_id: 'notify', name: 'channel' }],
  workflow: {
    name: 'Bug mails',
    trigger: { id: 'mail', service_id: 'gmail', capability_id: 'message.received', parameters: {} },
    reactions: [
      {
        id: 'notify',
        service_id: 'slack',
        capability_id: 'message.post',
        parameters: { message: '{{ mail.subject }}' },
      },
    ],
  },
  checksum: 'sha256:abc',
}

function renderImport(save: () => Response) {
  const sent: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      if (request.method === 'POST') {
        sent.push(await request.json())
        return save()
      }
      if (request.url.endsWith('/subscriptions')) {
        return Response.json({ subscriptions: [{ service_id: 'gmail', status: 'active' }] })
      }
      return Response.json(catalogue)
    }),
  )
  render(
    <I18nextProvider i18n={createI18n('en')}>
      <MemoryRouter initialEntries={['/workflows']}>
        <SessionContext value={{ session, expired: false, signIn() {}, signOut() {}, expire() {} }}>
          <Routes>
            <Route path="/workflows" element={<ImportButton />} />
            <Route path="/workflows/import" element={<ImportWorkflow apiBaseUrl="http://api.test" />} />
          </Routes>
        </SessionContext>
      </MemoryRouter>
    </I18nextProvider>,
  )
  return sent
}

function choose(content: string) {
  fireEvent.change(screen.getByLabelText('Workflow file'), {
    target: { files: [new File([content], 'shared.area.json')] },
  })
}

const box = (name: RegExp) =>
  within(screen.getByRole('complementary')).getByRole('checkbox', { name }) as HTMLInputElement

test('shows the file in the editor and ticks what is done', async () => {
  const sent = renderImport(() => Response.json({}, { status: 201 }))
  choose(JSON.stringify(template))

  const channel = await screen.findByLabelText('Channel')
  expect((screen.getByLabelText('Name') as HTMLInputElement).value).toBe('Bug mails')
  await vi.waitFor(() => expect(box(/Connect Gmail/).checked).toBe(true))
  expect(box(/Connect Slack/).checked).toBe(false)
  expect(box(/Channel/).checked).toBe(false)

  fireEvent.change(channel, { target: { value: '#triage' } })
  expect(box(/Channel/).checked).toBe(true)
  fireEvent.click(screen.getByRole('button', { name: 'Import the workflow' }))

  await screen.findByLabelText('Workflow file')
  expect(sent).toEqual([
    {
      template,
      workflow: {
        ...template.workflow,
        reactions: [
          {
            ...template.workflow.reactions[0],
            parameters: { channel: '#triage', message: '{{ mail.subject }}' },
          },
        ],
      },
    },
  ])
})

test('says why the server refused the file', async () => {
  renderImport(() =>
    Response.json(
      { title: 'Rejected', status: 422, errors: [{ code: 'checksum_mismatch', field: 'checksum' }] },
      { status: 422 },
    ),
  )
  choose(JSON.stringify(template))

  fireEvent.change(await screen.findByLabelText('Channel'), { target: { value: '#triage' } })
  fireEvent.click(screen.getByRole('button', { name: 'Import the workflow' }))

  expect(await screen.findByText(/was changed after its export/)).toBeDefined()
})

test('does not open a file that is not a workflow', async () => {
  renderImport(() => Response.json({}))

  choose('not json')

  expect(await screen.findByText('This file is not a workflow exported from AREA.')).toBeDefined()
})
