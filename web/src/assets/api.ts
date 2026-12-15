// Client for /api/v1/assets. Acquisition cost is sensitive: it is absent from
// the answer when the caller may not see it, so keep it in memory only.

import { formatStatusLabel } from '@/components/ui/status'
import type { StoredValues } from '@/fields/values'
import type { Locale } from '@/i18n'
import { ApiError, call, errorMessage, fieldMessage } from '@/org/api'
import {
  formatUrgency,
  WORK_REQUEST_URGENCIES,
  type WorkRequestUrgency,
} from '@/workrequests/api'

export const statusLabels: Record<string, string> = {
  DIPESAN: 'Dipesan',
  AKTIF: 'Aktif',
  DALAM_PERBAIKAN: 'Dalam perbaikan',
  IDLE: 'Idle',
  DIPINJAM: 'Dipinjam',
  HILANG: 'Hilang',
  DIHAPUSKAN: 'Dihapuskan',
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
  siteId: string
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
  siteId: '',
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
  if (f.siteId) p.set('site_id', f.siteId)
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
  list: (t: string, f: AssetFilter, offset: number, signal?: AbortSignal, limit = PAGE_SIZE) => {
    const p = queryOf(f)
    p.set('limit', String(limit))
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

const fieldTextsEn: Record<string, Record<string, string>> = {
  location_id: {
    inactive: 'This location is inactive.',
    not_found: 'Location not found.',
    site_locked: 'Assets with a parent or components cannot move sites. Detach them first.',
  },
  department_id: { inactive: 'This department is inactive.', not_found: 'Department not found.' },
  category_id: { inactive: 'This category is inactive.', not_found: 'Category not found.' },
  custodian_employee_id: { inactive: 'This employee is inactive.', not_found: 'Employee not found.' },
  supplier_vendor_id: {
    inactive: 'This vendor is inactive.',
    not_found: 'Vendor not found.',
    wrong_role: 'This vendor is not a supplier.',
  },
  service_vendor_id: {
    inactive: 'This vendor is inactive.',
    not_found: 'Vendor not found.',
    wrong_role: 'This vendor is not a service provider.',
  },
  condition_id: { inactive: 'This condition is inactive.', not_found: 'Condition not found.' },
  parent_asset_id: {
    cycle: 'An asset cannot be installed under itself or its components.',
    too_deep: 'Component hierarchy can be at most 8 levels deep.',
    different_site: 'Parent must be at the same site.',
    not_found: 'Parent asset not found.',
    written_off: 'A disposed asset cannot be a parent.',
  },
  status: { not_allowed: 'This status is managed by another workflow, not via this form.', invalid: 'Invalid status.' },
  acquisition_cost: {
    invalid_format: 'Numbers only, up to two decimals. Example: 1500000 or 1500000.50',
    not_allowed: 'You do not have permission to change the acquisition cost.',
  },
  acquired_at: { invalid_format: 'Use year-month-day format, e.g. 2026-03-15.' },
  name: { too_long: 'Maximum 200 characters.', invalid_characters: 'Contains disallowed characters.' },
}

const genericFieldTextsEn: Record<string, string> = {
  required: 'Required.',
  too_short: 'Too short.',
  too_long: 'Too long.',
  invalid: 'Invalid value.',
  invalid_format: 'Invalid format.',
}

/** Text for a field error where the default (about codes) does not fit. */
export function assetFieldMessage(field: string, code: string | undefined, locale: Locale = 'id'): string | undefined {
  if (!code) return undefined
  if (locale === 'en') {
    return fieldTextsEn[field]?.[code] ?? genericFieldTextsEn[code] ?? fieldMessage(code, 'en')
  }
  return fieldTexts[field]?.[code] ?? fieldMessage(code)
}

export function assetErrorMessage(err: unknown, locale: Locale = 'id'): string {
  if (err instanceof ApiError) {
    if (locale === 'en') {
      if (err.code === 'validation_failed') return 'Please review the highlighted fields.'
      if (err.code === 'locked') return 'Disposed assets cannot be modified.'
      if (err.code === 'code_taken') return 'Asset code conflict. Please try saving again.'
      if (err.code === 'already_installed') return 'This asset is already installed on another parent. Detach it first.'
      if (err.code === 'not_installed') return 'This asset is not currently installed.'
      if (err.code === 'busy') return 'Asset is currently being used by another process. Please try again shortly.'
    } else {
      if (err.code === 'validation_failed') return 'Periksa kembali isian yang ditandai.'
      if (err.code === 'locked') return 'Aset yang sudah dihapuskan tidak bisa diubah.'
      if (err.code === 'code_taken') return 'Kode aset bentrok. Coba simpan lagi.'
      if (err.code === 'already_installed') return 'Aset ini sudah terpasang di induk lain. Lepas dulu.'
      if (err.code === 'not_installed') return 'Aset ini tidak sedang terpasang.'
      if (err.code === 'busy') return 'Aset sedang dipakai proses lain. Coba lagi sebentar.'
    }
  }
  return errorMessage(err, locale)
}

export const eventLabels: Record<string, string> = {
  CREATED: 'Dibuat',
  UPDATED: 'Diubah',
  MOVED: 'Dipindah lokasi',
  INSTALLED: 'Dipasang sebagai komponen',
  REMOVED: 'Dilepas dari induk',
  CONDITION_CHANGED: 'Kondisi berubah',
  STATUS_CHANGED: 'Status berubah',
  CUSTODIAN_CHANGED: 'Penanggung jawab berubah',
  ATTACHMENT_ADDED: 'Lampiran ditambahkan',
  ATTACHMENT_REMOVED: 'Lampiran dihapus',
  METER_ADDED: 'Meter ditambahkan',
  METER_RESET: 'Meter direset',
  DAMAGE_REPORTED: 'Kerusakan dilaporkan',
}

const eventLabelsEn: Record<string, string> = {
  CREATED: 'Created',
  UPDATED: 'Updated',
  MOVED: 'Location moved',
  INSTALLED: 'Installed as component',
  REMOVED: 'Detached from parent',
  CONDITION_CHANGED: 'Condition changed',
  STATUS_CHANGED: 'Status changed',
  CUSTODIAN_CHANGED: 'Custodian changed',
  ATTACHMENT_ADDED: 'Attachment added',
  ATTACHMENT_REMOVED: 'Attachment removed',
  METER_ADDED: 'Meter added',
  METER_RESET: 'Meter reset',
  DAMAGE_REPORTED: 'Damage reported',
}

function formatUnknownEventType(type: string): string {
  const spaced = type.replace(/[_-]+/g, ' ').trim().toLowerCase()
  return spaced ? spaced.charAt(0).toUpperCase() + spaced.slice(1) : type
}

export function eventLabel(type: string, locale: Locale = 'id'): string {
  const known = locale === 'en' ? eventLabelsEn[type] : eventLabels[type]
  return known ?? formatUnknownEventType(type)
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

const fieldLabelsEn: Record<string, string> = {
  name: 'name',
  department_id: 'department',
  supplier_vendor_id: 'supplier',
  service_vendor_id: 'service vendor',
  is_tool: 'work tool',
  acquired_at: 'acquisition date',
  custom_fields: 'custom fields',
}

const str = (v: unknown): string | null => (typeof v === 'string' && v !== '' ? v : null)

/**
 * One line of detail for a history entry, from its payload (ids and codes
 * only; the server never puts the cost or personal data there). Null when
 * the payload says nothing worth showing.
 */
export function eventDetail(e: AssetEvent, locale: Locale = 'id'): string | null {
  const d = e.data ?? {}
  switch (e.type) {
    case 'CREATED': {
      const code = str(d.asset_code)
      return code && (locale === 'en' ? `Code ${code}` : `Kode ${code}`)
    }
    case 'INSTALLED':
    case 'REMOVED': {
      if (d.role === 'parent') {
        const part = str(d.component_code)
        if (!part) return null
        if (locale === 'en') {
          const verb = e.type === 'INSTALLED' ? 'installed on' : 'detached from'
          return `Component ${part} ${verb} this asset`
        }
        const verb = e.type === 'INSTALLED' ? 'dipasang di' : 'dilepas dari'
        return `Komponen ${part} ${verb} aset ini`
      }
      const parent = str(d.parent_code)
      return parent && (locale === 'en' ? `Parent ${parent}` : `Induk ${parent}`)
    }
    case 'METER_ADDED':
    case 'METER_RESET': {
      const name = str(d.name)
      return name && `Meter ${name}`
    }
    case 'STATUS_CHANGED': {
      const from = str(d.from)
      const to = str(d.to)
      if (!from || !to) return null
      const fromLabel = locale === 'en' ? formatStatusLabel(from, 'en') : (statusLabels[from] ?? from)
      const toLabel = locale === 'en' ? formatStatusLabel(to, 'en') : (statusLabels[to] ?? to)
      return `${fromLabel} → ${toLabel}`
    }
    case 'UPDATED': {
      const fields = Array.isArray(d.fields) ? d.fields.filter((f): f is string => typeof f === 'string') : []
      if (fields.length === 0) return null
      const labels = locale === 'en' ? fieldLabelsEn : fieldLabels
      const prefix = locale === 'en' ? 'Updated: ' : 'Yang diubah: '
      return `${prefix}${fields.map((f) => labels[f] ?? f).join(', ')}`
    }
    case 'DAMAGE_REPORTED': {
      const requestNo = str(d.request_no)
      const title = str(d.title)
      const rawUrgency = str(d.urgency)
      const urgency =
        rawUrgency && (WORK_REQUEST_URGENCIES as readonly string[]).includes(rawUrgency)
          ? formatUrgency(rawUrgency as WorkRequestUrgency, locale)
          : rawUrgency
      const parts = [requestNo, title, urgency].filter((part): part is string => Boolean(part))
      return parts.length > 0 ? parts.join(' · ') : null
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

const attachmentErrorTextsEn: Record<string, string> = {
  too_many_attachments: 'This asset has reached the maximum of 50 attachments.',
  upload_failed: 'Storage rejected this file.',
}

export function attachmentErrorText(code: string, locale: Locale = 'id'): string | undefined {
  return locale === 'en' ? attachmentErrorTextsEn[code] : attachmentErrorTexts[code]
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

/** "1250.50" formatted by locale ("1.250,5" in ID, "1,250.5" in EN); never parsed as a float. */
export function formatMeterValue(value: string, locale: Locale = 'id'): string {
  const [whole, fraction] = value.split('.')
  const thousandSep = locale === 'en' ? ',' : '.'
  const decimalSep = locale === 'en' ? '.' : ','
  const grouped = whole.replace(/\B(?=(\d{3})+(?!\d))/g, thousandSep)
  const frac = (fraction ?? '').replace(/0+$/, '')
  return frac ? `${grouped}${decimalSep}${frac}` : grouped
}

export const meterErrorTexts: Record<string, string> = {
  too_many_meters: 'Aset ini sudah punya 10 meter, batas maksimal.',
  meter_name_taken: 'Nama meter ini sudah dipakai di aset ini.',
  meter_changed: 'Meter baru saja berubah. Muat ulang lalu coba lagi.',
}

const meterErrorTextsEn: Record<string, string> = {
  too_many_meters: 'This asset already has the maximum of 10 meters.',
  meter_name_taken: 'This meter name is already used on this asset.',
  meter_changed: 'This meter was just updated. Refresh and try again.',
}

export function meterErrorText(code: string, locale: Locale = 'id'): string | undefined {
  return locale === 'en' ? meterErrorTextsEn[code] : meterErrorTexts[code]
}

/** What a rejected meter form field means, in words. */
export function meterFieldMessage(field: string, code: string | undefined, locale: Locale = 'id'): string | undefined {
  if (!code) return undefined
  if (locale === 'en') {
    if (code === 'backwards') return 'Value is lower than the last reading. If the meter was replaced or rolled over, use Reset.'
    if (code === 'no_baseline') return 'This meter has no readings yet, so there is nothing to reset.'
    if (field === 'read_at') return 'Invalid reading timestamp.'
    if (code === 'required') return 'Required.'
    if (code === 'too_short') return 'Too short.'
    if (code === 'too_long') return 'Too long.'
    if (field === 'value' || field === 'initial_value') return 'Enter a non-negative number with up to 2 decimals (e.g. 1250.5).'
    return 'Invalid value.'
  }
  if (code === 'backwards') return 'Nilai lebih kecil dari pembacaan terakhir. Kalau meternya diganti atau kembali ke nol, pakai Reset.'
  if (code === 'no_baseline') return 'Meter belum punya pembacaan, belum ada yang bisa direset.'
  if (field === 'read_at') return 'Waktu pembacaan tidak valid.'
  if (code === 'required') return 'Wajib diisi.'
  if (code === 'too_short') return 'Terlalu pendek.'
  if (code === 'too_long') return 'Terlalu panjang.'
  if (field === 'value' || field === 'initial_value') return 'Isi angka tanpa tanda minus, maksimal 2 desimal (contoh 1250.5).'
  return 'Isian tidak valid.'
}
