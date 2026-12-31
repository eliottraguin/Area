import { afterEach, expect, test, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { createI18n, I18nextProvider } from '@area/i18n'
import ServiceConnection from './ServiceConnection'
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

function renderConnection(connection: 'api_key' | 'none', answer: () => Response) {
  const bodies: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      bodies.push(await request.json())
      return answer()
    }),
  )
  const onChanged = vi.fn()
  render(
    <I18nextProvider i18n={createI18n('en')}>
      <SessionContext value={{ session, expired: false, signIn() {}, signOut() {}, expire: vi.fn() }}>
        <ServiceConnection
          service={{ id: 'claude', name: 'Claude', description: '', actions: [], reactions: [], connection }}
          apiBaseUrl="http://api.test"
          onChanged={onChanged}
        />
      </SessionContext>
    </I18nextProvider>,
  )
  return { bodies, onChanged }
}

const active = () => Response.json({ service_id: 'claude', status: 'active' })

test('sends the typed API key without opening a tab, then forgets it', async () => {
  const open = vi.fn()
  vi.stubGlobal('open', open)
  const { bodies, onChanged } = renderConnection('api_key', active)

  fireEvent.click(screen.getByRole('button', { name: 'Connect Claude' }))
  const field = screen.getByLabelText('Claude API key')
  expect(field.getAttribute('type')).toBe('password')
  fireEvent.change(field, { target: { value: '  sk-test ' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save the key' }))

  await waitFor(() => expect(onChanged).toHaveBeenCalled())
  expect(bodies).toEqual([{ api_key: 'sk-test' }])
  expect(screen.queryByLabelText('Claude API key')).toBeNull()
  expect(open).not.toHaveBeenCalled()
})

test('keeps the form open when the key is rejected', async () => {
  const { onChanged } = renderConnection('api_key', () =>
    Response.json(
      { title: 'Unprocessable Content', status: 422, errors: [{ field: 'api_key', code: 'invalid_api_key' }] },
      { status: 422, headers: { 'Content-Type': 'application/problem+json' } },
    ),
  )

  fireEvent.click(screen.getByRole('button', { name: 'Connect Claude' }))
  fireEvent.change(screen.getByLabelText('Claude API key'), { target: { value: 'bad key' } })
  fireEvent.click(screen.getByRole('button', { name: 'Save the key' }))

  expect(await screen.findByRole('alert')).toBeDefined()
  expect(screen.getByLabelText('Claude API key')).toBeDefined()
  expect(onChanged).not.toHaveBeenCalled()
})

test('connects a service without account in one click', async () => {
  const { bodies, onChanged } = renderConnection('none', active)

  fireEvent.click(screen.getByRole('button', { name: 'Connect Claude' }))

  await waitFor(() => expect(onChanged).toHaveBeenCalled())
  expect(bodies).toEqual([{}])
})
