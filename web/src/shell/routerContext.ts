import { createContext, useContext } from 'react'

export interface Location {
  path: string
  search: string
}

export interface Router extends Location {
  /** Moves to `to` (path and optional query). `state` goes to history.state. */
  go: (to: string, opts?: { replace?: boolean; state?: unknown }) => void
}

export const RouterContext = createContext<Router | null>(null)

export function useRouter(): Router {
  const r = useContext(RouterContext)
  if (!r) throw new Error('useRouter must be used inside RouterProvider')
  return r
}
