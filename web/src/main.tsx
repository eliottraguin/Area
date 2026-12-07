import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { createI18n, I18nextProvider, pickLanguage } from '@area/i18n'
import './index.css'
import App from './App.tsx'

const i18n = createI18n(pickLanguage(navigator.languages))

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <I18nextProvider i18n={i18n}>
      {/* The API origin; behind Caddy and the dev server it is /api. */}
      <App apiBaseUrl={import.meta.env.VITE_API_URL || '/api'} />
    </I18nextProvider>
  </StrictMode>,
)
