// Client for /api/v1/imports (docs/import.md). The rows of an import file may
// be personal data: the browser sends the file straight to storage and keeps
// only counts and row numbers; nothing of the file is kept in memory here.

import type { Locale } from '@/i18n'
import { ApiError, call, errorMessage } from '@/org/api'

export type ImportKind = 'ASSET' | 'LOCATION' | 'EMPLOYEE' | 'VENDOR'

export const kindLabels: Record<ImportKind, string> = {
  ASSET: 'Aset',
  LOCATION: 'Lokasi',
  EMPLOYEE: 'Pegawai',
  VENDOR: 'Vendor',
}

const kindLabelsEn: Record<ImportKind, string> = {
  ASSET: 'Assets',
  LOCATION: 'Locations',
  EMPLOYEE: 'Employees',
  VENDOR: 'Vendors',
}

export function kindLabel(kind: ImportKind, locale: Locale = 'id'): string {
  return locale === 'en' ? kindLabelsEn[kind] : kindLabels[kind]
}

/** The permission that lets someone import a kind, as the server decides it. */
export const kindPermission: Record<ImportKind, { code: string; tenantWide: boolean }> = {
  ASSET: { code: 'asset.manage', tenantWide: false },
  LOCATION: { code: 'location.manage', tenantWide: false },
  EMPLOYEE: { code: 'masterdata.manage', tenantWide: false },
  VENDOR: { code: 'masterdata.manage', tenantWide: true },
}

export type ImportStatus = 'UPLOADING' | 'VALIDATING' | 'VALIDATED' | 'APPLYING' | 'APPLIED' | 'FAILED'

export const statusLabels: Record<ImportStatus, string> = {
  UPLOADING: 'Menunggu file',
  VALIDATING: 'Memeriksa…',
  VALIDATED: 'Siap diterapkan',
  APPLYING: 'Menerapkan…',
  APPLIED: 'Selesai',
  FAILED: 'Gagal',
}

const statusLabelsEn: Record<ImportStatus, string> = {
  UPLOADING: 'Waiting for file',
  VALIDATING: 'Validating…',
  VALIDATED: 'Ready to apply',
  APPLYING: 'Applying…',
  APPLIED: 'Completed',
  FAILED: 'Failed',
}

export function statusLabel(status: ImportStatus, locale: Locale = 'id'): string {
  return locale === 'en' ? statusLabelsEn[status] : statusLabels[status]
}

export interface ImportJob {
  id: string
  kind: ImportKind
  status: ImportStatus
  file_name: string
  format: string
  size_bytes: number
  total_rows: number
  valid_rows: number
  error_rows: number
  applied_rows: number
  skip_error_rows: boolean
  failure_code?: string
  failure_message?: string
  created_at: string
  validated_at: string | null
  applied_at: string | null
}

export interface RowProblem {
  column: string
  code: string
  message: string
}

export interface ImportRow {
  row: number
  status: 'VALID' | 'ERROR' | 'APPLIED'
  errors: RowProblem[]
}

export interface RowsPage {
  items: ImportRow[]
  next_cursor: number | null
}

interface Ticket {
  import: ImportJob
  upload: { url: string; method: string; headers: Record<string, string> }
}

export const CSV_TYPE = 'text/csv'
export const XLSX_TYPE = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'

/** The browser often reports CSV as application/vnd.ms-excel: go by the extension. */
export function contentTypeOf(file: { name: string }): string | null {
  const name = file.name.toLowerCase()
  if (name.endsWith('.csv')) return CSV_TYPE
  if (name.endsWith('.xlsx')) return XLSX_TYPE
  return null
}

const base = '/api/v1/imports'
const one = (id: string) => `${base}/${encodeURIComponent(id)}`

export interface MyPermissions {
  permissions: string[]
  tenant_wide: string[]
}

/** Downloads a file with the access token (a plain link cannot send it). */
async function fetchBlob(token: string, path: string): Promise<Blob> {
  const res = await fetch(path, { headers: { Authorization: `Bearer ${token}` } })
  if (!res.ok) {
    let code = 'unknown'
    try {
      const data = (await res.json()) as { error?: unknown }
      if (typeof data.error === 'string') code = data.error
    } catch {
      // Not JSON.
    }
    throw new ApiError(res.status, code)
  }
  return res.blob()
}

