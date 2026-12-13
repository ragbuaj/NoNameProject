import { useEffect, useState } from 'react'
import { LogIn, LogOut } from 'lucide-react'
import { ErrorResponse } from 'oidc-client-ts'
import { useAuth } from 'react-oidc-context'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Separator } from '@/components/ui/separator'
import { useT } from '@/i18n'

import { clearPwaCaches } from '@/pwa/register'

import { startLogin } from './login'
import { useSessionBootstrap } from './useSessionBootstrap'

/** GET /api/v1/me */
export interface Me {
  id: string
  tenant_id: string
  email?: string
  display_name?: string
  employee_id: string | null
}

type MeErrorKey = 'auth.error.inactive' | 'auth.error.loadFailed' | 'auth.error.unreachable'

type MeState = { kind: 'idle' } | { kind: 'ok'; me: Me } | { kind: 'error'; errorKey: MeErrorKey }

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

function getInitials(label: string): string {
  const parts = label
    .trim()
    .split(/[\s@._-]+/)
    .filter(Boolean)
  if (parts.length === 0) return 'U'
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase()
  return `${parts[0][0]}${parts[1][0]}`.toUpperCase()
}

export function AccountPanel({ embedded = false }: { embedded?: boolean }) {
  const { t } = useT()
  const auth = useAuth()
  const { removeUser } = auth
  const [me, setMe] = useState<MeState>({ kind: 'idle' })
  const error = auth.error as AuthError | undefined

  useSessionBootstrap()

  const token = auth.user?.access_token
  const hasToken = Boolean(token)
  const [prevHasToken, setPrevHasToken] = useState(hasToken)
  if (hasToken !== prevHasToken) {
    setPrevHasToken(hasToken)
    if (!hasToken) {
      setMe({ kind: 'idle' })
    }
  }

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
        if (ctrl.signal.aborted) return
        if (res.ok) {
          const data = (await res.json()) as Me
          if (ctrl.signal.aborted) return
          setMe({ kind: 'ok', me: data })
        } else if (res.status === 401) {
          // The backend no longer accepts this token: back to the login button.
          void removeUser()
        } else if (res.status === 403) {
          setMe({ kind: 'error', errorKey: 'auth.error.inactive' })
        } else {
          setMe({ kind: 'error', errorKey: 'auth.error.loadFailed' })
        }
      })
      .catch((err: unknown) => {
        if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
        setMe({ kind: 'error', errorKey: 'auth.error.unreachable' })
      })
    return () => ctrl.abort()
  }, [token, removeUser])

  // The cache holds no personal data, but it is wiped on logout anyway.
  const logout = async () => {
    await clearPwaCaches()
    await auth.signoutRedirect()
  }

  let body: React.ReactNode

  if (auth.isLoading || auth.activeNavigator) {
    body = (
      <p role="status" className="text-sm text-muted-foreground">
        {t('auth.checkingSession')}
      </p>
    )
  } else if (!auth.isAuthenticated) {
    body = (
      <div className="space-y-3">
        {loginFailed(error) && (
          <p
            role="alert"
            className="rounded-md border border-[var(--status-danger-border)] bg-[var(--status-danger-bg)] px-3 py-2 text-xs font-medium text-[var(--status-danger-fg)]"
          >
            {t('auth.loginFailed')}
          </p>
        )}
        <div className="space-y-1">
          <p className="text-sm font-semibold text-foreground">{t('auth.signedOutTitle')}</p>
          <p className="text-xs text-muted-foreground">{t('auth.signedOutDescription')}</p>
        </div>
        <Button className="w-full" onClick={() => startLogin(auth)}>
          <LogIn className="size-4" aria-hidden="true" />
          {t('auth.signIn')}
        </Button>
      </div>
    )
  } else {
    const fallbackUser = t('auth.fallbackUser')
    const displayName = me.kind === 'ok' ? me.me.display_name || me.me.email || fallbackUser : fallbackUser
    body = (
      <div className="space-y-3">
        <div data-testid="account">
          {me.kind === 'ok' ? (
            <div role="status" className="flex items-start gap-3">
              <span
                aria-hidden="true"
                className="inline-flex size-9 shrink-0 items-center justify-center rounded-full bg-accent text-xs font-bold text-primary"
              >
                {getInitials(displayName)}
              </span>
              <div className="min-w-0 flex-1 space-y-1">
                <p className="truncate text-sm font-semibold text-foreground">{displayName}</p>
                {me.me.email && <p className="truncate text-xs text-muted-foreground">{me.me.email}</p>}
                <div className="pt-0.5">
                  <Badge variant={me.me.employee_id ? 'accent' : 'neutral'}>
                    {me.me.employee_id ? t('auth.badge.employeeLinked') : t('auth.badge.ssoAccount')}
                  </Badge>
                </div>
              </div>
            </div>
          ) : me.kind === 'error' ? (
            <p
              role="alert"
              className="rounded-md border border-[var(--status-danger-border)] bg-[var(--status-danger-bg)] px-3 py-2 text-xs font-medium text-[var(--status-danger-fg)]"
            >
              {t(me.errorKey)}
            </p>
          ) : (
            <p role="status" className="text-sm text-muted-foreground">
              {t('auth.loadingAccount')}
            </p>
          )}
        </div>
        <Separator />
        <Button className="w-full" variant="outline" size="sm" onClick={() => void logout()}>
          <LogOut className="size-4" aria-hidden="true" />
          {t('auth.signOut')}
        </Button>
      </div>
    )
  }

  if (embedded) {
    return body
  }

  return (
    <Card className="py-4">
      <CardContent className="px-4">{body}</CardContent>
    </Card>
  )
}
