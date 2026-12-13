import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'

import { formatCost, type Asset } from './api'
import { AssetsPage } from './AssetsPage'

const renderAssetsPage = (props: { token?: string; assetId?: string | null; onOpen?: (id: string | null) => void } = {}) =>
  render(
    <ToastProvider>
      <AssetsPage token={props.token ?? 't'} assetId={props.assetId ?? null} onOpen={props.onOpen ?? (() => {})} />
    </ToastProvider>,
  )

const ref = (id: string, name: string, code?: string) => ({ id, name, code })

const printer: Asset = {
  id: 'ast-1',
  asset_code: 'JKT-ELK-00001',
  name: 'Printer Lantai 2',
  category: ref('cat-1', 'Elektronik', 'ELK'),
  company_id: 'co-1',
  site: ref('site-1', 'Jakarta', 'JKT'),
  location: ref('loc-1', 'Ruang IT'),
  department: ref('dep-1', 'IT'),
  status: 'AKTIF',
  is_tool: false,
  acquisition_cost: '1500000.50',
  acquired_at: '2026-03-15',
  custom_fields: {},
  version: 3,
  component_count: 1,
  created_at: '2026-03-15T01:00:00Z',
  updated_at: '2026-03-15T01:00:00Z',
}

type Handler = (body: unknown) => { status: number; body?: unknown; headers?: Record<string, string> }

let routes: Record<string, Handler>
let calls: string[]

const permissions = (codes: string[]) => () => ({ status: 200, body: { permissions: codes, tenant_wide: [] } })
const page = (items: Asset[], total = items.length) => () => ({ status: 200, body: { items, total, limit: 25, offset: 0 } })

beforeEach(() => {
  calls = []
  routes = {
    'GET /api/v1/me/permissions': permissions(['asset.read', 'asset.manage']),
    'GET /api/v1/asset-categories': () => ({ status: 200, body: { items: [] } }),
    'GET /api/v1/assets?sort=name&limit=25': page([printer]),
  }
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
      const key = `${init.method ?? 'GET'} ${input.toString()}`
      calls.push(key)
      const body = init.body ? JSON.parse(String(init.body)) : undefined
      const r = routes[key]?.(body) ?? { status: 404, body: { error: 'not_found' } }
      return new Response(r.body === undefined ? null : JSON.stringify(r.body), { status: r.status, headers: r.headers })
    }),
  )
})

