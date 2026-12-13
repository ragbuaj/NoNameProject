// Client for tenant onboarding (/api/v1/onboarding/*) and user invitations
// (/api/v1/invitations/*).

import type { DepartmentMode, ScopeType } from '@/access/api'
import type { Locale } from '@/i18n'
import { ApiError, call } from '@/org/api'

export interface AssetCodeFormatInfo {
  format: string
  no_width: number
  version: number
  configured: boolean
  example: string
}

export interface OnboardingStatus {
  tenant_id: string
  tenant_slug: string
  tenant_name: string
  company_count: number
  site_count: number
  department_count: number
  user_count: number
  invitation_count: number
  condition_count: number
  failure_code_count: number
  completed: boolean
  asset_code_format: AssetCodeFormatInfo
  keycloak_admin_configured: boolean
}

export interface OnboardingSetupInput {
  company_code: string
  company_name: string
  site_code: string
  site_name: string
  department_code?: string
  department_name?: string
  asset_code_format?: {
    format: string
    no_width: number
  }
}

export interface OnboardingSetupResult {
  company_id: string
  company_code: string
  company_name: string
  site_id: string
  site_code: string
  site_name: string
  department_id: string | null
  asset_code_format: AssetCodeFormatInfo
}

export type InvitationStatus = 'pending' | 'accepted' | 'revoked' | 'expired'

export interface Invitation {
  id: string
  email: string
  display_name: string
  role_id: string
  role_name: string
  role_builtin_key: string | null
  scope_type: ScopeType
  scope_id: string | null
  company_id: string | null
  include_descendants: boolean
  department_mode: DepartmentMode
  department_id: string | null
  invited_user_id: string | null
  status: InvitationStatus
  invited_by: string
  invited_by_name: string
  expires_at: string
  accepted_at: string | null
  revoked_at: string | null
  created_at: string
}

export interface InviteUserInput {
  email: string
  display_name: string
  role_id: string
  scope_type: ScopeType
  scope_id: string | null
  include_descendants: boolean
  department_mode: DepartmentMode
  department_id: string | null
}

const q = encodeURIComponent

export const onboardingApi = {
  getStatus: (token: string, signal?: AbortSignal) =>
    call<OnboardingStatus>(token, 'GET', '/api/v1/onboarding/status', undefined, signal),

  completeSetup: (token: string, body: OnboardingSetupInput) =>
    call<OnboardingSetupResult>(token, 'POST', '/api/v1/onboarding/setup', body),

  listInvitations: (token: string, signal?: AbortSignal) =>
    call<{ items: Invitation[] }>(token, 'GET', '/api/v1/invitations', undefined, signal).then((r) => r.items),

  inviteUser: (token: string, body: InviteUserInput) =>
    call<Invitation>(token, 'POST', '/api/v1/invitations', body),

  revokeInvitation: (token: string, id: string) =>
    call<Invitation>(token, 'POST', `/api/v1/invitations/${q(id)}/revoke`),
}

