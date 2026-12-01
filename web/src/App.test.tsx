import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'

import App from './App'

// Signed out; AccountPanel has its own tests.
vi.mock('react-oidc-context', () => ({
  hasAuthParams: () => false,
  useAuth: () => ({
    isLoading: false,
    isAuthenticated: false,
    activeNavigator: undefined,
    error: undefined,
    user: null,
    events: { addAccessTokenExpired: () => () => {} },
    removeUser: async () => undefined,
    signinSilent: async () => null,
    signinRedirect: async () => undefined,
    signoutRedirect: async () => undefined,
  }),
}))

function mockFetch(responses: Record<string, number | Error>) {
  const fn = vi.fn(async (input: RequestInfo | URL) => {
    const path = typeof input === 'string' ? input : input.toString()
    const r = responses[path]
    if (r instanceof Error) throw r
    return new Response('{}', { status: r ?? 404 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('App', () => {
  it('shows backend and database as up when both checks pass', async () => {
    mockFetch({ '/healthz': 200, '/readyz': 200 })
    render(<App />)

    expect(await within(screen.getByTestId('status-backend')).findByText('Aktif')).toBeInTheDocument()
    expect(within(screen.getByTestId('status-database')).getByText('Aktif')).toBeInTheDocument()
  })

  it('shows the database as down when readiness fails', async () => {
    mockFetch({ '/healthz': 200, '/readyz': 503 })
    render(<App />)

    expect(await within(screen.getByTestId('status-database')).findByText('Tidak terhubung')).toBeInTheDocument()
    expect(within(screen.getByTestId('status-backend')).getByText('Aktif')).toBeInTheDocument()
  })

  it('shows both as down when the backend is unreachable, then re-checks', async () => {
    mockFetch({ '/healthz': new TypeError('Failed to fetch'), '/readyz': new TypeError('Failed to fetch') })
    render(<App />)

    expect(await within(screen.getByTestId('status-backend')).findByText('Tidak terhubung')).toBeInTheDocument()

    const second = mockFetch({ '/healthz': 200, '/readyz': 200 })
    await userEvent.click(screen.getByRole('button', { name: 'Periksa ulang' }))

    expect(await within(screen.getByTestId('status-backend')).findByText('Aktif')).toBeInTheDocument()
    expect(second).toHaveBeenCalledTimes(2)
  })
})
