import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { UserManager } from 'oidc-client-ts'
import { AuthProvider } from 'react-oidc-context'
import './index.css'
import App from './App.tsx'
import { registerServiceWorker } from './pwa/register.ts'
import { SILENT_CALLBACK_PATH, oidcSettings, onSigninCallback } from './auth/oidc.ts'

if (window.location.pathname === SILENT_CALLBACK_PATH) {
  // Runs inside the hidden iframe of a silent sign-in: hand the result to
  // the parent window and render nothing.
  new UserManager({ ...oidcSettings, automaticSilentRenew: false })
    .signinSilentCallback()
    .catch((err: unknown) => console.error('silent sign-in callback failed', err))
} else {
  registerServiceWorker()
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <AuthProvider {...oidcSettings} onSigninCallback={onSigninCallback}>
        <App />
      </AuthProvider>
    </StrictMode>,
  )
}
