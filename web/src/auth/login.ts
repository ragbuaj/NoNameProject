import type { AuthContextProps } from 'react-oidc-context'

import type { LoginState } from './oidc'

/** Sends the user to Keycloak and brings them back to the page they were on. */
export function startLogin(auth: Pick<AuthContextProps, 'signinRedirect'>): void {
  const state: LoginState = { returnTo: window.location.pathname + window.location.search }
  void auth.signinRedirect({ state })
}
