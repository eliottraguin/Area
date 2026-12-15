import { isLanguage, languageNames, languages, useTranslation } from '@area/i18n'
import { saveLanguage } from './language'
import Select from './Select'

/** Only the name of the language is shown; the word "language" is the list's accessible name. */
export default function LanguageSwitch() {
  const { t, i18n } = useTranslation()
  return (
    <div className="language">
      <Select
        label={t('language.label')}
        value={i18n.language}
        onChange={(language) => {
          if (!isLanguage(language)) return
          saveLanguage(language)
          void i18n.changeLanguage(language)
        }}
        choices={languages.map((language) => ({
          value: language,
          label: languageNames[language],
          lang: language,
        }))}
      />
    </div>
  )
}
