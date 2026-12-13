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
  window.localStorage.removeItem('nonameproject.locale')
})
afterEach(() => {
  vi.unstubAllGlobals()
  window.localStorage.removeItem('nonameproject.locale')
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
    stubFetch(['stock.move'])
    open('/stok')
    render(<App />)
    expect(await screen.findByText('Stok spare part belum tersedia')).toBeInTheDocument()
  })

  it('fails closed with a retry when permissions cannot be loaded', async () => {
    stubFetch(new TypeError('Failed to fetch'))
    open('/aset')
    render(<App />)
    expect(await screen.findByText('Izin tidak bisa diperiksa')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Coba lagi' })).toBeInTheDocument()
  })

  it('navigates without a page load and marks the current page', async () => {
    stubFetch(['stock.move'])
    render(<App />)
    await userEvent.click(await screen.findByRole('link', { name: 'Stok' }))
    expect(window.location.pathname).toBe('/stok')
    expect(await screen.findByText('Stok spare part belum tersedia')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Stok' })).toHaveAttribute('aria-current', 'page')
  })

  it('renders canonical topbar with notification bell, account popover, and no permanent Online badge', async () => {
    stubFetch(['asset.read', 'role.manage'])
    render(<App />)
    const nav = screen.getByRole('navigation', { name: 'Menu utama' })
    expect(await within(nav).findByRole('group', { name: 'Operasional' })).toBeInTheDocument()
    expect(within(nav).getByRole('group', { name: 'Master & Pengaturan' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Lewati ke konten' })).toBeInTheDocument()

    expect(screen.getByRole('button', { name: 'Notifikasi' })).toBeInTheDocument()
    expect(screen.queryByText(/^Online$/i)).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Menu akun' }))
    expect(await screen.findByText('Alice')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Keluar' })).toBeInTheDocument()
  })
  it('renders language toggle in header and switches between ID and EN with toast', async () => {
    window.localStorage.removeItem('nonameproject.locale')
    stubFetch(['asset.read'])
    render(<App />)
    const trigger = await screen.findByRole('button', { name: 'Pilih bahasa' })
    expect(trigger).toHaveTextContent('ID')
    await userEvent.click(trigger)
    await userEvent.click(await screen.findByRole('menuitem', { name: /English/i }))
    expect(trigger).toHaveTextContent('EN')
    expect(document.documentElement.lang).toBe('en')
    expect(window.localStorage.getItem('nonameproject.locale')).toBe('en')
    expect(await screen.findByText('Language switched')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Dismiss notification' })).toBeInTheDocument()
  })

  it('translates sidebar navigation, header title, and Home page content to English when switching locale to EN', async () => {
    stubFetch(['asset.read', 'wo.read', 'role.manage'])
    open('/')
    render(<App />)

    // Verify default Indonesian labels first
    expect(await screen.findByRole('heading', { name: 'Beranda Operasional' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Periksa ulang' })).toBeInTheDocument()

    // Switch locale to EN
    const trigger = screen.getByRole('button', { name: 'Pilih bahasa' })
    await userEvent.click(trigger)
    await userEvent.click(await screen.findByRole('menuitem', { name: /English/i }))

    // Sidebar navigation & groups translated
    const nav = await screen.findByRole('navigation', { name: 'Main menu' })
    expect(within(nav).getByRole('group', { name: 'Operations' })).toBeInTheDocument()
    expect(within(nav).getByRole('group', { name: 'Master & Settings' })).toBeInTheDocument()
    expect(within(nav).getByRole('link', { name: 'Assets' })).toBeInTheDocument()
    expect(within(nav).getByRole('link', { name: 'Work Orders' })).toBeInTheDocument()
    expect(within(nav).getByRole('link', { name: 'Roles & Access' })).toBeInTheDocument()

    // Header title & skip link translated
    const header = screen.getByRole('banner')
    expect(within(header).getByText('Home')).toBeInTheDocument()
    expect(within(header).getByText('Operations')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Skip to content' })).toBeInTheDocument()

    // Home page headings, buttons, and health badges translated
    expect(screen.getByRole('heading', { name: 'Operations Home' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open Assets' })).toBeInTheDocument()
    expect(screen.getByText('Operational Shortcuts')).toBeInTheDocument()
    expect(screen.getByText('Service Status')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Re-check' })).toBeInTheDocument()
    expect(await within(screen.getByTestId('status-backend')).findByText('Active')).toBeInTheDocument()

    // Account popover translated
    await userEvent.click(screen.getByRole('button', { name: 'Account menu' }))
    expect(await screen.findByRole('button', { name: 'Sign out' })).toBeInTheDocument()
  })

  it('collapses and expands the desktop sidebar and persists state', async () => {
    window.localStorage.removeItem('nonameproject.sidebarCollapsed')
    stubFetch(['asset.read'])
    render(<App />)

    const aside = document.querySelector('aside')
    expect(aside).toHaveAttribute('data-collapsed', 'false')

    const collapseBtn = await screen.findByRole('button', { name: 'Ciutkan sidebar' })
    expect(collapseBtn).toHaveAttribute('aria-expanded', 'true')
    await userEvent.click(collapseBtn)

    expect(aside).toHaveAttribute('data-collapsed', 'true')
    expect(window.localStorage.getItem('nonameproject.sidebarCollapsed')).toBe('true')
    const expandBtn = screen.getByRole('button', { name: 'Perluas sidebar' })
    expect(expandBtn).toHaveAttribute('aria-expanded', 'false')

    const nav = screen.getByRole('navigation', { name: 'Menu utama' })
    await userEvent.hover(within(nav).getByRole('link', { name: 'Aset' }))
    expect(await screen.findByRole('tooltip', { name: 'Aset' })).toBeInTheDocument()

    await userEvent.click(expandBtn)
    expect(aside).toHaveAttribute('data-collapsed', 'false')
    expect(window.localStorage.getItem('nonameproject.sidebarCollapsed')).toBe('false')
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

  it('preserves query params when toggling menu sheet and replaces ?sheet=menu on navigation', async () => {
    stubFetch(['wo.read'])
    open('/?tab=1')
    render(<App />)
    await userEvent.click(screen.getByRole('button', { name: 'Menu' }))
    expect(window.location.search).toBe('?tab=1&sheet=menu')

    const sheet = screen.getByRole('dialog', { name: 'Menu' })
    await userEvent.click(await within(sheet).findByRole('link', { name: 'WO' }))
    expect(window.location.pathname).toBe('/wo')
    expect(window.location.search).toBe('')
    expect(screen.queryByRole('dialog', { name: 'Menu' })).not.toBeInTheDocument()

    // Pressing Back should return directly to /?tab=1, not /?tab=1&sheet=menu
    window.history.back()
    await waitFor(() => expect(window.location.pathname + window.location.search).toBe('/?tab=1'))
    expect(screen.queryByRole('dialog', { name: 'Menu' })).not.toBeInTheDocument()
  })
})
