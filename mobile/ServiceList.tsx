import { useEffect, useState } from 'react'
import { Button, StyleSheet, Text, View } from 'react-native'
import { createApiClient, type Schemas } from '@area/api-client'

export default function ServiceList({ serverUrl }: { serverUrl: string }) {
  // Undefined while loading.
  const [services, setServices] = useState<Schemas['Service'][] | 'error'>()
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    let active = true
    createApiClient(serverUrl)
      .GET('/services')
      .then(({ data }) => {
        if (active) setServices(data?.services ?? 'error')
      })
      .catch(() => {
        if (active) setServices('error')
      })
    return () => {
      active = false
    }
  }, [serverUrl, attempt])

  const retry = () => {
    setServices(undefined)
    setAttempt((count) => count + 1)
  }

  return (
    <View style={styles.list}>
      <Text accessibilityRole="header" style={styles.heading}>
        Services
      </Text>
      {!services && <Text>Loading the services…</Text>}
      {services === 'error' && (
        <>
          <Text accessibilityRole="alert">The services cannot be loaded.</Text>
          <Button title="Retry" onPress={retry} />
        </>
      )}
      {services?.length === 0 && (
        <Text>No service is available.</Text>
      )}
      {Array.isArray(services) &&
        services.map((service) => (
          <View key={service.id} style={styles.service}>
            <Text accessibilityRole="header" style={styles.name}>
              {service.name}
            </Text>
            <Text>{service.description}</Text>
            <Capabilities title="Actions" serviceId={service.id} items={service.actions} />
            <Capabilities title="REActions" serviceId={service.id} items={service.reactions} />
          </View>
        ))}
    </View>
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
    <View>
      <Text accessibilityRole="header" style={styles.kind}>
        {title}
      </Text>
      {items.map((item) => (
        <View key={item.id}>
          <Text>{item.description}</Text>
          <Text style={styles.id}>{`${serviceId}/${item.id}`}</Text>
        </View>
      ))}
    </View>
  )
}

const styles = StyleSheet.create({
  list: { alignSelf: 'stretch', gap: 12 },
  heading: { fontSize: 20, fontWeight: '600' },
  service: { gap: 4 },
  name: { fontSize: 18, fontWeight: '600' },
  kind: { fontWeight: '600' },
  id: { fontFamily: 'monospace' },
})
