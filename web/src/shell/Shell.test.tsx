import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import App from '@/App'

let signedIn = true
vi.mock('react-oidc-context', () => ({
  hasAuthParams: () => false,
  useAuth: () => ({
    isLoading: false,
    isAuthenticated: signedIn,
    activeNavigator: undefined,
    error: undefined,
    user: signedIn ? { access_token: 'tok', profile: { sub: 'u1' } } : null,
    events: { addAccessTokenExpired: () => () => {} },
    removeUser: async () => undefined,
    signinSilent: async () => null,
    signinRedirect: async () => undefined,
    signoutRedirect: async () => undefined,
  }),
}))

function stubFetch(permissions: string[] | Error) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL) => {
      const path = typeof input === 'string' ? input : input.toString()
      if (path === '/api/v1/me/permissions') {
        if (permissions instanceof Error) throw permissions
        return new Response(JSON.stringify({ permissions, tenant_wide: [] }), { status: 200 })
      }
      if (path === '/api/v1/me') return new Response(JSON.stringify({ id: '1', tenant_id: 't', display_name: 'Alice' }), { status: 200 })
      return new Response('{}', { status: 200 })
    }),
  )
}

function mobile(on: boolean) {
  vi.stubGlobal(
    'matchMedia',
    (query: string) => ({ matches: on && query.includes('max-width'), media: query, addEventListener: () => {}, removeEventListener: () => {} }),
  )
}

const open = (path: string) => window.history.pushState({}, '', path)

beforeEach(() => {
  signedIn = true
  window.localStorage.clear()
})
afterEach(() => {
  vi.unstubAllGlobals()
  window.localStorage.clear()
  window.history.pushState({}, '', '/')
})

describe('desktop shell', () => {
  it('lists only the menus the user holds a permission for', async () => {
    stubFetch(['asset.read', 'wo.read'])
    open('/')
    render(<App />)
    const nav = screen.getByRole('navigation', { name: 'Menu utama' })
    expect(await within(nav).findByRole('link', { name: 'Aset' })).toBeInTheDocument()
    expect(within(nav).getByRole('link', { name: 'WO' })).toBeInTheDocument()
    expect(within(nav).getByRole('link', { name: 'Dashboard' })).toHaveAttribute('aria-current', 'page')
    expect(within(nav).getByRole('link', { name: 'Approval' })).toBeInTheDocument() // any signed-in user
    expect(within(nav).queryByRole('link', { name: 'Role & hak akses' })).not.toBeInTheDocument()
    expect(within(nav).queryByRole('link', { name: 'Stok' })).not.toBeInTheDocument()
    expect(within(nav).queryByRole('link', { name: 'Konfigurasi tenant' })).not.toBeInTheDocument()
  })

  it('shows the settings group to an admin', async () => {
    stubFetch(['role.manage', 'tenant.settings.manage'])
    render(<App />)
    const nav = screen.getByRole('navigation', { name: 'Menu utama' })
    expect(await within(nav).findByRole('link', { name: 'Role & hak akses' })).toBeInTheDocument()
    expect(within(nav).getByRole('link', { name: 'Konfigurasi tenant' })).toBeInTheDocument()
    expect(within(nav).queryByRole('link', { name: 'Aset' })).not.toBeInTheDocument()
  })

  it('shows only the dashboard when signed out', () => {
    signedIn = false
    stubFetch([])
    render(<App />)
    const nav = screen.getByRole('navigation', { name: 'Menu utama' })
    expect(within(nav).getAllByRole('link')).toHaveLength(1)
    expect(screen.getByRole('button', { name: 'Masuk' })).toBeInTheDocument()
  })

  it('blocks a screen the user may not open, even by address', async () => {
    stubFetch(['asset.read'])
    open('/pengaturan/role')
    render(<App />)
    expect(await screen.findByText('Anda tidak punya akses ke halaman ini')).toBeInTheDocument()
  })

  it('shows a placeholder, not an invented feature, for a module that is not built', async () => {
    stubFetch(['wo.read'])
    open('/wo')
    render(<App />)
    expect(await screen.findByText('Work order belum tersedia')).toBeInTheDocument()
  })

  it('fails closed with a retry when permissions cannot be loaded', async () => {
    stubFetch(new TypeError('Failed to fetch'))
    open('/aset')
    render(<App />)
    expect(await screen.findByText('Izin tidak bisa diperiksa')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Coba lagi' })).toBeInTheDocument()
  })

  it('navigates without a page load and marks the current page', async () => {
    stubFetch(['wo.read'])
    render(<App />)
    await userEvent.click(await screen.findByRole('link', { name: 'WO' }))
    expect(window.location.pathname).toBe('/wo')
    expect(await screen.findByText('Work order belum tersedia')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'WO' })).toHaveAttribute('aria-current', 'page')
  })

  it('toggles sidebar collapsed state via button and Ctrl+B and persists in localStorage', async () => {
    stubFetch(['asset.read', 'wo.read'])
    render(<App />)
    const user = userEvent.setup()

    const collapseBtn = screen.getByRole('button', { name: 'Ciutkan sidebar' })
    expect(collapseBtn).toHaveAttribute('aria-expanded', 'true')
    await user.click(collapseBtn)

    expect(window.localStorage.getItem('nn.sidebar.collapsed')).toBe('1')
    const expandBtn = screen.getByRole('button', { name: 'Perluas sidebar' })
    expect(expandBtn).toHaveAttribute('aria-expanded', 'false')

    const nav = screen.getByRole('navigation', { name: 'Menu utama' })
    expect(await within(nav).findByRole('link', { name: 'Aset' })).toBeInTheDocument()

    await user.keyboard('{Control>}b{/Control}')
    expect(window.localStorage.getItem('nn.sidebar.collapsed')).toBe('0')
    expect(screen.getByRole('button', { name: 'Ciutkan sidebar' })).toHaveAttribute('aria-expanded', 'true')
  })
})

