// Client for /api/v1/disposals (issue #34, asset disposals / write-offs).

import type { BadgeProps } from '@/components/ui/badge'
import type { Locale } from '@/i18n'
import { ApiError, call, errorMessage } from '@/org/api'

export type DisposalMethod = 'SOLD' | 'DONATED' | 'SCRAPPED'

export type DisposalComponentAction = 'DISPOSE_WITH_PARENT' | 'DETACH_IDLE'

export type DisposalStatus = 'DRAFT' | 'DIAJUKAN' | 'DISETUJUI' | 'DITOLAK' | 'DIBATALKAN'

export const DISPOSAL_METHODS: readonly DisposalMethod[] = ['SOLD', 'DONATED', 'SCRAPPED']

export const DISPOSAL_COMPONENT_ACTIONS: readonly DisposalComponentAction[] = [
  'DISPOSE_WITH_PARENT',
  'DETACH_IDLE',
]

export const DISPOSAL_STATUSES: readonly DisposalStatus[] = [
  'DRAFT',
  'DIAJUKAN',
  'DISETUJUI',
  'DITOLAK',
  'DIBATALKAN',
]

export interface DisposalSummary {
  total_draft: number
  total_pending: number
  total_approved: number
  total_rejected: number
}

export interface Disposal {
  id: string
  disposal_no: string
  company_id: string
  site_id: string
  site_code: string
  site_name: string
  department_id: string
  department_name: string
  asset_id: string
  asset_code: string
  asset_name: string
  asset_status: string
  category_id: string
  category_name: string
  location_name: string
  /** Absent or null when caller lacks `asset.cost.read`. */
  acquisition_cost?: string | null
  component_count: number
  method: DisposalMethod
  component_action: DisposalComponentAction
  status: DisposalStatus
  reason: string
  /** Absent or null when caller lacks `asset.cost.read` or not recorded. */
  proceeds_amount?: string | null
  recipient_name: string
  disposal_date: string | null
  current_approval_request_id: string | null
  requested_by: string
  requested_by_name: string
  submitted_at: string | null
  approved_at: string | null
  completed_at: string | null
  version: number
  created_at: string
  updated_at: string
}

export interface DisposalListResponse {
  summary: DisposalSummary
  items: Disposal[]
  total: number
  limit: number
  offset: number
}

export interface DisposalListFilter {
  status?: DisposalStatus | ''
  method?: DisposalMethod | ''
  site_id?: string
  asset_id?: string
  q?: string
  limit?: number
  offset?: number
}

export interface CreateDisposalInput {
  asset_id: string
  method: DisposalMethod
  component_action?: DisposalComponentAction
  reason: string
  proceeds_amount?: string | null
  recipient_name?: string
  disposal_date?: string | null
}

const base = '/api/v1/disposals'
const one = (id: string) => `${base}/${encodeURIComponent(id)}`

function buildQuery(params: Record<string, string | number | undefined>): string {
  const qs = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== '') {
      qs.set(k, String(v))
    }
  }
  const s = qs.toString()
  return s ? `?${s}` : ''
}

export const disposalApi = {
  list: (t: string, filter: DisposalListFilter = {}, signal?: AbortSignal) =>
    call<DisposalListResponse>(
      t,
      'GET',
      `${base}${buildQuery({
        status: filter.status || undefined,
        method: filter.method || undefined,
        site_id: filter.site_id || undefined,
        asset_id: filter.asset_id || undefined,
        q: filter.q?.trim() || undefined,
        limit: filter.limit,
        offset: filter.offset,
      })}`,
      undefined,
      signal,
    ),

  get: (t: string, id: string, signal?: AbortSignal) =>
    call<Disposal>(t, 'GET', one(id), undefined, signal),

  create: (t: string, input: CreateDisposalInput) =>
    call<Disposal>(t, 'POST', base, input),

  submit: (t: string, id: string, version: number) =>
    call<Disposal>(t, 'POST', `${one(id)}/submit`, { version }),

  cancel: (t: string, id: string, version: number) =>
    call<Disposal>(t, 'POST', `${one(id)}/cancel`, { version }),
}

export function formatDisposalMethod(method: DisposalMethod, locale: Locale = 'id'): string {
  const idMap: Record<DisposalMethod, string> = {
    SOLD: 'Dijual',
    DONATED: 'Dihibahkan',
    SCRAPPED: 'Dibuang',
  }
  const enMap: Record<DisposalMethod, string> = {
    SOLD: 'Sold',
    DONATED: 'Donated',
    SCRAPPED: 'Scrapped',
  }
  return (locale === 'en' ? enMap : idMap)[method] ?? method.replaceAll('_', ' ')
}

