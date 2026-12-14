import react from '@vitejs/plugin-react'
import { configDefaults, defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [react()],
  server: {
    // Same layout as production: Caddy strips /api before the server.
    proxy: {
      '/api': {
        target: process.env.AREA_API_URL ?? 'http://localhost:8080',
        rewrite: (path) => path.replace(/^\/api/, ''),
      },
    },
  },
  test: {
    environment: 'jsdom',
    // The browser tests are run by Playwright.
    exclude: [...configDefaults.exclude, 'e2e/**'],
  },
})
