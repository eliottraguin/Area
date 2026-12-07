import { Pressable, StyleSheet, Text, View } from 'react-native'
import { languageNames, languages, useTranslation } from '@area/i18n'
import { saveLanguage } from './language'

export default function LanguageSwitch() {
  const { t, i18n } = useTranslation()
  return (
    <View
      accessibilityRole="radiogroup"
      accessibilityLabel={t('language.label')}
      style={styles.group}
    >
      {languages.map((language) => {
        const selected = i18n.language === language
        return (
          <Pressable
            key={language}
            accessibilityRole="radio"
            accessibilityState={{ checked: selected }}
            onPress={() => {
              void saveLanguage(language)
              void i18n.changeLanguage(language)
            }}
            style={[styles.choice, selected && styles.selected]}
          >
            <Text style={selected && styles.selectedText}>{languageNames[language]}</Text>
          </Pressable>
        )
      })}
    </View>
  )
}

const styles = StyleSheet.create({
  group: { flexDirection: 'row', gap: 8 },
  // At least 48 dp high, the Android touch target size.
  choice: {
    minHeight: 48,
    justifyContent: 'center',
    borderWidth: 1,
    borderColor: '#1d4ed8',
    borderRadius: 8,
    paddingHorizontal: 16,
  },
  selected: { backgroundColor: '#1d4ed8' },
  selectedText: { color: '#fff', fontWeight: '600' },
})
