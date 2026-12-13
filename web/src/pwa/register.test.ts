import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

type Listener = () => void

class FakeServiceWorker {
  state: ServiceWorkerState
  private listeners = new Map<string, Set<Listener>>()
  postMessage = vi.fn()

  constructor(initialState: ServiceWorkerState) {
    this.state = initialState
  }

  addEventListener(type: string, fn: Listener) {
    let set = this.listeners.get(type)
    if (!set) {
      set = new Set()
      this.listeners.set(type, set)
    }
    set.add(fn)
  }

  setState(next: ServiceWorkerState) {
    this.state = next
    this.listeners.get('statechange')?.forEach((fn) => fn())
  }
}

class FakeRegistration {
  installing: FakeServiceWorker | null = null
  waiting: FakeServiceWorker | null = null
  private listeners = new Map<string, Set<Listener>>()

  addEventListener(type: string, fn: Listener) {
    let set = this.listeners.get(type)
    if (!set) {
      set = new Set()
      this.listeners.set(type, set)
    }
    set.add(fn)
  }

  emitUpdateFound() {
    this.listeners.get('updatefound')?.forEach((fn) => fn())
  }
}

function createServiceWorkerContainer(reg: FakeRegistration) {
  const listeners = new Map<string, Set<Listener>>()
  return {
    controller: {} as ServiceWorker,
    register: vi.fn(async () => reg),
    addEventListener(type: string, fn: Listener) {
      let set = listeners.get(type)
      if (!set) {
        set = new Set()
        listeners.set(type, set)
      }
      set.add(fn)
    },
    emit(type: string) {
      listeners.get(type)?.forEach((fn) => fn())
    },
  }
}

describe('registerServiceWorker lifecycle', () => {
  const originalProd = import.meta.env.PROD
  const originalSw = Object.getOwnPropertyDescriptor(navigator, 'serviceWorker')
  const originalReadyState = Object.getOwnPropertyDescriptor(document, 'readyState')

  beforeEach(() => {
    vi.resetModules()
    ;(import.meta.env as { PROD: boolean }).PROD = true
  })

  afterEach(() => {
    ;(import.meta.env as { PROD: boolean }).PROD = originalProd
    if (originalSw) {
      Object.defineProperty(navigator, 'serviceWorker', originalSw)
    } else {
      Reflect.deleteProperty(navigator, 'serviceWorker')
    }
    if (originalReadyState) {
      Object.defineProperty(document, 'readyState', originalReadyState)
    } else {
      Reflect.deleteProperty(document, 'readyState')
    }
    vi.restoreAllMocks()
  })

  it('registers immediately when document.readyState is complete and guards against duplicate registration', async () => {
    Object.defineProperty(document, 'readyState', { value: 'complete', configurable: true })
    const reg = new FakeRegistration()
    const sw = createServiceWorkerContainer(reg)
    Object.defineProperty(navigator, 'serviceWorker', { value: sw, configurable: true })

    const mod = await import('./register')
    mod.registerServiceWorker()
    mod.registerServiceWorker()

    await vi.waitFor(() => expect(sw.register).toHaveBeenCalledWith('/sw.js'))
    expect(sw.register).toHaveBeenCalledTimes(1)
  })

  it('waits for window load when document.readyState is not complete', async () => {
    Object.defineProperty(document, 'readyState', { value: 'interactive', configurable: true })
    const reg = new FakeRegistration()
    const sw = createServiceWorkerContainer(reg)
    Object.defineProperty(navigator, 'serviceWorker', { value: sw, configurable: true })

    const mod = await import('./register')
    mod.registerServiceWorker()
    expect(sw.register).not.toHaveBeenCalled()

    window.dispatchEvent(new Event('load'))
    await vi.waitFor(() => expect(sw.register).toHaveBeenCalledWith('/sw.js'))
    expect(sw.register).toHaveBeenCalledTimes(1)
  })

  it('detects a worker already in reg.installing when register() resolves and clears it if redundant', async () => {
    const reg = new FakeRegistration()
    const installingWorker = new FakeServiceWorker('installing')
    reg.installing = installingWorker
    const sw = createServiceWorkerContainer(reg)
    Object.defineProperty(navigator, 'serviceWorker', { value: sw, configurable: true })

    const mod = await import('./register')
    const { result } = renderHook(() => mod.useUpdateAvailable())
    expect(result.current).toBe(false)

    mod.registerServiceWorker()
    window.dispatchEvent(new Event('load'))
    await vi.waitFor(() => expect(sw.register).toHaveBeenCalledWith('/sw.js'))

    act(() => {
      installingWorker.setState('installed')
    })
    expect(result.current).toBe(true)

    act(() => {
      installingWorker.setState('redundant')
    })
    expect(result.current).toBe(false)
  })

  it('clears waiting state on cross-tab controllerchange when this tab did not trigger applyUpdate', async () => {
    const reg = new FakeRegistration()
    const waitingWorker = new FakeServiceWorker('installed')
    reg.waiting = waitingWorker
    const sw = createServiceWorkerContainer(reg)
    Object.defineProperty(navigator, 'serviceWorker', { value: sw, configurable: true })

    const mod = await import('./register')
    const { result } = renderHook(() => mod.useUpdateAvailable())

    mod.registerServiceWorker()
    window.dispatchEvent(new Event('load'))
    await vi.waitFor(() => expect(result.current).toBe(true))

    act(() => {
      sw.emit('controllerchange')
    })
    expect(result.current).toBe(false)
  })
})
