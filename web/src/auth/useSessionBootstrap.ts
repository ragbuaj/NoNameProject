import { useEffect } from 'react'
import { hasAuthParams, useAuth } from 'react-oidc-context'

import { sessionBootstrap } from './oidc'

/**
 * Session upkeep that must run once the app is open, whichever screen is
 * showing (on phones the account panel is not always on screen):
 * - tokens live only in memory, so after a reload try Keycloak's session once
 *   per page load before the login button appears;
 * - if renewal failed and the access token ran out, sign out locally;
 * - a failed redirect back from Keycloak must not leave ?error=... in the address bar.
 * Safe to call from more than one component: every step is idempotent.
 */
export function useSessionBootstrap() {
  const auth = useAuth()
  const { removeUser } = auth
  const error = auth.error as (Error & { source?: string }) | undefined

  useEffect(() => {
    if (sessionBootstrap.silentSigninTried || auth.isLoading || auth.isAuthenticated || auth.activeNavigator || hasAuthParams()) {
      return
    }
    sessionBootstrap.silentSigninTried = true
    void auth.signinSilent()
  }, [auth])

  useEffect(() => auth.events.addAccessTokenExpired(() => void removeUser()), [auth.events, removeUser])

  useEffect(() => {
    if (error?.source === 'signinCallback' && hasAuthParams()) {
      window.history.replaceState({}, document.title, '/')
      window.dispatchEvent(new PopStateEvent('popstate'))
    }
  }, [error])
}
