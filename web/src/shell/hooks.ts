import { useSyncExternalStore } from 'react'

function mediaQuery(query: string) {
  return typeof window !== 'undefined' && typeof window.matchMedia === 'function' ? window.matchMedia(query) : null
}

/** `fallback` is the answer where matchMedia does not exist (tests, server). */
export function useMediaQuery(query: string, fallback = false): boolean {
  return useSyncExternalStore(
    (notify) => {
      const m = mediaQuery(query)
      m?.addEventListener('change', notify)
      return () => m?.removeEventListener('change', notify)
    },
    () => mediaQuery(query)?.matches ?? fallback,
    () => fallback,
  )
}

/** The mobile shell is used below 768px (ADR-0018, same breakpoint as Tailwind's md). */
export const MOBILE_QUERY = '(max-width: 767px)'
export const useIsMobile = () => useMediaQuery(MOBILE_QUERY)

/**
 * Lists are a table from 1024px up (Tailwind's lg) and cards below it, so
 * tablets get cards too. Overlays (forms, filters) are bottom sheets only on
 * phones; tablets keep the modal and the side drawer.
 */
export const DESKTOP_QUERY = '(min-width: 1024px)'
export const useIsDesktop = () => useMediaQuery(DESKTOP_QUERY, true)

export function useOnline(): boolean {
  return useSyncExternalStore(
    (notify) => {
      window.addEventListener('online', notify)
      window.addEventListener('offline', notify)
      return () => {
        window.removeEventListener('online', notify)
        window.removeEventListener('offline', notify)
      }
    },
    () => navigator.onLine,
    () => true,
  )
}
