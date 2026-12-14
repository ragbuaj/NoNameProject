import { afterEach, describe, expect, it, vi } from 'vitest'

describe('oidc runtime config', () => {
  afterEach(() => {
    delete window.__APP_CONFIG__
    vi.resetModules()
  })

  it('prefers trimmed window.__APP_CONFIG__ values over build-time defaults', async () => {
    window.__APP_CONFIG__ = {
      VITE_OIDC_AUTHORITY: '  https://id.example.com/realms/prod  ',
      VITE_OIDC_CLIENT_ID: '  web-prod  ',
    }
    vi.resetModules()

    const { oidcSettings } = await import('./oidc')
    expect(oidcSettings.authority).toBe('https://id.example.com/realms/prod')
    expect(oidcSettings.client_id).toBe('web-prod')
  })

  it('falls back to dev defaults when window.__APP_CONFIG__ values are blank', async () => {
    window.__APP_CONFIG__ = {
      VITE_OIDC_AUTHORITY: '   ',
      VITE_OIDC_CLIENT_ID: '',
    }
    vi.resetModules()

    const { oidcSettings } = await import('./oidc')
    expect(oidcSettings.authority).toBe('http://localhost:8180/realms/nonameproject')
    expect(oidcSettings.client_id).toBe('nonameproject-web')
  })
})
