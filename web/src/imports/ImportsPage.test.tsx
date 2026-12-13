import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'

import type { ImportJob } from './api'
import { contentTypeOf, importErrorMessage } from './api'
import { ImportsPage } from './ImportsPage'
import { ApiError } from '@/org/api'

const renderImports = () =>
  render(
    <ToastProvider>
      <ImportsPage token="t" pollMs={5} />
    </ToastProvider>,
  )

const job = (over: Partial<ImportJob> = {}): ImportJob => ({
  id: 'imp-1',
  kind: 'VENDOR',
  status: 'VALIDATING',
  file_name: 'vendor.csv',
  format: 'CSV',
  size_bytes: 40,
  total_rows: 0,
  valid_rows: 0,
  error_rows: 0,
  applied_rows: 0,
  skip_error_rows: false,
  created_at: '2026-01-05T08:00:00Z',
  validated_at: null,
  applied_at: null,
  ...over,
})

type Handler = (body: unknown) => { status: number; body?: unknown; text?: string }

let routes: Record<string, Handler>
let calls: { key: string; body: unknown }[]
let downloads: string[]

const json = (body: unknown, status = 200) => () => ({ status, body })
const permissions = (permissions: string[], tenantWide: string[] = permissions) =>
  json({ permissions, tenant_wide: tenantWide })

beforeEach(() => {
  calls = []
  downloads = []
  routes = {
    'GET /api/v1/me/permissions': permissions(['asset.manage', 'masterdata.manage']),
    'GET /api/v1/imports': json({ items: [] }),
  }
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
      const key = `${init.method ?? 'GET'} ${input.toString()}`
      const body = typeof init.body === 'string' ? JSON.parse(init.body) : init.body
      calls.push({ key, body })
      const r = routes[key]?.(body) ?? { status: 404, body: { error: 'not_found' } }
      if (r.text !== undefined) return new Response(r.text, { status: r.status })
      return new Response(r.body === undefined ? null : JSON.stringify(r.body), { status: r.status })
    }),
  )
  URL.createObjectURL = vi.fn(() => 'blob:x')
  URL.revokeObjectURL = vi.fn()
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
    downloads.push(this.download)
  })
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

const csv = (name = 'vendor.csv') => new File(['name,roles\r\nPT A,SUPPLIER\r\n'], name, { type: 'text/csv' })

async function selectKind(user: ReturnType<typeof userEvent.setup>, label: string) {
  await user.click(await screen.findByLabelText(/^Jenis data/))
  const option = await screen.findByRole('option', { name: label })
  await waitFor(() => expect(option).not.toHaveAttribute('aria-disabled', 'true'))
  await user.click(option)
}

async function pickAndUpload(user: ReturnType<typeof userEvent.setup>, kindLabelText: string, file = csv()) {
  await selectKind(user, kindLabelText)
  await user.upload(screen.getByLabelText(/^File impor \(\.csv atau \.xlsx\)/), file)
  await user.click(screen.getByRole('button', { name: 'Unggah dan periksa' }))
}

