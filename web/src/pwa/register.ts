import { useSyncExternalStore } from 'react'

// Registers the service worker (public/sw.js), tells the UI when a new
// version is waiting, and wipes its caches on logout. Production only: in
// development a service worker would serve stale files while editing.

let waiting: ServiceWorker | null = null
let reloadOnTakeover = false
let registered = false
const listeners = new Set<() => void>()

function setWaiting(w: ServiceWorker | null) {
  waiting = w
  listeners.forEach((l) => l())
}

export function registerServiceWorker(): void {
  if (registered || !import.meta.env.PROD || !('serviceWorker' in navigator)) return
  registered = true

  // The first install also takes control; only reload for an update the user asked for.
  navigator.serviceWorker.addEventListener('controllerchange', () => {
    if (reloadOnTakeover) {
      window.location.reload()
    } else {
      setWaiting(null)
    }
  })

  const register = () => {
    navigator.serviceWorker
      .register('/sw.js')
      .then((reg) => {
        const watch = (w: ServiceWorker) =>
          w.addEventListener('statechange', () => {
            if (w.state === 'installed' && navigator.serviceWorker.controller) {
              setWaiting(w)
            } else if (w.state === 'redundant' && waiting === w) {
              setWaiting(null)
            }
          })
        if (reg.waiting && navigator.serviceWorker.controller) {
          setWaiting(reg.waiting)
          watch(reg.waiting)
        }
        if (reg.installing) watch(reg.installing)
        reg.addEventListener('updatefound', () => {
          if (reg.installing) watch(reg.installing)
        })
      })
      .catch((err: unknown) => console.error('service worker registration failed', err))
  }

  if (document.readyState === 'complete') {
    register()
  } else {
    window.addEventListener('load', register, { once: true })
  }
}

export function useUpdateAvailable(): boolean {
  return useSyncExternalStore(
    (notify) => {
      listeners.add(notify)
      return () => listeners.delete(notify)
    },
    () => waiting !== null,
    () => false,
  )
}

/** Activates the waiting worker; the page reloads once it takes over. */
export function applyUpdate(): void {
  if (!waiting) return
  reloadOnTakeover = true
  waiting.postMessage({ type: 'SKIP_WAITING' })
}

/**
 * Logout cleanup: delete every cache, then let the worker fetch the public
 * app shell again so the installed app still opens offline. The worker never
 * stores API responses, so this is a second line of defence, not the first.
 */
export async function clearPwaCaches(): Promise<void> {
  try {
    if ('caches' in window) await Promise.all((await caches.keys()).map((k) => caches.delete(k)))
    const reg = 'serviceWorker' in navigator ? await navigator.serviceWorker.getRegistration() : undefined
    reg?.active?.postMessage({ type: 'REFRESH_SHELL' })
  } catch (err) {
    console.error('could not clear caches', err)
  }
}
