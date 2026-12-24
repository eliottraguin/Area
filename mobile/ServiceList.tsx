import { useCallback } from 'react'
import { Button, StyleSheet, Text, View } from 'react-native'
import { createApiClient, toResult, type Schemas } from '@area/api-client'
import { useCatalogue, useTranslation } from '@area/i18n'
import { useApi } from './useApi'

export default function ServiceList({ serverUrl }: { serverUrl: string }) {
  const { t } = useTranslation()
  const translate = useCatalogue()
  const { result, retry } = useApi(
    useCallback(
      (signal: AbortSignal) =>
        toResult(createApiClient(serverUrl).GET('/services', { signal }), {
          isValid: (data) =>
            Array.isArray(data.services) &&
            data.services.every(
              (service) =>
                service !== null &&
                Array.isArray(service.actions) &&
                Array.isArray(service.reactions),
            ),
        }),
      [serverUrl],
    ),
  )
  const services = result?.ok ? result.data.services : undefined

  return (
    <View style={styles.list}>
      <Text accessibilityRole="header" style={styles.heading}>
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
          <Button title={t('services.retry')} onPress={retry} />
        </>
      )}
      {services?.length === 0 && (
        <Text accessibilityLiveRegion="polite">{t('services.empty')}</Text>
      )}
      {services?.map((service) => (
          <View key={service.id} style={styles.service}>
            <Text accessibilityRole="header" style={styles.name}>
              {service.name}
            </Text>
            <Text>{translate.service(service)}</Text>
            <Capabilities title={t('services.actions')} serviceId={service.id} items={service.actions} />
            <Capabilities title={t('services.reactions')} serviceId={service.id} items={service.reactions} />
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
  const { capability } = useCatalogue()
  if (items.length === 0) return null
  return (
    <View>
      <Text accessibilityRole="header" style={styles.kind}>
        {title}
      </Text>
      {items.map((item) => (
        <View key={item.id}>
          <Text>{capability(serviceId, item)}</Text>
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
