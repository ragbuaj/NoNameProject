// Client for /api/v1/assets. Acquisition cost is sensitive: it is absent from
// the answer when the caller may not see it, so keep it in memory only.

import type { StatusTone } from '@/components/StatusPill'
import type { StoredValues } from '@/fields/values'
import { ApiError, call, errorMessage, fieldMessage } from '@/org/api'

export const statusLabels: Record<string, string> = {
  DIPESAN: 'Dipesan',
  AKTIF: 'Aktif',
  DALAM_PERBAIKAN: 'Dalam perbaikan',
  IDLE: 'Idle',
  DIPINJAM: 'Dipinjam',
  HILANG: 'Hilang',
  DIHAPUSKAN: 'Dihapuskan',
}

export function assetStatusTone(status: string): StatusTone {
  switch (status) {
    case 'AKTIF':
      return 'success'
    case 'DALAM_PERBAIKAN':
      return 'warning'
    case 'DIPINJAM':
    case 'DIPESAN':
      return 'info'
    case 'HILANG':
    case 'DIHAPUSKAN':
      return 'danger'
    default:
      return 'neutral'
  }
}

export function assetConditionTone(name: string | undefined): StatusTone {
  if (!name) return 'neutral'
  const lower = name.toLowerCase()
  if (lower.includes('berat') || lower.includes('buruk') || lower.includes('kritis')) return 'danger'
  if (lower.includes('ringan') || lower.includes('rusak') || lower.includes('sedang') || lower.includes('perlu')) return 'warning'
  if (lower.includes('baik') || lower.includes('normal') || lower.includes('prima')) return 'success'
  return 'neutral'
}

export function eventTone(type: string): StatusTone {
  switch (type) {
    case 'CREATED':
    case 'INSTALLED':
    case 'ATTACHMENT_ADDED':
    case 'METER_ADDED':
      return 'success'
    case 'STATUS_CHANGED':
    case 'CONDITION_CHANGED':
    case 'METER_RESET':
      return 'warning'
    case 'REMOVED':
    case 'ATTACHMENT_REMOVED':
      return 'danger'
    case 'MOVED':
    case 'CUSTODIAN_CHANGED':
    case 'UPDATED':
      return 'info'
    default:
      return 'neutral'
  }
}

/** The statuses a person sets by hand; the others belong to their own flows. */
export const manualStatuses = ['DIPESAN', 'AKTIF', 'IDLE'] as const

export interface Ref {
  id: string
  code?: string
  name: string
}

export interface Asset {
  id: string
  asset_code: string
  name: string
  category: Ref
  parent?: Ref
  company_id: string
  site: Ref
  location: Ref
  department: Ref
  custodian?: Ref
  supplier?: Ref
  service_vendor?: Ref
  status: string
  condition?: Ref
  is_tool: boolean
  /** Absent when the caller may not see it. */
  acquisition_cost?: string | null
  acquired_at: string | null
  custom_fields: StoredValues
  version: number
  component_count: number
  created_at: string
  updated_at: string
}

export interface AssetInput {
  name: string
  category_id?: string
  location_id: string
  department_id: string
  custodian_employee_id: string | null
  supplier_vendor_id: string | null
  service_vendor_id: string | null
  condition_id: string | null
  status: string
  is_tool: boolean
  /** Left out: kept (callers who may not see it). null: cleared. */
  acquisition_cost?: string | null
  acquired_at: string | null
  custom_fields: StoredValues
}

export interface AssetFilter {
  q: string
  status: string
  categoryId: string
  conditionId: string
  siteId: string
  locationId: string
  isTool: '' | 'true' | 'false'
  /** '' : every asset; 'true' : top-level only. */
  roots: '' | 'true'
  parentId: string
  sort: string
  order: 'asc' | 'desc'
}

export const emptyFilter: AssetFilter = {
  q: '',
  status: '',
  categoryId: '',
  conditionId: '',
  siteId: '',
  locationId: '',
  isTool: '',
  roots: '',
  parentId: '',
  sort: 'name',
  order: 'asc',
}

export interface AssetPage {
  items: Asset[]
  total: number
  limit: number
  offset: number
}

