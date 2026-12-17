import AsyncStorage from '@react-native-async-storage/async-storage'
import { fireEvent, render, screen } from '@testing-library/react-native'
import catalogue from '../../api/fixtures/listServices/200.json'
import App from '../App'

// The native module only exists on a device.
jest.mock('@react-native-async-storage/async-storage', () =>
  // A jest.mock factory cannot use an import.
  // eslint-disable-next-line @typescript-eslint/no-require-imports
  require('@react-native-async-storage/async-storage/jest/async-storage-mock'),
)

jest.mock('expo-localization', () => ({ getLocales: () => [{ languageTag: 'en-US' }] }))

afterEach(async () => {
  jest.restoreAllMocks()
  await AsyncStorage.clear()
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

test('shows the server version and the services', async () => {
  mockServices(answer(catalogue))
  await renderApp()
  expect(await screen.findByText('GitHub')).toBeTruthy()
  expect(await screen.findByText('Server v1.2.3')).toBeTruthy()
})

test('reports an unreachable server', async () => {
  jest.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('network down'))
  await renderApp()
  expect(await screen.findByRole('alert')).toHaveTextContent('The server cannot be reached.')
})

test('lists both Gmail reactions in French', async () => {
  mockServices(answer(catalogue))
  await renderApp('fr')
  expect(await screen.findByText('Envoyer un mail')).toBeTruthy()
  expect(screen.getByText('Répondre dans la conversation Gmail d’origine')).toBeTruthy()
})

test('is translated in French', async () => {
  mockServices(answer({ version: 1, services: [] }))
  await renderApp('fr')
  expect(await screen.findByText('Aucun service n’est disponible.')).toBeTruthy()
})

test('switches the language and keeps it after a restart', async () => {
  mockServices(answer({ version: 1, services: [] }))
  const app = await render(<App serverUrl="http://api.test" />)
  expect(await screen.findByText('No service is available.')).toBeTruthy()
  await fireEvent.press(screen.getByRole('radio', { name: 'Français' }))
  expect(await screen.findByText('Aucun service n’est disponible.')).toBeTruthy()
  await app.unmount()

  await render(<App serverUrl="http://api.test" />)
  expect(await screen.findByText('Aucun service n’est disponible.')).toBeTruthy()
  expect(screen.getByRole('radio', { name: 'Français' })).toBeChecked()
})