export function onboardingErrorMessage(err: unknown, locale: Locale = 'id'): string {
  const en = locale === 'en'
  if (err instanceof ApiError) {
    switch (err.code) {
      case 'code_taken':
        return en ? 'This code is already used in this tenant.' : 'Kode ini sudah dipakai di tenant ini.'
      case 'duplicate':
        return en ? 'A record with this value already exists.' : 'Data dengan nilai ini sudah ada.'
      case 'busy':
        return en
          ? 'Another operation is in progress. Please try again shortly.'
          : 'Sedang ada perubahan lain yang berlangsung. Coba lagi sebentar.'
      case 'already_onboarded':
        return en
          ? 'This tenant has already completed initial onboarding.'
          : 'Tenant ini sudah menyelesaikan onboarding awal.'
      case 'last_admin':
        return en
          ? 'Cannot remove or revoke the last tenant administrator.'
          : 'Tidak dapat menghapus atau mencabut administrator terakhir di tenant ini.'
      case 'validation_failed':
        return en ? 'Please review the highlighted fields.' : 'Periksa kembali isian yang ditandai.'
      case 'forbidden':
        return en
          ? 'You do not have permission to perform this action.'
          : 'Anda tidak memiliki izin untuk tindakan ini.'
      case 'not_found':
        return en ? 'The requested record was not found.' : 'Data tidak ditemukan.'
      case 'version_conflict':
        return en
          ? 'This record was modified by someone else. Reload and try again.'
          : 'Data ini sudah diubah orang lain. Muat ulang lalu coba lagi.'
      case 'already_invited':
        return en
          ? 'There is already a pending invitation for this email.'
          : 'Email ini sudah memiliki undangan yang masih menunggu.'
      case 'email_taken':
        return en
          ? 'This email is already registered in Keycloak.'
          : 'Email ini sudah terdaftar di Keycloak.'
      case 'not_pending':
        return en
          ? 'This invitation is no longer pending.'
          : 'Undangan ini sudah tidak berstatus menunggu.'
      case 'sensitive_scope':
        return en
          ? 'Roles with sensitive permissions must be assigned at tenant scope for all departments.'
          : 'Role dengan izin sensitif wajib diberikan pada cakupan seluruh tenant dan semua departemen.'
      case 'escalation':
        return en
          ? 'You cannot grant permissions that you do not hold.'
          : 'Anda tidak bisa memberikan izin yang tidak Anda miliki.'
      case 'identity_admin_unconfigured':
        return en
          ? 'Keycloak Admin credentials are not configured on the server yet.'
          : 'Kredensial Keycloak Admin belum dikonfigurasi di server.'
      case 'identity_unavailable':
        return en
          ? 'Keycloak identity service is currently unreachable.'
          : 'Layanan identitas Keycloak sedang tidak dapat dijangkau.'
      default:
        if (err.status === 401) {
          return en ? 'Your session has expired. Please sign in again.' : 'Sesi tidak berlaku. Silakan masuk lagi.'
        }
        if (err.status === 403) {
          return en
            ? 'You do not have permission to perform this action.'
            : 'Anda tidak memiliki izin untuk tindakan ini.'
        }
        return en
          ? 'A server error occurred. Please try again later.'
          : 'Terjadi kesalahan di server. Coba lagi nanti.'
    }
  }
  return en ? 'Unable to reach the server. Please try again.' : 'Backend tidak terhubung. Coba lagi.'
}

export function onboardingFieldMessage(code: string, locale: Locale = 'id'): string {
  const en = locale === 'en'
  switch (code) {
    case 'required':
      return en ? 'Required.' : 'Wajib diisi.'
    case 'invalid_format':
      return en
        ? 'Use letters, numbers, dot, underscore, or hyphen (max 50 chars).'
        : 'Gunakan huruf, angka, titik, garis bawah, atau tanda hubung (maks. 50 karakter).'
    case 'invalid_email':
      return en ? 'Enter a valid email address.' : 'Masukkan alamat email yang valid.'
    case 'invalid_characters':
      return en ? 'Contains unsupported characters.' : 'Mengandung karakter yang tidak didukung.'
    case 'too_long':
      return en ? 'Too long.' : 'Terlalu panjang.'
    case 'code_too_long':
      return en ? 'Code is too long.' : 'Kode terlalu panjang.'
    case 'out_of_range':
      return en ? 'Value must be between 1 and 10.' : 'Nilai harus antara 1 dan 10.'
    case 'number_required':
      return en ? 'Format must include {NO}.' : 'Format wajib memuat {NO}.'
    case 'number_repeated':
      return en ? '{NO} may only appear once.' : '{NO} hanya boleh muncul satu kali.'
    case 'unknown_token':
      return en ? 'Only {SITE}, {KATEGORI}, and {NO} are supported.' : 'Hanya {SITE}, {KATEGORI}, dan {NO} yang didukung.'
    case 'unbalanced_braces':
      return en ? 'Unbalanced curly braces.' : 'Tanda kurung kurawal tidak seimbang.'
    case 'not_found':
      return en ? 'Selected record was not found.' : 'Data yang dipilih tidak ditemukan.'
    case 'needs_company_scope':
      return en ? 'Department filter requires company or site scope.' : 'Filter departemen butuh cakupan perusahaan atau site.'
    case 'invalid_id':
      return en ? 'Invalid identifier.' : 'ID tidak valid.'
    case 'invalid':
      return en ? 'Invalid value.' : 'Isian tidak valid.'
    case 'not_allowed':
      return en ? 'This value is not allowed.' : 'Nilai ini tidak diizinkan.'
    case 'taken':
    case 'code_taken':
      return en ? 'This code is already in use.' : 'Kode ini sudah dipakai.'
    default:
      return en ? 'Invalid value.' : 'Isian tidak valid.'
  }
}
