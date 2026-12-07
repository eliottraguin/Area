import { fireEvent, render, screen } from '@testing-library/react-native'
// The response of the server: go test fails if it no longer gives this one.
import catalogue from '../../api/fixtures/listServices/200.json'
import ServiceList from '../ServiceList'

afterEach(() => {
  jest.restoreAllMocks()
})

function mockFetch(response: Response) {
  jest.spyOn(globalThis, 'fetch').mockResolvedValue(response)
}

test('lists the services and the identifiers of the catalogue', async () => {
  mockFetch(Response.json(catalogue))
  await render(<ServiceList serverUrl="http://api.test" />)
  expect(await screen.findByText('GitHub')).toBeTruthy()
  expect(screen.getByText('Gmail')).toBeTruthy()
  expect(screen.getByText('Slack')).toBeTruthy()
  for (const id of [
    'gmail/message.received',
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
  await render(<ServiceList serverUrl="http://api.test" />)
  expect(await screen.findByText('No service is available.')).toBeTruthy()
})

test('reports an API error', async () => {
  mockFetch(Response.json({ title: 'Internal Server Error', status: 500 }, { status: 500 }))
  await render(<ServiceList serverUrl="http://api.test" />)
  expect(await screen.findByText('The services cannot be loaded.')).toBeTruthy()
})

test('loads the services again on retry', async () => {
  jest
    .spyOn(globalThis, 'fetch')
    .mockRejectedValueOnce(new TypeError('network down'))
    .mockResolvedValueOnce(Response.json(catalogue))
  await render(<ServiceList serverUrl="http://api.test" />)
  await fireEvent.press(await screen.findByText('Retry'))
  expect(await screen.findByText('GitHub')).toBeTruthy()
  expect(screen.queryByText('The services cannot be loaded.')).toBeNull()
})