afterEach(() => {
  window.localStorage.removeItem('nonameproject.locale')
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('formatCost', () => {
  it('groups thousands and drops zero cents', () => {
    expect(formatCost('1500000.50')).toBe('Rp 1.500.000,50')
    expect(formatCost('250000.00')).toBe('Rp 250.000')
    expect(formatCost('99')).toBe('Rp 99')
  })
})

describe('AssetsPage list', () => {
  it('shows the assets and the count', async () => {
    renderAssetsPage()
    expect((await screen.findAllByText('Printer Lantai 2')).length).toBeGreaterThan(0)
    expect(await screen.findByText('1–1 dari 1 aset')).toBeInTheDocument()
  })

  it('offers adding only to who may manage', async () => {
    routes['GET /api/v1/me/permissions'] = permissions(['asset.read'])
    renderAssetsPage()
    await screen.findByText('1–1 dari 1 aset')
    expect(screen.queryByRole('button', { name: /Tambah aset/ })).not.toBeInTheDocument()
  })

  it('asks the server to sort and filter', async () => {
    routes['GET /api/v1/assets?status=IDLE&sort=code&limit=25'] = page([])
    routes['GET /api/v1/assets?sort=code&limit=25'] = page([printer])
    const user = userEvent.setup()
    renderAssetsPage()
    await screen.findByText('1–1 dari 1 aset')

    await user.click(screen.getByRole('button', { name: 'Kode' }))
    await waitFor(() => expect(calls).toContain('GET /api/v1/assets?sort=code&limit=25'))

    await user.click(screen.getByRole('button', { name: 'Status', expanded: false }))
    await user.click(await screen.findByText('Idle'))
    await waitFor(() => expect(calls.some((c) => c.includes('status=IDLE'))).toBe(true))
    expect(await screen.findByText('Tidak ada aset yang cocok.')).toBeInTheDocument()
  })

  it('opens an asset from the table', async () => {
    const onOpen = vi.fn()
    const user = userEvent.setup()
    renderAssetsPage({ onOpen })
    const table = await screen.findByRole('table')
    await user.click(await within(table).findByRole('button', { name: 'Printer Lantai 2' }))
    expect(onOpen).toHaveBeenCalledWith('ast-1')
  })

  it('shows a toast when an export was cut short', async () => {
    routes['GET /api/v1/assets/export?sort=name'] = () => ({ status: 200, body: undefined, headers: { 'X-Export-Truncated': 'true' } })
    vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: () => 'blob:x', revokeObjectURL: () => {} }))
    const user = userEvent.setup()
    renderAssetsPage()
    await screen.findByText('1–1 dari 1 aset')
    await user.click(screen.getByRole('button', { name: /Export CSV/ }))
    expect(await screen.findByText('Export dipotong')).toBeInTheDocument()
  })

  it('shows a toast on export failure', async () => {
    routes['GET /api/v1/assets/export?sort=name'] = () => ({ status: 500, body: { error: 'internal' } })
    const user = userEvent.setup()
    renderAssetsPage()
    await screen.findByText('1–1 dari 1 aset')
    await user.click(screen.getByRole('button', { name: /Export CSV/ }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Export gagal')
  })

  it('renders create asset as a dedicated full-page view and returns to the list', async () => {
    routes['GET /api/v1/companies'] = () => ({ status: 200, body: { items: [] } })
    routes['GET /api/v1/asset-conditions'] = () => ({ status: 200, body: { items: [] } })
    routes['GET /api/v1/vendors?role=SUPPLIER&active=true'] = () => ({ status: 200, body: { items: [], next_cursor: null } })
    routes['GET /api/v1/vendors?role=SERVICE&active=true'] = () => ({ status: 200, body: { items: [], next_cursor: null } })
    const user = userEvent.setup()
    renderAssetsPage()
    await screen.findByText('1–1 dari 1 aset')

    await user.click(screen.getByRole('button', { name: /Tambah aset/ }))
    expect(screen.getByRole('heading', { name: 'Tambah aset' })).toBeInTheDocument()
    expect(screen.queryByRole('table')).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /Kembali ke Daftar Aset/ }))
    expect(await screen.findByRole('table')).toBeInTheDocument()
  })

  it('renders English headings, columns, actions, and status badges when locale is en', async () => {
    window.localStorage.setItem('nonameproject.locale', 'en')
    const activePrinter: Asset = { ...printer, status: 'DALAM_PERBAIKAN', condition: ref('cond-1', 'BAIK') }
    routes['GET /api/v1/assets?sort=name&limit=25'] = page([activePrinter])

    renderAssetsPage()

    expect(screen.getByRole('heading', { name: 'Assets' })).toBeInTheDocument()
    expect(await screen.findByText('1–1 of 1 asset')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Add asset/ })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Print labels/ })).toBeInTheDocument()

    const table = screen.getByRole('table')
    expect(within(table).getByRole('button', { name: 'Code' })).toBeInTheDocument()
    expect(within(table).getByRole('button', { name: 'Name' })).toBeInTheDocument()
    expect(within(table).getByRole('button', { name: 'Status' })).toBeInTheDocument()
    expect(within(table).getByText('Condition')).toBeInTheDocument()
    expect(within(table).getByText('Category')).toBeInTheDocument()
    expect(within(table).getByText('Location')).toBeInTheDocument()
    expect(within(table).getByText('Under Repair')).toBeInTheDocument()
    expect(within(table).getByText('Good')).toBeInTheDocument()
    expect(within(table).getByText('1 component')).toBeInTheDocument()
  })

  it('includes sites outside loaded asset pages in the site filter', async () => {
    routes['GET /api/v1/companies'] = () => ({
      status: 200,
      body: { items: [{ id: 'co-1', code: 'PT', name: 'PT Maju', is_active: true, version: 1 }] },
    })
    routes['GET /api/v1/sites?company_id=co-1'] = () => ({
      status: 200,
      body: {
        items: [
          { id: 'site-1', company_id: 'co-1', parent_site_id: null, code: 'JKT', name: 'Jakarta', is_active: true, version: 1 },
          { id: 'site-2', company_id: 'co-1', parent_site_id: null, code: 'SBY', name: 'Surabaya', is_active: true, version: 1 },
        ],
      },
    })
    const user = userEvent.setup()
    renderAssetsPage()
    await screen.findByText('1–1 dari 1 aset')

    await user.click(screen.getByRole('button', { name: /^Site/ }))
    expect(await screen.findByRole('checkbox', { name: 'Surabaya' })).toBeInTheDocument()
    expect(screen.getByRole('checkbox', { name: 'Jakarta' })).toBeInTheDocument()
  })
})

