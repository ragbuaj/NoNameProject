import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'

import type { Vendor } from './api'
import { VendorsPage } from './VendorsPage'

const renderVendors = (token = 't') => render(<VendorsPage token={token} />, { wrapper: ToastProvider })

const lift: Vendor = {
  id: 'ven-1',
  name: 'PT Lift Jaya',
  roles: ['SERVICE'],
  tax_id: '0123456789012345',
  contact: { name: 'Budi', phone: '021-555', email: 'budi@lift.test' },
  is_active: true,
  version: 4,
}

type Handler = (body: unknown) => { status: number; body?: unknown }

let routes: Record<string, Handler>
let calls: { key: string; body: unknown }[]

const listKey = 'GET /api/v1/vendors?active=true'
const page = (items: Vendor[], next: string | null = null) => () => ({ status: 200, body: { items, next_cursor: next } })
const permissions = (codes: string[]) => () => ({ status: 200, body: { tenant_wide: codes } })

beforeEach(() => {
  calls = []
  routes = {
    'GET /api/v1/me/permissions': permissions(['masterdata.manage']),
    [listKey]: page([lift]),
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
      const body = init.body ? JSON.parse(String(init.body)) : undefined
      calls.push({ key, body })
      const r = routes[key]?.(body) ?? { status: 404, body: { error: 'not_found' } }
      return new Response(r.body === undefined ? null : JSON.stringify(r.body), { status: r.status })
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('VendorsPage', () => {
  it('asks for a role, then creates a vendor', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/vendors'] = (body) => ({ status: 201, body: { ...(body as object), id: 'ven-2', version: 1 } })
    renderVendors()

    await user.click(await screen.findByRole('button', { name: 'Tambah vendor' }))
    const form = screen.getByRole('form', { name: 'Vendor baru' })
    await user.type(within(form).getByLabelText(/^Nama\s*\*/), 'CV Sumber')
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))
    expect(within(form).getByText('Pilih minimal satu peran.')).toBeInTheDocument()
    expect(calls.some((c) => c.key.startsWith('POST'))).toBe(false)

    await user.click(within(form).getByLabelText('Supplier'))
    await user.type(within(form).getByLabelText(/^Telepon/), '0812')
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    expect(await screen.findByText('Vendor "CV Sumber" disimpan.')).toBeInTheDocument()
    expect(await screen.findByText('Vendor ditambahkan')).toBeInTheDocument()
    expect(calls.find((c) => c.key.startsWith('POST'))?.body).toEqual({
      name: 'CV Sumber',
      roles: ['SUPPLIER'],
      tax_id: '',
      contact: { name: '', phone: '0812', email: '' },
      is_active: true,
    })
  })

  it('sends the version on update and shows the server field error', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/vendors/ven-1'] = () => ({ status: 409, body: { error: 'name_taken', fields: { name: 'taken' } } })
    renderVendors()

    await user.click(await screen.findByRole('button', { name: 'PT Lift Jaya' }))
    await user.click(screen.getByLabelText('Aktif'))
    await user.click(screen.getByRole('button', { name: 'Simpan' }))

    expect(await screen.findByText('Nama ini sudah dipakai vendor lain.')).toBeInTheDocument()
    expect(calls.find((c) => c.key.startsWith('PUT'))?.body).toMatchObject({
      version: 4,
      is_active: false,
      tax_id: lift.tax_id,
      contact: lift.contact,
    })
  })

  it('says to deactivate when a referenced vendor cannot be deleted', async () => {
    const user = userEvent.setup()
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    routes['DELETE /api/v1/vendors/ven-1'] = () => ({ status: 409, body: { error: 'in_use' } })
    renderVendors()

    await user.click(await screen.findByRole('button', { name: 'PT Lift Jaya' }))
    const form = screen.getByRole('form', { name: 'Ubah vendor' })
    await user.click(within(form).getByRole('button', { name: 'Hapus' }))

    expect(await within(form).findByRole('alert')).toHaveTextContent('Nonaktifkan saja.')
    expect(await screen.findByText('Gagal menghapus vendor')).toBeInTheDocument()
  })

  it('is read-only without the permission, and hides contacts the server withheld', async () => {
    routes['GET /api/v1/me/permissions'] = permissions([])
    routes[listKey] = page([{ id: lift.id, name: lift.name, roles: lift.roles, is_active: true, version: 4 }])
    renderVendors()

    expect(await screen.findByRole('cell', { name: 'PT Lift Jaya' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'PT Lift Jaya' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Tambah vendor' })).not.toBeInTheDocument()
    expect(screen.queryByRole('columnheader', { name: 'Kontak' })).not.toBeInTheDocument()
  })

  it('can retry when the permission check fails', async () => {
    const user = userEvent.setup()
    routes['GET /api/v1/me/permissions'] = () => ({ status: 500, body: { error: 'internal' } })
    renderVendors()

    expect(await screen.findByRole('alert')).toHaveTextContent('Gagal memeriksa izin.')
    routes['GET /api/v1/me/permissions'] = permissions(['masterdata.manage'])
    await user.click(screen.getByRole('button', { name: 'Periksa izin lagi' }))
    expect(await screen.findByRole('button', { name: 'Tambah vendor' })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('loads the next page, filters by role, and searches', async () => {
    const user = userEvent.setup()
    routes[listKey] = page([lift], 'ven-1')
    routes[`${listKey}&cursor=ven-1`] = page([{ ...lift, id: 'ven-9', name: 'Zeta' }])
    routes['GET /api/v1/vendors?role=SUPPLIER&active=true'] = page([])
    routes['GET /api/v1/vendors?role=SUPPLIER&active=true&q=abc'] = page([{ ...lift, id: 'ven-3', name: 'ABC' }])
    renderVendors()

    await user.click(await screen.findByRole('button', { name: 'Muat lagi' }))
    expect(await screen.findByRole('button', { name: 'Zeta' })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Peran' }))
    await user.click(within(screen.getByLabelText('Filter Peran')).getByLabelText('Supplier'))
    expect(await screen.findByText('Tidak ada vendor yang cocok.')).toBeInTheDocument()
    await user.type(screen.getByLabelText('Cari nama'), 'abc')
    expect(await screen.findByRole('button', { name: 'ABC' })).toBeInTheDocument()
  })

  it('validates optional email format before calling API and clears error on edit', async () => {
    const user = userEvent.setup()
    renderVendors()

    await user.click(await screen.findByRole('button', { name: 'Tambah vendor' }))
    const form = screen.getByRole('form', { name: 'Vendor baru' })
    await user.type(within(form).getByLabelText(/^Nama\s*\*/), 'CV Email')
    await user.click(within(form).getByLabelText('Supplier'))
    const emailInput = within(form).getByLabelText(/^Email/)
    await user.type(emailInput, 'not-an-email')
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    expect(calls.some((c) => c.key.startsWith('POST'))).toBe(false)
    expect(emailInput).toHaveAttribute('aria-invalid', 'true')
    expect(emailInput).toHaveFocus()
    expect(within(form).getByText('Alamat email tidak valid.')).toHaveAttribute('role', 'alert')

    await user.clear(emailInput)
    await user.type(emailInput, 'ok@example.test')
    expect(emailInput).not.toHaveAttribute('aria-invalid', 'true')
  })

  it('auto-loads the next page when BOTH role filter yields 0 rows on page 1', async () => {
    const user = userEvent.setup()
    const bothVendor: Vendor = {
      ...lift,
      id: 'ven-2',
      name: 'PT Lengkap',
      roles: ['SUPPLIER', 'SERVICE'],
    }
    routes[listKey] = page([lift], 'ven-1')
    routes[`${listKey}&cursor=ven-1`] = page([bothVendor], null)

    renderVendors()
    expect(await screen.findByRole('button', { name: 'PT Lift Jaya' })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Peran' }))
    await user.click(within(screen.getByLabelText('Filter Peran')).getByLabelText('Keduanya'))

    expect(await screen.findByRole('button', { name: 'PT Lengkap' })).toBeInTheDocument()
    expect(calls.some((c) => c.key === `${listKey}&cursor=ven-1`)).toBe(true)
  })

  it('does not open the Edit modal when row-delete hits 409 version_conflict', async () => {
    const user = userEvent.setup()
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    routes['DELETE /api/v1/vendors/ven-1'] = () => ({ status: 409, body: { error: 'version_conflict' } })
    routes['GET /api/v1/vendors/ven-1'] = () => ({ status: 200, body: { ...lift, version: 5 } })

    renderVendors()
    expect(await screen.findByRole('button', { name: 'PT Lift Jaya' })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /Aksi.*PT Lift Jaya/i }))
    await user.click(await screen.findByRole('menuitem', { name: 'Hapus vendor' }))

    expect(await screen.findByText('Gagal menghapus vendor')).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(calls.some((c) => c.key === 'GET /api/v1/vendors/ven-1')).toBe(false)
  })
})
