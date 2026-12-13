import { useEffect } from 'react'
import { NavLink, Route, Routes } from 'react-router'
import { useTranslation } from '@area/i18n'
import Home from './Home'
import LanguageSwitch from './LanguageSwitch'
import NotFound from './NotFound'
import Register from './Register'
import ServiceList from './ServiceList'

export default function App({ apiBaseUrl = '/api' }: { apiBaseUrl?: string }) {
  const { t, i18n } = useTranslation()

  // Screen readers pick their voice from the language of the page.
  useEffect(() => {
    document.documentElement.lang = i18n.language
  }, [i18n.language])

  return (
    <>
      <header>
        <h1>AREA</h1>
        <nav aria-label={t('nav.label')}>
          <NavLink to="/" end>
            {t('nav.home')}
          </NavLink>{' '}
          <NavLink to="/services">{t('nav.services')}</NavLink>{' '}
          <NavLink to="/register">{t('nav.register')}</NavLink>
        </nav>
        <LanguageSwitch />
      </header>
      <main>
        <Routes>
          <Route path="/" element={<Home apiBaseUrl={apiBaseUrl} />} />
          <Route path="/services" element={<ServiceList apiBaseUrl={apiBaseUrl} />} />
          <Route path="/register" element={<Register apiBaseUrl={apiBaseUrl} />} />
          <Route path="*" element={<NotFound />} />
        </Routes>
      </main>
    </>
  )
}
