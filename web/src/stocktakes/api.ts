// Client for /api/v1/stocktakes (issue #31, stock opname sessions & QR scan counts).

import type { BadgeProps } from '@/components/ui/badge'
import type { Locale } from '@/i18n'
import { ApiError, call, errorMessage } from '@/org/api'

export type StocktakeStatus =
  | 'DRAFT'
  | 'BERJALAN'
  | 'REKONSILIASI'
  | 'MENUNGGU_APPROVAL'
  | 'SELESAI'
  | 'DIBATALKAN'

export type ScanMethod = 'QR' | 'MANUAL'

export const STOCKTAKE_STATUSES: readonly StocktakeStatus[] = [
  'DRAFT',
  'BERJALAN',
  'REKONSILIASI',
  'MENUNGGU_APPROVAL',
  'SELESAI',
  'DIBATALKAN',
]

export interface StocktakeSummary {
  total_draft: number
  total_running: number
  total_reconciling: number
  total_completed: number
}

export interface Stocktake {
  id: string
  session_no: string
  title: string
  company_id: string
  site_id: string
  site_code: string
  site_name: string
  location_id: string | null
  location_name: string
  category_id: string | null
  category_name: string
  status: StocktakeStatus
  period_start: string
  period_end: string
  notes: string
  expected_count: number
  counted_count: number
  registered_count: number
  unregistered_count: number
  assignee_count: number
  current_approval_request_id: string | null
  created_by: string
  created_by_name: string
  started_at: string | null
  reconciliation_started_at: string | null
  completed_at: string | null
  version: number
  created_at: string
  updated_at: string
}

export interface StocktakeAssignee {
  id: string
  user_id: string
  display_name: string
  email: string
  created_at: string
}

export interface StocktakeDetail extends Stocktake {
  assignees: StocktakeAssignee[]
}

export interface StocktakeListResponse {
  items: Stocktake[]
  total: number
  summary: StocktakeSummary
}

export interface StocktakeListFilter {
  status?: StocktakeStatus | ''
  site_id?: string
  q?: string
  limit?: number
  offset?: number
}

export interface CreateStocktakeInput {
  title: string
  site_id: string
  location_id?: string | null
  category_id?: string | null
  period_start: string
  period_end: string
  notes?: string
  assignee_user_ids?: string[]
}

export interface CountItem {
  id: string
  stocktake_id: string
  idempotency_key: string
  scanned_code: string
  asset_id: string | null
  asset_code: string
  asset_name: string
  asset_status: string
  asset_site_id: string | null
  asset_location_id: string | null
  asset_location_name: string
  observed_location_id: string | null
  observed_location_name: string
  observed_condition_id: string | null
  observed_condition_code: string
  observed_condition_name: string
  scan_method: ScanMethod
  scanned_at: string
  synced_at: string
  counted_by: string
  counted_by_name: string
  notes: string
}

export interface CountListFilter {
  registered?: boolean
  q?: string
  limit?: number
  offset?: number
}

export interface CountListResponse {
  items: CountItem[]
  total: number
}

export interface BatchCountInputItem {
  idempotency_key: string
  scanned_code: string
  observed_location_id?: string | null
  observed_condition_id?: string | null
  scan_method: ScanMethod
  scanned_at: string
  notes?: string
}

export interface BatchCountResultItem {
  idempotency_key: string
  count_id: string
  outcome: 'ACCEPTED' | 'DUPLICATE'
  asset_id: string | null
  asset_code: string
  asset_name: string
  registered: boolean
}

export interface BatchCountResponse {
  items: BatchCountResultItem[]
  accepted_count: number
  duplicate_count: number
}

const base = '/api/v1/stocktakes'
const one = (id: string) => `${base}/${encodeURIComponent(id)}`

function buildQuery(params: Record<string, string | number | boolean | undefined>): string {
  const qs = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== '') {
      qs.set(k, String(v))
    }
  }
  const s = qs.toString()
  return s ? `?${s}` : ''
}

