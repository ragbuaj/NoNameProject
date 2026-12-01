import { StrictMode } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ErrorResponse } from 'oidc-client-ts'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AccountPanel } from './AccountPanel'
import { oidcSettings, safeReturnTo, sessionBootstrap } from './oidc'

const auth = {
  isLoading: false,
  isAuthenticated: false,
  activeNavigator: undefined as string | undefined,
  error: undefined as unknown,
  user: null as { access_token: string } | null,
  events: { addAccessTokenExpired: vi.fn(() => () => {}) },
  signinSilent: vi.fn(async () => null),
  signinRedirect: vi.fn(async (_args?: unknown) => undefined),
  signoutRedirect: vi.fn(async () => undefined),
  removeUser: vi.fn(async () => undefined),
}

// A fresh object per render, like the real hook, so effects that depend on
// it really re-run.
vi.mock('react-oidc-context', () => ({
  hasAuthParams: () => false,
  useAuth: () => ({ ...auth }),
}))

// The shape react-oidc-context gives auth.error.
function authError(source: string, code?: string) {
  const inner = code ? new ErrorResponse({ error: code }) : new Error('network down')
  return Object.assign(new Error(inner.message), { source, innerError: inner })
}

function signedIn(token = 'access-token-1') {
  auth.isAuthenticated = true
  auth.user = { access_token: token }
}

function mockMe(status: number, body: unknown = {}) {
  const fn = vi.fn(async () => new Response(JSON.stringify(body), { status }))
  vi.stubGlobal('fetch', fn)
  return fn
}

beforeEach(() => {
  Object.assign(auth, { isLoading: false, isAuthenticated: false, activeNavigator: undefined, error: undefined, user: null })
  sessionBootstrap.silentSigninTried = false
  vi.clearAllMocks()
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AccountPanel', () => {
  it('tries a silent sign-in once per page load, then offers the login button', async () => {
    auth.isLoading = true
    const { rerender, unmount } = render(
      <StrictMode>
        <AccountPanel />
      </StrictMode>,
    )
    expect(auth.signinSilent).not.toHaveBeenCalled()

    auth.isLoading = false
    rerender(
      <StrictMode>
        <AccountPanel />
      </StrictMode>,
    )
    auth.activeNavigator = 'signinSilent'
    rerender(<AccountPanel />)
    auth.activeNavigator = undefined
    auth.error = authError('signinSilent', 'login_required')
    rerender(<AccountPanel />)
    unmount()
    render(<AccountPanel />) // a remount does not start another attempt

    expect(auth.signinSilent).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Masuk' }))
    expect(auth.signinRedirect).toHaveBeenCalledWith({ state: { returnTo: '/' } })
  })

  it('does not report a missing Keycloak session or a silent timeout as an error', () => {
    for (const err of [authError('signinSilent', 'login_required'), authError('signinSilent'), authError('renewSilent')]) {
      auth.error = err
      const { unmount } = render(<AccountPanel />)
      expect(screen.queryByRole('alert')).not.toBeInTheDocument()
      unmount()
    }
  })

  it('reports a failed login the user started', () => {
    auth.error = authError('signinCallback', 'access_denied')
    render(<AccountPanel />)
    expect(screen.getByRole('alert')).toHaveTextContent('Login gagal')
  })

  it('loads the account with the access token as a bearer header', async () => {
    signedIn()
    const fetchMe = mockMe(200, { id: 'u1', tenant_id: 't1', email: 'alice@demo-a.test', display_name: 'Alice Demo', employee_id: null })
    render(<AccountPanel />)

    expect(await screen.findByText('Alice Demo')).toBeInTheDocument()
    expect(fetchMe).toHaveBeenCalledWith(
      '/api/v1/me',
      expect.objectContaining({ headers: expect.objectContaining({ Authorization: 'Bearer access-token-1' }) }),
    )
    expect(auth.signinSilent).not.toHaveBeenCalled()
  })

  it('logs out through Keycloak', async () => {
    signedIn()
    mockMe(200, { id: 'u1', tenant_id: 't1', employee_id: null })
    render(<AccountPanel />)

    await userEvent.click(screen.getByRole('button', { name: 'Keluar' }))
    expect(auth.signoutRedirect).toHaveBeenCalledTimes(1)
  })

  it('explains a disabled account', async () => {
    signedIn()
    mockMe(403, { error: 'forbidden' })
    render(<AccountPanel />)

    expect(await screen.findByRole('alert')).toHaveTextContent('tidak aktif')
  })

  it('drops a token the backend rejects, so the login button returns', async () => {
    signedIn()
    mockMe(401, { error: 'unauthorized' })
    render(<AccountPanel />)

    await vi.waitFor(() => expect(auth.removeUser).toHaveBeenCalledTimes(1))
  })

  it('signs out locally when the access token expires', () => {
    signedIn()
    mockMe(200, { id: 'u1', tenant_id: 't1', employee_id: null })
    render(<AccountPanel />)

    const onExpired = (auth.events.addAccessTokenExpired.mock.calls.at(-1) as unknown as [() => void])[0]
    onExpired()
    expect(auth.removeUser).toHaveBeenCalled()
  })
})

describe('oidc settings', () => {
  it('keeps the signed-in user (tokens) in memory, not in web storage', async () => {
    localStorage.clear()
    sessionStorage.clear()
    await oidcSettings.userStore!.set('user', JSON.stringify({ access_token: 'secret-token' }))

    expect(await oidcSettings.userStore!.get('user')).toContain('secret-token')
    expect(localStorage.length + sessionStorage.length).toBe(0)
  })

  it('uses exact redirect URIs and the code flow', () => {
    expect(oidcSettings.response_type).toBe('code')
    expect(oidcSettings.redirect_uri).toBe(`${window.location.origin}/auth/callback`)
    expect(oidcSettings.silent_redirect_uri).toBe(`${window.location.origin}/auth/silent-callback`)
  })

  it('returns only to same-origin paths after login', () => {
    expect(safeReturnTo('/assets?x=1')).toBe('/assets?x=1')
    for (const bad of ['https://evil.test/', '//evil.test', '/\\evil.test', 'javascript:alert(1)', undefined, 42]) {
      expect(safeReturnTo(bad)).toBe('/')
    }
  })
})
