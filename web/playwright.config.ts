import { defineConfig } from '@playwright/test'

// Run by hand: `pnpm --filter @area/web test:e2e`. The API is simulated in the test.
export default defineConfig({
  testDir: 'e2e',
  use: { baseURL: 'http://localhost:5199' },
  webServer: {
    command: 'pnpm dev --port 5199 --strictPort',
    url: 'http://localhost:5199',
  },
})
