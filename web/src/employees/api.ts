// Client for the employee API (/api/v1/employees). Employee records are
// personal data: keep them in memory only (no localStorage, no logging).

import type { Locale } from '@/i18n'
import { ApiError, call, errorMessage } from '@/org/api'

export interface LinkedUser {
  id: string
  email: string
  display_name: string
}

export interface Employee {
  id: string
  company_id: string
  site_id: string
  department_id: string
  employee_no: string
  name: string
  position: string
  is_active: boolean
  user: LinkedUser | null
  version: number
}

export interface EmployeeInput {
  site_id: string
  department_id: string
  employee_no: string
  name: string
  position: string
  is_active: boolean
}

export interface EmployeeFilter {
  companyId: string
  active: '' | 'true' | 'false'
  query: string
}

export interface EmployeePage {
  items: Employee[]
  next_cursor: string | null
}

const enc = encodeURIComponent

export const employeeApi = {
  myPermissions: (t: string, signal?: AbortSignal) =>
    call<{ tenant_wide: string[] }>(t, 'GET', '/api/v1/me/permissions', undefined, signal).then((r) => r.tenant_wide),
  list: (t: string, f: EmployeeFilter, cursor: string | null, signal?: AbortSignal) => {
    const params = new URLSearchParams()
    if (f.companyId) params.set('company_id', f.companyId)
    if (f.active) params.set('active', f.active)
    if (f.query.trim()) params.set('q', f.query.trim())
    if (cursor) params.set('cursor', cursor)
    const qs = params.toString()
    return call<EmployeePage>(t, 'GET', `/api/v1/employees${qs ? `?${qs}` : ''}`, undefined, signal)
  },
  get: (t: string, id: string) => call<Employee>(t, 'GET', `/api/v1/employees/${enc(id)}`),
  create: (t: string, companyId: string, input: EmployeeInput) =>
    call<Employee>(t, 'POST', '/api/v1/employees', { ...input, company_id: companyId }),
  update: (t: string, e: Employee, input: EmployeeInput) =>
    call<Employee>(t, 'PUT', `/api/v1/employees/${enc(e.id)}`, { ...input, version: e.version }),
  linkableUsers: (t: string, signal?: AbortSignal) =>
    call<{ items: LinkedUser[] }>(t, 'GET', '/api/v1/employee-linkable-users', undefined, signal).then((r) => r.items),
  link: (t: string, e: Employee, userId: string) =>
    call<Employee>(t, 'PUT', `/api/v1/employees/${enc(e.id)}/user`, { user_id: userId }),
  unlink: (t: string, e: Employee) => call<void>(t, 'DELETE', `/api/v1/employees/${enc(e.id)}/user`),
}

/** Localized text for a field error where the default (about codes) does not fit. */
export function employeeFieldMessage(field: string, code: string | undefined, locale: Locale = 'id'): string | undefined {
  if (!code) return undefined
  if (field === 'employee_no') {
    if (code === 'invalid_format') {
      return locale === 'en'
        ? 'Letters, numbers, dots, hyphens, underscores, and slashes only (max 50).'
        : 'Hanya huruf, angka, titik, minus, garis bawah, dan garis miring (maks. 50).'
    }
    if (code === 'taken') {
      return locale === 'en'
        ? 'This employee number is already used in this company.'
        : 'Nomor ini sudah dipakai di perusahaan tersebut.'
    }
  }
  if (field === 'position' && code === 'too_long') {
    return locale === 'en' ? 'Maximum 100 characters.' : 'Maksimal 100 karakter.'
  }
  return undefined
}

export function employeeErrorMessage(err: unknown, locale: Locale = 'id'): string {
  if (err instanceof ApiError) {
    if (locale === 'en') {
      switch (err.code) {
        case 'forbidden':
          return 'You do not have permission for this action. Changing the link, department, or status of an employee with an account affects their account access.'
        case 'user_inactive':
          return 'That account has been deactivated.'
        case 'number_taken':
          return 'Please review the highlighted fields.'
        case 'employee_inactive':
          return 'Inactive employees cannot be linked.'
        case 'employee_linked':
          return 'This employee is already linked to another account. Reload the list.'
        case 'user_linked':
          return 'That account is already linked to another employee.'
        case 'busy':
          return 'This record is being modified by someone else. Please try again shortly.'
      }
    } else {
      switch (err.code) {
        case 'forbidden':
          return 'Anda tidak punya izin untuk tindakan ini. Mengubah tautan, departemen, atau status pegawai berakun mengubah akses akunnya.'
        case 'user_inactive':
          return 'Akun itu sudah dinonaktifkan.'
        case 'number_taken':
          return 'Periksa kembali isian yang ditandai.'
        case 'employee_inactive':
          return 'Pegawai nonaktif tidak bisa ditautkan.'
        case 'employee_linked':
          return 'Pegawai ini sudah tertaut ke akun lain. Muat ulang daftar.'
        case 'user_linked':
          return 'Akun itu sudah tertaut ke pegawai lain.'
        case 'busy':
          return 'Data sedang diubah orang lain. Coba lagi sebentar.'
      }
    }
  }
  return errorMessage(err, locale)
}
