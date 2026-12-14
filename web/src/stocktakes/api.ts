// Client for /api/v1/stocktakes (issues #31 & #32, stock opname sessions, QR scan counts,
// reconciliation findings, and approval submission).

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

export type FindingType =
  | 'SESUAI'
  | 'PINDAH_LOKASI'
  | 'TIDAK_DITEMUKAN'
  | 'TIDAK_TERDAFTAR'
  | 'KONDISI_BERBEDA'

export const FINDING_TYPES: readonly FindingType[] = [
  'SESUAI',
  'PINDAH_LOKASI',
  'TIDAK_DITEMUKAN',
  'TIDAK_TERDAFTAR',
  'KONDISI_BERBEDA',
]

export type ProposedAction =
  | 'NONE'
  | 'MOVE_LOCATION'
  | 'MARK_LOST'
  | 'REGISTER_ASSET'
  | 'UPDATE_CONDITION'
  | 'CREATE_DAMAGE_REPORT'
  | 'IGNORE'

export type DamageUrgency = 'LOW' | 'MEDIUM' | 'HIGH' | 'CRITICAL'

export const DAMAGE_URGENCIES: readonly DamageUrgency[] = ['LOW', 'MEDIUM', 'HIGH', 'CRITICAL']

export interface ReconciliationSummary {
  total_matched: number
  total_moved: number
  total_missing: number
  total_unregistered: number
  total_condition_diff: number
  total_actionable: number
}

export interface ReconciliationItem {
  id: string
  stocktake_id: string
  asset_id: string | null
  asset_code: string
  asset_name: string
  asset_status: string
  count_id: string | null
  scanned_code: string
  finding_type: FindingType
  expected_location_id: string | null
  expected_location_name: string
  observed_location_id: string | null
  observed_location_name: string
  expected_condition_id: string | null
  expected_condition_code: string
  expected_condition_name: string
  observed_condition_id: string | null
  observed_condition_code: string
  observed_condition_name: string
  proposed_action: ProposedAction
  proposed_payload: Record<string, unknown>
  resolution_notes: string
  applied_at: string | null
  applied_result: Record<string, unknown> | null
  created_at: string
  updated_at: string
}

export interface ReconciliationListResponse {
  items: ReconciliationItem[]
  total: number
  summary: ReconciliationSummary
}

export interface ReconciliationListFilter {
  finding_type?: FindingType | ''
  action?: ProposedAction | ''
  limit?: number
  offset?: number
}

export interface UpdateReconciliationInput {
  proposed_action: ProposedAction
  resolution_notes?: string
  proposed_payload?: Record<string, unknown>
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

  reconcile: (t: string, id: string, version: number) =>
    call<StocktakeDetail>(t, 'POST', `${one(id)}/reconcile`, { version }),

  listReconciliations: (
    t: string,
    id: string,
    filter: ReconciliationListFilter = {},
    signal?: AbortSignal,
  ) =>
    call<ReconciliationListResponse>(
      t,
      'GET',
      `${one(id)}/reconciliations${buildQuery({
        finding_type: filter.finding_type || undefined,
        action: filter.action || undefined,
        limit: filter.limit,
        offset: filter.offset,
      })}`,
      undefined,
      signal,
    ),

  updateReconciliation: (
    t: string,
    id: string,
    recId: string,
    input: UpdateReconciliationInput,
  ) =>
    call<ReconciliationItem>(
      t,
      'PATCH',
      `${one(id)}/reconciliations/${encodeURIComponent(recId)}`,
      input,
    ),