export interface AssetEvent {
  id: string
  type: string
  actor_user_id: string
  occurred_at: string
  data: Record<string, unknown> | null
}

export const PAGE_SIZE = 25

const base = '/api/v1/assets'
const one = (id: string) => `${base}/${encodeURIComponent(id)}`

function queryOf(f: AssetFilter): URLSearchParams {
  const p = new URLSearchParams()
  if (f.q.trim()) p.set('q', f.q.trim())
  if (f.status) p.set('status', f.status)
  if (f.categoryId) p.set('category_id', f.categoryId)
  if (f.conditionId) p.set('condition_id', f.conditionId)
  if (f.siteId) p.set('site_id', f.siteId)
  if (f.locationId) p.set('location_id', f.locationId)
  if (f.isTool) p.set('is_tool', f.isTool)
  if (f.roots) p.set('roots', f.roots)
  if (f.parentId) p.set('parent_id', f.parentId)
  if (f.sort) p.set('sort', f.sort)
  if (f.order === 'desc') p.set('order', 'desc')
  return p
}

export const assetApi = {
  /** Permissions held in any scope: it only decides what buttons to show. */
  myPermissions: (t: string, signal?: AbortSignal) =>
    call<{ permissions: string[] }>(t, 'GET', '/api/v1/me/permissions', undefined, signal).then((r) => r.permissions),
  list: (t: string, f: AssetFilter, offset: number, signal?: AbortSignal) => {
    const p = queryOf(f)
    p.set('limit', String(PAGE_SIZE))
    if (offset > 0) p.set('offset', String(offset))
    return call<AssetPage>(t, 'GET', `${base}?${p.toString()}`, undefined, signal)
  },
  get: (t: string, id: string, signal?: AbortSignal) => call<Asset>(t, 'GET', one(id), undefined, signal),
  create: (t: string, input: AssetInput) => call<Asset>(t, 'POST', base, input),
  update: (t: string, a: Asset, input: AssetInput) => call<Asset>(t, 'PUT', one(a.id), { ...input, version: a.version }),
  events: (t: string, id: string, cursor: string | null, signal?: AbortSignal) =>
    call<{ items: AssetEvent[]; next_cursor: string | null }>(
      t,
      'GET',
      `${one(id)}/events${cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''}`,
      undefined,
      signal,
    ),
  install: (t: string, a: Asset, parentId: string) =>
    call<Asset>(t, 'POST', `${one(a.id)}/install`, { parent_asset_id: parentId, version: a.version }),
  remove: (t: string, a: Asset, status: string) =>
    call<Asset>(t, 'POST', `${one(a.id)}/remove`, { status, version: a.version }),
  /** The CSV of the filter as a Blob, and whether the server cut it short. */
  exportCsv: async (t: string, f: AssetFilter): Promise<{ blob: Blob; truncated: boolean }> => {
    const res = await fetch(`${base}/export?${queryOf(f).toString()}`, { headers: { Authorization: `Bearer ${t}` } })
    if (!res.ok) {
      let code = 'unknown'
      try {
        const body = (await res.json()) as { error?: unknown }
        if (typeof body.error === 'string') code = body.error
      } catch {
        // Not JSON; the status is all there is.
      }
      throw new ApiError(res.status, code)
    }
    return { blob: await res.blob(), truncated: res.headers.get('X-Export-Truncated') === 'true' }
  },
}

