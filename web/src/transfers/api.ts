// Client for /api/v1/transfers (issue #33, cross-site asset transfers).

import type { BadgeProps } from '@/components/ui/badge'
import type { Locale } from '@/i18n'
import { ApiError, call, errorMessage } from '@/org/api'

export type TransferStatus =
  | 'DRAFT'
  | 'DIAJUKAN'
  | 'DISETUJUI'
  | 'DALAM_PERJALANAN'
  | 'DITERIMA'
  | 'DITOLAK'
  | 'DIBATALKAN'

export type TransferDirection = 'incoming' | 'outgoing'

export const TRANSFER_STATUSES: readonly TransferStatus[] = [
  'DRAFT',
  'DIAJUKAN',
  'DISETUJUI',
  'DALAM_PERJALANAN',
  'DITERIMA',
  'DITOLAK',
  'DIBATALKAN',
]

export interface TransferSummary {
  total_draft: number
  total_pending: number
  total_approved: number
  total_in_transit: number
  total_received: number
}

export interface TransferLine {
  id: string
  transfer_id: string
  asset_id: string
  asset_code: string
  asset_name: string
  asset_status: string
  component_count: number
  from_location_id: string
  from_location_name: string
  from_department_id: string
  from_department_name: string
  from_custodian_employee_id: string | null
  from_custodian_name: string
  shipped_condition_id: string | null
  shipped_condition_name: string
  received_condition_id: string | null
  received_condition_name: string
  notes: string
  created_at: string
}

export interface Transfer {
  id: string
  transfer_no: string
  company_id: string
  from_site_id: string
  from_site_code: string
  from_site_name: string
  to_site_id: string
  to_site_code: string
  to_site_name: string
  to_location_id: string
  to_location_name: string
  to_department_id: string | null
  to_department_name: string
  to_custodian_employee_id: string | null
  to_custodian_name: string
  department_id: string | null
  department_name: string
  status: TransferStatus
  reason: string
  shipping_ref: string
  handover_notes: string
  current_approval_request_id: string | null
  requested_by: string
  requested_by_name: string
  submitted_at: string | null
  approved_at: string | null
  shipped_at: string | null
  shipped_by: string | null
  shipped_by_name: string
  received_at: string | null
  received_by: string | null
  received_by_name: string
  line_count: number
  version: number
  created_at: string
  updated_at: string
}

export interface TransferDetail extends Transfer {
  lines: TransferLine[]
}

export interface TransferListResponse {
  summary: TransferSummary
  items: Transfer[]
  total: number
  limit: number
  offset: number
}

export interface TransferListFilter {
  status?: TransferStatus | ''
  from_site_id?: string
  to_site_id?: string
  site_id?: string
  direction?: TransferDirection | ''
  q?: string
  limit?: number
  offset?: number
}

export interface CreateTransferLineInput {
  asset_id: string
  notes?: string
}

export interface CreateTransferInput {
  to_site_id: string
  to_location_id: string
  to_department_id?: string | null
  to_custodian_employee_id?: string | null
  reason: string
  lines: CreateTransferLineInput[]
}

export interface ShipLineConditionInput {
  asset_id: string
  shipped_condition_id?: string | null
}

export interface ShipTransferInput {
  version: number
  shipping_ref?: string
  line_conditions?: ShipLineConditionInput[]
}

export interface ReceiveLineConditionInput {
  asset_id: string
  received_condition_id?: string | null
  notes?: string
}

export interface ReceiveTransferInput {
  version: number
  handover_notes?: string
  line_conditions?: ReceiveLineConditionInput[]
}

const base = '/api/v1/transfers'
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