  submitApproval: (t: string, id: string, version: number) =>
    call<StocktakeDetail>(t, 'POST', `${one(id)}/submit-approval`, { version }),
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

export function formatFindingType(finding: FindingType, locale: Locale = 'id'): string {
  const idMap: Record<FindingType, string> = {
    SESUAI: 'Sesuai',
    PINDAH_LOKASI: 'Pindah Lokasi',
    TIDAK_DITEMUKAN: 'Tidak Ditemukan',
    TIDAK_TERDAFTAR: 'Tidak Terdaftar',
    KONDISI_BERBEDA: 'Kondisi Berbeda',
  }
  const enMap: Record<FindingType, string> = {
    SESUAI: 'Matched',
    PINDAH_LOKASI: 'Moved Location',
    TIDAK_DITEMUKAN: 'Missing',
    TIDAK_TERDAFTAR: 'Unregistered',
    KONDISI_BERBEDA: 'Condition Changed',
  }
  return (locale === 'en' ? enMap : idMap)[finding] ?? finding.replaceAll('_', ' ')
}

export function findingBadgeVariant(finding: FindingType): NonNullable<BadgeProps['variant']> {
  switch (finding) {
    case 'SESUAI':
      return 'success'
    case 'PINDAH_LOKASI':
      return 'info'
    case 'TIDAK_DITEMUKAN':
      return 'danger'
    case 'TIDAK_TERDAFTAR':
      return 'warning'
    case 'KONDISI_BERBEDA':
      return 'accent'
    default:
      return 'neutral'
  }
}

export function formatProposedAction(action: ProposedAction, locale: Locale = 'id'): string {
  const idMap: Record<ProposedAction, string> = {
    NONE: 'Tidak ada tindakan',
    MOVE_LOCATION: 'Mutasi lokasi',
    MARK_LOST: 'Tandai Hilang',
    REGISTER_ASSET: 'Registrasi aset baru',
    UPDATE_CONDITION: 'Ubah kondisi',
    CREATE_DAMAGE_REPORT: 'Buat laporan kerusakan',
    IGNORE: 'Abaikan',
  }
  const enMap: Record<ProposedAction, string> = {
    NONE: 'No action',
    MOVE_LOCATION: 'Move location',
    MARK_LOST: 'Mark as Lost',
    REGISTER_ASSET: 'Register new asset',
    UPDATE_CONDITION: 'Update condition',
    CREATE_DAMAGE_REPORT: 'Create damage report',
    IGNORE: 'Ignore',
  }
  return (locale === 'en' ? enMap : idMap)[action] ?? action.replaceAll('_', ' ')
}

export function formatDamageUrgency(urgency: DamageUrgency, locale: Locale = 'id'): string {
  const idMap: Record<DamageUrgency, string> = {
    LOW: 'Rendah',
    MEDIUM: 'Sedang',
    HIGH: 'Tinggi',
    CRITICAL: 'Kritis',
  }
  const enMap: Record<DamageUrgency, string> = {
    LOW: 'Low',
    MEDIUM: 'Medium',
    HIGH: 'High',
    CRITICAL: 'Critical',
  }
  return (locale === 'en' ? enMap : idMap)[urgency] ?? urgency
}

export function allowedActionsForFinding(finding: FindingType): readonly ProposedAction[] {
  switch (finding) {
    case 'SESUAI':
      return ['NONE']
    case 'PINDAH_LOKASI':
      return ['MOVE_LOCATION', 'IGNORE']
    case 'TIDAK_DITEMUKAN':
      return ['MARK_LOST', 'IGNORE']
    case 'TIDAK_TERDAFTAR':
      return ['REGISTER_ASSET', 'IGNORE']
    case 'KONDISI_BERBEDA':
      return ['UPDATE_CONDITION', 'CREATE_DAMAGE_REPORT', 'IGNORE']
    default:
      return ['IGNORE']
  }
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
        case 'no_approval_rule':
          return 'No active approval rule is configured for stocktake adjustments. Contact your administrator.'
        case 'busy':
          return 'This session is being modified by someone else. Please try again shortly.'
        case 'not_found':
          return 'Opname session not found or outside your site access scope.'
        case 'validation':
          if (Object.keys(err.fields).some((k) => k.includes('reconciliations') || k.includes('proposed_payload'))) {
            return 'Some reconciliation proposals are incomplete. Complete all required fields for "Register new asset" items before submitting.'
          }
          break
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
        case 'no_approval_rule':
          return 'Belum ada aturan approval aktif untuk penyesuaian stock opname. Hubungi administrator.'
        case 'busy':
          return 'Sesi opname sedang diproses pengguna lain. Coba lagi sebentar.'
        case 'not_found':
          return 'Sesi opname tidak ditemukan atau berada di luar cakupan site Anda.'
        case 'validation':
          if (Object.keys(err.fields).some((k) => k.includes('reconciliations') || k.includes('proposed_payload'))) {
            return 'Sebagian usulan rekonsiliasi belum lengkap. Lengkapi semua kolom wajib untuk usulan "Registrasi aset baru" sebelum mengajukan approval.'
          }
          break
      }
    }
  }
  return errorMessage(err, locale)
}
