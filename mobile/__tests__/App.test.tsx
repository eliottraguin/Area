import { render, screen } from '@testing-library/react-native'
import App from '../App'

afterEach(() => {
  jest.restoreAllMocks()
})

test('shows the server version reported by the API', async () => {
  jest
    .spyOn(globalThis, 'fetch')
    .mockResolvedValue(Response.json({ version: 'v1.2.3', commit: 'abc' }))
  await render(<App serverUrl="http://api.test" />)
  expect(await screen.findByText('Server v1.2.3')).toBeTruthy()
})

test('reports an unreachable server', async () => {
  jest.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('network down'))
  await render(<App serverUrl="http://api.test" />)
  expect(await screen.findByText('The server cannot be reached.')).toBeTruthy()
})
