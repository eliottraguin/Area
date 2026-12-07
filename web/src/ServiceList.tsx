import { useEffect, useState } from 'react'
import { createApiClient, type Schemas } from '@area/api-client'

export default function ServiceList({ apiBaseUrl }: { apiBaseUrl: string }) {
  // Undefined while loading.
  const [services, setServices] = useState<Schemas['Service'][] | 'error'>()
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    createApiClient(apiBaseUrl)
      .GET('/services', { signal: controller.signal })
      .then(({ data }) => setServices(data?.services ?? 'error'))
      .catch(() => {
        if (!controller.signal.aborted) setServices('error')
      })
    return () => controller.abort()
  }, [apiBaseUrl, attempt])

  const retry = () => {
    setServices(undefined)
    setAttempt((count) => count + 1)
  }

  return (
    <section aria-labelledby="services-title">
      <h2 id="services-title">Services</h2>
      {!services && <p>Loading the services…</p>}
      {services === 'error' && (
        <>
          <p role="alert">The services cannot be loaded.</p>
          <button type="button" onClick={retry}>
            Retry
          </button>
        </>
      )}
      {services?.length === 0 && <p>No service is available.</p>}
      {Array.isArray(services) &&
        services.map((service) => (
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
