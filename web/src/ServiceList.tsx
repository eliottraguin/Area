import { useEffect, useState } from 'react'
import { createApiClient, type Schemas } from '@area/api-client'

type State =
  | { kind: 'loading' }
  | { kind: 'ready'; services: Schemas['Service'][] }
  | { kind: 'error' }

export default function ServiceList({ apiBaseUrl }: { apiBaseUrl: string }) {
  const [state, setState] = useState<State>({ kind: 'loading' })

  useEffect(() => {
    const controller = new AbortController()
    createApiClient(apiBaseUrl)
      .GET('/services', { signal: controller.signal })
      .then(({ data }) =>
        setState(data ? { kind: 'ready', services: data.services } : { kind: 'error' }),
      )
      .catch(() => {
        if (!controller.signal.aborted) setState({ kind: 'error' })
      })
    return () => controller.abort()
  }, [apiBaseUrl])

  return (
    <section aria-labelledby="services-title">
      <h2 id="services-title">Services</h2>
      {state.kind === 'loading' && <p>Loading the services…</p>}
      {state.kind === 'error' && <p role="alert">The services cannot be loaded.</p>}
      {state.kind === 'ready' && state.services.length === 0 && <p>No service is available.</p>}
      {state.kind === 'ready' &&
        state.services.map((service) => (
          <article key={service.id}>
            <h3>{service.name}</h3>
            <p>{service.description}</p>
            <Capabilities title="Actions" serviceId={service.id} items={service.actions} />
            <Capabilities title="REActions" serviceId={service.id} items={service.reactions} />
          </article>
        ))}
    </section>
  )
}

function Capabilities({
  title,
  serviceId,
  items,
}: {
  title: string
  serviceId: string
  items: Schemas['Capability'][]
}) {
  if (items.length === 0) return null
  return (
    <>
      <h4>{title}</h4>
      <ul>
        {items.map((item) => (
          <li key={item.id}>
            {item.description} <code>{`${serviceId}/${item.id}`}</code>
          </li>
        ))}
      </ul>
    </>
  )
}
