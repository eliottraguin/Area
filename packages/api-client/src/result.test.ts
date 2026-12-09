import { expect, test } from 'vitest'
import { createApiClient } from './index'
import { toResult } from './result'

function services(answer: () => Promise<Response>) {
  return toResult(createApiClient('http://api.test', answer).GET('/services'))
}

const respond = (response: Response) => () => Promise.resolve(response)

test('gives the data of a successful answer', async () => {
  const result = await services(respond(Response.json({ services: [] })))
  expect(result).toEqual({ ok: true, data: { services: [] } })
})

test('keeps the problem of an error answer', async () => {
  const problem = { title: 'Service Unavailable', status: 503 }
  const result = await services(respond(Response.json(problem, { status: 503 })))
  expect(result).toEqual({ ok: false, error: { kind: 'http', status: 503, problem } })
})

test('reports the status of an error answer that is not a problem', async () => {
  const result = await services(respond(new Response('Bad gateway', { status: 502 })))
  expect(result).toEqual({ ok: false, error: { kind: 'http', status: 502 } })
})

test('reports an unreadable success', async () => {
  const result = await services(respond(new Response('<!doctype html>', { status: 200 })))
  expect(result).toEqual({ ok: false, error: { kind: 'invalid' } })
})

test('reports a null success', async () => {
  const result = await services(respond(Response.json(null)))
  expect(result).toEqual({ ok: false, error: { kind: 'invalid' } })
})

test('accepts a 204 answer when the caller expects no body', async () => {
  const request = createApiClient(
    'http://api.test',
    respond(new Response(null, { status: 204 })),
  ).GET('/services')
  const result = await toResult(request, { expectsBody: false })
  expect(result).toEqual({ ok: true, data: undefined })
})

test('reports a 204 answer that the caller did not expect', async () => {
  const result = await services(respond(new Response(null, { status: 204 })))
  expect(result).toEqual({ ok: false, error: { kind: 'invalid' } })
})

test('accepts a success without a body when the caller expects none', async () => {
  const request = createApiClient(
    'http://api.test',
    respond(new Response(null, { status: 202 })),
  ).GET('/services')
  const result = await toResult(request, { expectsBody: false })
  expect(result).toEqual({ ok: true, data: undefined })
})

test('reports a success without a body that the caller did not expect', async () => {
  const result = await services(respond(new Response(null, { status: 202 })))
  expect(result).toEqual({ ok: false, error: { kind: 'invalid' } })
})

test('reports a success that the caller rejects', async () => {
  const request = createApiClient('http://api.test', respond(Response.json({}))).GET('/services')
  const result = await toResult(request, { isValid: (data) => Array.isArray(data.services) })
  expect(result).toEqual({ ok: false, error: { kind: 'invalid' } })
})

test('reports a server that does not answer', async () => {
  const result = await services(() => Promise.reject(new TypeError('network down')))
  expect(result).toEqual({ ok: false, error: { kind: 'network' } })
})

test('lets an aborted request throw', async () => {
  const aborted = () => Promise.reject(new DOMException('aborted', 'AbortError'))
  await expect(services(aborted)).rejects.toThrow('aborted')
})
