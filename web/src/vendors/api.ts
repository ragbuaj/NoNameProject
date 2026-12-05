// Client for /api/v1/vendors. Contact details and tax ids may be personal
// data: keep them in memory only (no localStorage, no logging).

import { ApiError, call, errorMessage, fieldMessage } from '@/org/api'

export type VendorRole = 'SUPPLIER' | 'SERVICE'

export const roleLabels: Record<VendorRole, string> = { SUPPLIER: 'Supplier', SERVICE: 'Penyedia jasa' }

export interface VendorContact {
  name: string
  phone: string
  email: string
}

export interface Vendor {
  id: string
  name: string
  roles: VendorRole[]
  /** Absent when the caller may not see it. */
  tax_id?: string
  contact?: VendorContact
  is_active: boolean
  version: number
}

export interface VendorInput {
  name: string
  roles: VendorRole[]
  tax_id: string
  contact: VendorContact
  is_active: boolean
}

export interface VendorFilter {
  role: '' | VendorRole
  active: '' | 'true' | 'false'
  query: string
}

export interface VendorPage {
  items: Vendor[]
  next_cursor: string | null
}

const base = '/api/v1/vendors'
const one = (id: string) => `${base}/${encodeURIComponent(id)}`

export const vendorApi = {
  list: (t: string, f: VendorFilter, cursor: string | null, signal?: AbortSignal) => {
    const params = new URLSearchParams()
    if (f.role) params.set('role', f.role)
    if (f.active) params.set('active', f.active)
    if (f.query.trim()) params.set('q', f.query.trim())
    if (cursor) params.set('cursor', cursor)
    const qs = params.toString()
    return call<VendorPage>(t, 'GET', `${base}${qs ? `?${qs}` : ''}`, undefined, signal)
  },
  get: (t: string, id: string) => call<Vendor>(t, 'GET', one(id)),
  create: (t: string, input: VendorInput) => call<Vendor>(t, 'POST', base, input),
  update: (t: string, v: Vendor, input: VendorInput) => call<Vendor>(t, 'PUT', one(v.id), { ...input, version: v.version }),
  delete: (t: string, v: Vendor) => call<void>(t, 'DELETE', one(v.id)),
}

/** Text for a field error where the default (about codes) does not fit. */
export function vendorFieldMessage(field: string, code: string | undefined): string | undefined {
  if (!code) return undefined
  if (field === 'name' && code === 'taken') return 'Nama ini sudah dipakai vendor lain.'
  if (field === 'roles' && code === 'required') return 'Pilih minimal satu peran.'
  if (code === 'invalid_format') {
    if (field === 'tax_id') return 'Hanya huruf, angka, spasi, titik, minus, dan garis miring (maks. 40).'
    if (field === 'contact_phone') return 'Hanya angka, spasi, + ( ) . dan minus (maks. 30).'
    if (field === 'contact_email') return 'Alamat email tidak valid.'
  }
  if (field === 'contact_name' && code === 'too_long') return 'Maksimal 100 karakter.'
  return fieldMessage(code)
}

export function vendorErrorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === 'name_taken') return 'Periksa kembali isian yang ditandai.'
    if (err.code === 'in_use') return 'Vendor ini sudah dipakai data lain, jadi tidak bisa dihapus. Nonaktifkan saja.'
    if (err.code === 'busy') return 'Vendor sedang dipakai proses lain. Coba lagi sebentar.'
  }
  return errorMessage(err)
}