export function formatComponentAction(
  action: DisposalComponentAction,
  locale: Locale = 'id',
): string {
  const idMap: Record<DisposalComponentAction, string> = {
    DISPOSE_WITH_PARENT: 'Hapus bersama aset induk',
    DETACH_IDLE: 'Lepas komponen menjadi Idle',
  }
  const enMap: Record<DisposalComponentAction, string> = {
    DISPOSE_WITH_PARENT: 'Dispose with parent asset',
    DETACH_IDLE: 'Detach components as Idle',
  }
  return (locale === 'en' ? enMap : idMap)[action] ?? action.replaceAll('_', ' ')
}

export function formatDisposalStatus(status: DisposalStatus, locale: Locale = 'id'): string {
  const idMap: Record<DisposalStatus, string> = {
    DRAFT: 'Draf',
    DIAJUKAN: 'Menunggu Approval',
    DISETUJUI: 'Dihapuskan',
    DITOLAK: 'Ditolak',
    DIBATALKAN: 'Dibatalkan',
  }
  const enMap: Record<DisposalStatus, string> = {
    DRAFT: 'Draft',
    DIAJUKAN: 'Pending Approval',
    DISETUJUI: 'Disposed',
    DITOLAK: 'Rejected',
    DIBATALKAN: 'Cancelled',
  }
  return (locale === 'en' ? enMap : idMap)[status] ?? status.replaceAll('_', ' ')
}

export function disposalStatusBadgeVariant(
  status: DisposalStatus,
): NonNullable<BadgeProps['variant']> {
  switch (status) {
    case 'DRAFT':
      return 'neutral'
    case 'DIAJUKAN':
      return 'warning'
    case 'DISETUJUI':
      return 'danger'
    case 'DITOLAK':
      return 'danger'
    case 'DIBATALKAN':
      return 'neutral'
    default:
      return 'neutral'
  }
}

export function disposalErrorMessage(err: unknown, locale: Locale = 'id'): string {
  if (err instanceof ApiError) {
    if (locale === 'en') {
      switch (err.code) {
        case 'no_approval_rule':
          return 'No active approval rule matches this disposal. Configure a DISPOSAL approval rule in Settings first.'
        case 'version_conflict':
          return 'This disposal was updated by someone else. Latest data has been reloaded.'
        case 'asset_already_disposed':
          return 'The selected asset has already been written off (Disposed).'
        case 'asset_in_active_disposal':
          return 'The selected asset already has an active disposal request.'
        case 'invalid_status':
          return 'This action is not allowed for the current disposal status.'
        case 'already_pending':
          return 'This disposal already has an active approval request.'
        case 'self_approval_forbidden':
          return 'You cannot approve your own disposal request.'
        case 'busy':
          return 'This disposal is being modified by someone else. Please try again shortly.'
        case 'not_found':
          return 'Disposal not found or outside your site access scope.'
      }
    } else {
      switch (err.code) {
        case 'no_approval_rule':
          return 'Belum ada aturan approval aktif yang cocok untuk penghapusan ini. Atur aturan approval jenis Penghapusan Aset terlebih dahulu di Pengaturan.'
        case 'version_conflict':
          return 'Data penghapusan sudah diubah oleh pengguna lain. Data terbaru telah dimuat ulang.'
        case 'asset_already_disposed':
          return 'Aset yang dipilih sudah berstatus Dihapuskan.'
        case 'asset_in_active_disposal':
          return 'Aset yang dipilih sudah memiliki pengajuan penghapusan yang aktif.'
        case 'invalid_status':
          return 'Tindakan ini tidak dapat dilakukan pada status penghapusan saat ini.'
        case 'already_pending':
          return 'Penghapusan ini sudah memiliki pengajuan approval yang aktif.'
        case 'self_approval_forbidden':
          return 'Anda tidak dapat menyetujui pengajuan penghapusan milik sendiri.'
        case 'busy':
          return 'Data penghapusan sedang diproses pengguna lain. Coba lagi sebentar.'
        case 'not_found':
          return 'Data penghapusan tidak ditemukan atau berada di luar cakupan site Anda.'
      }
    }
  }
  return errorMessage(err, locale)
}
