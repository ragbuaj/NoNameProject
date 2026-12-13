import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'

import type { Category } from './api'
import { CategoriesPage } from './CategoriesPage'

const renderCategories = () =>
  render(
    <ToastProvider>
      <CategoriesPage token="t" />
    </ToastProvider>,
  )

const vehicle: Category = {
  id: 'cat-1',
  code: 'KDR',
  name: 'Kendaraan',
  is_active: true,
  version: 4,
  fields: [{ key: 'chassis_no', label: 'No. Rangka', type: 'text', required: true }],
}

type Reply = { status: number; body?: unknown }
type Handler = (body: unknown) => Reply | Promise<Reply>

let routes: Record<string, Handler>
let calls: { key: string; body: unknown }[]

beforeEach(() => {
  calls = []
  routes = { 'GET /api/v1/asset-categories': () => ({ status: 200, body: { items: [vehicle] } }) }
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
      const r = (await routes[key]?.(body)) ?? { status: 404, body: { error: 'not_found' } }
      return new Response(r.body === undefined ? null : JSON.stringify(r.body), { status: r.status })
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('CategoriesPage', () => {
  it('creates a category with fields in a modal dialog, deriving the key from the label', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/asset-categories'] = (body) => ({ status: 201, body: { ...(body as object), id: 'cat-2', version: 1 } })
    renderCategories()

    await user.click(await screen.findByRole('button', { name: /Tambah kategori/ }))
    const dialog = screen.getByRole('dialog')
    const form = within(dialog).getByRole('form', { name: 'Kategori baru' })
    await user.type(within(form).getByLabelText(/^Kode/), 'LPT')
    await user.type(within(form).getByLabelText(/^Nama/), 'Laptop')
    await user.click(within(form).getByRole('button', { name: 'Tambah field' }))
    await user.type(within(form).getByLabelText(/^Label/), 'MAC Address')
    expect(within(form).getByLabelText(/^Kunci/)).toHaveValue('mac_address')
    await user.click(within(form).getByLabelText(/^Tipe/))
    await user.click(screen.getByRole('option', { name: 'Pilihan' }))
    await user.type(within(form).getByLabelText(/^Pilihan/), 'A\n\n B ')
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    expect(await screen.findByText('Kategori "Laptop" disimpan.')).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(calls.find((c) => c.key.startsWith('POST'))?.body).toEqual({
      code: 'LPT',
      name: 'Laptop',
      is_active: true,
      fields: [{ key: 'mac_address', label: 'MAC Address', type: 'choice', required: false, options: ['A', 'B'] }],
    })
  })

  it('shows a read-only detail view when selecting a category, and opens edit in a dialog', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/asset-categories/cat-1'] = (body) => ({ status: 200, body: { ...(body as object), id: 'cat-1', version: 5 } })
    renderCategories()

    await user.click(await screen.findByRole('button', { name: 'Kendaraan' }))
    expect(screen.getByText('No. Rangka')).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Ubah' }))
    const dialog = screen.getByRole('dialog')
    expect(within(dialog).getByLabelText(/^Kunci/)).toHaveAttribute('readonly')
    expect(within(dialog).getByLabelText(/^Tipe/)).toBeDisabled()
    expect(within(dialog).queryByRole('button', { name: 'Buang field' })).not.toBeInTheDocument()
    await user.click(within(dialog).getByLabelText('Arsipkan'))
    await user.click(within(dialog).getByRole('button', { name: 'Simpan' }))

    await screen.findByText('Kategori "Kendaraan" disimpan.')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(calls.find((c) => c.key.startsWith('PUT'))?.body).toMatchObject({
      version: 4,
      fields: [{ key: 'chassis_no', type: 'text', archived: true }],
    })
  })

  it('closes the dialog on cancel or Escape', async () => {
    const user = userEvent.setup()
    renderCategories()

    await user.click(await screen.findByRole('button', { name: /Tambah kategori/ }))
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Batal' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /Tambah kategori/ }))
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('does not save when Enter is pressed in the preview', async () => {
    const user = userEvent.setup()
    renderCategories()
    await user.click(await screen.findByRole('button', { name: 'Kendaraan' }))
    await user.click(screen.getByRole('button', { name: 'Ubah' }))
    const preview = screen.getByRole('region', { name: 'Pratinjau isian' })
    await user.type(within(preview).getByLabelText(/^No\. Rangka/), 'abc{Enter}')
    expect(calls.filter((c) => !c.key.startsWith('GET'))).toEqual([])
  })

  it('refetches the list after a version conflict', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/asset-categories/cat-1'] = () => ({ status: 409, body: { error: 'version_conflict' } })
    renderCategories()
    await user.click(await screen.findByRole('button', { name: 'Kendaraan' }))
    await user.click(screen.getByRole('button', { name: 'Ubah' }))
    await user.click(screen.getByRole('button', { name: 'Simpan' }))
    expect(await within(screen.getByRole('dialog')).findByRole('alert')).toHaveTextContent('sudah diubah orang lain')
    await vi.waitFor(() => expect(calls.filter((c) => c.key === 'GET /api/v1/asset-categories')).toHaveLength(2))
  })

  it('refreshes the open dialog with fresh version on version_conflict so retry succeeds', async () => {
    const user = userEvent.setup()
    let puts = 0
    routes['GET /api/v1/asset-categories/cat-1'] = () => ({
      status: 200,
      body: { ...vehicle, name: 'Kendaraan Operasional', version: 5 },
    })
    routes['PUT /api/v1/asset-categories/cat-1'] = (body) => {
      puts++
      if (puts === 1) return { status: 409, body: { error: 'version_conflict' } }
      return { status: 200, body: { ...(body as object), id: 'cat-1', version: 6 } }
    }

    renderCategories()
    await user.click(await screen.findByRole('button', { name: 'Kendaraan' }))
    await user.click(screen.getByRole('button', { name: 'Ubah' }))
    await user.click(screen.getByRole('button', { name: 'Simpan' }))

    const dialog = screen.getByRole('dialog')
    expect(await within(dialog).findByRole('status')).toBeInTheDocument()
    expect(within(dialog).getByLabelText(/^Nama/)).toHaveValue('Kendaraan Operasional')

    await user.click(within(dialog).getByRole('button', { name: 'Simpan' }))
    expect(await screen.findByText('Kategori "Kendaraan Operasional" disimpan.')).toBeInTheDocument()
    const putCalls = calls.filter((c) => c.key === 'PUT /api/v1/asset-categories/cat-1')
    expect(putCalls).toHaveLength(2)
    expect(putCalls[0]?.body).toMatchObject({ version: 4 })
    expect(putCalls[1]?.body).toMatchObject({ version: 5 })
  })

  it('disables label, options, and required controls when a field is archived, and marks fields error with role=alert', async () => {
    const user = userEvent.setup()
    const withChoice: Category = {
      ...vehicle,
      fields: [{ key: 'fuel', label: 'Bahan Bakar', type: 'choice', required: true, options: ['Bensin', 'Solar'] }],
    }
    routes['GET /api/v1/asset-categories'] = () => ({ status: 200, body: { items: [withChoice] } })
    routes['PUT /api/v1/asset-categories/cat-1'] = () => ({
      status: 422,
      body: { error: 'validation_failed', fields: { fields: 'removed' } },
    })

    renderCategories()
    await user.click(await screen.findByRole('button', { name: 'Kendaraan' }))
    await user.click(screen.getByRole('button', { name: 'Ubah' }))
    const dialog = screen.getByRole('dialog')

    // Archive the saved choice field: label, options, and required controls become disabled.
    const archiveSwitch = within(dialog).getByLabelText('Arsipkan')
    await user.click(archiveSwitch)
    expect(within(dialog).getByLabelText(/^Label/)).toBeDisabled()
    expect(within(dialog).getByLabelText(/^Pilihan/)).toBeDisabled()
    expect(within(dialog).getByLabelText('Wajib')).toBeDisabled()
    expect(archiveSwitch).toBeEnabled()

    // Trigger top-level fields error and verify role="alert".
    await user.click(within(dialog).getByRole('button', { name: 'Simpan' }))
    const alerts = await within(dialog).findAllByRole('alert')
    expect(alerts.some((el) => el.textContent?.includes('Field yang sudah disimpan tidak bisa dihapus.'))).toBe(true)
  })

  it('shows server errors next to the field they are about', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/asset-categories/cat-1'] = () => ({
      status: 422,
      body: { error: 'validation_failed', fields: { 'fields.0.label': 'required' } },
    })
    renderCategories()

    await user.click(await screen.findByRole('button', { name: 'Kendaraan' }))
    await user.click(screen.getByRole('button', { name: 'Ubah' }))
    await user.click(screen.getByRole('button', { name: 'Simpan' }))

    const alerts = await within(screen.getByRole('dialog')).findAllByRole('alert')
    expect(alerts.some((el) => el.textContent?.includes('Periksa kembali isian'))).toBe(true)
    expect(screen.getByLabelText(/^Label/)).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByLabelText(/^Label/)).toHaveFocus()
  })

  it('validates code, name, and dynamic fields client-side before calling API and clears errors on change', async () => {
    const user = userEvent.setup()
    renderCategories()

    await user.click(await screen.findByRole('button', { name: /Tambah kategori/ }))
    const dialog = screen.getByRole('dialog')
    const form = within(dialog).getByRole('form', { name: 'Kategori baru' })

    // Empty submit blocks API call and focuses Kode.
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))
    expect(calls.filter((c) => !c.key.startsWith('GET'))).toEqual([])
    const codeInput = within(form).getByLabelText(/^Kode/)
    const nameInput = within(form).getByLabelText(/^Nama/)
    expect(codeInput).toHaveAttribute('aria-invalid', 'true')
    expect(nameInput).toHaveAttribute('aria-invalid', 'true')
    expect(codeInput).toHaveFocus()

    // Typing clears code error without stealing focus.
    await user.type(codeInput, 'LPT')
    expect(codeInput).toHaveAttribute('aria-invalid', 'false')
    expect(codeInput).toHaveFocus()
    await user.type(nameInput, 'Laptop')
    expect(nameInput).toHaveAttribute('aria-invalid', 'false')

    // Add a choice field with no label and no options -> blocked client-side.
    await user.click(within(form).getByRole('button', { name: 'Tambah field' }))
    await user.click(within(form).getByLabelText(/^Tipe/))
    await user.click(screen.getByRole('option', { name: 'Pilihan' }))
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    expect(calls.filter((c) => !c.key.startsWith('GET'))).toEqual([])
    expect(within(form).getByLabelText(/^Label/)).toHaveAttribute('aria-invalid', 'true')
    expect(within(form).getByLabelText(/^Label/)).toHaveFocus()
    expect(within(form).getByLabelText(/^Pilihan/)).toHaveAttribute('aria-invalid', 'true')
  })

  it('does not let a late save replace a category selected after closing the dialog', async () => {
    const user = userEvent.setup()
    const other: Category = { ...vehicle, id: 'cat-2', code: 'IT', name: 'Perangkat IT' }
    let releaseSave!: () => void
    routes['GET /api/v1/asset-categories'] = () => ({ status: 200, body: { items: [vehicle, other] } })
    routes['PUT /api/v1/asset-categories/cat-1'] = async () => {
      await new Promise<void>((resolve) => {
        releaseSave = resolve
      })
      return { status: 200, body: { ...vehicle, name: 'Kendaraan Dinas', version: 5 } }
    }
    renderCategories()

    await user.click(await screen.findByText('Kendaraan'))
    await user.click(screen.getByRole('button', { name: 'Ubah' }))
    const form = screen.getByRole('form', { name: 'Ubah kategori' })
    await user.clear(within(form).getByLabelText(/^Nama/))
    await user.type(within(form).getByLabelText(/^Nama/), 'Kendaraan Dinas')
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    // Close the dialog while save is in flight and pick another category.
    await user.keyboard('{Escape}')
    await user.click(screen.getByText('Perangkat IT'))
    expect(screen.getByRole('button', { name: /Perangkat IT/ })).toHaveAttribute('aria-current', 'true')

    releaseSave()
    expect(await screen.findByText('Kategori "Kendaraan Dinas" disimpan.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Perangkat IT/ })).toHaveAttribute('aria-current', 'true')
  })
})
