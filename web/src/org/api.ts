// Client for the organization master data API (/api/v1/companies, /sites,
// /departments). Every call carries the access token from memory; the
// backend takes the tenant from that token.

import type { Locale } from '@/i18n'

export interface Company {
  id: string
  code: string
  name: string
  is_active: boolean
  version: number
}

export interface Site {
  id: string
  company_id: string
  parent_site_id: string | null
  code: string
  name: string
  is_active: boolean
  version: number
}

export interface Department {
  id: string
  company_id: string
  code: string
  name: string
  is_active: boolean
  version: number
}

export type FieldErrors = Partial<Record<string, string>>

/** A non-2xx answer: `code` is the API's stable error code. */
export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly fields: FieldErrors
  /** Permission codes the caller lacks (error "escalation"). */
  readonly permissions: string[]
  /** Optional list of reason codes (e.g. completion_requirements_unmet). */
  readonly reasons: string[]

  constructor(
    status: number,
    code: string,
    fields: FieldErrors = {},
    permissions: string[] = [],
    reasons: string[] = [],
  ) {
    super(`API ${status} ${code}`)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.fields = fields
    this.permissions = permissions
    this.reasons = reasons
  }
}

/** Sends one API request with the access token; throws ApiError on a non-2xx answer. */
export async function call<T>(token: string, method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json', Authorization: `Bearer ${token}` }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  const res = await fetch(path, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
    signal,
  })
  if (res.status === 204) return undefined as T
  let data: unknown = null
  try {
    data = await res.json()
  } catch {
    // Not JSON (a proxy error page and the like); handled below.
  }
  if (!res.ok) {
    const err = (data ?? {}) as { error?: unknown; fields?: unknown; permissions?: unknown; reasons?: unknown }
    const fields = err.fields && typeof err.fields === 'object' ? (err.fields as FieldErrors) : {}
    const permissions = Array.isArray(err.permissions) ? err.permissions.filter((p): p is string => typeof p === 'string') : []
    const reasons = Array.isArray(err.reasons) ? err.reasons.filter((r): r is string => typeof r === 'string') : []
    throw new ApiError(res.status, typeof err.error === 'string' ? err.error : 'unknown', fields, permissions, reasons)
  }
  return data as T
}

const q = encodeURIComponent

export interface CompanyInput {
  code: string
  name: string
  is_active: boolean
}

export interface SiteInput extends CompanyInput {
  parent_site_id: string | null
}

export const orgApi = {
  listCompanies: (t: string, signal?: AbortSignal) =>
    call<{ items: Company[] }>(t, 'GET', '/api/v1/companies', undefined, signal).then((r) => r.items),
  createCompany: (t: string, input: CompanyInput) => call<Company>(t, 'POST', '/api/v1/companies', input),
  updateCompany: (t: string, c: Company, input: CompanyInput) =>
    call<Company>(t, 'PUT', `/api/v1/companies/${q(c.id)}`, { ...input, version: c.version }),
  deleteCompany: (t: string, c: Company) => call<void>(t, 'DELETE', `/api/v1/companies/${q(c.id)}`),

  listSites: (t: string, companyId: string, signal?: AbortSignal) =>
    call<{ items: Site[] }>(t, 'GET', `/api/v1/sites?company_id=${q(companyId)}`, undefined, signal).then((r) => r.items),
  createSite: (t: string, companyId: string, input: SiteInput) =>
    call<Site>(t, 'POST', '/api/v1/sites', { ...input, company_id: companyId }),
  updateSite: (t: string, s: Site, input: SiteInput) =>
    call<Site>(t, 'PUT', `/api/v1/sites/${q(s.id)}`, { ...input, version: s.version }),
  deleteSite: (t: string, s: Site) => call<void>(t, 'DELETE', `/api/v1/sites/${q(s.id)}`),

  listDepartments: (t: string, companyId: string, signal?: AbortSignal) =>
    call<{ items: Department[] }>(t, 'GET', `/api/v1/departments?company_id=${q(companyId)}`, undefined, signal).then(
      (r) => r.items,
    ),
  createDepartment: (t: string, companyId: string, input: CompanyInput) =>
    call<Department>(t, 'POST', '/api/v1/departments', { ...input, company_id: companyId }),
  updateDepartment: (t: string, d: Department, input: CompanyInput) =>
    call<Department>(t, 'PUT', `/api/v1/departments/${q(d.id)}`, { ...input, version: d.version }),
  deleteDepartment: (t: string, d: Department) => call<void>(t, 'DELETE', `/api/v1/departments/${q(d.id)}`),
}

