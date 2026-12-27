import { fireEvent, render, screen } from '@testing-library/react-native'
// The response of the server: go test fails if it no longer gives this one.
import catalogue from '../../api/fixtures/listServices/200.json'
import { createI18n, I18nextProvider } from '@area/i18n'
import ServiceList from '../ServiceList'

afterEach(() => {
  jest.restoreAllMocks()
})

function mockFetch(response: Response) {
  jest.spyOn(globalThis, 'fetch').mockResolvedValue(response)
}

const renderList = () =>
  render(
    <I18nextProvider i18n={createI18n('en')}>
      <ServiceList serverUrl="http://api.test" />
    </I18nextProvider>,
  )

test('lists the services and the identifiers of the catalogue', async () => {
  mockFetch(Response.json(catalogue))
  await renderList()
  expect(await screen.findByText('GitHub')).toBeTruthy()
  expect(screen.getByText('Gmail')).toBeTruthy()
  expect(screen.getByText('Slack')).toBeTruthy()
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
    expect(screen.getByText(id)).toBeTruthy()
  }
})

test('says when no service is available', async () => {
  mockFetch(Response.json({ version: 1, services: [] }))
  await renderList()
  expect(await screen.findByText('No service is available.')).toBeTruthy()
})

test('reports an API error', async () => {
  mockFetch(Response.json({ title: 'Internal Server Error', status: 500 }, { status: 500 }))
  await renderList()
  expect(await screen.findByText('The server answered with an error (500).')).toBeTruthy()
})

test('reports an answer without a catalogue', async () => {
  mockFetch(Response.json({}))
  await renderList()
  expect(await screen.findByRole('alert')).toBeTruthy()
  expect(screen.getByText('Retry')).toBeTruthy()
})

test('loads the services again on retry', async () => {
  jest
    .spyOn(globalThis, 'fetch')
    .mockRejectedValueOnce(new TypeError('network down'))
    .mockResolvedValueOnce(Response.json(catalogue))
  await renderList()
  await fireEvent.press(await screen.findByText('Retry'))
  expect(await screen.findByText('GitHub')).toBeTruthy()
  expect(screen.queryByRole('alert')).toBeNull()
})
