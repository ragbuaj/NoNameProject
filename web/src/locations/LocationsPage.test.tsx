import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'

import type { Location, LocationType } from './api'
import { LocationsPage } from './LocationsPage'

const renderLocations = (token = 't') => render(<LocationsPage token={token} />, { wrapper: ToastProvider })

const company = { id: 'co-1', code: 'PT-A', name: 'PT Maju Jaya', is_active: true, version: 1 }
const site = { id: 'kp', company_id: 'co-1', parent_site_id: null, code: 'KP', name: 'Kantor Pusat', is_active: true, version: 1 }

function location(id: string, parent: string | null, type: LocationType, name: string, warehouse: string | null = null): Location {
  return {
    id,
    site_id: 'kp',
    parent_location_id: parent,
    type,
    warehouse_location_id: warehouse,
    code: id.toUpperCase(),
    name,
    is_active: true,
    version: 1,
  }
}

const list = [
  location('gd', null, 'GEDUNG', 'Gedung A'),
  location('gdg', 'gd', 'GUDANG', 'Gudang Teknik', 'gdg'),
  location('rak', 'gdg', 'AREA', 'Rak T1', 'gdg'),
]

type Handler = () => { status: number; body?: unknown }

let routes: Record<string, Handler>
let calls: { key: string; body: unknown }[]

beforeEach(() => {
  calls = []
  routes = {
    'GET /api/v1/companies': () => ({ status: 200, body: { items: [company] } }),
    'GET /api/v1/sites?company_id=co-1': () => ({ status: 200, body: { items: [site] } }),
    'GET /api/v1/locations?site_id=kp': () => ({ status: 200, body: { items: list } }),
  }
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
      const key = `${init.method ?? 'GET'} ${input.toString()}`
      calls.push({ key, body: init.body ? JSON.parse(String(init.body)) : undefined })
      const r = routes[key]?.() ?? { status: 404, body: { error: 'not_found' } }
      return new Response(r.body === undefined ? null : JSON.stringify(r.body), { status: r.status })
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

async function openTree() {
  const tree = await screen.findByRole('tree', { name: 'Lokasi Kantor Pusat' })
  await within(tree).findByText('Rak T1')
  return tree
}

describe('LocationsPage', () => {
  it('shows the tree of the first site with types', async () => {
    renderLocations()
    const tree = await openTree()
    const items = within(tree).getAllByRole('treeitem')
    expect(items.map((i) => i.getAttribute('aria-level'))).toEqual(['1', '2', '3'])
    expect(within(tree).getByText('Gudang', { exact: true })).toBeInTheDocument()
  })

  it('indents options with non-breaking spaces, which browsers keep', async () => {
    const user = userEvent.setup()
    renderLocations()
    await openTree()
    await user.click(screen.getByRole('button', { name: 'Tambah lokasi' }))
    await user.click(screen.getByLabelText(/^Induk/))
    const options = screen.getAllByRole('option')
    expect(options[2].textContent).toBe('\u00A0\u00A0Gudang Teknik (GDG)')
  })

  it('adds a child under the selected location', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/locations'] = () => ({ status: 201, body: location('r2', 'gdg', 'AREA', 'Rak T2', 'gdg') })
    renderLocations()
    await openTree()
    await user.click(screen.getByText('Gudang Teknik'))
    expect(screen.getByText(/bisa menyimpan stok ·|· bisa menyimpan stok/i)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Tambah lokasi' }))

    const form = screen.getByRole('form', { name: 'Lokasi baru' })
    await user.type(within(form).getByLabelText(/^Kode/), 'R2')
    await user.type(within(form).getByLabelText(/^Nama/), 'Rak T2')
    await user.click(within(form).getByLabelText(/^Tipe/))
    await user.click(screen.getByRole('option', { name: 'Area' }))
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    expect(calls.find((c) => c.key === 'POST /api/v1/locations')?.body).toEqual({
      site_id: 'kp',
      parent_location_id: 'gdg',
      type: 'AREA',
      code: 'R2',
      name: 'Rak T2',
      is_active: true,
    })
    expect(await screen.findByText('Lokasi ditambahkan')).toBeInTheDocument()
  })

  it('does not offer the location or its descendants as parent, and shows the server refusal', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/locations/gdg'] = () => ({
      status: 422,
      body: { error: 'validation_failed', fields: { parent_location_id: 'too_deep' } },
    })
    renderLocations()
    await openTree()
    // A site must be picked, so that select has no empty option.
    await user.click(screen.getByLabelText('Site'))
    expect(screen.getAllByRole('option')).toHaveLength(1)
    await user.keyboard('{Escape}')
    await user.click(screen.getByText('Gudang Teknik'))
    await user.click(screen.getByRole('button', { name: 'Ubah lokasi' }))

    const form = screen.getByRole('form', { name: 'Ubah lokasi' })
    const parent = within(form).getByLabelText(/^Induk/)
    await user.click(parent)
    expect(screen.getAllByRole('option').map((o) => o.textContent?.trim())).toEqual(['— Tanpa induk —', 'Gedung A (GD)'])
    await user.keyboard('{Escape}')
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))
    expect(await within(form).findByText('Pohon lokasi maksimal 16 tingkat.')).toBeInTheDocument()
    expect(await screen.findByText('Gagal memperbarui lokasi')).toBeInTheDocument()
    expect(calls.find((c) => c.key === 'PUT /api/v1/locations/gdg')?.body).toMatchObject({ parent_location_id: 'gd', version: 1 })
  })
})
