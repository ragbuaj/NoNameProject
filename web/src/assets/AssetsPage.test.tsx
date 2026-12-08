import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { formatCost, type Asset } from './api'
import { AssetsPage } from './AssetsPage'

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
    render(<AssetsPage token="t" assetId={null} onOpen={() => {}} />)
    expect((await screen.findAllByText('Printer Lantai 2')).length).toBeGreaterThan(0)
    expect(await screen.findByText('1–1 dari 1 aset')).toBeInTheDocument()
  })

  it('offers adding only to who may manage', async () => {
    routes['GET /api/v1/me/permissions'] = permissions(['asset.read'])
    render(<AssetsPage token="t" assetId={null} onOpen={() => {}} />)
    await screen.findByText('1–1 dari 1 aset')
    expect(screen.queryByRole('button', { name: /Tambah aset/ })).not.toBeInTheDocument()
  })

  it('asks the server to sort and filter via FilterBar drawer and chips', async () => {
    routes['GET /api/v1/assets?status=IDLE&sort=code&limit=25'] = page([])
    routes['GET /api/v1/assets?sort=code&limit=25'] = page([printer])
    const user = userEvent.setup()
    render(<AssetsPage token="t" assetId={null} onOpen={() => {}} />)
    await screen.findByText('1–1 dari 1 aset')

    await user.click(screen.getByRole('button', { name: 'Kode' }))
    await waitFor(() => expect(calls).toContain('GET /api/v1/assets?sort=code&limit=25'))

    await user.click(screen.getByRole('button', { name: /^Filter/ }))
    const drawer = screen.getByRole('dialog', { name: 'Filter Aset' })
    await user.selectOptions(within(drawer).getByLabelText('Status'), 'IDLE')
    await user.click(within(drawer).getByRole('button', { name: 'Terapkan' }))
    await waitFor(() => expect(calls.some((c) => c.includes('status=IDLE'))).toBe(true))
    expect(await screen.findByText('Tidak ada aset yang cocok.')).toBeInTheDocument()

    // Active chip appears with remove button and Reset semua.
    expect(screen.getByText('Status: Idle')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Hapus filter Status: Idle' }))
    await waitFor(() => expect(screen.queryByText('Status: Idle')).not.toBeInTheDocument())
  })

  it('opens an asset from the table', async () => {
    const onOpen = vi.fn()
    const user = userEvent.setup()
    render(<AssetsPage token="t" assetId={null} onOpen={onOpen} />)
    const table = await screen.findByRole('table')
    await user.click(await within(table).findByRole('button', { name: 'Printer Lantai 2' }))
    expect(onOpen).toHaveBeenCalledWith('ast-1')
  })

  it('says so when an export was cut short', async () => {
    routes['GET /api/v1/assets/export?sort=name'] = () => ({ status: 200, body: undefined, headers: { 'X-Export-Truncated': 'true' } })
    vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: () => 'blob:x', revokeObjectURL: () => {} }))
    const user = userEvent.setup()
    render(<AssetsPage token="t" assetId={null} onOpen={() => {}} />)
    await screen.findByText('1–1 dari 1 aset')
    await user.click(screen.getByRole('button', { name: /Export CSV/ }))
    expect(await screen.findByText(/Export dipotong/)).toBeInTheDocument()
  })

  it('filters by location TreeSelect and tool toggle inside FilterBar drawer', async () => {
    routes['GET /api/v1/companies'] = () => ({ status: 200, body: { items: [{ id: 'co-1', code: 'PT', name: 'PT Maju' }] } })
    routes['GET /api/v1/sites?company_id=co-1'] = () => ({ status: 200, body: { items: [{ id: 'site-1', code: 'JKT', name: 'Jakarta' }] } })
    routes['GET /api/v1/locations?site_id=site-1'] = () => ({
      status: 200,
      body: { items: [{ id: 'loc-1', site_id: 'site-1', parent_location_id: null, type: 'RUANGAN', warehouse_location_id: null, code: 'IT', name: 'Ruang IT', is_active: true, version: 1 }] },
    })
    routes['GET /api/v1/assets?location_id=loc-1&sort=name&limit=25'] = page([printer])
    routes['GET /api/v1/assets?location_id=loc-1&is_tool=true&sort=name&limit=25'] = page([])

    const user = userEvent.setup()
    render(<AssetsPage token="t" assetId={null} onOpen={() => {}} />)
    await screen.findByText('1–1 dari 1 aset')

    await user.click(screen.getByRole('button', { name: /^Filter/ }))
    const drawer = screen.getByRole('dialog', { name: 'Filter Aset' })
    const locSelect = await within(drawer).findByLabelText('Lokasi')
    await user.selectOptions(locSelect, 'loc-1')
    await waitFor(() => expect(calls).toContain('GET /api/v1/assets?location_id=loc-1&sort=name&limit=25'))

    const toolGroup = within(drawer).getByRole('group', { name: 'Filter alat kerja' })
    await user.click(within(toolGroup).getByRole('button', { name: /Alat\/Tools/ }))
    await waitFor(() => expect(calls).toContain('GET /api/v1/assets?location_id=loc-1&is_tool=true&sort=name&limit=25'))
  })

  it('navigates to /aset/baru when clicking Tambah aset with onNavigate', async () => {
    const onNavigate = vi.fn()
    const user = userEvent.setup()
    render(<AssetsPage token="t" mode="list" onNavigate={onNavigate} />)
    await screen.findByText('1–1 dari 1 aset')
    await user.click(screen.getByRole('button', { name: /Tambah aset/ }))
    expect(onNavigate).toHaveBeenCalledWith('/aset/baru')
  })

  it('works standalone without router props and opens full-page create form', async () => {
    routes['GET /api/v1/companies'] = () => ({ status: 200, body: { items: [] } })
    routes['GET /api/v1/asset-conditions'] = () => ({ status: 200, body: { items: [] } })
    routes['GET /api/v1/vendors?role=SUPPLIER&active=true'] = () => ({ status: 200, body: { items: [], next_cursor: null } })
    routes['GET /api/v1/vendors?role=SERVICE&active=true'] = () => ({ status: 200, body: { items: [], next_cursor: null } })

    const user = userEvent.setup()
    render(<AssetsPage token="t" />)
    await screen.findByText('1–1 dari 1 aset')

    await user.click(screen.getByRole('button', { name: /Tambah aset/ }))
    expect(await screen.findByRole('heading', { level: 1, name: 'Tambah aset' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Kembali ke daftar/ })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Batal' }))
    expect(await screen.findByRole('heading', { level: 1, name: 'Daftar aset' })).toBeInTheDocument()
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
    render(<AssetsPage token="t" assetId="ast-1" onOpen={() => {}} />)
    expect(await screen.findByText('Rp 1.500.000,50')).toBeInTheDocument()
    expect(await screen.findByText('Dibuat')).toBeInTheDocument()
  })

  it('shows the history as a timeline with what changed', async () => {
    render(<AssetsPage token="t" assetId="ast-1" onOpen={() => {}} />)
    expect(await screen.findByText('Status berubah')).toBeInTheDocument()
    expect(screen.getByText('Aktif → Idle')).toBeInTheDocument()
    expect(screen.getByText('Kode JKT-ELK-00001')).toBeInTheDocument()
  })

  it('leaves the cost row out when the server did', async () => {
    const hidden: Asset = { ...printer }
    delete hidden.acquisition_cost
    routes['GET /api/v1/assets/ast-1'] = () => ({ status: 200, body: hidden })
    render(<AssetsPage token="t" assetId="ast-1" onOpen={() => {}} />)
    expect((await screen.findAllByText('JKT-ELK-00001')).length).toBeGreaterThan(0)
    expect(screen.queryByText('Nilai perolehan')).not.toBeInTheDocument()
  })

  it('switches across the 5 WAI-ARIA tabs with click and keyboard', async () => {
    routes['GET /api/v1/assets/ast-1/meters'] = () => ({ status: 200, body: { items: [] } })
    routes['GET /api/v1/assets/ast-1/attachments'] = () => ({ status: 200, body: { items: [] } })
    const user = userEvent.setup()
    render(<AssetsPage token="t" assetId="ast-1" onOpen={() => {}} />)

    const tablist = await screen.findByRole('tablist', { name: 'Bagian detail aset' })
    const tabs = within(tablist).getAllByRole('tab')
    expect(tabs).toHaveLength(5)
    expect(tabs[0]).toHaveAttribute('aria-selected', 'true')

    tabs[0].focus()
    await user.keyboard('{ArrowRight}')
    expect(tabs[1]).toHaveAttribute('aria-selected', 'true')
    expect(await screen.findByText('parent_asset_id')).toBeInTheDocument()

    await user.click(tabs[2])
    expect(tabs[2]).toHaveAttribute('aria-selected', 'true')
    expect(await screen.findByText('Meter Operasi')).toBeInTheDocument()

    await user.click(tabs[3])
    expect(tabs[3]).toHaveAttribute('aria-selected', 'true')
    expect(await screen.findByText('Lampiran Foto & Dokumen')).toBeInTheDocument()

    await user.click(tabs[4])
    expect(tabs[4]).toHaveAttribute('aria-selected', 'true')
    expect(await screen.findByText(/Append-only/)).toBeInTheDocument()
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
    render(<AssetsPage token="t" assetId="ast-2" onOpen={() => {}} />)
    await user.click(await screen.findByRole('button', { name: 'Lepas dari induk' }))
    expect(await screen.findByText('Komponen dilepas dari induknya.')).toBeInTheDocument()
    expect(sent).toEqual({ status: '', version: 3 })
  })

  it('navigates to /aset/:id/ubah when clicking Ubah', async () => {
    const onNavigate = vi.fn()
    const user = userEvent.setup()
    render(<AssetsPage token="t" mode="detail" assetId="ast-1" onNavigate={onNavigate} />)
    await screen.findByRole('heading', { level: 1, name: 'Printer Lantai 2' })
    const ubahButtons = screen.getAllByRole('button', { name: /Ubah/ })
    await user.click(ubahButtons[0])
    expect(onNavigate).toHaveBeenCalledWith('/aset/ast-1/ubah')
  })

  it('renders full-page edit form on mode="edit"', async () => {
    routes['GET /api/v1/companies'] = () => ({ status: 200, body: { items: [] } })
    routes['GET /api/v1/asset-conditions'] = () => ({ status: 200, body: { items: [] } })
    routes['GET /api/v1/vendors?role=SUPPLIER&active=true'] = () => ({ status: 200, body: { items: [], next_cursor: null } })
    routes['GET /api/v1/vendors?role=SERVICE&active=true'] = () => ({ status: 200, body: { items: [], next_cursor: null } })
    routes['GET /api/v1/sites?company_id=co-1'] = () => ({ status: 200, body: { items: [] } })
    routes['GET /api/v1/departments?company_id=co-1'] = () => ({ status: 200, body: { items: [] } })
    routes['GET /api/v1/employees?company_id=co-1&active=true'] = () => ({ status: 200, body: { items: [], next_cursor: null } })
    routes['GET /api/v1/locations?site_id=site-1'] = () => ({ status: 200, body: { items: [] } })

    render(<AssetsPage token="t" mode="edit" assetId="ast-1" onNavigate={() => {}} />)
    expect(await screen.findByRole('heading', { level: 1, name: 'Ubah aset JKT-ELK-00001' })).toBeInTheDocument()
    expect(screen.getByLabelText('Nama')).toHaveValue('Printer Lantai 2')
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1)
  })
})