const fieldText: Record<string, { id: string; en: string }> = {
  required: { id: 'Wajib diisi.', en: 'Required.' },
  invalid_format: {
    id: 'Hanya huruf, angka, titik, minus, dan garis bawah (maks. 50), diawali huruf atau angka.',
    en: 'Letters, numbers, dots, hyphens, and underscores only (max 50), starting with a letter or number.',
  },
  too_long: { id: 'Maksimal 200 karakter.', en: 'Maximum 200 characters.' },
  invalid_characters: { id: 'Mengandung karakter yang tidak diizinkan.', en: 'Contains disallowed characters.' },
  taken: { id: 'Kode ini sudah dipakai.', en: 'This code is already in use.' },
  not_found: { id: 'Tidak ditemukan.', en: 'Not found.' },
  cycle: {
    id: 'Induk tidak valid: tidak bisa dipindah ke bawah dirinya sendiri atau bawahannya.',
    en: 'Invalid parent: cannot move under itself or its descendants.',
  },
  too_deep: { id: 'Pohon lokasi maksimal 16 tingkat.', en: 'Location tree cannot exceed 16 levels.' },
  invalid: { id: 'Isian tidak valid.', en: 'Invalid value.' },
}

/** Localized text for a field error code from the API or client validation. */
export function fieldMessage(code: string | undefined, locale: Locale = 'id'): string | undefined {
  if (!code) return undefined
  const entry = fieldText[code]
  if (entry) return locale === 'en' ? entry.en : entry.id
  return locale === 'en' ? 'Invalid value.' : 'Isian tidak valid.'
}

/** Localized text for an error that is not about one field. */
export function errorMessage(err: unknown, locale: Locale = 'id'): string {
  if (!(err instanceof ApiError)) {
    return locale === 'en' ? 'Could not reach the backend. Please try again.' : 'Backend tidak terhubung. Coba lagi.'
  }
  if (locale === 'en') {
    switch (err.code) {
      case 'version_conflict':
        return 'This record was modified by someone else. Reload and try again.'
      case 'in_use':
        return 'Still in use by other records (such as sub-items, sites, locations, or departments) and cannot be deleted.'
      case 'not_found':
        return 'Record not found. It may have been deleted.'
      case 'busy':
        return 'The tree is being modified by someone else. Please try again shortly.'
      case 'validation_failed':
      case 'code_taken':
        return 'Please review the highlighted fields.'
      default:
        if (err.status === 401) return 'Your session has expired. Please sign in again.'
        if (err.status === 403) return 'You do not have permission for this data or action.'
        return 'A server error occurred. Please try again later.'
    }
  }
  switch (err.code) {
    case 'version_conflict':
      return 'Data ini sudah diubah orang lain. Muat ulang lalu coba lagi.'
    case 'in_use':
      return 'Masih dipakai data lain (misalnya data bawahannya, site, lokasi, atau departemen), jadi belum bisa dihapus.'
    case 'not_found':
      return 'Data tidak ditemukan. Mungkin sudah dihapus.'
    case 'busy':
      return 'Pohon sedang diubah oleh orang lain. Coba lagi sebentar.'
    case 'validation_failed':
    case 'code_taken':
      return 'Periksa kembali isian yang ditandai.'
    default:
      if (err.status === 401) return 'Sesi tidak berlaku. Masuk lagi.'
      if (err.status === 403) return 'Anda tidak punya izin untuk data atau tindakan ini.'
      return 'Terjadi kesalahan di server. Coba lagi nanti.'
  }
}
