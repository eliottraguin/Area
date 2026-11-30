import { useEffect, useState } from 'react'
import { StatusBar } from 'expo-status-bar'
import { StyleSheet, Text, View } from 'react-native'
import { createApiClient } from '@area/api-client'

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
    <View style={styles.container}>
      <Text accessibilityRole="header" style={styles.title}>
        AREA
      </Text>
      <Text accessibilityLiveRegion="polite">{status}</Text>
      <StatusBar style="auto" />
    </View>
  )
}

const styles = StyleSheet.create({
  container: { flex: 1, alignItems: 'center', justifyContent: 'center', gap: 8 },
  title: { fontSize: 24, fontWeight: '600' },
})
