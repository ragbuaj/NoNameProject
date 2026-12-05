// Client for /api/v1/asset-categories.

import type { FieldDef } from '@/fields/values'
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
  create: (t: string, input: CategoryInput) => call<Category>(t, 'POST', base, input),
  update: (t: string, c: Category, input: CategoryInput) =>
    call<Category>(t, 'PUT', `${base}/${encodeURIComponent(c.id)}`, { ...input, version: c.version }),
  delete: (t: string, c: Category) => call<void>(t, 'DELETE', `${base}/${encodeURIComponent(c.id)}`),
}

export function categoryErrorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === 'in_use') return 'Kategori ini masih dipakai aset, jadi belum bisa dihapus. Nonaktifkan saja.'
    if (err.code === 'limit_reached') return 'Sudah mencapai batas 500 kategori.'
    if (err.code === 'body_too_large' || err.fields.fields === 'too_large') {
      return 'Definisi field terlalu besar. Kurangi jumlah atau panjang pilihan.'
    }
    if (err.code === 'busy') return 'Kategori sedang dipakai proses lain. Coba lagi sebentar.'
    if (err.fields.fields === 'removed') return 'Field yang sudah disimpan tidak bisa dihapus. Arsipkan saja.'
  }
  return errorMessage(err)
}
