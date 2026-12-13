// Client for roles and role assignments (/api/v1/roles, /role-assignments,
// /permissions, /users). Every route needs role.manage over the whole
// tenant; the backend checks it, this file only talks to it.

import type { Locale } from '@/i18n'
import { ApiError, call, errorMessage } from '@/org/api'

export type DataScope = 'ALL' | 'OWN'
export type ScopeType = 'TENANT' | 'COMPANY' | 'SITE'
export type DepartmentMode = 'ALL' | 'FIXED' | 'FOLLOW_EMPLOYEE'

export interface Permission {
  code: string
  group: string
  label: string
  has_data_scope: boolean
  is_sensitive: boolean
}

export interface RolePermission {
  code: string
  data_scope: DataScope
}

export interface Role {
  id: string
  name: string
  description: string
  builtin_key: string | null
  permissions: RolePermission[]
  assigned_users: number
  version: number
}

export interface RoleInput {
  name: string
  description: string
  permissions: RolePermission[]
}

export interface Assignment {
  id: string
  user_id: string
  user_email: string
  user_name: string
  role_id: string
  role_name: string
  role_builtin_key: string | null
  scope_type: ScopeType
  scope_id: string | null
  company_id: string | null
  include_descendants: boolean
  department_mode: DepartmentMode
  department_id: string | null
}

export interface AssignmentInput {
  user_id: string
  role_id: string
  scope_type: ScopeType
  scope_id: string | null
  include_descendants: boolean
  department_mode: DepartmentMode
  department_id: string | null
}

export interface User {
  id: string
  email: string
  display_name: string
  status: string
}

const q = encodeURIComponent

export const accessApi = {
  listPermissions: (t: string, signal?: AbortSignal) =>
    call<{ items: Permission[] }>(t, 'GET', '/api/v1/permissions', undefined, signal).then((r) => r.items),
  listRoles: (t: string, signal?: AbortSignal) =>
    call<{ items: Role[] }>(t, 'GET', '/api/v1/roles', undefined, signal).then((r) => r.items),
  createRole: (t: string, input: RoleInput) => call<Role>(t, 'POST', '/api/v1/roles', input),
  updateRole: (t: string, r: Role, input: RoleInput) =>
    call<Role>(t, 'PUT', `/api/v1/roles/${q(r.id)}`, { ...input, version: r.version }),
  duplicateRole: (t: string, r: Role, name: string) =>
    call<Role>(t, 'POST', `/api/v1/roles/${q(r.id)}/duplicate`, { name }),
  deleteRole: (t: string, r: Role) => call<void>(t, 'DELETE', `/api/v1/roles/${q(r.id)}`),

  listAssignments: (t: string, signal?: AbortSignal) =>
    call<{ items: Assignment[] }>(t, 'GET', '/api/v1/role-assignments', undefined, signal).then((r) => r.items),
  createAssignment: (t: string, input: AssignmentInput) => call<Assignment>(t, 'POST', '/api/v1/role-assignments', input),
  deleteAssignment: (t: string, a: Assignment) => call<void>(t, 'DELETE', `/api/v1/role-assignments/${q(a.id)}`),

  listUsers: (t: string, signal?: AbortSignal) =>
    call<{ items: User[] }>(t, 'GET', '/api/v1/users', undefined, signal).then((r) => r.items),
}

const accessFieldText: Record<string, { id: string; en: string }> = {
  required: { id: 'Wajib diisi.', en: 'Required.' },
  not_found: { id: 'Tidak ditemukan.', en: 'Not found.' },
  own_not_allowed: {
    id: 'Hak ini tidak bisa dibatasi "hanya miliknya".',
    en: 'This permission cannot be limited to "own only".',
  },
  needs_company_scope: {
    id: 'Departemen tertentu butuh cakupan perusahaan atau site.',
    en: 'A specific department requires a company or site scope.',
  },
  not_allowed: { id: 'Tidak boleh diisi untuk pilihan ini.', en: 'Not allowed for this selection.' },
  taken: { id: 'Nama role ini sudah dipakai.', en: 'This role name is already in use.' },
  too_long: { id: 'Terlalu panjang.', en: 'Too long.' },
  invalid_characters: { id: 'Mengandung karakter yang tidak diizinkan.', en: 'Contains disallowed characters.' },
}

/** Localized text for a field error code of the role API. */
export function accessFieldMessage(code: string | undefined, locale: Locale = 'id', field?: string): string | undefined {
  if (!code) return undefined
  if (field === 'permissions' && code === 'required') {
    return locale === 'en' ? 'Select at least one permission.' : 'Pilih minimal satu hak akses.'
  }
  const entry = accessFieldText[code]
  if (entry) return locale === 'en' ? entry.en : entry.id
  return locale === 'en' ? 'Invalid value.' : 'Isian tidak valid.'
}

/** Localized text for an error of the role API that is not about one field. */
export function accessErrorMessage(
  err: unknown,
  permissionLabel: (code: string) => string = (c) => c,
  locale: Locale = 'id',
): string {
  if (err instanceof ApiError) {
    if (locale === 'en') {
      switch (err.code) {
        case 'forbidden':
          return 'You do not have permission to manage roles and assignments (requires tenant-wide "Manage roles & assignments").'
        case 'escalation': {
          const missing = err.permissions.map(permissionLabel).join(', ')
          return `You cannot grant or revoke permissions you do not hold${missing ? `: ${missing}` : ''}.`
        }
        case 'builtin_locked':
          return 'Built-in roles cannot be edited or deleted. Duplicate it first to create your own version.'
        case 'in_use':
          return 'This role is still assigned to users. Revoke their assignments first.'
        case 'last_admin':
          return 'At least one active Tenant Admin must remain.'
        case 'sensitive_scope':
          return 'This role contains sensitive permissions (users, roles, approvals, settings), so it can only be assigned tenant-wide without a department filter.'
        case 'duplicate':
          return 'An identical assignment already exists.'
        case 'name_taken':
          return 'Please review the highlighted fields.'
        case 'busy':
          return 'This role is being modified by someone else. Please try again shortly.'
      }
    } else {
      switch (err.code) {
        case 'forbidden':
          return 'Anda tidak punya hak mengelola role dan penugasan (butuh "Kelola role & penugasan" untuk seluruh tenant).'
        case 'escalation': {
          const missing = err.permissions.map(permissionLabel).join(', ')
          return `Anda tidak bisa memberi atau mencabut hak yang tidak Anda miliki${missing ? `: ${missing}` : ''}.`
        }
        case 'builtin_locked':
          return 'Role bawaan tidak bisa diubah atau dihapus. Duplikat dulu untuk membuat versi sendiri.'
        case 'in_use':
          return 'Role ini masih dipakai pengguna. Cabut penugasannya dulu.'
        case 'last_admin':
          return 'Harus tetap ada minimal satu Admin Tenant aktif.'
        case 'sensitive_scope':
          return 'Role ini berisi hak sensitif (pengguna, role, approval, pengaturan), jadi hanya boleh diberikan untuk seluruh tenant tanpa filter departemen.'
        case 'duplicate':
          return 'Penugasan yang sama sudah ada.'
        case 'name_taken':
          return 'Periksa kembali isian yang ditandai.'
        case 'busy':
          return 'Role sedang diubah orang lain. Coba lagi sebentar.'
      }
    }
  }
  return errorMessage(err, locale)
}
