import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useAuth } from 'react-oidc-context'

import { call } from '@/org/api'

import { PermContext, type PermState } from './permState'

// What the signed-in user may do, from GET /api/v1/me/permissions. Only used
// to hide menus and screens: the API checks every request again.

export function PermissionsProvider({ children }: { children: ReactNode }) {
  const auth = useAuth()
  const token = auth.user?.access_token
  const userId = auth.user?.profile?.sub
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const [attempt, setAttempt] = useState(0)
  const [result, setResult] = useState<{ userId: string; attempt: number; state: PermState } | null>(null)

  const signedIn = Boolean(token)
  useEffect(() => {
    if (!signedIn || !tokenRef.current) return
    const ctrl = new AbortController()
    const id = userId ?? ''
    call<{ permissions: string[] }>(tokenRef.current, 'GET', '/api/v1/me/permissions', undefined, ctrl.signal)
      .then((r) => setResult({ userId: id, attempt, state: { status: 'ready', held: new Set(r.permissions) } }))
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setResult({ userId: id, attempt, state: { status: 'error', retry: () => setAttempt((n) => n + 1) } })
      })
    return () => ctrl.abort()
  }, [signedIn, userId, attempt])

  const value = useMemo<PermState>(() => {
    if (!signedIn) return { status: 'signed-out' }
    if (result && result.userId === (userId ?? '') && result.attempt === attempt) return result.state
    // Keep showing the last answer for this user while a retry runs.
    if (result && result.userId === (userId ?? '') && result.state.status === 'ready') return result.state
    return { status: 'loading' }
  }, [signedIn, userId, attempt, result])

  return <PermContext.Provider value={value}>{children}</PermContext.Provider>
}
