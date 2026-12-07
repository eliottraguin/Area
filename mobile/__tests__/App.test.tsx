import { fireEvent, render, screen } from '@testing-library/react-native'
import catalogue from '../../api/fixtures/listServices/200.json'
import App from '../App'

afterEach(() => {
  jest.restoreAllMocks()
})

const version = { version: 'v1.2.3', commit: 'abc' }

function mockServices(services: () => Promise<Response>) {
  jest.spyOn(globalThis, 'fetch').mockImplementation((request) =>
    (request as Request).url.endsWith('/version')
      ? Promise.resolve(Response.json(version))
      : services(),
  )
}

const answer = (body: unknown, status = 200) => () =>
  Promise.resolve(Response.json(body, { status }))

const renderApp = (language: 'en' | 'fr' = 'en') =>
  render(<App serverUrl="http://api.test" language={language} />)

test('lists the services of the contract fixture', async () => {
  mockServices(answer(catalogue))
  await renderApp()
  expect(await screen.findByText('GitHub')).toBeTruthy()
  expect(screen.getByText('Create an issue')).toBeTruthy()
  expect(await screen.findByText('Server v1.2.3')).toBeTruthy()
})

test('says when there is no service', async () => {
  mockServices(answer({ services: [] }))
  await renderApp()
  expect(await screen.findByText('No service is available yet.')).toBeTruthy()
})

test('reports an API error and tries again', async () => {
  mockServices(answer({ title: 'Unavailable', status: 503 }, 503))
  await renderApp()
  expect(await screen.findByText('The server answered with an error (503).')).toBeTruthy()
  mockServices(answer(catalogue))
  await fireEvent.press(screen.getByRole('button', { name: 'Try again' }))
  expect(await screen.findByText('Slack')).toBeTruthy()
})

test('reports an unreachable server', async () => {
  jest.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('network down'))
  await renderApp()
  expect(await screen.findByRole('alert')).toHaveTextContent('The server cannot be reached.')
})

test('is translated in French', async () => {
  mockServices(answer({ services: [] }))
  await renderApp('fr')
  expect(await screen.findByText('Aucun service n’est encore disponible.')).toBeTruthy()
})