describe('mobile shell', () => {
  beforeEach(() => mobile(true))

  it('has a top bar, no sidebar, and five bottom tabs with Scan in the middle', async () => {
    stubFetch(['asset.read'])
    render(<App />)
    const bottom = screen.getByRole('navigation', { name: 'Navigasi bawah' })
    await waitFor(() => expect(within(bottom).getAllByRole('link')).toHaveLength(5))
    expect(within(bottom).getAllByRole('link').map((l) => l.getAttribute('aria-label'))).toEqual(['Beranda', 'Aset', 'Scan', 'Tugas', 'Akun'])
    expect(screen.queryByRole('navigation', { name: 'Menu utama' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Menu' })).toBeInTheDocument()
  })

  it('hides tabs the user may not use', async () => {
    stubFetch([])
    render(<App />)
    const bottom = screen.getByRole('navigation', { name: 'Navigasi bawah' })
    await waitFor(() => expect(within(bottom).getAllByRole('link').map((l) => l.getAttribute('aria-label'))).toEqual(['Beranda', 'Tugas', 'Akun']))
  })

  it('opens the menu in a bottom sheet kept in the address and closes it with Back', async () => {
    stubFetch(['wo.read'])
    render(<App />)
    await userEvent.click(screen.getByRole('button', { name: 'Menu' }))
    expect(window.location.search).toBe('?sheet=menu')
    const sheet = screen.getByRole('dialog', { name: 'Menu' })
    expect(await within(sheet).findByRole('link', { name: 'WO' })).toBeInTheDocument()
    window.history.back()
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('shows a back button on inner screens only', async () => {
    stubFetch(['wo.read'])
    open('/wo')
    render(<App />)
    expect(await screen.findByRole('button', { name: 'Kembali' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('link', { name: 'Beranda' }))
    expect(screen.queryByRole('button', { name: 'Kembali' })).not.toBeInTheDocument()
  })
})