const fieldTexts: Record<string, Record<string, string>> = {
  location_id: {
    inactive: 'Lokasi ini sudah nonaktif.',
    not_found: 'Lokasi tidak ditemukan.',
    site_locked: 'Aset yang punya induk atau komponen tidak bisa pindah site. Lepas dulu.',
  },
  department_id: { inactive: 'Departemen ini sudah nonaktif.', not_found: 'Departemen tidak ditemukan.' },
  category_id: { inactive: 'Kategori ini sudah nonaktif.', not_found: 'Kategori tidak ditemukan.' },
  custodian_employee_id: { inactive: 'Pegawai ini sudah nonaktif.', not_found: 'Pegawai tidak ditemukan.' },
  supplier_vendor_id: {
    inactive: 'Vendor ini sudah nonaktif.',
    not_found: 'Vendor tidak ditemukan.',
    wrong_role: 'Vendor ini bukan supplier.',
  },
  service_vendor_id: {
    inactive: 'Vendor ini sudah nonaktif.',
    not_found: 'Vendor tidak ditemukan.',
    wrong_role: 'Vendor ini bukan penyedia jasa.',
  },
  condition_id: { inactive: 'Kondisi ini sudah nonaktif.', not_found: 'Kondisi tidak ditemukan.' },
  parent_asset_id: {
    cycle: 'Aset tidak bisa dipasang di bawah dirinya sendiri atau komponennya.',
    too_deep: 'Pohon komponen maksimal 8 tingkat.',
    different_site: 'Induk harus berada di site yang sama.',
    not_found: 'Aset induk tidak ditemukan.',
    written_off: 'Aset yang sudah dihapuskan tidak bisa jadi induk.',
  },
  status: { not_allowed: 'Status ini diatur oleh proses lain, bukan lewat form.', invalid: 'Status tidak valid.' },
  acquisition_cost: {
    invalid_format: 'Angka saja, maksimal dua desimal. Contoh: 1500000 atau 1500000.50',
    not_allowed: 'Anda tidak berhak mengubah nilai perolehan.',
  },
  acquired_at: { invalid_format: 'Pakai format tahun-bulan-tanggal, misalnya 2026-03-15.' },
  name: { too_long: 'Maksimal 200 karakter.', invalid_characters: 'Mengandung karakter yang tidak diizinkan.' },
}

/** Text for a field error where the default (about codes) does not fit. */
export function assetFieldMessage(field: string, code: string | undefined): string | undefined {
  if (!code) return undefined
  return fieldTexts[field]?.[code] ?? fieldMessage(code)
}

export function assetErrorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === 'validation_failed') return 'Periksa kembali isian yang ditandai.'
    if (err.code === 'locked') return 'Aset yang sudah dihapuskan tidak bisa diubah.'
    if (err.code === 'code_taken') return 'Kode aset bentrok. Coba simpan lagi.'
    if (err.code === 'already_installed') return 'Aset ini sudah terpasang di induk lain. Lepas dulu.'
    if (err.code === 'not_installed') return 'Aset ini tidak sedang terpasang.'
    if (err.code === 'busy') return 'Aset sedang dipakai proses lain. Coba lagi sebentar.'
  }
  return errorMessage(err)
}

export const eventLabels: Record<string, string> = {
  CREATED: 'Dibuat',
  UPDATED: 'Diubah',
  MOVED: 'Dipindah lokasi',
  INSTALLED: 'Dipasang sebagai komponen',
  REMOVED: 'Dilepas dari induk',
  CONDITION_CHANGED: 'Kondisi berubah',
  STATUS_CHANGED: 'Status berubah',
  CUSTODIAN_CHANGED: 'Custodian berubah',
  ATTACHMENT_ADDED: 'Lampiran ditambahkan',
  ATTACHMENT_REMOVED: 'Lampiran dihapus',
  METER_ADDED: 'Meter ditambahkan',
  METER_RESET: 'Meter direset',
}

const fieldLabels: Record<string, string> = {
  name: 'nama',
  department_id: 'departemen',
  supplier_vendor_id: 'pemasok',
  service_vendor_id: 'vendor servis',
  is_tool: 'alat kerja',
  acquired_at: 'tanggal perolehan',
  custom_fields: 'field kustom',
}

const str = (v: unknown): string | null => (typeof v === 'string' && v !== '' ? v : null)

/**
 * One line of detail for a history entry, from its payload (ids and codes
 * only; the server never puts the cost or personal data there). Null when
 * the payload says nothing worth showing.
 */
