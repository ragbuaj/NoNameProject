import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'

import type { AssetCodeFormat, Condition, FailureCode } from './api'
import { TenantConfigPage } from './TenantConfigPage'

const renderTenantConfig = (token = 't') => render(<TenantConfigPage token={token} />, { wrapper: ToastProvider })

const defaultFormat: AssetCodeFormat = { format: '{SITE}-{KATEGORI}-{NO}', no_width: 4, version: 0, configured: false, example: 'HQ-IT-0001' }
const baik: Condition = { id: 'c-1', code: 'BAIK', name: 'Baik', severity: 0, is_active: true, version: 2 }
const ringan: Condition = { id: 'c-2', code: 'RUSAK_RINGAN', name: 'Rusak ringan', severity: 1, is_active: false, version: 1 }
const symptom: FailureCode = { id: 'f-1', kind: 'SYMPTOM', parent_id: null, code: 'G01', name: 'Mati total', is_active: true, version: 1 }
const cause: FailureCode = { id: 'f-2', kind: 'CAUSE', parent_id: 'f-1', code: 'C01', name: 'Kabel putus', is_active: true, version: 3 }

type Handler = (body: unknown) => { status: number; body?: unknown }

let routes: Record<string, Handler>
let calls: { key: string; body: unknown }[]

const ok = (body: unknown, status = 200) => () => ({ status, body })
const permissions = (codes: string[]) => ok({ tenant_wide: codes })

