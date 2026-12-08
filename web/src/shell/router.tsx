import { useCallback, useEffect, useMemo, useState, type MouseEvent, type ReactNode } from 'react'

import { RouterContext, useRouter, type Location, type Router } from './routerContext'

// A router library is not worth it yet: pages are picked by path and the
// only other state kept in the address is a query string (for example the
// open bottom sheet, so the browser's back button closes it, ADR-0018).

const read = (): Location => ({ path: window.location.pathname, search: window.location.search })

export function RouterProvider({ children }: { children: ReactNode }) {
  const [loc, setLoc] = useState<Location>(read)
  useEffect(() => {
    const onPop = () => setLoc(read())
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [])
  const go = useCallback<Router['go']>((to, opts) => {
    if (to === window.location.pathname + window.location.search && !opts?.replace) return
    if (opts?.replace) window.history.replaceState(opts.state ?? {}, '', to)
    else window.history.pushState(opts?.state ?? {}, '', to)
    setLoc(read())
  }, [])
  const value = useMemo(() => ({ ...loc, go }), [loc, go])
  return <RouterContext.Provider value={value}>{children}</RouterContext.Provider>
}

interface LinkProps {
  to: string
  children: ReactNode
  className?: string
  current?: boolean
  replace?: boolean
  onNavigate?: () => void
  'aria-label'?: string
  title?: string
}

/** An anchor that navigates without a page load (plain clicks only). */
export function Link({ to, children, className, current, replace, onNavigate, title, ...rest }: LinkProps) {
  const { go } = useRouter()
  const onClick = (e: MouseEvent<HTMLAnchorElement>) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return
    e.preventDefault()
    go(to, replace ? { replace: true } : undefined)
    onNavigate?.()
  }
  return (
    <a href={to} onClick={onClick} aria-current={current ? 'page' : undefined} className={className} aria-label={rest['aria-label']} title={title}>
      {children}
    </a>
  )
}
