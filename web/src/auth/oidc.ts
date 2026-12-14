// Login with Keycloak over OpenID Connect (ADR-0006, docs/auth.md).
//
// - Authorization Code + PKCE (S256), which oidc-client-ts does by default.
// - Tokens live only in memory (InMemoryWebStorage), never in localStorage
//   or sessionStorage, so an injected script cannot lift them from storage.
//   After a page reload the app signs in again silently through Keycloak's
//   session cookie (hidden iframe, prompt=none); if that session is gone the
//   user sees the login button. This needs the app and Keycloak on the same
//   site (for example app.example.com and id.example.com).
// - sessionStorage keeps only the short-lived login state (PKCE verifier)
//   while the browser is away at Keycloak.
// - Access tokens are renewed with the refresh token before they expire;
//   the realm rotates refresh tokens on every use.
import { InMemoryWebStorage, WebStorageStateStore, type User, type UserManagerSettings } from 'oidc-client-ts'

export const CALLBACK_PATH = '/auth/callback'
export const SILENT_CALLBACK_PATH = '/auth/silent-callback'

export interface AppConfig {
  VITE_OIDC_AUTHORITY?: string
  VITE_OIDC_CLIENT_ID?: string
}

declare global {
  interface Window {
    __APP_CONFIG__?: AppConfig
  }
}

const origin = window.location.origin

// Runtime config from /env-config.js takes precedence so one container image
// can be promoted across staging and production (ADR-0001). Defaults are for
// local development only; a production build must set both values.
function setting(name: 'VITE_OIDC_AUTHORITY' | 'VITE_OIDC_CLIENT_ID', devDefault: string): string {
  const runtime = window.__APP_CONFIG__?.[name]?.trim()
  if (runtime) return runtime
  const value = (import.meta.env[name] as string | undefined)?.trim()
  if (value) return value
  if (import.meta.env.PROD) throw new Error(`${name} must be set for a production build`)
  return devDefault
}

const authority = setting('VITE_OIDC_AUTHORITY', 'http://localhost:8180/realms/nonameproject')
if (import.meta.env.PROD && !authority.startsWith('https://')) {
  throw new Error('VITE_OIDC_AUTHORITY must use https in a production build')
}

export const oidcSettings: UserManagerSettings = {
  authority,
  client_id: setting('VITE_OIDC_CLIENT_ID', 'nonameproject-web'),
  // Exact URIs registered on the Keycloak client (no wildcards).
  redirect_uri: origin + CALLBACK_PATH,
  silent_redirect_uri: origin + SILENT_CALLBACK_PATH,
  post_logout_redirect_uri: origin + '/',
  response_type: 'code',
  scope: 'openid profile email',
  userStore: new WebStorageStateStore({ store: new InMemoryWebStorage() }),
  stateStore: new WebStorageStateStore({ store: window.sessionStorage }),
  automaticSilentRenew: true,
  silentRequestTimeoutInSeconds: 5,
  // The session lives in Keycloak; nothing to poll from here.
  monitorSession: false,
}

/** State carried through the login redirect. */
export interface LoginState {
  returnTo?: string
}

/** Only same-origin paths: never redirect to another site after login. */
export function safeReturnTo(value: unknown): string {
  return typeof value === 'string' && value.startsWith('/') && !value.startsWith('//') && !value.startsWith('/\\')
    ? value
    : '/'
}

/** Back to where the user was, and the ?code=...&state=... out of the address bar. */
export function onSigninCallback(user: User | void): void {
  const state = user ? (user.state as LoginState | undefined) : undefined
  window.history.replaceState({}, document.title, safeReturnTo(state?.returnTo))
  // replaceState is silent; tell the router the address changed.
  window.dispatchEvent(new PopStateEvent('popstate'))
}

/** Silent sign-in is tried once per page load, not once per component mount. */
export const sessionBootstrap = { silentSigninTried: false }
