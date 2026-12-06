import { useSyncExternalStore } from 'react'

function mediaQuery(query: string) {
  return typeof window !== 'undefined' && typeof window.matchMedia === 'function' ? window.matchMedia(query) : null
}

export function useMediaQuery(query: string): boolean {
  return useSyncExternalStore(
    (notify) => {
      const m = mediaQuery(query)
      m?.addEventListener('change', notify)
      return () => m?.removeEventListener('change', notify)
    },
    () => mediaQuery(query)?.matches ?? false,
    () => false,
  )
}

/** The mobile shell is used below 768px (ADR-0018, same breakpoint as Tailwind's md). */
export const MOBILE_QUERY = '(max-width: 767px)'
export const useIsMobile = () => useMediaQuery(MOBILE_QUERY)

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
