import { createContext, useContext } from 'react'

export type PermState =
  | { status: 'signed-out' }
  | { status: 'loading' }
  | { status: 'ready'; held: ReadonlySet<string> }
  | { status: 'error'; retry: () => void }


export const PermContext = createContext<PermState>({ status: 'signed-out' })

export const usePermissions = () => useContext(PermContext)

/** Who may see a route. */
export type Access = 'public' | 'signed-in' | readonly string[]

/** true / false once known; null while the answer is still loading. */
export function allows(state: PermState, access: Access): boolean | null {
  if (access === 'public') return true
  if (state.status === 'signed-out') return false
  if (access === 'signed-in') return true
  if (state.status === 'error') return false
  if (state.status === 'loading') return null
  return access.some((p) => state.held.has(p))
}
