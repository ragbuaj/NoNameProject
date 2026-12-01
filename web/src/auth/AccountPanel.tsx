import { useEffect, useState } from 'react'
import { ErrorResponse } from 'oidc-client-ts'
import { hasAuthParams, useAuth } from 'react-oidc-context'

import { Button } from '@/components/ui/button'

import { sessionBootstrap, type LoginState } from './oidc'

/** GET /api/v1/me */
export interface Me {
  id: string
  tenant_id: string
  email?: string
  display_name?: string
  employee_id: string | null
}

type MeState = { kind: 'idle' } | { kind: 'ok'; me: Me } | { kind: 'error'; message: string }

/** What react-oidc-context puts in auth.error. */
type AuthError = Error & { source?: string; innerError?: unknown }

const NO_SESSION = new Set(['login_required', 'interaction_required', 'consent_required'])

// A failed silent sign-in or renewal just means "no Keycloak session"; only
// a login the user started is worth an error message.
function loginFailed(err: AuthError | undefined): boolean {
  if (!err || err.source === 'signinSilent' || err.source === 'renewSilent') return false
  const inner = err.innerError
  return !(inner instanceof ErrorResponse && NO_SESSION.has(inner.error ?? ''))
}

export function AccountPanel() {
  const auth = useAuth()
  const { removeUser } = auth
  const [me, setMe] = useState<MeState>({ kind: 'idle' })
  const error = auth.error as AuthError | undefined

  // Tokens live only in memory, so after a reload try Keycloak's session
  // once per page load before showing the login button.
  useEffect(() => {
    if (sessionBootstrap.silentSigninTried || auth.isLoading || auth.isAuthenticated || auth.activeNavigator || hasAuthParams()) {
      return
    }
    sessionBootstrap.silentSigninTried = true
    void auth.signinSilent()
  }, [auth])

  // If renewal failed and the access token ran out, sign out locally so the
  // login button comes back instead of a dead session.
  useEffect(() => auth.events.addAccessTokenExpired(() => void removeUser()), [auth.events, removeUser])

  // A failed redirect back from Keycloak (?error=...) must not leave the
  // auth parameters in the address bar.
  useEffect(() => {
    if (error?.source === 'signinCallback' && hasAuthParams()) {
      window.history.replaceState({}, document.title, '/')
    }
  }, [error])

  const token = auth.user?.access_token
  useEffect(() => {
    if (!token) return
    const ctrl = new AbortController()
    // No "loading" reset here: the first load shows the idle text, and a
    // renewed token keeps showing the account while it re-fetches.
    fetch('/api/v1/me', {
      headers: { Accept: 'application/json', Authorization: `Bearer ${token}` },
      signal: ctrl.signal,
    })
      .then(async (res) => {
        if (res.ok) {
          setMe({ kind: 'ok', me: (await res.json()) as Me })
        } else if (res.status === 401) {
          // The backend no longer accepts this token: back to the login button.
          void removeUser()
        } else if (res.status === 403) {
          setMe({ kind: 'error', message: 'Akun Anda tidak aktif di organisasi ini. Hubungi admin.' })
        } else {
          setMe({ kind: 'error', message: 'Akun tidak bisa dimuat. Coba lagi nanti.' })
        }
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setMe({ kind: 'error', message: 'Backend tidak terhubung.' })
      })
    return () => ctrl.abort()
  }, [token, removeUser])

  if (auth.isLoading || auth.activeNavigator) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        Memeriksa sesi…
      </p>
    )
  }

  if (!auth.isAuthenticated) {
    const login = () => {
      const state: LoginState = { returnTo: window.location.pathname + window.location.search }
      void auth.signinRedirect({ state })
    }
    return (
      <div className="space-y-2">
        {loginFailed(error) && (
          <p role="alert" className="text-sm text-destructive">
            Login gagal. Coba lagi.
          </p>
        )}
        <Button className="w-full" onClick={login}>
          Masuk
        </Button>
      </div>
    )
  }

  return (
    <div className="space-y-3">
      <div data-testid="account">
        {me.kind === 'ok' ? (
          <div role="status">
            <p className="font-medium">{me.me.display_name || me.me.email || 'Pengguna'}</p>
            {me.me.email && <p className="text-sm text-muted-foreground">{me.me.email}</p>}
          </div>
        ) : me.kind === 'error' ? (
          <p role="alert" className="text-sm text-destructive">
            {me.message}
          </p>
        ) : (
          <p role="status" className="text-sm text-muted-foreground">
            Memuat akun…
          </p>
        )}
      </div>
      <Button className="w-full" variant="outline" onClick={() => void auth.signoutRedirect()}>
        Keluar
      </Button>
    </div>
  )
}
