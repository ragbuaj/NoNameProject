import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { Category } from './api'
import { CategoriesPage } from './CategoriesPage'

const vehicle: Category = {
  id: 'cat-1',
  code: 'KDR',
  name: 'Kendaraan',
  is_active: true,
  version: 4,
  fields: [{ key: 'chassis_no', label: 'No. Rangka', type: 'text', required: true }],
}

type Handler = (body: unknown) => { status: number; body?: unknown }

let routes: Record<string, Handler>
let calls: { key: string; body: unknown }[]

beforeEach(() => {
  calls = []
  routes = { 'GET /api/v1/asset-categories': () => ({ status: 200, body: { items: [vehicle] } }) }
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
      const key = `${init.method ?? 'GET'} ${input.toString()}`
      const body = init.body ? JSON.parse(String(init.body)) : undefined
      calls.push({ key, body })
      const r = routes[key]?.(body) ?? { status: 404, body: { error: 'not_found' } }
      return new Response(r.body === undefined ? null : JSON.stringify(r.body), { status: r.status })
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

async function findCategoryButton(name: string) {
  const table = await screen.findByRole('table', { name: 'Daftar kategori aset' })
  return within(table).findByRole('button', { name })
}

describe('CategoriesPage', () => {
  it('renders categories in a DataTable and supports router navigation', async () => {
    const user = userEvent.setup()
    const onNavigate = vi.fn()
    render(<CategoriesPage token="t" formTarget={null} onNavigate={onNavigate} />)

    expect(screen.getByRole('heading', { level: 1, name: 'Kategori aset' })).toBeInTheDocument()
    const table = await screen.findByRole('table', { name: 'Daftar kategori aset' })
    expect(within(table).getByText('1 field')).toBeInTheDocument()

    await user.click(within(table).getByRole('button', { name: 'Kendaraan' }))
    expect(onNavigate).toHaveBeenCalledWith('cat-1')

    await user.click(screen.getByRole('button', { name: 'Tambah kategori' }))
    expect(onNavigate).toHaveBeenCalledWith('new')
  })

  it('creates a category with fields, deriving the key from the label', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/asset-categories'] = (body) => ({ status: 201, body: { ...(body as object), id: 'cat-2', version: 1 } })
    render(<CategoriesPage token="t" />)

    await user.click(await screen.findByRole('button', { name: 'Tambah kategori' }))
    const form = screen.getByRole('form', { name: 'Kategori baru' })
    await user.type(within(form).getByLabelText('Kode'), 'LPT')
    await user.type(within(form).getByLabelText('Nama'), 'Laptop')
    await user.click(within(form).getByRole('button', { name: 'Tambah field' }))
    await user.type(within(form).getByLabelText('Label'), 'MAC Address')
    expect(within(form).getByLabelText('Kunci')).toHaveValue('mac_address')
    await user.selectOptions(within(form).getByLabelText('Tipe'), 'Pilihan')
    await user.type(within(form).getByLabelText('Pilihan'), 'A\n\n B ')
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    expect(await screen.findByText('Kategori "Laptop" disimpan.')).toBeInTheDocument()
    expect(calls.find((c) => c.key.startsWith('POST'))?.body).toEqual({
      code: 'LPT',
      name: 'Laptop',
      is_active: true,
      fields: [{ key: 'mac_address', label: 'MAC Address', type: 'choice', required: false, options: ['A', 'B'] }],
    })
  })

  it('locks key and type of a saved field, archives it, and sends the version', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/asset-categories/cat-1'] = (body) => ({ status: 200, body: { ...(body as object), id: 'cat-1', version: 5 } })
    render(<CategoriesPage token="t" />)

    await user.click(await findCategoryButton('Kendaraan'))
    expect(screen.getByLabelText('Kunci')).toHaveAttribute('readonly')
    expect(screen.getByLabelText('Tipe')).toBeDisabled()
    expect(screen.queryByRole('button', { name: 'Buang field' })).not.toBeInTheDocument()
    await user.click(screen.getByLabelText('Arsipkan'))
    await user.click(screen.getByRole('button', { name: 'Simpan' }))

    await screen.findByText('Kategori "Kendaraan" disimpan.')
    expect(calls.find((c) => c.key.startsWith('PUT'))?.body).toMatchObject({
      version: 4,
      fields: [{ key: 'chassis_no', type: 'text', archived: true }],
    })
  })

  it('does not save when Enter is pressed in the preview', async () => {
    const user = userEvent.setup()
    render(<CategoriesPage token="t" />)
    await user.click(await findCategoryButton('Kendaraan'))
    const preview = screen.getByRole('region', { name: 'Pratinjau isian' })
    await user.type(within(preview).getByLabelText('No. Rangka (wajib)'), 'abc{Enter}')
    expect(calls.filter((c) => !c.key.startsWith('GET'))).toEqual([])
  })

  it('refetches the list after a version conflict', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/asset-categories/cat-1'] = () => ({ status: 409, body: { error: 'version_conflict' } })
    render(<CategoriesPage token="t" />)
    await user.click(await findCategoryButton('Kendaraan'))
    await user.click(screen.getByRole('button', { name: 'Simpan' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('sudah diubah orang lain')
    await vi.waitFor(() => expect(calls.filter((c) => c.key.startsWith('GET'))).toHaveLength(2))
  })

  it('shows server errors next to the field they are about', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/asset-categories/cat-1'] = () => ({
      status: 422,
      body: { error: 'validation_failed', fields: { 'fields.0.label': 'required' } },
    })
    render(<CategoriesPage token="t" />)

    await user.click(await findCategoryButton('Kendaraan'))
    await user.click(screen.getByRole('button', { name: 'Simpan' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Periksa kembali isian')
    expect(screen.getByLabelText('Label')).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByLabelText('Label')).toHaveFocus()
  })
})