describe('ImportsPage', () => {
  it('offers only the kinds the user may import, and stock as not available', async () => {
    const user = userEvent.setup()
    routes['GET /api/v1/me/permissions'] = permissions(['location.manage'], [])
    renderImports()
    await waitFor(() => expect(calls.some((c) => c.key === 'GET /api/v1/me/permissions')).toBe(true))
    await user.click(await screen.findByLabelText(/^Jenis data/))
    const lokasi = await screen.findByRole('option', { name: 'Lokasi' })
    expect(lokasi).not.toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByRole('option', { name: 'Aset (tanpa izin)' })).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByRole('option', { name: 'Vendor (tanpa izin)' })).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByRole('option', { name: 'Stok (menunggu modul stok)' })).toHaveAttribute('aria-disabled', 'true')
  })

  it('downloads the template of the chosen kind with the token', async () => {
    const user = userEvent.setup()
    routes['GET /api/v1/import-templates/VENDOR'] = () => ({ status: 200, text: 'name,roles\r\n' })
    renderImports()
    await screen.findByLabelText(/^Jenis data/)
    expect(screen.getByRole('button', { name: /Unduh template/ })).toBeDisabled()
    await waitFor(() => expect(calls.some((c) => c.key === 'GET /api/v1/me/permissions')).toBe(true))
    await selectKind(user, 'Vendor')
    await user.click(screen.getByRole('button', { name: /Unduh template/ }))
    await waitFor(() => expect(downloads).toEqual(['template-VENDOR.csv']))
  })

  it('uploads, shows the rows to fix, applies after skipping them, and downloads the result', async () => {
    const user = userEvent.setup()
    let polls = 0
    routes['POST /api/v1/imports'] = () => ({
      status: 201,
      body: {
        import: job({ status: 'UPLOADING' }),
        upload: { url: 'https://files.test/put', method: 'PUT', headers: { 'Content-Type': 'text/csv' } },
      },
    })
    routes['PUT https://files.test/put'] = () => ({ status: 200 })
    routes['POST /api/v1/imports/imp-1/validate'] = json(job({ status: 'VALIDATING' }), 202)
    routes['GET /api/v1/imports/imp-1'] = () => {
      polls++
      const applied = calls.some((c) => c.key === 'POST /api/v1/imports/imp-1/apply')
      if (applied) return { status: 200, body: job({ status: 'APPLIED', total_rows: 3, valid_rows: 2, error_rows: 1, applied_rows: 2 }) }
      return { status: 200, body: job({ status: 'VALIDATED', total_rows: 3, valid_rows: 2, error_rows: 1 }) }
    }
    routes['GET /api/v1/imports/imp-1/rows?status=ERROR'] = json({
      items: [{ row: 4, status: 'ERROR', errors: [{ column: 'name', code: 'name_taken', message: 'nama sudah dipakai' }] }],
      next_cursor: null,
    })
    routes['POST /api/v1/imports/imp-1/apply'] = json(job({ status: 'APPLYING', total_rows: 3, valid_rows: 2, error_rows: 1 }), 202)
    routes['GET /api/v1/imports/imp-1/result'] = () => ({ status: 200, text: 'nomor_baris,status\r\n' })

    renderImports()
    await waitFor(() => expect(calls.some((c) => c.key === 'GET /api/v1/me/permissions')).toBe(true))
    await pickAndUpload(user, 'Vendor')

    // The browser sends the file straight to storage, typed by its extension.
    const create = calls.find((c) => c.key === 'POST /api/v1/imports')
    expect(create?.body).toMatchObject({ kind: 'VENDOR', file_name: 'vendor.csv', content_type: 'text/csv' })
    expect(calls.some((c) => c.key === 'PUT https://files.test/put')).toBe(true)

    const card = await screen.findByLabelText('Hasil pemeriksaan')
    expect(await within(card).findByText('Siap diterapkan')).toBeInTheDocument()
    expect(polls).toBeGreaterThan(0)
    // Only the row number, the column and the fixed text: no cell values.
    expect(await within(card).findByText('nama sudah dipakai')).toBeInTheDocument()
    expect(within(card).getByRole('cell', { name: '4' })).toBeInTheDocument()

    // With errors, apply waits for the choice to skip them.
    const applyButton = within(card).getByRole('button', { name: 'Terapkan 2 baris' })
    expect(applyButton).toBeDisabled()
    await user.click(within(card).getByLabelText('Lewati 1 baris yang salah, terapkan sisanya'))
    await user.click(applyButton)
    expect(calls.find((c) => c.key === 'POST /api/v1/imports/imp-1/apply')?.body).toEqual({ skip_error_rows: true })

    expect(await within(card).findByText('Selesai')).toBeInTheDocument()
    await user.click(within(card).getByRole('button', { name: /Unduh hasil per baris/ }))
    await waitFor(() => expect(downloads).toContain('hasil-impor-VENDOR.csv'))
  })

  it('shows why a whole file failed', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/imports'] = json(
      { import: job({ status: 'UPLOADING' }), upload: { url: 'https://files.test/put', method: 'PUT', headers: {} } },
      201,
    )
    routes['PUT https://files.test/put'] = () => ({ status: 200 })
    routes['POST /api/v1/imports/imp-1/validate'] = json(
      job({ status: 'FAILED', failure_code: 'missing_column', failure_message: 'ada kolom wajib yang tidak ada di baris pertama' }),
      202,
    )
    renderImports()
    await waitFor(() => expect(calls.some((c) => c.key === 'GET /api/v1/me/permissions')).toBe(true))
    await pickAndUpload(user, 'Vendor')

    const card = await screen.findByLabelText('Hasil pemeriksaan')
    expect(await within(card).findByText('ada kolom wajib yang tidak ada di baris pertama')).toBeInTheDocument()
    expect(within(card).getByText('Gagal')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Terapkan/ })).not.toBeInTheDocument()
  })

  it('says so when storage refuses the file, and does not start the check', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/imports'] = json(
      { import: job({ status: 'UPLOADING' }), upload: { url: 'https://files.test/put', method: 'PUT', headers: {} } },
      201,
    )
    routes['PUT https://files.test/put'] = () => ({ status: 403 })
    renderImports()
    await waitFor(() => expect(calls.some((c) => c.key === 'GET /api/v1/me/permissions')).toBe(true))
    await pickAndUpload(user, 'Vendor')

    const alerts = await screen.findAllByRole('alert')
    expect(alerts.some((a) => a.textContent?.includes('Penyimpanan menolak file ini'))).toBe(true)
    expect(calls.some((c) => c.key.endsWith('/validate'))).toBe(false)
  })

  it('opens an earlier import from the list', async () => {
    const user = userEvent.setup()
    const earlier = job({ id: 'imp-9', status: 'APPLIED', kind: 'ASSET', file_name: 'aset.xlsx', total_rows: 5, valid_rows: 5, applied_rows: 5 })
    routes['GET /api/v1/imports'] = json({ items: [earlier] })
    routes['GET /api/v1/imports/imp-9'] = json(earlier)
    renderImports()
    await user.click(await screen.findByRole('button', { name: 'Buka impor aset.xlsx' }))
    const card = await screen.findByLabelText('Hasil pemeriksaan')
    expect(within(card).getByText('Selesai')).toBeInTheDocument()
    expect(within(card).queryByRole('button', { name: /Terapkan/ })).not.toBeInTheDocument()
  })

  it('validates entity kind and file extension/size client-side before calling the API', async () => {
    const user = userEvent.setup()
    renderImports()
    await waitFor(() => expect(calls.some((c) => c.key === 'GET /api/v1/me/permissions')).toBe(true))

    // Submitting with neither kind nor file shows inline alerts, focuses kind, and makes no POST.
    await user.click(screen.getByRole('button', { name: 'Unggah dan periksa' }))
    expect(calls.some((c) => c.key === 'POST /api/v1/imports')).toBe(false)
    const kindTrigger = screen.getByLabelText(/^Jenis data/)
    expect(kindTrigger).toHaveAttribute('aria-invalid', 'true')
    expect(kindTrigger).toHaveFocus()
    expect(screen.getByLabelText(/^File impor \(\.csv atau \.xlsx\)/)).toHaveAttribute('aria-invalid', 'true')

    // Picking kind clears kind error; picking invalid extension blocks upload.
    await selectKind(user, 'Vendor')
    expect(kindTrigger).toHaveAttribute('aria-invalid', 'false')

    const fileInput = screen.getByLabelText(/^File impor \(\.csv atau \.xlsx\)/)
    const badExt = new File(['hello'], 'notes.txt', { type: 'text/plain' })
    fireEvent.change(fileInput, { target: { files: [badExt] } })
    await user.click(screen.getByRole('button', { name: 'Unggah dan periksa' }))
    expect(calls.some((c) => c.key === 'POST /api/v1/imports')).toBe(false)
    expect(fileInput).toHaveAttribute('aria-invalid', 'true')
    expect(fileInput).toHaveFocus()
    expect(screen.getAllByRole('alert').some((a) => a.textContent?.includes('Pakai file .csv atau .xlsx.'))).toBe(true)

    // Oversized file (> 5 MiB) is rejected client-side.
    const bigFile = new File([new Uint8Array(5 * 1024 * 1024 + 1)], 'big.csv', { type: 'text/csv' })
    fireEvent.change(fileInput, { target: { files: [bigFile] } })
    expect(fileInput).toHaveAttribute('aria-invalid', 'false')
    await user.click(screen.getByRole('button', { name: 'Unggah dan periksa' }))
    expect(calls.some((c) => c.key === 'POST /api/v1/imports')).toBe(false)
    expect(fileInput).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getAllByRole('alert').some((a) => a.textContent?.includes('File terlalu besar (maksimal 5 MB).'))).toBe(true)
  })

  it('keeps polling across unchanged VALIDATING ticks and resumes via Retry after a transient error', async () => {
    const user = userEvent.setup()
    let polls = 0
    routes['POST /api/v1/imports'] = () => ({
      status: 201,
      body: {
        import: job({ status: 'UPLOADING' }),
        upload: { url: 'https://files.test/put', method: 'PUT', headers: { 'Content-Type': 'text/csv' } },
      },
    })
    routes['PUT https://files.test/put'] = () => ({ status: 200 })
    routes['POST /api/v1/imports/imp-1/validate'] = json(job({ status: 'VALIDATING', valid_rows: 0 }), 202)
    routes['GET /api/v1/imports/imp-1'] = () => {
      polls++
      if (polls <= 2) {
        return { status: 200, body: job({ status: 'VALIDATING', valid_rows: 0 }) }
      }
      if (polls === 3) {
        return { status: 500, body: { error: 'internal' } }
      }
      return { status: 200, body: job({ status: 'VALIDATED', total_rows: 2, valid_rows: 2, error_rows: 0 }) }
    }

    renderImports()
    await waitFor(() => expect(calls.some((c) => c.key === 'GET /api/v1/me/permissions')).toBe(true))
    await pickAndUpload(user, 'Vendor')

    const retryBtn = await screen.findByRole('button', { name: 'Coba lagi' })
    expect(polls).toBe(3)
    expect(screen.getAllByRole('alert').length).toBeGreaterThan(0)

    await user.click(retryBtn)

    const card = await screen.findByLabelText('Hasil pemeriksaan')
    expect(await within(card).findByText('Siap diterapkan')).toBeInTheDocument()
    expect(polls).toBe(4)
  })
})

describe('import helpers', () => {
  it('types a file by its extension, not by what the browser says', () => {
    expect(contentTypeOf({ name: 'Data.CSV' })).toBe('text/csv')
    expect(contentTypeOf({ name: 'data.xlsx' })).toContain('spreadsheetml')
    expect(contentTypeOf({ name: 'data.xls' })).toBeNull()
    expect(contentTypeOf({ name: 'data.csv.exe' })).toBeNull()
  })

  it('words the errors of the API', () => {
    expect(importErrorMessage(new ApiError(409, 'has_errors'))).toContain('baris yang salah')
    expect(importErrorMessage(new ApiError(422, 'file_invalid', { file: 'too_large' }))).toContain('5 MB')
    expect(importErrorMessage(new ApiError(422, 'validation_failed', { kind: 'not_available_yet' }))).toContain('modul stok')
    expect(importErrorMessage(new TypeError('x'))).toContain('tidak terhubung')
  })
})