export const importApi = {
  /** Only decides which kinds to offer; the server checks again at every step. */
  myPermissions: (t: string, signal?: AbortSignal) => call<MyPermissions>(t, 'GET', '/api/v1/me/permissions', undefined, signal),
  recent: (t: string, signal?: AbortSignal) => call<{ items: ImportJob[] }>(t, 'GET', base, undefined, signal).then((r) => r.items),
  get: (t: string, id: string, signal?: AbortSignal) => call<ImportJob>(t, 'GET', one(id), undefined, signal),
  /** Registers the import and sends the file straight to storage. */
  upload: async (t: string, kind: ImportKind, file: File): Promise<ImportJob> => {
    const contentType = contentTypeOf(file)
    if (!contentType) throw new ApiError(422, 'validation_failed', { file_name: 'extension_mismatch' })
    const ticket = await call<Ticket>(t, 'POST', base, { kind, file_name: file.name, content_type: contentType, size: file.size })
    const put = await fetch(ticket.upload.url, { method: ticket.upload.method, headers: ticket.upload.headers, body: file })
    if (!put.ok) throw new ApiError(put.status, 'upload_failed')
    return ticket.import
  },
  validate: (t: string, id: string) => call<ImportJob>(t, 'POST', `${one(id)}/validate`),
  apply: (t: string, id: string, skipErrorRows: boolean) =>
    call<ImportJob>(t, 'POST', `${one(id)}/apply`, { skip_error_rows: skipErrorRows }),
  rows: (t: string, id: string, status: 'ERROR' | '', cursor: number | null, signal?: AbortSignal) => {
    const p = new URLSearchParams()
    if (status) p.set('status', status)
    if (cursor !== null) p.set('cursor', String(cursor))
    const qs = p.toString()
    return call<RowsPage>(t, 'GET', `${one(id)}/rows${qs ? `?${qs}` : ''}`, undefined, signal)
  },
  template: (t: string, kind: ImportKind) => fetchBlob(t, `/api/v1/import-templates/${kind}`),
  result: (t: string, id: string) => fetchBlob(t, `${one(id)}/result`),
}

/** Hands a file to the browser's download. */
export function saveBlob(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = name
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
}

const fileProblems: Record<string, string> = {
  too_large: 'File terlalu besar (maksimal 5 MB).',
  too_many_rows: 'Baris terlalu banyak (maksimal 2000).',
  extension_mismatch: 'Pakai file .csv atau .xlsx.',
}

const fileProblemsEn: Record<string, string> = {
  too_large: 'File is too large (maximum 5 MB).',
  too_many_rows: 'Too many rows (maximum 2,000).',
  extension_mismatch: 'Use a .csv or .xlsx file.',
}

export function importErrorMessage(err: unknown, locale: Locale = 'id'): string {
  if (err instanceof ApiError) {
    if (locale === 'en') {
      switch (err.code) {
        case 'upload_failed':
          return 'Storage rejected this file. Please try uploading again.'
        case 'wrong_state':
          return 'Import status has changed. Please reload this page.'
        case 'has_errors':
          return 'There are still invalid rows. Fix the file, or choose to skip invalid rows.'
        case 'nothing_to_apply':
          return 'There are no valid rows to apply.'
        case 'busy':
          return 'Server is busy. Please try again shortly.'
        case 'file_invalid':
          return fileProblemsEn[err.fields.file ?? ''] ?? 'File could not be read. Use the template in .csv or .xlsx format.'
        case 'validation_failed':
          if (err.fields.kind === 'not_available_yet') return 'Stock import is awaiting the stock module.'
          if (err.fields.size) return 'File is empty or exceeds 5 MB.'
          if (err.fields.file_name || err.fields.content_type) return fileProblemsEn.extension_mismatch
          return 'Please review the selected file.'
      }
    } else {
      switch (err.code) {
        case 'upload_failed':
          return 'Penyimpanan menolak file ini. Coba unggah ulang.'
        case 'wrong_state':
          return 'Status impor sudah berubah. Muat ulang halaman ini.'
        case 'has_errors':
          return 'Masih ada baris yang salah. Perbaiki file, atau pilih untuk melewati baris yang salah.'
        case 'nothing_to_apply':
          return 'Tidak ada baris yang benar untuk diterapkan.'
        case 'busy':
          return 'Server sedang sibuk. Coba lagi sebentar.'
        case 'file_invalid':
          return fileProblems[err.fields.file ?? ''] ?? 'File tidak bisa dibaca. Pakai template dan format .csv atau .xlsx.'
        case 'validation_failed':
          if (err.fields.kind === 'not_available_yet') return 'Impor stok menunggu modul stok.'
          if (err.fields.size) return 'File kosong atau lebih dari 5 MB.'
          if (err.fields.file_name || err.fields.content_type) return fileProblems.extension_mismatch
          return 'Periksa kembali file yang dipilih.'
      }
    }
  }
  return errorMessage(err, locale)
}
