// Service worker: keeps the public app shell (HTML, JS, CSS, icons) so the
// installed app opens without a network (ADR-0018).
//
// It NEVER caches API answers or anything that carries credentials: tenant
// and personal data stay out of Cache Storage. Only these requests are
// handled at all: same-origin GET for the page itself and for static files.
// Everything else (/api, /auth, health checks, requests with an
// Authorization header, other origins) goes straight to the network.
//
// Bump VERSION when this file's logic changes; old caches are deleted on activate.

const VERSION = 'v1'
const SHELL = `shell-${VERSION}`
const STATIC = `static-${VERSION}`
const SHELL_FILES = ['/', '/manifest.webmanifest', '/favicon.svg', '/icons/icon-192.png', '/icons/icon-512.png']

const NETWORK_ONLY = ['/api/', '/auth/', '/healthz', '/readyz']

function handled(request) {
  if (request.method !== 'GET' || request.headers.has('Authorization') || request.headers.has('Range')) return false
  const url = new URL(request.url)
  if (url.origin !== self.location.origin) return false
  return !NETWORK_ONLY.some((p) => url.pathname === p || url.pathname.startsWith(p))
}

async function precache() {
  const cache = await caches.open(SHELL)
  // One missing file must not block the install.
  await Promise.all(SHELL_FILES.map((f) => cache.add(new Request(f, { credentials: 'omit' })).catch(() => undefined)))
}

self.addEventListener('install', (event) => {
  event.waitUntil(precache())
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    (async () => {
      const keep = new Set([SHELL, STATIC])
      for (const key of await caches.keys()) if (!keep.has(key)) await caches.delete(key)
      await self.clients.claim()
    })(),
  )
})

self.addEventListener('message', (event) => {
  if (event.data?.type === 'SKIP_WAITING') self.skipWaiting()
  // After logout the page deleted every cache; fetch the public shell again.
  if (event.data?.type === 'REFRESH_SHELL') event.waitUntil(precache())
})

self.addEventListener('fetch', (event) => {
  const { request } = event
  if (!handled(request)) return
  const url = new URL(request.url)

  if (request.mode === 'navigate') {
    // Network first so a deploy shows at once; the cached shell only when offline.
    event.respondWith(
      fetch(request)
        .then((res) => {
          // The single-page app answers every path with the same index.html.
          if (res.ok && res.type === 'basic' && (res.headers.get('Content-Type') ?? '').includes('text/html')) {
            const copy = res.clone()
            event.waitUntil(caches.open(SHELL).then((c) => c.put('/', copy)))
          }
          return res
        })
        .catch(async () => (await caches.match('/', { cacheName: SHELL })) ?? Response.error()),
    )
    return
  }

  // Built files have a hash in their name and never change: cache first.
  if (url.pathname.startsWith('/assets/')) {
    event.respondWith(
      (async () => {
        const cached = await caches.match(request, { cacheName: STATIC })
        if (cached) return cached
        const res = await fetch(request)
        if (res.ok && res.type === 'basic') (await caches.open(STATIC)).put(request, res.clone())
        return res
      })(),
    )
    return
  }

  // Icons, manifest, favicon: show the cached copy and refresh it in the background.
  if (SHELL_FILES.includes(url.pathname)) {
    event.respondWith(
      (async () => {
        const cache = await caches.open(SHELL)
        const cached = await cache.match(request)
        const fresh = fetch(request)
          .then((res) => {
            if (res.ok && res.type === 'basic') cache.put(request, res.clone())
            return res
          })
          .catch(() => undefined)
        return cached ?? (await fresh) ?? Response.error()
      })(),
    )
  }
})
