import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'

import type { Company, Site } from './api'
import { OrganizationPage } from './OrganizationPage'

const renderOrg = (token: string) => render(<OrganizationPage token={token} />, { wrapper: ToastProvider })

const company: Company = { id: 'co-1', code: 'PT-A', name: 'PT Maju Jaya', is_active: true, version: 1 }

function site(id: string, parent: string | null, name: string): Site {
  return { id, company_id: 'co-1', parent_site_id: parent, code: id.toUpperCase(), name, is_active: true, version: 1 }
}

const sites = [
  site('kp', null, 'Kantor Pusat'),
  site('jatim', 'kp', 'Kanwil Jatim'),
  site('sby', 'jatim', 'Cabang Surabaya'),
  site('jabar', 'kp', 'Kanwil Jabar'),
]

type Handler = (init: RequestInit) => { status: number; body?: unknown }

let routes: Record<string, Handler>
let calls: { key: string; body: unknown; auth: string | null }[]

beforeEach(() => {
  calls = []
  routes = {
    'GET /api/v1/companies': () => ({ status: 200, body: { items: [company] } }),
    'GET /api/v1/sites?company_id=co-1': () => ({ status: 200, body: { items: sites } }),
    'GET /api/v1/departments?company_id=co-1': () => ({ status: 200, body: { items: [] } }),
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
      const headers = new Headers(init.headers)
      calls.push({ key, body: init.body ? JSON.parse(String(init.body)) : undefined, auth: headers.get('Authorization') })
      const r = routes[key]?.(init) ?? { status: 404, body: { error: 'not_found' } }
      return new Response(r.body === undefined ? null : JSON.stringify(r.body), { status: r.status })
    }),
  )
})

afterEach(() => {
  localStorage.removeItem('nonameproject.locale')
  vi.unstubAllGlobals()
})

