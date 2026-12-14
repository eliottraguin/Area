import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import { createI18n, I18nextProvider } from '@area/i18n'
import '@fontsource-variable/martian-mono'
import '@fontsource-variable/schibsted-grotesk'
import './theme.css'
import App from './App.tsx'
import { initialLanguage } from './language'
import SessionProvider from './SessionProvider'

const i18n = createI18n(initialLanguage())
// The API origin; behind Caddy and the dev server it is /api.
const apiBaseUrl = import.meta.env.VITE_API_URL || '/api'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <I18nextProvider i18n={i18n}>
      <BrowserRouter>
        <SessionProvider apiBaseUrl={apiBaseUrl}>
          <App apiBaseUrl={apiBaseUrl} />
        </SessionProvider>
      </BrowserRouter>
    </I18nextProvider>
  </StrictMode>,
)
