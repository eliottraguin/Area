import { Link } from 'react-router'
import { useTranslation } from '@area/i18n'

export default function NotFound() {
  const { t } = useTranslation()
  return (
    <section className="narrow" aria-labelledby="not-found-title">
      <h2 id="not-found-title">{t('notFound.title')}</h2>
      <p>{t('notFound.text')}</p>
      <p>
        <Link to="/">{t('notFound.back')}</Link>
      </p>
    </section>
  )
}
