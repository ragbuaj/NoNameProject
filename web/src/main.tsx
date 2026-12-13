import { UserManager } from 'oidc-client-ts'

import { SILENT_CALLBACK_PATH, oidcSettings } from './auth/oidc.ts'

if (window.location.pathname === SILENT_CALLBACK_PATH) {
  // Runs inside the hidden iframe of a silent sign-in: hand the result to
  // the parent window and render nothing.
  new UserManager({ ...oidcSettings, automaticSilentRenew: false })
    .signinSilentCallback()
    .catch((err: unknown) => console.error('silent sign-in callback failed', err))
} else {
  void import('./mount.tsx').then((m) => m.mountApp())
}
