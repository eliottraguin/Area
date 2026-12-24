import { useEffect, useState } from 'react'
import { NavLink, Route, Routes, useLocation } from 'react-router'
import { useTranslation } from '@area/i18n'
import Home from './Home'
import ImportWorkflow from './ImportWorkflow'
import LanguageSwitch from './LanguageSwitch'
import Login from './Login'
import NotFound from './NotFound'
import Confirm from './Confirm'
import Register from './Register'
import ServiceList from './ServiceList'
import { useSession } from './session'
import WorkflowEditor from './WorkflowEditor'
import WorkflowList from './WorkflowList'

// The pages of the account itself are not where a user wants to land after signing in.
const accountPages = ['/login', '/register', '/confirm']

export default function App({ apiBaseUrl = '/api' }: { apiBaseUrl?: string }) {
  const { t, i18n } = useTranslation()
  const { session, signOut } = useSession()

  // Where the user was before the sign-in, to take them back there.
  const location = useLocation()
  const [lastPage, setLastPage] = useState('/')
  const page = location.pathname + location.search
  if (!accountPages.includes(location.pathname) && page !== lastPage) setLastPage(page)

  // Screen readers pick their voice from the language of the page.
  useEffect(() => {
    document.documentElement.lang = i18n.language
  }, [i18n.language])

  return (
    <>
      <header className="app-header">
        <h1>AREA</h1>
        <nav aria-label={t('nav.label')}>
          <NavLink to="/" end>
            {t('nav.home')}
          </NavLink>{' '}
          <NavLink to="/services">{t('nav.services')}</NavLink>{' '}
          <NavLink to="/workflows">{t('nav.workflows')}</NavLink>
          {!session && (
            <>
              {' '}
              <NavLink className="account" to="/login">{t('nav.login')}</NavLink>{' '}
              <NavLink to="/register">{t('nav.register')}</NavLink>
            </>
          )}
        </nav>
        <div className="tools">
          {session && (
            <p className="session">
              <span>
                {t('session.signedInAs', { email: session.account.email })}
              </span>
              <button type="button" onClick={signOut}>
                {t('session.signOut')}
              </button>
            </p>
          )}
          <LanguageSwitch />
        </div>
      </header>
      <main>
        <Routes>
          <Route path="/" element={<Home apiBaseUrl={apiBaseUrl} />} />
          <Route path="/services" element={<ServiceList apiBaseUrl={apiBaseUrl} />} />
          <Route path="/workflows" element={<WorkflowList apiBaseUrl={apiBaseUrl} />} />
          <Route path="/workflows/import" element={<ImportWorkflow apiBaseUrl={apiBaseUrl} />} />
          <Route path="/workflows/new" element={<WorkflowEditor apiBaseUrl={apiBaseUrl} />} />
          <Route path="/workflows/:workflowId" element={<WorkflowEditor apiBaseUrl={apiBaseUrl} />} />
          <Route path="/login" element={<Login apiBaseUrl={apiBaseUrl} returnTo={lastPage} />} />
          <Route path="/register" element={<Register apiBaseUrl={apiBaseUrl} />} />
          <Route path="/confirm" element={<Confirm apiBaseUrl={apiBaseUrl} />} />
          <Route path="*" element={<NotFound />} />
        </Routes>
      </main>
    </>
  )
}
