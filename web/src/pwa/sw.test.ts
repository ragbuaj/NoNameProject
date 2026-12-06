import { describe, expect, it } from 'vitest'

import swSource from '../../public/sw.js?raw'

// Runs public/sw.js in a sandbox and drives its fetch handler, to prove it
// keeps API answers and credentialed requests out of Cache Storage.

type Listener = (event: unknown) => void

function load() {
  const listeners: Record<string, Listener> = {}
  const puts: string[] = []
  const cache = {
    add: async () => undefined,
    put: async (req: { url: string }) => void puts.push(req.url),
    match: async () => undefined,
  }
  const self = {
    location: { origin: 'https://app.test' },
    addEventListener: (type: string, fn: Listener) => (listeners[type] = fn),
    clients: { claim: async () => undefined },
    skipWaiting: () => undefined,
  }
  const sandbox = {
    self,
    caches: { open: async () => cache, keys: async () => [], delete: async () => true, match: async () => undefined },
    fetch: async (r: { url: string }) => ({ ok: true, type: 'basic', url: r.url, headers: new Headers({ 'Content-Type': 'application/json' }), clone() { return this } }),
    Request,
    Response,
    URL,
    Headers,
  }
  new Function(...Object.keys(sandbox), swSource)(...Object.values(sandbox))
  return { listeners, puts }
}

function dispatch(fetchHandler: Listener, url: string, init: { method?: string; headers?: Record<string, string>; mode?: string } = {}) {
  const request = { url, method: init.method ?? 'GET', mode: init.mode ?? 'cors', headers: new Headers(init.headers) }
  let responded: Promise<unknown> | undefined
  const waits: Promise<unknown>[] = []
  fetchHandler({ request, respondWith: (p: Promise<unknown>) => (responded = p), waitUntil: (p: Promise<unknown>) => waits.push(p) })
  return { handled: responded !== undefined, response: responded, waits }
}

describe('service worker', () => {
  it.each([
    ['https://app.test/api/v1/assets', {}],
    ['https://app.test/api/v1/me', {}],
    ['https://app.test/auth/callback?code=x', { mode: 'navigate' }],
    ['https://app.test/auth/silent-callback', { mode: 'navigate' }],
    ['https://app.test/healthz', {}],
    ['https://app.test/assets/index-abc.js', { headers: { Authorization: 'Bearer secret' } }],
    ['https://app.test/api/v1/assets', { method: 'POST' }],
    ['https://id.example.com/realms/x/protocol/openid-connect/token', {}],
  ])('does not touch %s', (url, init) => {
    const { listeners, puts } = load()
    const r = dispatch(listeners.fetch, url, init)
    expect(r.handled).toBe(false)
    expect(puts).toEqual([])
  })

  it('caches built static files', async () => {
    const { listeners, puts } = load()
    const r = dispatch(listeners.fetch, 'https://app.test/assets/index-abc.js')
    expect(r.handled).toBe(true)
    await r.response
    expect(puts).toEqual(['https://app.test/assets/index-abc.js'])
  })

  it('handles page navigations itself', async () => {
    const { listeners } = load()
    const r = dispatch(listeners.fetch, 'https://app.test/aset', { mode: 'navigate' })
    expect(r.handled).toBe(true)
  })
})
