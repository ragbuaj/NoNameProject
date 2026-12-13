// Client for the tenant configuration: /api/v1/asset-code-format,
// /asset-conditions and /failure-codes (docs/konfigurasi-tenant.md).

import type { Locale } from '@/i18n'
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

const fieldTexts: Record<string, Record<string, { id: string; en: string }>> = {
  format: {
    required: { id: 'Format wajib diisi.', en: 'Format is required.' },
    too_long: { id: 'Maksimal 60 karakter.', en: 'Maximum 60 characters.' },
    invalid_characters: {
      id: 'Hanya huruf, angka, titik, minus, garis miring, dan token dalam kurung kurawal.',
      en: 'Only letters, numbers, dots, hyphens, slashes, and brace tokens are allowed.',
    },
    unknown_token: {
      id: 'Token tidak dikenal. Pakai {SITE}, {KATEGORI}, dan {NO}.',
      en: 'Unknown token. Use {SITE}, {KATEGORI}, and {NO}.',
    },
    unbalanced_braces: { id: 'Kurung kurawal tidak berpasangan.', en: 'Unbalanced braces.' },
    number_required: {
      id: 'Format harus memuat {NO} (nomor urut) satu kali.',
      en: 'Format must include {NO} (running number) once.',
    },
    number_repeated: { id: '{NO} hanya boleh sekali.', en: '{NO} may only appear once.' },
    code_too_long: { id: 'Kode yang dihasilkan terlalu panjang.', en: 'Generated code is too long.' },
  },
  no_width: {
    out_of_range: { id: 'Panjang nomor 1 sampai 10 digit.', en: 'Number width must be between 1 and 10 digits.' },
    required: { id: 'Panjang nomor wajib diisi.', en: 'Number width is required.' },
  },
  site_code: { invalid_format: { id: 'Kode site tidak valid.', en: 'Invalid site code.' } },
  category_code: { invalid_format: { id: 'Kode kategori tidak valid.', en: 'Invalid category code.' } },
  code: {
    taken: { id: 'Kode ini sudah dipakai.', en: 'This code is already in use.' },
    invalid_format: {
      id: 'Pakai huruf, angka, minus, atau garis bawah, diawali huruf atau angka.',
      en: 'Use letters, numbers, hyphens, or underscores, starting with a letter or number.',
    },
  },
  severity: {
    out_of_range: { id: 'Angka 0 sampai 100.', en: 'Must be an integer from 0 to 100.' },
    required: { id: 'Tingkat keparahan wajib diisi.', en: 'Severity level is required.' },
  },
  name: { too_long: { id: 'Nama terlalu panjang.', en: 'Name is too long.' } },
  parent_id: {
    required: { id: 'Induk gejala wajib dipilih untuk penyebab.', en: 'Parent symptom is required for a cause.' },
  },
}

/** Localized text for a field error where the default (about codes) does not fit. */
export function configFieldMessage(field: string, code: string | undefined, locale: Locale = 'id'): string | undefined {
  if (!code) return undefined
  const entry = fieldTexts[field]?.[code]
  if (entry) return locale === 'en' ? entry.en : entry.id
  return fieldMessage(code, locale)
}

export function configErrorMessage(err: unknown, locale: Locale = 'id'): string {
  if (err instanceof ApiError) {
    if (locale === 'en') {
      if (err.code === 'in_use') {
        return 'Still in use by other records or has child items, so it cannot be deleted. Deactivate it instead, or delete its children first.'
      }
      if (err.code === 'busy') return 'Currently being used by another process. Please try again shortly.'
      if (err.code === 'code_taken') return 'Please review the highlighted fields.'
    } else {
      if (err.code === 'in_use')
        return 'Masih dipakai data lain atau punya turunan, jadi tidak bisa dihapus. Nonaktifkan saja, atau hapus turunannya dulu.'
      if (err.code === 'busy') return 'Sedang dipakai proses lain. Coba lagi sebentar.'
      if (err.code === 'code_taken') return 'Periksa kembali isian yang ditandai.'
    }
  }
  return errorMessage(err, locale)
}
