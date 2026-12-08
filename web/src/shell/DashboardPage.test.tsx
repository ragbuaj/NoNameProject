import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { DashboardPage } from './DashboardPage'
import { PermContext, type PermState } from './permState'
import { RouterProvider } from './router'

let signedIn = true
vi.mock('react-oidc-context', () => ({
  useAuth: () => ({
    isLoading: false,
    isAuthenticated: signedIn,
    activeNavigator: undefined,
    user: signedIn ? { access_token: 'tok', profile: { name: 'Rina Saputri', email: 'rina@example.test' } } : null,
    signinRedirect: async () => undefined,
  }),
}))

function setMobile(on: boolean) {
  vi.stubGlobal(
    'matchMedia',
    (query: string) => ({
      matches: on && query.includes('max-width'),
      media: query,
      addEventListener: () => {},
      removeEventListener: () => {},
    }),
  )
}

function renderDashboard(perms: PermState) {
  return render(
    <RouterProvider>
      <PermContext.Provider value={perms}>
        <DashboardPage />
      </PermContext.Provider>
    </RouterProvider>,
  )
}

beforeEach(() => {
  signedIn = true
  setMobile(false)
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DashboardPage', () => {
  it('shows real asset counts and condition breakdown when user has asset.read, and honest empty states for inactive modules', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : input.toString()
        if (url === '/healthz' || url === '/readyz') return new Response('{}', { status: 200 })
        if (url.startsWith('/api/v1/assets')) {
          return new Response(
            JSON.stringify({
              total: 3,
              items: [
                { id: '1', status: 'AKTIF', condition: { id: 'c1', name: 'Baik' } },
                { id: '2', status: 'AKTIF', condition: { id: 'c1', name: 'Baik' } },
                { id: '3', status: 'IDLE', condition: { id: 'c2', name: 'Rusak Ringan' } },
              ],
            }),
            { status: 200 },
          )
        }
        return new Response('{}', { status: 404 })
      }),
    )

    renderDashboard({ status: 'ready', held: new Set(['asset.read']) })

    expect(await screen.findByText('3')).toBeInTheDocument()
    expect(screen.getByText('2 berstatus Aktif')).toBeInTheDocument()

    const conditionSection = screen.getByRole('region', { name: 'Kesehatan Kondisi Aset' })
    expect(within(conditionSection).getByText('Baik')).toBeInTheDocument()
    expect(within(conditionSection).getByText('Rusak Ringan')).toBeInTheDocument()
    expect(within(conditionSection).getByText('67%')).toBeInTheDocument()
    expect(within(conditionSection).getByText('33%')).toBeInTheDocument()

    // Inactive modules show honest empty state (no fabricated figures).
    expect(screen.getAllByText('Modul belum aktif')).toHaveLength(3)
    expect(await within(screen.getByTestId('status-backend')).findByText('Aktif')).toBeInTheDocument()
  })

  it('shows error fallback with retry when asset API fails', async () => {
    let calls = 0
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : input.toString()
        if (url === '/healthz' || url === '/readyz') return new Response('{}', { status: 200 })
        if (url.startsWith('/api/v1/assets')) {
          calls += 1
          if (calls === 1) return new Response('err', { status: 500 })
          return new Response(JSON.stringify({ total: 1, items: [{ id: '1', status: 'AKTIF', condition: { id: 'c1', name: 'Baik' } }] }), {
            status: 200,
          })
        }
        return new Response('{}', { status: 404 })
      }),
    )

    renderDashboard({ status: 'ready', held: new Set(['asset.read']) })
    expect(await screen.findByText('Ringkasan kondisi aset gagal dimuat.')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Coba lagi' }))
    expect(await screen.findByText('1 berstatus Aktif')).toBeInTheDocument()
  })

  it('does not fetch assets when user lacks asset.read permission', async () => {
    const fetchMock = vi.fn(async (_input: RequestInfo | URL) => new Response('{}', { status: 200 }))
    vi.stubGlobal('fetch', fetchMock)

    renderDashboard({ status: 'ready', held: new Set(['role.manage']) })

    expect(await within(screen.getByTestId('status-backend')).findByText('Aktif')).toBeInTheDocument()
    expect(screen.getByText('Akun Anda belum memiliki izin baca aset (asset.read).')).toBeInTheDocument()
    expect(fetchMock.mock.calls.some(([u]) => String(u).includes('/api/v1/assets'))).toBe(false)
  })

  it('renders mobile greeting and quick links to Aset and Scan', async () => {
    setMobile(true)
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : input.toString()
        if (url.startsWith('/api/v1/assets')) return new Response(JSON.stringify({ total: 0, items: [] }), { status: 200 })
        return new Response('{}', { status: 200 })
      }),
    )

    renderDashboard({ status: 'ready', held: new Set(['asset.read']) })

    expect(screen.getByText('Rina Saputri')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Daftar Aset' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Scan QR' })).toBeInTheDocument()
  })
})
