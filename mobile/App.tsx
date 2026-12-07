import { useEffect, useState } from 'react'
import { StatusBar } from 'expo-status-bar'
import { ScrollView, StyleSheet, Text } from 'react-native'
import { createApiClient } from '@area/api-client'
import ServiceList from './ServiceList'

// The server address will become a user setting (the subject requires it).
const DEFAULT_SERVER = process.env.EXPO_PUBLIC_API_URL ?? 'http://10.0.2.2:8080'

export default function App({ serverUrl = DEFAULT_SERVER }: { serverUrl?: string }) {
  const [status, setStatus] = useState('Contacting the server…')

  useEffect(() => {
    let active = true
    createApiClient(serverUrl)
      .GET('/version')
      .then(({ data }) => {
        if (active) setStatus(data ? `Server ${data.version}` : 'The server cannot be reached.')
      })
      .catch(() => {
        if (active) setStatus('The server cannot be reached.')
      })
    return () => {
      active = false
    }
  }, [serverUrl])

  return (
    <ScrollView contentContainerStyle={styles.container}>
      <Text accessibilityRole="header" style={styles.title}>
        AREA
      </Text>
      <Text accessibilityLiveRegion="polite">{status}</Text>
      <ServiceList serverUrl={serverUrl} />
      <StatusBar style="auto" />
    </ScrollView>
  )
}

const styles = StyleSheet.create({
  container: { flexGrow: 1, alignItems: 'center', padding: 24, paddingTop: 64, gap: 8 },
  title: { fontSize: 24, fontWeight: '600' },
})
