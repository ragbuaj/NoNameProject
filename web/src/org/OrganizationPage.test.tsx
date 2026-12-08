import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { Company, Site } from './api'
import { OrganizationPage } from './OrganizationPage'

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
  vi.unstubAllGlobals()
})

describe('OrganizationPage', () => {
  it('shows the page header and the site tree of the first company with the token attached', async () => {
    render(<OrganizationPage token="tok-1" />)

    expect(screen.getByRole('heading', { level: 1, name: 'Organisasi' })).toBeInTheDocument()
    const tree = await screen.findByRole('tree', { name: 'Site PT Maju Jaya' })
    // The tree renders empty first, then the sites arrive.
    const items = await within(tree).findAllByRole('treeitem')
    expect(items.map((i) => i.getAttribute('aria-level'))).toEqual(['1', '2', '2', '3'])
    expect(within(tree).getByText('Cabang Surabaya')).toBeInTheDocument()
    expect(calls.every((c) => c.auth === 'Bearer tok-1')).toBe(true)
  })

  it('moves through the tree with the keyboard, selects with Enter, and opens edit modal', async () => {
    const user = userEvent.setup()
    render(<OrganizationPage token="t" />)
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

    // Detail panel shows direct child sites in a DataTable
    const subTable = screen.getByRole('table', { name: 'Subsite di bawah Kanwil Jatim' })
    expect(within(subTable).getByText('Cabang Surabaya')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Ubah site' }))
    const dialog = screen.getByRole('dialog', { name: 'Ubah site' })
    const form = within(dialog).getByRole('form', { name: 'Ubah site' })
    expect(within(form).getByLabelText('Nama')).toHaveValue('Kanwil Jatim')
  })

  it('keeps an open modal form when the access token is renewed, and uses the new token', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/sites/kp'] = () => ({ status: 200, body: { ...sites[0], version: 2 } })
    const { rerender } = render(<OrganizationPage token="old" />)
    await user.click(await screen.findByText('Kantor Pusat'))
    await user.click(screen.getByRole('button', { name: 'Ubah site' }))
    const name = within(screen.getByRole('form', { name: 'Ubah site' })).getByLabelText('Nama')
    await user.clear(name)
    await user.type(name, 'KP Baru')
    const before = calls.length

    rerender(<OrganizationPage token="new" />)
    expect(screen.getByLabelText('Nama')).toHaveValue('KP Baru')
    expect(calls.length).toBe(before) // nothing refetched

    await user.click(screen.getByRole('button', { name: 'Simpan' }))
    expect(calls.find((c) => c.key === 'PUT /api/v1/sites/kp')?.auth).toBe('Bearer new')
  })

  it('keeps a site and its descendants out of its own parent list', async () => {
    const user = userEvent.setup()
    render(<OrganizationPage token="t" />)
    await user.click(await screen.findByText('Kanwil Jatim'))
    await user.click(screen.getByRole('button', { name: 'Ubah site' }))

    const parent = within(screen.getByRole('form', { name: 'Ubah site' })).getByLabelText('Induk')
    const options = within(parent).getAllByRole('option').map((o) => o.textContent?.trim())
    expect(options).toContain('Kantor Pusat (KP)')
    expect(options).toContain('Kanwil Jabar (JABAR)')
    expect(options.some((o) => o?.includes('Kanwil Jatim'))).toBe(false)
    expect(options.some((o) => o?.includes('Cabang Surabaya'))).toBe(false)
  })

  it('moves a site by changing its parent, sending the version it read', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/sites/sby'] = () => ({ status: 200, body: { ...sites[2], parent_site_id: 'jabar', version: 2 } })
    render(<OrganizationPage token="t" />)
    await user.click(await screen.findByText('Cabang Surabaya'))
    await user.click(screen.getByRole('button', { name: 'Ubah site' }))

    const form = screen.getByRole('form', { name: 'Ubah site' })
    await user.selectOptions(within(form).getByLabelText('Induk'), 'jabar')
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
    render(<OrganizationPage token="t" />)
    await user.click(await screen.findByText('Kanwil Jatim'))
    await user.click(screen.getByRole('button', { name: 'Ubah site' }))
    const form = screen.getByRole('form', { name: 'Ubah site' })
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    expect(await within(form).findByText(/tidak bisa dipindah ke bawah dirinya sendiri/)).toBeInTheDocument()
    expect(within(form).getByLabelText('Induk')).toHaveAttribute('aria-invalid', 'true')
  })

  it('creates a site under the selected one in a FormModal', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/sites'] = () => ({ status: 201, body: site('sda', 'sby', 'Capem Sidoarjo') })
    render(<OrganizationPage token="t" />)
    await user.click(await screen.findByText('Cabang Surabaya'))
    await user.click(screen.getByRole('button', { name: 'Tambah site' }))

    const dialog = screen.getByRole('dialog', { name: 'Site baru di bawah Cabang Surabaya' })
    const form = within(dialog).getByRole('form', { name: 'Site baru di bawah Cabang Surabaya' })
    await user.type(within(form).getByLabelText('Kode'), 'CP-SDA')
    await user.type(within(form).getByLabelText('Nama'), 'Capem Sidoarjo')
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    const post = calls.find((c) => c.key === 'POST /api/v1/sites')
    expect(post?.body).toEqual({
      code: 'CP-SDA',
      name: 'Capem Sidoarjo',
      is_active: true,
      parent_site_id: 'sby',
      company_id: 'co-1',
    })
  })

  it('checks company fields in FormModal before calling the API', async () => {
    const user = userEvent.setup()
    render(<OrganizationPage token="t" />)
    await screen.findByText('Kantor Pusat')
    await user.click(screen.getByRole('button', { name: 'Tambah perusahaan' }))
    const dialog = screen.getByRole('dialog', { name: 'Perusahaan baru' })
    const form = within(dialog).getByRole('form', { name: 'Perusahaan baru' })
    await user.type(within(form).getByLabelText('Kode'), 'bad code')
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    expect(within(form).getByLabelText('Kode')).toHaveAttribute('aria-invalid', 'true')
    expect(within(form).getByLabelText('Nama')).toHaveAttribute('aria-invalid', 'true')
    expect(calls.some((c) => c.key.startsWith('POST'))).toBe(false)
  })

  it('explains a version conflict', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/sites/kp'] = () => ({ status: 409, body: { error: 'version_conflict' } })
    render(<OrganizationPage token="t" />)
    await user.click(await screen.findByText('Kantor Pusat'))
    await user.click(screen.getByRole('button', { name: 'Ubah site' }))
    await user.click(within(screen.getByRole('form', { name: 'Ubah site' })).getByRole('button', { name: 'Simpan' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('sudah diubah orang lain')
  })

  it('shows an error with a retry when the companies cannot load', async () => {
    const user = userEvent.setup()
    routes['GET /api/v1/companies'] = () => ({ status: 500, body: { error: 'internal' } })
    render(<OrganizationPage token="t" />)

    expect(await screen.findByRole('alert')).toHaveTextContent('kesalahan di server')
    routes['GET /api/v1/companies'] = () => ({ status: 200, body: { items: [company] } })
    await user.click(screen.getByRole('button', { name: 'Coba lagi' }))
    expect(await screen.findByRole('tree')).toBeInTheDocument()
  })

  it('lists departments in a DataTable and opens department modal', async () => {
    const user = userEvent.setup()
    routes['GET /api/v1/departments?company_id=co-1'] = () => ({
      status: 200,
      body: { items: [{ id: 'd1', company_id: 'co-1', code: 'IT', name: 'Teknologi Informasi', is_active: true, version: 1 }] },
    })
    render(<OrganizationPage token="t" />)
    await screen.findByText('Kantor Pusat')
    await user.click(screen.getByRole('tab', { name: 'Departemen' }))

    const table = await screen.findByRole('table', { name: 'Departemen PT Maju Jaya' })
    expect(within(table).getByRole('cell', { name: 'Teknologi Informasi' })).toBeInTheDocument()

    await user.click(within(table).getByRole('button', { name: 'Ubah Teknologi Informasi' }))
    expect(screen.getByRole('dialog', { name: 'Ubah departemen' })).toBeInTheDocument()
  })
})