describe('OrganizationPage', () => {
  it('shows the site tree of the first company with the token attached', async () => {
    renderOrg('tok-1')

    const tree = await screen.findByRole('tree', { name: 'Site PT Maju Jaya' })
    // The tree renders empty first, then the sites arrive.
    const items = await within(tree).findAllByRole('treeitem')
    expect(items.map((i) => i.getAttribute('aria-level'))).toEqual(['1', '2', '2', '3'])
    expect(within(tree).getByText('Cabang Surabaya')).toBeInTheDocument()
    expect(calls.every((c) => c.auth === 'Bearer tok-1')).toBe(true)
  })

  it('moves through the tree with the keyboard and selects with Enter', async () => {
    const user = userEvent.setup()
    renderOrg('t')
    const tree = await screen.findByRole('tree')
    const [kp] = await within(tree).findAllByRole('treeitem')

    kp.focus()
    await user.keyboard('{ArrowDown}{ArrowDown}{ArrowDown}')
    // kp › jabar, jatim › sby (sorted by code: JABAR before JATIM)
    expect(document.activeElement).toHaveTextContent('Cabang Surabaya')
    await user.keyboard('{ArrowLeft}')
    expect(document.activeElement?.firstElementChild).toHaveTextContent('Kanwil Jatim')
    await user.keyboard('{ArrowLeft}')
    expect(within(tree).queryByText('Cabang Surabaya')).not.toBeInTheDocument()
    await user.keyboard('{Enter}')
    await user.click(screen.getByRole('button', { name: 'Ubah site' }))

    const form = screen.getByRole('form', { name: 'Ubah site' })
    expect(within(form).getByLabelText(/^Nama/)).toHaveValue('Kanwil Jatim')
  })

  it('keeps an open form when the access token is renewed, and uses the new token', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/sites/kp'] = () => ({ status: 200, body: { ...sites[0], version: 2 } })
    const { rerender } = renderOrg('old')
    await user.click(await screen.findByText('Kantor Pusat'))
    await user.click(screen.getByRole('button', { name: 'Ubah site' }))
    const name = within(screen.getByRole('form', { name: 'Ubah site' })).getByLabelText(/^Nama/)
    await user.clear(name)
    await user.type(name, 'KP Baru')
    const before = calls.length

    rerender(<OrganizationPage token="new" />)
    expect(screen.getByLabelText(/^Nama/)).toHaveValue('KP Baru')
    expect(calls.length).toBe(before) // nothing refetched

    await user.click(screen.getByRole('button', { name: 'Simpan' }))
    expect(calls.find((c) => c.key === 'PUT /api/v1/sites/kp')?.auth).toBe('Bearer new')
  })

  it('keeps a site and its descendants out of its own parent list', async () => {
    const user = userEvent.setup()
    renderOrg('t')
    await user.click(await screen.findByText('Kanwil Jatim'))
    await user.click(screen.getByRole('button', { name: 'Ubah site' }))

    const parent = within(screen.getByRole('form', { name: 'Ubah site' })).getByLabelText(/^Induk/)
    await user.click(parent)
    const options = screen.getAllByRole('option').map((o) => o.textContent?.trim())
    expect(options).toContain('Kantor Pusat (KP)')
    expect(options).toContain('Kanwil Jabar (JABAR)')
    expect(options.some((o) => o?.includes('Kanwil Jatim'))).toBe(false)
    expect(options.some((o) => o?.includes('Cabang Surabaya'))).toBe(false)
  })

  it('moves a site by changing its parent, sending the version it read', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/sites/sby'] = () => ({ status: 200, body: { ...sites[2], parent_site_id: 'jabar', version: 2 } })
    renderOrg('t')
    await user.click(await screen.findByText('Cabang Surabaya'))
    await user.click(screen.getByRole('button', { name: 'Ubah site' }))

    const form = screen.getByRole('form', { name: 'Ubah site' })
    await user.click(within(form).getByLabelText(/^Induk/))
    await user.click(screen.getByRole('option', { name: /Kanwil Jabar/ }))
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    const put = calls.find((c) => c.key === 'PUT /api/v1/sites/sby')
    expect(put?.body).toEqual({ code: 'SBY', name: 'Cabang Surabaya', is_active: true, parent_site_id: 'jabar', version: 1 })
  })

  it('shows the server error next to the field', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/sites/jatim'] = () => ({
      status: 422,
      body: { error: 'validation_failed', fields: { parent_site_id: 'cycle' } },
    })
    renderOrg('t')
    await user.click(await screen.findByText('Kanwil Jatim'))
    await user.click(screen.getByRole('button', { name: 'Ubah site' }))
    const form = screen.getByRole('form', { name: 'Ubah site' })
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    expect(await within(form).findByText(/tidak bisa dipindah ke bawah dirinya sendiri/)).toBeInTheDocument()
    expect(within(form).getByLabelText(/^Induk/)).toHaveAttribute('aria-invalid', 'true')
  })

  it('creates a site under the selected one', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/sites'] = () => ({ status: 201, body: site('sda', 'sby', 'Capem Sidoarjo') })
    renderOrg('t')
    await user.click(await screen.findByText('Cabang Surabaya'))
    await user.click(screen.getByRole('button', { name: 'Tambah site' }))

    const form = screen.getByRole('form', { name: 'Site baru di bawah Cabang Surabaya' })
    await user.type(within(form).getByLabelText(/^Kode/), 'CP-SDA')
    await user.type(within(form).getByLabelText(/^Nama/), 'Capem Sidoarjo')
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    const post = calls.find((c) => c.key === 'POST /api/v1/sites')
    expect(post?.body).toEqual({
      code: 'CP-SDA',
      name: 'Capem Sidoarjo',
      is_active: true,
      parent_site_id: 'sby',
      company_id: 'co-1',
    })
    expect(await screen.findByText('Site ditambahkan')).toBeInTheDocument()
  })

  it('checks fields before calling the API', async () => {
    const user = userEvent.setup()
    renderOrg('t')
    await screen.findByText('Kantor Pusat')
    await user.click(screen.getByRole('button', { name: 'Tambah' }))
    const form = screen.getByRole('form', { name: 'Perusahaan baru' })
    await user.type(within(form).getByLabelText(/^Kode/), 'bad code')
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    expect(within(form).getByLabelText(/^Kode/)).toHaveAttribute('aria-invalid', 'true')
    expect(within(form).getByLabelText(/^Nama/)).toHaveAttribute('aria-invalid', 'true')
    expect(calls.some((c) => c.key.startsWith('POST'))).toBe(false)
  })

  it('explains a version conflict', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/sites/kp'] = () => ({ status: 409, body: { error: 'version_conflict' } })
    renderOrg('t')
    await user.click(await screen.findByText('Kantor Pusat'))
    await user.click(screen.getByRole('button', { name: 'Ubah site' }))
    const form = screen.getByRole('form', { name: 'Ubah site' })
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    expect(await within(form).findByRole('alert')).toHaveTextContent('sudah diubah orang lain')
    expect(await screen.findByText('Gagal memperbarui site')).toBeInTheDocument()
  })

  it('shows an error with a retry when the companies cannot load', async () => {
    const user = userEvent.setup()
    routes['GET /api/v1/companies'] = () => ({ status: 500, body: { error: 'internal' } })
    renderOrg('t')

    expect(await screen.findByRole('alert')).toHaveTextContent('kesalahan di server')
    routes['GET /api/v1/companies'] = () => ({ status: 200, body: { items: [company] } })
    await user.click(screen.getByRole('button', { name: 'Coba lagi' }))
    expect(await screen.findByRole('tree')).toBeInTheDocument()
  })

  it('lists departments on their tab', async () => {
    const user = userEvent.setup()
    routes['GET /api/v1/departments?company_id=co-1'] = () => ({
      status: 200,
      body: { items: [{ id: 'd1', company_id: 'co-1', code: 'IT', name: 'Teknologi Informasi', is_active: true, version: 1 }] },
    })
    renderOrg('t')
    await screen.findByText('Kantor Pusat')
    await user.click(screen.getByRole('tab', { name: 'Departemen' }))

    expect(await screen.findByRole('cell', { name: 'Teknologi Informasi' })).toBeInTheDocument()
  })

  it('renders English labels when locale is set to en', async () => {
    localStorage.setItem('nonameproject.locale', 'en')
    const user = userEvent.setup()
    renderOrg('t')

    expect(await screen.findByRole('tree', { name: 'Sites of PT Maju Jaya' })).toBeInTheDocument()
    expect(screen.getByText('Company')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Add' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Edit company' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Add site' })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Department' })).toBeInTheDocument()
    expect(screen.getByText('Active')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Add' }))
    const form = screen.getByRole('form', { name: 'New company' })
    expect(within(form).getByLabelText(/^Code/)).toBeInTheDocument()
    expect(within(form).getByLabelText(/^Name/)).toBeInTheDocument()
    expect(within(form).getByRole('button', { name: 'Save' })).toBeInTheDocument()
    expect(within(form).getByRole('button', { name: 'Cancel' })).toBeInTheDocument()
  })
})