beforeEach(() => {
  calls = []
  routes = {
    'GET /api/v1/me/permissions': permissions(['tenant.settings.manage']),
    'GET /api/v1/asset-code-format': ok(defaultFormat),
    'POST /api/v1/asset-code-format/preview': (b) => ({
      status: 200,
      body: { code: `${(b as { site_code: string }).site_code}-IT-0001`, next: 'HQ-IT-0002' },
    }),
    'GET /api/v1/asset-conditions': ok({ items: [baik, ringan] }),
    'GET /api/v1/failure-codes': ok({ items: [symptom, cause] }),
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

describe('TenantConfigPage', () => {
  it('shows the three settings, and read-only for someone who cannot manage', async () => {
    routes['GET /api/v1/me/permissions'] = permissions([])
    renderTenantConfig()

    expect(await screen.findByText('HQ-IT-0001')).toBeInTheDocument()
    expect(await screen.findByText('Rusak ringan')).toBeInTheDocument()
    expect(await screen.findByText('Kabel putus')).toBeInTheDocument()
    expect(screen.getByText('Nonaktif')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Tambah/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Ubah/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Simpan format' })).not.toBeInTheDocument()
  })

  it('previews the format as it is typed and saves it with the version', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/asset-code-format'] = (b) => ({
      status: 200,
      body: { ...defaultFormat, ...(b as object), version: 1, configured: true, example: 'KAT-0001' },
    })
    renderTenantConfig()

    const form = await screen.findByRole('form', { name: 'Format kode aset' })
    const input = within(form).getByLabelText(/^Format/)
    await user.clear(input)
    await user.type(input, 'AST/{{NO}')
    await waitFor(() => expect(within(form).getByLabelText('Pratinjau kode')).toHaveTextContent('HQ-IT-0001'))
    expect(calls.filter((c) => c.key === 'POST /api/v1/asset-code-format/preview').at(-1)?.body).toMatchObject({ format: 'AST/{NO}', no_width: 4 })

    await user.click(within(form).getByRole('button', { name: 'Simpan format' }))
    expect(await within(form).findByText(/Format disimpan/)).toBeInTheDocument()
    expect(await screen.findByText('Format kode aset disimpan')).toBeInTheDocument()
    expect(calls.find((c) => c.key === 'PUT /api/v1/asset-code-format')?.body).toEqual({ format: 'AST/{NO}', no_width: 4, version: 0 })
  })

  it('shows the server message for a bad format and keeps the field marked', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/asset-code-format'] = ok({ error: 'validation_failed', fields: { format: 'number_required' } }, 422)
    renderTenantConfig()

    const form = await screen.findByRole('form', { name: 'Format kode aset' })
    await user.click(within(form).getByRole('button', { name: 'Simpan format' }))
    expect(await within(form).findByText(/harus memuat \{NO\}/)).toBeInTheDocument()
    expect(within(form).getByLabelText(/^Format/)).toHaveAttribute('aria-invalid', 'true')
  })

  it('adds a condition, and cannot change the code of an existing one', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/asset-conditions'] = (b) => ({ status: 201, body: { ...(b as object), id: 'c-3', version: 1 } })
    routes['PUT /api/v1/asset-conditions/c-1'] = (b) => ({ status: 200, body: { ...baik, ...(b as object), version: 3 } })
    renderTenantConfig()

    await user.click(await screen.findByRole('button', { name: 'Tambah kondisi' }))
    const form = screen.getByRole('form', { name: 'Kondisi baru' })
    await user.type(within(form).getByLabelText(/^Kode/), 'perlu_cek')
    await user.type(within(form).getByLabelText(/^Nama/), 'Perlu cek')
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))
    expect(calls.find((c) => c.key === 'POST /api/v1/asset-conditions')?.body).toEqual({
      code: 'PERLU_CEK',
      name: 'Perlu cek',
      severity: 1,
      is_active: true,
    })

    await user.click(await screen.findByRole('button', { name: 'Ubah Baik' }))
    const edit = await screen.findByRole('form', { name: 'Ubah Baik' })
    expect(within(edit).getByLabelText('Kode')).toBeDisabled()
    await user.click(within(edit).getByRole('button', { name: 'Simpan' }))
    expect(calls.find((c) => c.key === 'PUT /api/v1/asset-conditions/c-1')?.body).toEqual({
      name: 'Baik',
      severity: 0,
      is_active: true,
      version: 2,
    })
  })

  it('tells that a condition in use cannot be deleted', async () => {
    const user = userEvent.setup()
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    routes['DELETE /api/v1/asset-conditions/c-1'] = ok({ error: 'in_use' }, 409)
    renderTenantConfig()

    await user.click(await screen.findByRole('button', { name: 'Ubah Baik' }))
    const form = await screen.findByRole('form', { name: 'Ubah Baik' })
    await user.click(within(form).getByRole('button', { name: 'Hapus' }))
    expect(await within(form).findByRole('alert')).toHaveTextContent('Nonaktifkan saja')
    expect(await screen.findByText('Gagal menghapus kondisi')).toBeInTheDocument()
  })

  it('adds a cause under its symptom and sends the parent', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/failure-codes'] = (b) => ({
      status: 201,
      body: { ...(b as object), id: 'f-9', version: 1 },
    })
    renderTenantConfig()

    await user.click(await screen.findByRole('button', { name: 'Tambah penyebab untuk Mati total' }))
    const form = screen.getByRole('form', { name: 'Penyebab baru' })
    await user.type(within(form).getByLabelText(/^Kode/), 'C02')
    await user.type(within(form).getByLabelText(/^Nama/), 'Sekring putus')
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))
    expect(calls.find((c) => c.key === 'POST /api/v1/failure-codes')?.body).toEqual({
      code: 'C02',
      name: 'Sekring putus',
      is_active: true,
      kind: 'CAUSE',
      parent_id: 'f-1',
    })
  })

  it('shows a taken code under the field', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/failure-codes'] = ok({ error: 'code_taken', fields: { code: 'taken' } }, 409)
    renderTenantConfig()

    await user.click(await screen.findByRole('button', { name: 'Tambah gejala' }))
    const form = screen.getByRole('form', { name: 'Gejala baru' })
    await user.type(within(form).getByLabelText(/^Kode/), 'G01')
    await user.type(within(form).getByLabelText(/^Nama/), 'Lain')
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))
    expect(await within(form).findByText('Kode ini sudah dipakai.')).toBeInTheDocument()
  })

  it('edits a failure code without sending kind or parent', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/failure-codes/f-2'] = (b) => ({ status: 200, body: { ...cause, ...(b as object), version: 4 } })
    renderTenantConfig()

    await user.click(await screen.findByRole('button', { name: 'Ubah Kabel putus' }))
    const form = await screen.findByRole('form', { name: 'Ubah Kabel putus' })
    await user.click(within(form).getByLabelText('Aktif'))
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))
    expect(calls.find((c) => c.key === 'PUT /api/v1/failure-codes/f-2')?.body).toEqual({
      code: 'C01',
      name: 'Kabel putus',
      is_active: false,
      version: 3,
    })
  })

  it('blocks invalid format, condition, and failure code forms before calling API and focuses first invalid field', async () => {
    const user = userEvent.setup()
    renderTenantConfig()

    // Format form validation
    const formatForm = await screen.findByRole('form', { name: 'Format kode aset' })
    expect(formatForm).toHaveAttribute('novalidate')
    const formatInput = within(formatForm).getByLabelText(/^Format/)
    const widthInput = within(formatForm).getByLabelText(/^Panjang nomor \(digit\)/)
    await user.clear(formatInput)
    await user.clear(widthInput)
    await user.type(widthInput, '99')
    await user.click(within(formatForm).getByRole('button', { name: 'Simpan format' }))

    expect(calls.some((c) => c.key === 'PUT /api/v1/asset-code-format')).toBe(false)
    expect(formatInput).toHaveAttribute('aria-invalid', 'true')
    expect(formatInput).toHaveFocus()
    expect(widthInput).toHaveAttribute('aria-invalid', 'true')
    expect(within(formatForm).getByText('Format wajib diisi.')).toHaveAttribute('role', 'alert')

    await user.type(formatInput, 'AST-{{NO}')
    expect(formatInput).not.toHaveAttribute('aria-invalid', 'true')

    // Condition form validation
    await user.click(screen.getByRole('button', { name: 'Tambah kondisi' }))
    const condForm = screen.getByRole('form', { name: 'Kondisi baru' })
    expect(condForm).toHaveAttribute('novalidate')
    const condCode = within(condForm).getByLabelText(/^Kode/)
    const condName = within(condForm).getByLabelText(/^Nama/)
    await user.type(condCode, 'bad code!')
    await user.click(within(condForm).getByRole('button', { name: 'Simpan' }))

    expect(calls.some((c) => c.key === 'POST /api/v1/asset-conditions')).toBe(false)
    expect(condCode).toHaveAttribute('aria-invalid', 'true')
    expect(condCode).toHaveFocus()
    expect(condName).toHaveAttribute('aria-invalid', 'true')

    await user.clear(condCode)
    await user.type(condCode, 'OK_1')
    expect(condCode).not.toHaveAttribute('aria-invalid', 'true')

    // Failure code form validation
    await user.click(screen.getByRole('button', { name: 'Tambah gejala' }))
    const failForm = screen.getByRole('form', { name: 'Gejala baru' })
    expect(failForm).toHaveAttribute('novalidate')
    const failCode = within(failForm).getByLabelText(/^Kode/)
    const failName = within(failForm).getByLabelText(/^Nama/)
    await user.click(within(failForm).getByRole('button', { name: 'Simpan' }))

    expect(calls.some((c) => c.key === 'POST /api/v1/failure-codes')).toBe(false)
    expect(failCode).toHaveAttribute('aria-invalid', 'true')
    expect(failCode).toHaveFocus()
    expect(failName).toHaveAttribute('aria-invalid', 'true')

    await user.type(failCode, 'G99')
    expect(failCode).not.toHaveAttribute('aria-invalid', 'true')
  })
})