export const transferApi = {
  list: (t: string, filter: TransferListFilter = {}, signal?: AbortSignal) =>
    call<TransferListResponse>(
      t,
      'GET',
      `${base}${buildQuery({
        status: filter.status || undefined,
        from_site_id: filter.from_site_id || undefined,
        to_site_id: filter.to_site_id || undefined,
        site_id: filter.site_id || undefined,
        direction: filter.direction || undefined,
        q: filter.q?.trim() || undefined,
        limit: filter.limit,
        offset: filter.offset,
      })}`,
      undefined,
      signal,
    ),

  get: (t: string, id: string, signal?: AbortSignal) =>
    call<TransferDetail>(t, 'GET', one(id), undefined, signal),

  create: (t: string, input: CreateTransferInput) =>
    call<TransferDetail>(t, 'POST', base, input),

  submit: (t: string, id: string, version: number) =>
    call<TransferDetail>(t, 'POST', `${one(id)}/submit`, { version }),

  ship: (t: string, id: string, input: ShipTransferInput) =>
    call<TransferDetail>(t, 'POST', `${one(id)}/ship`, input),

  receive: (t: string, id: string, input: ReceiveTransferInput) =>
    call<TransferDetail>(t, 'POST', `${one(id)}/receive`, input),

  cancel: (t: string, id: string, version: number) =>
    call<TransferDetail>(t, 'POST', `${one(id)}/cancel`, { version }),
}

export function formatTransferStatus(status: TransferStatus, locale: Locale = 'id'): string {
  const idMap: Record<TransferStatus, string> = {
    DRAFT: 'Draf',
    DIAJUKAN: 'Diajukan',
    DISETUJUI: 'Disetujui',
    DALAM_PERJALANAN: 'Dalam Perjalanan',
    DITERIMA: 'Diterima',
    DITOLAK: 'Ditolak',
    DIBATALKAN: 'Dibatalkan',
  }
  const enMap: Record<TransferStatus, string> = {
    DRAFT: 'Draft',
    DIAJUKAN: 'Submitted',
    DISETUJUI: 'Approved',
    DALAM_PERJALANAN: 'In Transit',
    DITERIMA: 'Received',
    DITOLAK: 'Rejected',
    DIBATALKAN: 'Cancelled',
  }
  return (locale === 'en' ? enMap : idMap)[status] ?? status.replaceAll('_', ' ')
}

export function transferStatusBadgeVariant(
  status: TransferStatus,
): NonNullable<BadgeProps['variant']> {
  switch (status) {
    case 'DRAFT':
      return 'neutral'
    case 'DIAJUKAN':
      return 'warning'
    case 'DISETUJUI':
      return 'accent'
    case 'DALAM_PERJALANAN':
      return 'info'
    case 'DITERIMA':
      return 'success'
    case 'DITOLAK':
      return 'danger'
    case 'DIBATALKAN':
      return 'neutral'
    default:
      return 'neutral'
  }
}

export function transferErrorMessage(err: unknown, locale: Locale = 'id'): string {
  if (err instanceof ApiError) {
    if (locale === 'en') {
      switch (err.code) {
        case 'no_approval_rule':
          return 'No active approval rule matches this transfer. Configure a TRANSFER approval rule in Settings first.'
        case 'version_conflict':
          return 'This transfer was updated by someone else. Latest data has been reloaded.'
        case 'asset_in_active_transfer':
          return 'One or more selected assets are already in an active transfer.'
        case 'invalid_status':
          return 'This action is not allowed for the current transfer status.'
        case 'already_pending':
          return 'This transfer already has an active approval request.'
        case 'self_approval_forbidden':
          return 'You cannot approve your own transfer request.'
        case 'busy':
          return 'This transfer is being modified by someone else. Please try again shortly.'
        case 'not_found':
          return 'Transfer not found or outside your site access scope.'
      }
    } else {
      switch (err.code) {
        case 'no_approval_rule':
          return 'Belum ada aturan approval aktif yang cocok untuk mutasi ini. Atur aturan approval jenis Mutasi Aset terlebih dahulu di Pengaturan.'
        case 'version_conflict':
          return 'Data mutasi sudah diubah oleh pengguna lain. Data terbaru telah dimuat ulang.'
        case 'asset_in_active_transfer':
          return 'Salah satu atau beberapa aset yang dipilih sudah berada dalam permintaan mutasi aktif.'
        case 'invalid_status':
          return 'Tindakan ini tidak dapat dilakukan pada status mutasi saat ini.'
        case 'already_pending':
          return 'Mutasi ini sudah memiliki pengajuan approval yang aktif.'
        case 'self_approval_forbidden':
          return 'Anda tidak dapat menyetujui pengajuan mutasi milik sendiri.'
        case 'busy':
          return 'Data mutasi sedang diproses pengguna lain. Coba lagi sebentar.'
        case 'not_found':
          return 'Data mutasi tidak ditemukan atau berada di luar cakupan site Anda.'
      }
    }
  }
  return errorMessage(err, locale)
}