export const stocktakeApi = {
  list: (t: string, filter: StocktakeListFilter = {}, signal?: AbortSignal) =>
    call<StocktakeListResponse>(
      t,
      'GET',
      `${base}${buildQuery({
        status: filter.status || undefined,
        site_id: filter.site_id || undefined,
        q: filter.q?.trim() || undefined,
        limit: filter.limit,
        offset: filter.offset,
      })}`,
      undefined,
      signal,
    ),

  create: (t: string, input: CreateStocktakeInput) =>
    call<StocktakeDetail>(t, 'POST', base, input),

  get: (t: string, id: string, signal?: AbortSignal) =>
    call<StocktakeDetail>(t, 'GET', one(id), undefined, signal),

  start: (t: string, id: string, version: number) =>
    call<StocktakeDetail>(t, 'POST', `${one(id)}/start`, { version }),

  cancel: (t: string, id: string, version: number) =>
    call<StocktakeDetail>(t, 'POST', `${one(id)}/cancel`, { version }),

  listCounts: (t: string, id: string, filter: CountListFilter = {}, signal?: AbortSignal) =>
    call<CountListResponse>(
      t,
      'GET',
      `${one(id)}/counts${buildQuery({
        registered: filter.registered,
        q: filter.q?.trim() || undefined,
        limit: filter.limit,
        offset: filter.offset,
      })}`,
      undefined,
      signal,
    ),

  recordCountsBatch: (t: string, id: string, items: BatchCountInputItem[]) =>
    call<BatchCountResponse>(t, 'POST', `${one(id)}/counts/batch`, { items }),
}

export function formatStocktakeStatus(status: StocktakeStatus, locale: Locale = 'id'): string {
  const idMap: Record<StocktakeStatus, string> = {
    DRAFT: 'Draf',
    BERJALAN: 'Berjalan',
    REKONSILIASI: 'Rekonsiliasi',
    MENUNGGU_APPROVAL: 'Menunggu Approval',
    SELESAI: 'Selesai',
    DIBATALKAN: 'Dibatalkan',
  }
  const enMap: Record<StocktakeStatus, string> = {
    DRAFT: 'Draft',
    BERJALAN: 'Running',
    REKONSILIASI: 'Reconciling',
    MENUNGGU_APPROVAL: 'Pending Approval',
    SELESAI: 'Completed',
    DIBATALKAN: 'Cancelled',
  }
  return (locale === 'en' ? enMap : idMap)[status] ?? status.replaceAll('_', ' ')
}

export function stocktakeStatusBadgeVariant(
  status: StocktakeStatus,
): NonNullable<BadgeProps['variant']> {
  switch (status) {
    case 'DRAFT':
      return 'neutral'
    case 'BERJALAN':
      return 'info'
    case 'REKONSILIASI':
      return 'warning'
    case 'MENUNGGU_APPROVAL':
      return 'accent'
    case 'SELESAI':
      return 'success'
    case 'DIBATALKAN':
      return 'danger'
    default:
      return 'neutral'
  }
}

export function formatScanMethod(method: ScanMethod, locale: Locale = 'id'): string {
  if (method === 'QR') return 'QR'
  return locale === 'en' ? 'Manual' : 'Manual'
}

export function stocktakeErrorMessage(err: unknown, locale: Locale = 'id'): string {
  if (err instanceof ApiError) {
    if (locale === 'en') {
      switch (err.code) {
        case 'version_conflict':
          return 'This opname session was updated by someone else. Latest data has been reloaded.'
        case 'invalid_status':
          return 'This action is not allowed for the current session status.'
        case 'session_not_running':
          return 'This opname session is not running, so new scans cannot be recorded.'
        case 'batch_too_large':
          return 'Too many scans in one batch. Please sync in smaller batches.'
        case 'busy':
          return 'This session is being modified by someone else. Please try again shortly.'
        case 'not_found':
          return 'Opname session not found or outside your site access scope.'
      }
    } else {
      switch (err.code) {
        case 'version_conflict':
          return 'Sesi opname sudah diubah oleh pengguna lain. Data terbaru telah dimuat ulang.'
        case 'invalid_status':
          return 'Tindakan ini tidak dapat dilakukan pada status sesi saat ini.'
        case 'session_not_running':
          return 'Sesi opname tidak berstatus Berjalan sehingga hasil scan tidak dapat dicatat.'
        case 'batch_too_large':
          return 'Jumlah scan dalam satu batch terlalu besar. Sinkronkan dalam potongan lebih kecil.'
        case 'busy':
          return 'Sesi opname sedang diproses pengguna lain. Coba lagi sebentar.'
        case 'not_found':
          return 'Sesi opname tidak ditemukan atau berada di luar cakupan site Anda.'
      }
    }
  }
  return errorMessage(err, locale)
}
