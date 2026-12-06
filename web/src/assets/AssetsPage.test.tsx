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

  it('asks the server to sort and filter', async () => {
    routes['GET /api/v1/assets?status=IDLE&sort=code&limit=25'] = page([])
    routes['GET /api/v1/assets?sort=code&limit=25'] = page([printer])
    const user = userEvent.setup()
    render(<AssetsPage token="t" assetId={null} onOpen={() => {}} />)
    await screen.findByText('1–1 dari 1 aset')

    await user.click(screen.getByRole('button', { name: 'Kode' }))
    await waitFor(() => expect(calls).toContain('GET /api/v1/assets?sort=code&limit=25'))

    // Only the search box is on the page; the other filters are in the panel.
    expect(screen.queryByLabelText('Status')).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: /Filter/ }))
    const panel = screen.getByRole('dialog', { name: 'Filter' })
    await user.selectOptions(within(panel).getByLabelText('Status'), 'IDLE')
    await waitFor(() => expect(calls.some((c) => c.includes('status=IDLE'))).toBe(true))
    expect(await screen.findByText('Tidak ada aset yang cocok.')).toBeInTheDocument()
  })

  it('counts active filters on the button, lists them as chips and resets them', async () => {
    routes['GET /api/v1/assets?status=IDLE&sort=name&limit=25'] = page([])
    const user = userEvent.setup()
    render(<AssetsPage token="t" assetId={null} onOpen={() => {}} />)
    await screen.findByText('1–1 dari 1 aset')
    expect(screen.queryByLabelText(/filter aktif/)).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /Filter/ }))
    await user.selectOptions(within(screen.getByRole('dialog', { name: 'Filter' })).getByLabelText('Status'), 'IDLE')
    await user.click(screen.getByRole('button', { name: 'Selesai' }))

    expect(screen.getByLabelText('1 filter aktif')).toBeInTheDocument()
    const chips = screen.getByRole('list', { name: 'Filter aktif' })
    expect(within(chips).getByRole('button', { name: 'Hapus filter Status: Idle' })).toBeInTheDocument()
    expect(await screen.findByText('Tidak ada aset yang cocok.')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Reset filter' }))
    expect(screen.queryByRole('list', { name: 'Filter aktif' })).not.toBeInTheDocument()
    expect(await screen.findByText('1–1 dari 1 aset')).toBeInTheDocument()
  })

  it('removes one filter from its chip', async () => {
    routes['GET /api/v1/assets?status=IDLE&sort=name&limit=25'] = page([])
    const user = userEvent.setup()
    render(<AssetsPage token="t" assetId={null} onOpen={() => {}} />)
    await screen.findByText('1–1 dari 1 aset')
    await user.click(screen.getByRole('button', { name: /Filter/ }))
    await user.selectOptions(within(screen.getByRole('dialog', { name: 'Filter' })).getByLabelText('Status'), 'IDLE')
    await user.click(screen.getByRole('button', { name: 'Selesai' }))
    await user.click(screen.getByRole('button', { name: 'Hapus filter Status: Idle' }))
    expect(await screen.findByText('1–1 dari 1 aset')).toBeInTheDocument()
  })

  it('opens the new-asset form as its own page, not inline', async () => {
    const onOpen = vi.fn()
    const user = userEvent.setup()
    const { rerender } = render(<AssetsPage token="t" assetId={null} onOpen={onOpen} />)
    await user.click(await screen.findByRole('button', { name: /Tambah aset/ }))
    expect(onOpen).toHaveBeenCalledWith(null, 'new')

    rerender(<AssetsPage token="t" assetId={null} view="new" onOpen={onOpen} />)
    expect(await screen.findByRole('button', { name: /Kembali ke daftar/ })).toBeInTheDocument()
    expect(screen.queryByRole('table')).not.toBeInTheDocument()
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
    await screen.findByText('JKT-ELK-00001')
    expect(screen.queryByText('Nilai perolehan')).not.toBeInTheDocument()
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
})
