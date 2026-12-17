// Serves the responses of api/fixtures, so the clients can be developed
// against data the server does not produce yet.
//
//   pnpm fixtures                     # http://localhost:4010
//   FIXTURES_DELAY_MS=3000 pnpm fixtures    # to see the loading states
//   FIXTURES_FAIL=1 pnpm fixtures           # every request fails, with a 503
import { readFile } from 'node:fs/promises'
import { createServer } from 'node:http'

const port = Number(process.env.PORT ?? 4010)
const host = process.env.HOST ?? '127.0.0.1'
const delay = Number(process.env.FIXTURES_DELAY_MS ?? 0)
const fail = process.env.FIXTURES_FAIL === '1'
const fixtures = new URL('../api/fixtures/', import.meta.url)

// The file name starts with the status of the response.
const routes = [
  ['GET', /^\/health$/, 'getHealth/200.json'],
  ['GET', /^\/version$/, 'getVersion/200.json'],
  ['GET', /^\/services$/, 'listServices/200.json'],
  ['GET', /^\/subscriptions$/, 'listSubscriptions/200.json'],
  ['GET', /^\/account$/, 'getAccount/200.json'],
  ['POST', /^\/accounts$/, 'registerAccount/422.json'],
  ['POST', /^\/sessions$/, 'createSession/201.json'],
  ['POST', /^\/oidc\/google\/start$/, 'startOIDC/200.json'],
  ['POST', /^\/account\/identities\/google\/start$/, 'startOIDCLink/200.json'],
  ['POST', /^\/oidc\/exchange$/, 'exchangeOIDC/200.json'],
  ['POST', /^\/oidc\/register$/, 'registerOIDC/201.json'],
  ['POST', /^\/account\/identities$/, 'linkOIDC/409.json'],
  ['GET', /^\/workflows$/, 'listWorkflows/200.json'],
  ['POST', /^\/workflows$/, 'createWorkflow/422.json'],
  ['GET', /^\/workflows\/[^/]+$/, 'getWorkflow/200.json'],
  ['GET', /^\/workflows\/[^/]+\/runs$/, 'listRuns/200.json'],
  ['GET', /^\/runs\/[^/]+$/, 'getRun/200-succeeded.json'],
]

function send(response, status, body) {
  const type = status < 400 ? 'application/json' : 'application/problem+json'
  response.writeHead(status, { 'Content-Type': type }).end(body)
}

function problem(response, status, title) {
  send(response, status, JSON.stringify({ title, status }))
}

createServer(async (request, response) => {
  const { pathname } = new URL(request.url, 'http://fixtures')
  console.log(request.method, pathname)
  await new Promise((resolve) => setTimeout(resolve, delay))

  if (fail) return problem(response, 503, 'Service Unavailable')
  const route = routes.find(
    ([method, path]) => method === request.method && path.test(pathname),
  )
  if (!route) return problem(response, 404, 'Not Found')

  const file = route[2]
  const status = Number.parseInt(file.split('/')[1], 10)
  try {
    send(response, status, await readFile(new URL(file, fixtures)))
  } catch (error) {
    console.error(error)
    problem(response, 500, 'Internal Server Error')
  }
}).listen(port, host, () => console.log(`Fixtures on http://${host}:${port}`))