describe('AssetsPage detail', () => {
  beforeEach(() => {
    routes['GET /api/v1/assets/ast-1'] = () => ({ status: 200, body: printer })
    routes['GET /api/v1/assets/ast-1/events'] = () => ({
      status: 200,
      body: {
        items: [
          { id: 'e2', type: 'STATUS_CHANGED', actor_user_id: 'u', occurred_at: '2026-03-16T01:00:00Z', data: { from: 'AKTIF', to: 'IDLE' } },
          { id: 'e1', type: 'CREATED', actor_user_id: 'u', occurred_at: '2026-03-15T01:00:00Z', data: { asset_code: 'JKT-ELK-00001' } },
        ],
        next_cursor: null,
      },
    })
    routes['GET /api/v1/assets?parent_id=ast-1&sort=code&limit=25'] = page([])
  })

  it('shows the cost to who may see it', async () => {
    const user = userEvent.setup()
    renderAssetsPage({ assetId: 'ast-1' })
    expect(await screen.findByText('Rp 1.500.000,50')).toBeInTheDocument()
    await user.click(screen.getByRole('tab', { name: 'Riwayat' }))
    expect(await screen.findByText('Dibuat')).toBeInTheDocument()
  })

  it('shows the history as a timeline with what changed', async () => {
    const user = userEvent.setup()
    renderAssetsPage({ assetId: 'ast-1' })
    await user.click(await screen.findByRole('tab', { name: 'Riwayat' }))
    expect(await screen.findByText('Status berubah')).toBeInTheDocument()
    expect(screen.getByText('Aktif → Idle')).toBeInTheDocument()
    expect(screen.getByText('Kode JKT-ELK-00001')).toBeInTheDocument()
  })

  it('leaves the cost row out when the server did', async () => {
    const hidden: Asset = { ...printer }
    delete hidden.acquisition_cost
    routes['GET /api/v1/assets/ast-1'] = () => ({ status: 200, body: hidden })
    renderAssetsPage({ assetId: 'ast-1' })
    await screen.findByText('JKT-ELK-00001')
    expect(screen.queryByText('Nilai perolehan')).not.toBeInTheDocument()
  })

  it('renders edit asset as a dedicated full-page view and returns to detail', async () => {
    routes['GET /api/v1/companies'] = () => ({ status: 200, body: { items: [] } })
    routes['GET /api/v1/asset-conditions'] = () => ({ status: 200, body: { items: [] } })
    routes['GET /api/v1/vendors?role=SUPPLIER&active=true'] = () => ({ status: 200, body: { items: [], next_cursor: null } })
    routes['GET /api/v1/vendors?role=SERVICE&active=true'] = () => ({ status: 200, body: { items: [], next_cursor: null } })
    const user = userEvent.setup()
    renderAssetsPage({ assetId: 'ast-1' })
    await user.click(await screen.findByRole('button', { name: 'Ubah' }))
    expect(screen.getByRole('heading', { name: 'Ubah aset' })).toBeInTheDocument()
    expect(screen.queryByRole('tab', { name: 'Riwayat' })).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /Kembali ke Detail Aset/ }))
    expect(await screen.findByRole('tab', { name: 'Riwayat' })).toBeInTheDocument()
  })

  it('detaches a component with the version it was read at', async () => {
    const child: Asset = { ...printer, id: 'ast-2', parent: ref('ast-9', 'Server', 'JKT-ELK-00009'), component_count: 0 }
    routes['GET /api/v1/assets/ast-2'] = () => ({ status: 200, body: child })
    routes['GET /api/v1/assets/ast-2/events'] = () => ({ status: 200, body: { items: [], next_cursor: null } })
    routes['GET /api/v1/assets?parent_id=ast-2&sort=code&limit=25'] = page([])
    let sent: unknown
    routes['POST /api/v1/assets/ast-2/remove'] = (body) => {
      sent = body
      return { status: 200, body: { ...child, parent: undefined, version: 4 } }
    }
    const user = userEvent.setup()
    renderAssetsPage({ assetId: 'ast-2' })
    await user.click(await screen.findByRole('button', { name: 'Lepas dari induk' }))
    expect(await screen.findByText('Komponen dilepas dari induknya.')).toBeInTheDocument()
    expect(sent).toEqual({ status: '', version: 3 })
  })

  it('keeps open edit form and custom_fields intact when token renews', async () => {
    const assetWithCustom: Asset = {
      ...printer,
      custom_fields: { serial_no: 'SN-999' },
    }
    routes['GET /api/v1/assets/ast-1'] = () => ({ status: 200, body: assetWithCustom })
    routes['GET /api/v1/asset-categories'] = () => ({
      status: 200,
      body: {
        items: [
          {
            id: 'cat-1',
            code: 'ELK',
            name: 'Elektronik',
            is_active: true,
            version: 1,
            fields: [{ key: 'serial_no', label: 'Nomor Seri', type: 'text', required: false, archived: false }],
          },
        ],
      },
    })
    routes['GET /api/v1/companies'] = () => ({
      status: 200,
      body: { items: [{ id: 'co-1', code: 'PT', name: 'PT Maju', is_active: true, version: 1 }] },
    })
    routes['GET /api/v1/sites?company_id=co-1'] = () => ({
      status: 200,
      body: { items: [{ id: 'site-1', company_id: 'co-1', parent_site_id: null, code: 'JKT', name: 'Jakarta', is_active: true, version: 1 }] },
    })
    routes['GET /api/v1/departments?company_id=co-1'] = () => ({
      status: 200,
      body: { items: [{ id: 'dep-1', company_id: 'co-1', code: 'IT', name: 'IT', is_active: true, version: 1 }] },
    })
    routes['GET /api/v1/employees?company_id=co-1&active=true'] = () => ({
      status: 200,
      body: { items: [], next_cursor: null },
    })
    routes['GET /api/v1/locations?site_id=site-1'] = () => ({
      status: 200,
      body: { items: [{ id: 'loc-1', site_id: 'site-1', parent_location_id: null, code: 'RIT', name: 'Ruang IT', type: 'RUANGAN', is_active: true, version: 1 }] },
    })
    routes['GET /api/v1/asset-conditions'] = () => ({ status: 200, body: { items: [] } })
    routes['GET /api/v1/vendors?role=SUPPLIER&active=true'] = () => ({ status: 200, body: { items: [], next_cursor: null } })
    routes['GET /api/v1/vendors?role=SERVICE&active=true'] = () => ({ status: 200, body: { items: [], next_cursor: null } })
    let sentBody: unknown
    routes['PUT /api/v1/assets/ast-1'] = (body) => {
      sentBody = body
      return { status: 200, body: { ...assetWithCustom, name: 'Printer Baru', version: 4 } }
    }

    const user = userEvent.setup()
    const { rerender } = renderAssetsPage({ token: 'token-1', assetId: 'ast-1' })

    await user.click(await screen.findByRole('button', { name: 'Ubah' }))
    const nameInput = await screen.findByLabelText(/Nama/)
    const saveBtn = screen.getByRole('button', { name: 'Simpan' })
    await waitFor(() => expect(saveBtn).toBeEnabled())

    await user.clear(nameInput)
    await user.type(nameInput, 'Printer Baru')

    const callsBeforeRenewal = calls.length
    // Simulate OIDC silent token renewal while the edit form is open.
    rerender(
      <ToastProvider>
        <AssetsPage token="token-2" assetId="ast-1" onOpen={() => {}} />
      </ToastProvider>,
    )

    // Form stays mounted with user edits intact and no refetches triggered.
    expect(screen.getByRole('heading', { name: 'Ubah aset' })).toBeInTheDocument()
    expect(nameInput).toHaveValue('Printer Baru')
    expect(calls.length).toBe(callsBeforeRenewal)

    await user.click(saveBtn)
    await waitFor(() => expect(sentBody).toBeDefined())
    expect(sentBody).toMatchObject({
      name: 'Printer Baru',
      custom_fields: { serial_no: 'SN-999' },
      version: 3,
    })
  })
})
