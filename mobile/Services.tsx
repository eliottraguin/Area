import { useCallback } from 'react'
import { Pressable, StyleSheet, Text, View } from 'react-native'
import { createApiClient, toResult, type Schemas } from '@area/api-client'
import { useTranslation } from '@area/i18n'
import { useApi } from './useApi'

export default function Services({ serverUrl }: { serverUrl: string }) {
  const { t } = useTranslation()
  const { result, retry } = useApi(
    useCallback(
      (signal: AbortSignal) => toResult(createApiClient(serverUrl).GET('/services', { signal })),
      [serverUrl],
    ),
  )

  return (
    <View style={styles.section}>
      <Text accessibilityRole="header" style={styles.title}>
        {t('services.title')}
      </Text>
      {!result && <Text accessibilityLiveRegion="polite">{t('services.loading')}</Text>}
      {result && !result.ok && (
        <>
          <Text accessibilityRole="alert" accessibilityLiveRegion="polite">
            {result.error.kind === 'http'
              ? t('errors.http', { status: result.error.status })
              : t(`errors.${result.error.kind}`)}
          </Text>
          <Pressable accessibilityRole="button" onPress={retry} style={styles.button}>
            <Text style={styles.buttonText}>{t('services.retry')}</Text>
          </Pressable>
        </>
      )}
      {result?.ok && result.data.services.length === 0 && (
        <Text accessibilityLiveRegion="polite">{t('services.empty')}</Text>
      )}
      {result?.ok &&
        result.data.services.map((service) => (
          <View key={service.id} style={styles.service}>
            <Text accessibilityRole="header" style={styles.name}>
              {service.name}
            </Text>
            <Text>{service.description}</Text>
            <Capabilities title={t('services.actions')} capabilities={service.actions} />
            <Capabilities title={t('services.reactions')} capabilities={service.reactions} />
          </View>
        ))}
    </View>
  )
}

function Capabilities({
  title,
  capabilities,
}: {
  title: string
  capabilities: Schemas['Capability'][]
}) {
  const { t } = useTranslation()
  return (
    <View>
      <Text style={styles.subtitle}>{title}</Text>
      {capabilities.length === 0 ? (
        <Text>{t('services.none')}</Text>
      ) : (
        capabilities.map((capability) => <Text key={capability.id}>{capability.description}</Text>)
      )}
    </View>
  )
}

const styles = StyleSheet.create({
  section: { gap: 12 },
  title: { fontSize: 20, fontWeight: '600' },
  service: { gap: 4, borderWidth: 1, borderColor: '#ccc', borderRadius: 8, padding: 12 },
  name: { fontSize: 18, fontWeight: '600' },
  subtitle: { fontWeight: '600', marginTop: 4 },
  // At least 48 dp high, the Android touch target size.
  button: {
    minHeight: 48,
    justifyContent: 'center',
    alignItems: 'center',
    borderRadius: 8,
    backgroundColor: '#1d4ed8',
    paddingHorizontal: 16,
  },
  buttonText: { color: '#fff', fontWeight: '600' },
})
