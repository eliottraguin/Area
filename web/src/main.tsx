import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import { createI18n, I18nextProvider } from '@area/i18n'
import './index.css'
import App from './App.tsx'
import { initialLanguage } from './language'

const i18n = createI18n(initialLanguage())

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <I18nextProvider i18n={i18n}>
      {/* The API origin; behind Caddy and the dev server it is /api. */}
      <BrowserRouter>
        <App apiBaseUrl={import.meta.env.VITE_API_URL || '/api'} />
      </BrowserRouter>
    </I18nextProvider>
  </StrictMode>,
)
