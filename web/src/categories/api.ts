// Client for /api/v1/asset-categories.

import type { FieldDef } from '@/fields/values'
import type { Locale } from '@/i18n'
import { ApiError, call, errorMessage } from '@/org/api'

export interface Category {
  id: string
  code: string
  name: string
  fields: FieldDef[]
  is_active: boolean
  version: number
}

export type CategoryInput = Pick<Category, 'code' | 'name' | 'fields' | 'is_active'>

const base = '/api/v1/asset-categories'

export const categoryApi = {
  list: (t: string, signal?: AbortSignal) => call<{ items: Category[] }>(t, 'GET', base, undefined, signal).then((r) => r.items),
  get: (t: string, id: string, signal?: AbortSignal) =>
    call<Category>(t, 'GET', `${base}/${encodeURIComponent(id)}`, undefined, signal),
  create: (t: string, input: CategoryInput) => call<Category>(t, 'POST', base, input),
  update: (t: string, c: Category, input: CategoryInput) =>
    call<Category>(t, 'PUT', `${base}/${encodeURIComponent(c.id)}`, { ...input, version: c.version }),
  delete: (t: string, c: Category) => call<void>(t, 'DELETE', `${base}/${encodeURIComponent(c.id)}`),
}

export function categoryErrorMessage(err: unknown, locale: Locale = 'id'): string {
  if (err instanceof ApiError) {
    if (locale === 'en') {
      if (err.code === 'in_use') return 'This category is still used by assets and cannot be deleted. Deactivate it instead.'
      if (err.code === 'limit_reached') return 'Maximum limit of 500 categories reached.'
      if (err.code === 'body_too_large' || err.fields.fields === 'too_large') {
        return 'Field definitions are too large. Reduce the number or length of options.'
      }
      if (err.code === 'busy') return 'This category is currently being used by another process. Please try again shortly.'
      if (err.fields.fields === 'removed') return 'Saved fields cannot be deleted. Archive them instead.'
    } else {
      if (err.code === 'in_use') return 'Kategori ini masih dipakai aset, jadi belum bisa dihapus. Nonaktifkan saja.'
      if (err.code === 'limit_reached') return 'Sudah mencapai batas 500 kategori.'
      if (err.code === 'body_too_large' || err.fields.fields === 'too_large') {
        return 'Definisi field terlalu besar. Kurangi jumlah atau panjang pilihan.'
      }
      if (err.code === 'busy') return 'Kategori sedang dipakai proses lain. Coba lagi sebentar.'
      if (err.fields.fields === 'removed') return 'Field yang sudah disimpan tidak bisa dihapus. Arsipkan saja.'
    }
  }
  return errorMessage(err, locale)
}
