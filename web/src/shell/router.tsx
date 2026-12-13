import { useCallback, useEffect, useMemo, useState, type ComponentProps, type MouseEvent, type ReactNode } from 'react'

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

interface LinkProps extends Omit<ComponentProps<'a'>, 'href'> {
  to: string
  current?: boolean
  onNavigate?: () => void
}

/** An anchor that navigates without a page load (plain clicks only). */
export function Link({ to, children, className, current, onNavigate, onClick, ...rest }: LinkProps) {
  const { go } = useRouter()
  const handleClick = (e: MouseEvent<HTMLAnchorElement>) => {
    onClick?.(e)
    if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return
    e.preventDefault()
    go(to)
    onNavigate?.()
  }
  return (
    <a
      {...rest}
      href={to}
      onClick={handleClick}
      aria-current={current ? 'page' : undefined}
      className={className}
    >
      {children}
    </a>
  )
}