export function eventDetail(e: AssetEvent): string | null {
  const d = e.data ?? {}
  switch (e.type) {
    case 'CREATED': {
      const code = str(d.asset_code)
      return code && `Kode ${code}`
    }
    case 'INSTALLED':
    case 'REMOVED': {
      const verb = e.type === 'INSTALLED' ? 'dipasang di' : 'dilepas dari'
      if (d.role === 'parent') {
        const part = str(d.component_code)
        return part && `Komponen ${part} ${verb} aset ini`
      }
      const parent = str(d.parent_code)
      return parent && `Induk ${parent}`
    }
    case 'METER_ADDED':
    case 'METER_RESET': {
      const name = str(d.name)
      return name && `Meter ${name}`
    }
    case 'STATUS_CHANGED': {
      const from = str(d.from)
      const to = str(d.to)
      return from && to && `${statusLabels[from] ?? from} → ${statusLabels[to] ?? to}`
    }
    case 'UPDATED': {
      const fields = Array.isArray(d.fields) ? d.fields.filter((f): f is string => typeof f === 'string') : []
      return fields.length > 0 ? `Yang diubah: ${fields.map((f) => fieldLabels[f] ?? f).join(', ')}` : null
    }
    default:
      return null
  }
}

/** Rupiah with thousands separators; the cost stays a string until shown. */
export function formatCost(cost: string): string {
  const [whole, fraction] = cost.split('.')
  const grouped = whole.replace(/\B(?=(\d{3})+(?!\d))/g, '.')
  return `Rp ${grouped}${fraction && fraction !== '00' ? `,${fraction}` : ''}`
}

/** Pulls an optional serial number from custom_fields without inventing data. */
export function serialOf(asset: Asset): string | null {
  for (const [key, val] of Object.entries(asset.custom_fields)) {
    const k = key.toLowerCase()
    if ((k === 'serial_number' || k === 'nomor_seri' || k === 'no_seri' || k === 'sn') && val !== null && val !== undefined) {
      const text = String(val).trim()
      if (text) return text
    }
  }
  return null
}

/** A saved CSV: the browser needs an anchor to start the download. */
export function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.append(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
}

export interface Attachment {
  id: string
  kind: 'PHOTO' | 'DOCUMENT'
  file_name: string
  content_type: string
  size: number
  status: string
  created_at: string
}

interface UploadTicket {
  attachment: Attachment
  upload: { url: string; method: string; headers: Record<string, string> }
}

async function htmlOrThrow(res: Response): Promise<Blob> {
  if (res.ok) return res.blob()
  let code = 'unknown'
  try {
    const body = (await res.json()) as { error?: unknown }
    if (typeof body.error === 'string') code = body.error
  } catch {
    // Not JSON; the status is all there is.
  }
  throw new ApiError(res.status, code)
}

/** Files and QR labels of assets (docs/lampiran-label.md). */
export const attachmentApi = {
  list: (t: string, id: string, signal?: AbortSignal) =>
    call<{ items: Attachment[] }>(t, 'GET', `${base}/${encodeURIComponent(id)}/attachments`, undefined, signal).then((r) => r.items),
  /** Asks for an upload URL, sends the file straight to storage, then has the server check it. */
  upload: async (t: string, id: string, file: File): Promise<Attachment> => {
    const path = `${base}/${encodeURIComponent(id)}/attachments`
    const ticket = await call<UploadTicket>(t, 'POST', path, { file_name: file.name, content_type: file.type, size: file.size })
    const put = await fetch(ticket.upload.url, { method: ticket.upload.method, headers: ticket.upload.headers, body: file })
    if (!put.ok) {
      // Storage refused the file: drop the pending record.
      await call(t, 'DELETE', `${path}/${ticket.attachment.id}`).catch(() => undefined)
      throw new ApiError(put.status, 'upload_failed')
    }
    return call<Attachment>(t, 'POST', `${path}/${ticket.attachment.id}/complete`)
  },
  downloadUrl: (t: string, id: string, attachmentId: string) =>
    call<{ url: string }>(t, 'GET', `${base}/${encodeURIComponent(id)}/attachments/${attachmentId}/download`).then((r) => r.url),
  remove: (t: string, id: string, attachmentId: string) =>
    call<void>(t, 'DELETE', `${base}/${encodeURIComponent(id)}/attachments/${attachmentId}`),
  /** The printable label sheet of one asset (ids of one) or many (up to 100). */
  labels: async (t: string, ids: string[]): Promise<Blob> => {
    const res =
      ids.length === 1
        ? await fetch(`${base}/${encodeURIComponent(ids[0])}/label`, { headers: { Authorization: `Bearer ${t}` } })
        : await fetch(`${base}/labels`, {
            method: 'POST',
            headers: { Authorization: `Bearer ${t}`, 'Content-Type': 'application/json' },
            body: JSON.stringify({ ids }),
          })
    return htmlOrThrow(res)
  },
}

