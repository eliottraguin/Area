import { isLanguage, languageNames, languages, useTranslation } from '@area/i18n'
import { saveLanguage } from './language'

export default function LanguageSwitch() {
  const { t, i18n } = useTranslation()
  return (
    <label>
      {t('language.label')}{' '}
      <select
        value={i18n.language}
        onChange={(event) => {
          const language = event.target.value
          if (!isLanguage(language)) return
          saveLanguage(language)
          void i18n.changeLanguage(language)
        }}
      >
        {languages.map((language) => (
          <option key={language} value={language} lang={language}>
            {languageNames[language]}
          </option>
        ))}
      </select>
    </label>
  )
}
