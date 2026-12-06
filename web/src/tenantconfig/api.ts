// Client for the tenant configuration: /api/v1/asset-code-format,
// /asset-conditions and /failure-codes (docs/konfigurasi-tenant.md).

import { ApiError, call, errorMessage, fieldMessage } from '@/org/api'

export interface AssetCodeFormat {
  format: string
  no_width: number
  /** 0 while the tenant still uses the default. */
  version: number
  configured: boolean
  example: string
}

export interface FormatPreview {
  code: string
  next: string
}

export interface Condition {
  id: string
  code: string
  name: string
  severity: number
  is_active: boolean
  version: number
}

export interface ConditionInput {
  code: string
  name: string
  severity: number
  is_active: boolean
}

export type FailureKind = 'SYMPTOM' | 'CAUSE' | 'ACTION'

export const kindLabels: Record<FailureKind, string> = { SYMPTOM: 'Gejala', CAUSE: 'Penyebab', ACTION: 'Tindakan' }

export interface FailureCode {
  id: string
  kind: FailureKind
  parent_id: string | null
  code: string
  name: string
  is_active: boolean
  version: number
}

export interface FailureCodeInput {
  code: string
  name: string
  is_active: boolean
}

const format = '/api/v1/asset-code-format'
const conditions = '/api/v1/asset-conditions'
const failures = '/api/v1/failure-codes'
const one = (base: string, id: string) => `${base}/${encodeURIComponent(id)}`

export const configApi = {
  myPermissions: (t: string, signal?: AbortSignal) =>
    call<{ tenant_wide: string[] }>(t, 'GET', '/api/v1/me/permissions', undefined, signal).then((r) => r.tenant_wide),

  getFormat: (t: string, signal?: AbortSignal) => call<AssetCodeFormat>(t, 'GET', format, undefined, signal),
  putFormat: (t: string, f: { format: string; no_width: number }, version: number) =>
    call<AssetCodeFormat>(t, 'PUT', format, { ...f, version }),
  previewFormat: (t: string, body: { format: string; no_width: number; site_code: string; category_code: string }, signal?: AbortSignal) =>
    call<FormatPreview>(t, 'POST', `${format}/preview`, body, signal),

  listConditions: (t: string, signal?: AbortSignal) =>
    call<{ items: Condition[] }>(t, 'GET', conditions, undefined, signal).then((r) => r.items),
  createCondition: (t: string, input: ConditionInput) => call<Condition>(t, 'POST', conditions, input),
  updateCondition: (t: string, c: Condition, input: Omit<ConditionInput, 'code'>) =>
    call<Condition>(t, 'PUT', one(conditions, c.id), { ...input, version: c.version }),
  deleteCondition: (t: string, c: Condition) => call<void>(t, 'DELETE', one(conditions, c.id)),

  listFailureCodes: (t: string, signal?: AbortSignal) =>
    call<{ items: FailureCode[] }>(t, 'GET', failures, undefined, signal).then((r) => r.items),
  createFailureCode: (t: string, input: FailureCodeInput & { kind: FailureKind; parent_id: string | null }) =>
    call<FailureCode>(t, 'POST', failures, input),
  updateFailureCode: (t: string, f: FailureCode, input: FailureCodeInput) =>
    call<FailureCode>(t, 'PUT', one(failures, f.id), { ...input, version: f.version }),
  deleteFailureCode: (t: string, f: FailureCode) => call<void>(t, 'DELETE', one(failures, f.id)),
}

const fieldTexts: Record<string, Record<string, string>> = {
  format: {
    required: 'Format wajib diisi.',
    too_long: 'Maksimal 60 karakter.',
    invalid_characters: 'Hanya huruf, angka, titik, minus, garis miring, dan token dalam kurung kurawal.',
    unknown_token: 'Token tidak dikenal. Pakai {SITE}, {KATEGORI}, dan {NO}.',
    unbalanced_braces: 'Kurung kurawal tidak berpasangan.',
    number_required: 'Format harus memuat {NO} (nomor urut) satu kali.',
    number_repeated: '{NO} hanya boleh sekali.',
    code_too_long: 'Kode yang dihasilkan terlalu panjang.',
  },
  no_width: { out_of_range: 'Panjang nomor 1 sampai 10 digit.', required: 'Panjang nomor wajib diisi.' },
  site_code: { invalid_format: 'Kode site tidak valid.' },
  category_code: { invalid_format: 'Kode kategori tidak valid.' },
  code: {
    taken: 'Kode ini sudah dipakai.',
    invalid_format: 'Pakai huruf, angka, titik, minus, atau garis bawah (maks. 30; kondisi: huruf besar, angka, garis bawah).',
  },
  severity: { out_of_range: 'Angka 0 sampai 100.', required: 'Tingkat keparahan wajib diisi.' },
  name: { too_long: 'Nama terlalu panjang.' },
}

/** Text for a field error where the default (about codes) does not fit. */
export function configFieldMessage(field: string, code: string | undefined): string | undefined {
  if (!code) return undefined
  return fieldTexts[field]?.[code] ?? fieldMessage(code)
}

export function configErrorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === 'in_use')
      return 'Masih dipakai data lain atau punya turunan, jadi tidak bisa dihapus. Nonaktifkan saja, atau hapus turunannya dulu.'
    if (err.code === 'busy') return 'Sedang dipakai proses lain. Coba lagi sebentar.'
    if (err.code === 'code_taken') return 'Periksa kembali isian yang ditandai.'
  }
  return errorMessage(err)
}