/** Opens a label sheet in a new tab so it can be printed. */
export function openLabelSheet(sheet: Blob) {
  const url = URL.createObjectURL(new Blob([sheet], { type: 'text/html' }))
  window.open(url, '_blank', 'noopener')
  setTimeout(() => URL.revokeObjectURL(url), 60_000)
}

export const attachmentErrorTexts: Record<string, string> = {
  too_many_attachments: 'Lampiran aset ini sudah penuh (maksimal 50).',
  upload_failed: 'Penyimpanan menolak file ini.',
}

/** One entry of a meter's log. Values are decimal strings, never numbers. */
export interface MeterReading {
  id: string
  seq: number
  kind: 'READING' | 'RESET'
  value: string
  delta: string
  read_at: string
  reason?: string
  recorded_at: string
}

export interface Meter {
  id: string
  name: string
  unit: string
  created_at: string
  latest: MeterReading | null
}

export interface MeterReadingPage {
  items: MeterReading[]
  next_cursor: number | null
}

/** Meters of assets and their append-only readings (docs/meter.md). */
export const meterApi = {
  list: (t: string, id: string, signal?: AbortSignal) =>
    call<{ items: Meter[] }>(t, 'GET', `${one(id)}/meters`, undefined, signal).then((r) => r.items),
  create: (t: string, id: string, input: { name: string; unit: string; initial_value?: string }) =>
    call<Meter>(t, 'POST', `${one(id)}/meters`, input),
  readings: (t: string, id: string, meterId: string, cursor: number | null, signal?: AbortSignal) =>
    call<MeterReadingPage>(
      t,
      'GET',
      `${one(id)}/meters/${encodeURIComponent(meterId)}/readings${cursor ? `?cursor=${cursor}` : ''}`,
      undefined,
      signal,
    ),
  record: (t: string, id: string, meterId: string, value: string) =>
    call<MeterReading>(t, 'POST', `${one(id)}/meters/${encodeURIComponent(meterId)}/readings`, { value }),
  reset: (t: string, id: string, meterId: string, value: string, reason: string) =>
    call<MeterReading>(t, 'POST', `${one(id)}/meters/${encodeURIComponent(meterId)}/reset`, { value, reason }),
}

/** A meter value as the user typed it: plain decimal, at most 2 decimals. */
export const meterValuePattern = /^[0-9]{1,12}(\.[0-9]{1,2})?$/

/** "1250.50" shown the Indonesian way ("1.250,5"); the string is never parsed as a float. */
export function formatMeterValue(value: string): string {
  const [whole, fraction] = value.split('.')
  const grouped = whole.replace(/\B(?=(\d{3})+(?!\d))/g, '.')
  const frac = (fraction ?? '').replace(/0+$/, '')
  return frac ? `${grouped},${frac}` : grouped
}

export const meterErrorTexts: Record<string, string> = {
  too_many_meters: 'Aset ini sudah punya 10 meter, batas maksimal.',
  meter_name_taken: 'Nama meter ini sudah dipakai di aset ini.',
  meter_changed: 'Meter baru saja berubah. Muat ulang lalu coba lagi.',
}

/** What a rejected meter form field means, in words. */
export function meterFieldMessage(field: string, code: string | undefined): string | undefined {
  if (!code) return undefined
  if (code === 'backwards') return 'Nilai lebih kecil dari pembacaan terakhir. Kalau meternya diganti atau kembali ke nol, pakai Reset.'
  if (code === 'no_baseline') return 'Meter belum punya pembacaan, belum ada yang bisa direset.'
  if (field === 'read_at') return 'Waktu pembacaan tidak valid.'
  if (code === 'required') return 'Wajib diisi.'
  if (code === 'too_short') return 'Terlalu pendek.'
  if (code === 'too_long') return 'Terlalu panjang.'
  if (field === 'value' || field === 'initial_value') return 'Isi angka tanpa tanda minus, maksimal 2 desimal (contoh 1250.5).'
  return 'Isian tidak valid.'
}
