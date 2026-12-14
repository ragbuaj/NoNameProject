import { defineConfig } from '@playwright/test'

// End-to-end tests run against the production build (the service worker only
// exists there) with the API and the Keycloak login mocked in the browser,
// so no backend or Keycloak is needed. See e2e/support.ts.
const PORT = 4173

export default defineConfig({
  testDir: './e2e',
  fullyParallel: true,
  forbidOnly: Boolean(process.env.CI),
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL: `http://localhost:${PORT}`,
    trace: 'retain-on-failure',
    serviceWorkers: 'block',
  },
  projects: [
    {
      // Phone: 390x844, touch, mobile user agent (ADR-0018, spec 10.1).
      name: 'mobile',
      use: { browserName: 'chromium', viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true, deviceScaleFactor: 2 },
      testMatch: /mobile\.spec\.ts|pwa\.spec\.ts/,
    },
    {
      name: 'desktop',
      use: { browserName: 'chromium', viewport: { width: 1280, height: 800 } },
      testMatch: /desktop\.spec\.ts|tool-reservations\.spec\.ts|maintenance-schedules\.spec\.ts|transfers\.spec\.ts|disposals\.spec\.ts|stocktakes\.spec\.ts|stock\.spec\.ts/,
    },
  ],
  webServer: {
    command: `npm run build && npx vite preview --port ${PORT} --strictPort`,
    url: `http://localhost:${PORT}`,
    reuseExistingServer: !process.env.CI,
    timeout: 180_000,
    env: { VITE_OIDC_AUTHORITY: 'https://id.e2e.test/realms/e2e', VITE_OIDC_CLIENT_ID: 'e2e' },
  },
})
