import type { Page } from '@playwright/test'

// Mocks for the two things the app talks to, so e2e needs neither a backend
// nor Keycloak: the OpenID Connect endpoints of the build-time authority and
// the /api/v1 routes. Nothing here runs in the shipped app.

export const AUTHORITY = 'https://id.e2e.test/realms/e2e'

const b64 = (o: object) => Buffer.from(JSON.stringify(o)).toString('base64url')

function idToken(): string {
  const now = Math.floor(Date.now() / 1000)
  // oidc-client-ts reads the claims; the signature is checked by the server, not by the browser app.
  return `${b64({ alg: 'none', typ: 'JWT' })}.${b64({ iss: AUTHORITY, sub: 'user-1', aud: 'e2e', exp: now + 3600, iat: now, name: 'Alice Teknisi', email: 'alice@example.test' })}.sig`
}

const assets = [
  { id: 'a1', asset_code: 'AST-0001', name: 'Pompa air utama', category: { id: 'c1', name: 'Pompa' }, company_id: 'co', site: { id: 's1', name: 'Pabrik A' }, location: { id: 'l1', name: 'Gudang 1' }, department: { id: 'd1', name: 'Produksi' }, status: 'AKTIF', is_tool: false, acquired_at: null, custom_fields: {}, version: 1, component_count: 2, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' },
  { id: 'a2', asset_code: 'AST-0002', name: 'Genset 100 kVA', category: { id: 'c2', name: 'Genset' }, company_id: 'co', site: { id: 's1', name: 'Pabrik A' }, location: { id: 'l2', name: 'Ruang listrik' }, department: { id: 'd1', name: 'Produksi' }, status: 'IDLE', is_tool: false, acquired_at: null, custom_fields: {}, version: 1, component_count: 0, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' },
]

export interface MockOptions {
  permissions: string[]
  /** Permissions held tenant-wide (some pages read this list instead). */
  tenantWide?: string[]
  /** Every API path the app asked for, to assert what was (not) requested. */
  seen?: string[]
}

/** Answers the Keycloak endpoints; the authorize step sends the browser straight back with a code. */
export async function mockLogin(page: Page) {
  await page.route(`${AUTHORITY}/**`, async (route) => {
    const url = new URL(route.request().url())
    if (url.pathname.endsWith('/.well-known/openid-configuration')) {
      return route.fulfill({
        json: {
          issuer: AUTHORITY,
          authorization_endpoint: `${AUTHORITY}/protocol/openid-connect/auth`,
          token_endpoint: `${AUTHORITY}/protocol/openid-connect/token`,
          end_session_endpoint: `${AUTHORITY}/protocol/openid-connect/logout`,
          jwks_uri: `${AUTHORITY}/protocol/openid-connect/certs`,
        },
      })
    }
    if (url.pathname.endsWith('/protocol/openid-connect/auth')) {
      const redirect = new URL(url.searchParams.get('redirect_uri')!)
      // prompt=none is the silent check at page load: no Keycloak session yet.
      if (url.searchParams.get('prompt') === 'none') redirect.searchParams.set('error', 'login_required')
      else redirect.searchParams.set('code', 'e2e-code')
      redirect.searchParams.set('state', url.searchParams.get('state')!)
      return route.fulfill({ status: 302, headers: { location: redirect.toString() } })
    }
    if (url.pathname.endsWith('/protocol/openid-connect/token')) {
      return route.fulfill({ json: { access_token: 'e2e-access-token', token_type: 'Bearer', id_token: idToken(), expires_in: 3600, scope: 'openid profile email' } })
    }
    if (url.pathname.endsWith('/protocol/openid-connect/logout')) {
      return route.fulfill({ status: 302, headers: { location: new URL('/', page.url()).toString() } })
    }
    return route.fulfill({ status: 404, body: '' })
  })
}

export async function mockApi(page: Page, { permissions, tenantWide = [], seen }: MockOptions) {
  await page.route('**/healthz', (r) => r.fulfill({ json: {} }))
  await page.route('**/readyz', (r) => r.fulfill({ json: {} }))
  await page.route('**/api/v1/**', (route) => {
    const url = new URL(route.request().url())
    seen?.push(url.pathname)
    switch (url.pathname) {
      case '/api/v1/me':
        return route.fulfill({ json: { id: 'user-1', tenant_id: 'tenant-1', display_name: 'Alice Teknisi', email: 'alice@example.test', employee_id: null } })
      case '/api/v1/me/permissions':
        return route.fulfill({ json: { permissions, tenant_wide: tenantWide } })
      case '/api/v1/assets':
        return route.fulfill({ json: { items: assets, total: assets.length } })
      default:
        return route.fulfill({ json: { items: [], total: 0 } })
    }
  })
}

/** Opens the app, logs in through the mocked Keycloak and waits until the permissions are loaded. */
export async function signIn(page: Page, path = '/') {
  await page.goto(path)
  const loaded = page.waitForResponse((r) => new URL(r.url()).pathname === '/api/v1/me/permissions')
  await page.getByRole('button', { name: 'Masuk' }).first().click()
  await loaded
}
