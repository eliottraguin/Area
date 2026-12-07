import { useEffect, useState } from 'react'
import { createApiClient, type Schemas } from '@area/api-client'
import ServiceList from './ServiceList'

type State =
  | { kind: 'loading' }
  | { kind: 'ready'; version: Schemas['Version'] }
  | { kind: 'error' }

export default function App({ apiBaseUrl = '/api' }: { apiBaseUrl?: string }) {
  const [state, setState] = useState<State>({ kind: 'loading' })

  useEffect(() => {
    const controller = new AbortController()
    createApiClient(apiBaseUrl)
      .GET('/version', { signal: controller.signal })
      .then(({ data }) => setState(data ? { kind: 'ready', version: data } : { kind: 'error' }))
      .catch(() => {
        if (!controller.signal.aborted) setState({ kind: 'error' })
      })
    return () => controller.abort()
  }, [apiBaseUrl])

  return (
    <main>
      <h1>AREA</h1>
      <p role="status">
        {state.kind === 'loading' && 'Contacting the server…'}
        {state.kind === 'error' && 'The server cannot be reached.'}
        {state.kind === 'ready' &&
          `Server ${state.version.version} (${state.version.commit.slice(0, 7)})`}
      </p>
      <ServiceList apiBaseUrl={apiBaseUrl} />
    </main>
  )
}
