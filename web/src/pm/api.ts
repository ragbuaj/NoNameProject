import { formatMeterValue } from '@/assets/api'
import type { Locale } from '@/i18n'
import { ApiError, call, errorMessage } from '@/org/api'

export type PMTargetType = 'ASSET' | 'CATEGORY'
export type PMTriggerType = 'TIME_FIXED' | 'TIME_FLOATING' | 'METER'
export type PMIntervalUnit = 'DAY' | 'MONTH'
export type PMPriority = 'LOW' | 'MEDIUM' | 'HIGH' | 'CRITICAL'

export const PM_TARGET_TYPES: readonly PMTargetType[] = ['ASSET', 'CATEGORY']
export const PM_TRIGGER_TYPES: readonly PMTriggerType[] = ['TIME_FIXED', 'TIME_FLOATING', 'METER']
export const PM_INTERVAL_UNITS: readonly PMIntervalUnit[] = ['DAY', 'MONTH']
export const PM_PRIORITIES: readonly PMPriority[] = ['LOW', 'MEDIUM', 'HIGH', 'CRITICAL']

export interface MaintenanceSchedule {
  id: string
  code: string
  name: string
  description: string
  target_type: PMTargetType
  asset_id: string | null
  asset_code?: string
  asset_name?: string
  category_id: string | null
  category_name?: string
  site_id: string | null
  site_name?: string
  department_id: string | null
  department_name?: string
  job_template_id: string
  job_template_code?: string
  job_template_name?: string
  trigger_type: PMTriggerType
  interval_value: number | null
  interval_unit: PMIntervalUnit | null
  lead_days: number
  anchor_date: string | null
  next_due_date: string | null
  last_completed_at: string | null
  meter_id: string | null
  meter_name: string
  meter_unit: string
  meter_interval: string | null
  meter_lead: string
  last_meter_value: string | null
  next_due_meter: string | null
  current_meter_value: string | null
  remaining_meter: string | null
  priority: PMPriority
  assigned_employee_id: string | null
  assigned_employee_name?: string
  vendor_id: string | null
  vendor_name?: string
  is_active: boolean
  is_overdue: boolean
  is_due_soon: boolean
  version: number
  created_by: string
  created_by_name?: string
  created_at: string
  updated_at: string
}

export interface MaintenanceScheduleSummary {
  total_active: number
  due_within_7_days: number
  overdue: number
  meter_based: number
}

export interface MaintenanceScheduleListFilter {
  q?: string
  target_type?: PMTargetType | ''
  trigger_type?: PMTriggerType | ''
  asset_id?: string
  category_id?: string
  site_id?: string
  active_only?: boolean
  limit?: number
  offset?: number
}

export interface MaintenanceScheduleListResponse {
  summary: MaintenanceScheduleSummary
  items: MaintenanceSchedule[]
  total: number
}

export interface MaintenanceScheduleCalendarEvent {
  schedule_id: string
  schedule_code: string
  schedule_name: string
  target_type: PMTargetType
  asset_id: string | null
  asset_code?: string
  asset_name?: string
  site_name?: string
  category_name?: string
  trigger_type: PMTriggerType
  job_template_code?: string
  job_template_name?: string
  priority: PMPriority
  date: string
  is_overdue: boolean
  is_due_soon: boolean
  is_projected: boolean
}

export interface MaintenanceScheduleCalendarResponse {
  from: string
  to: string
  items: MaintenanceScheduleCalendarEvent[]
}

export interface GeneratedPMWorkOrder {
  schedule_id: string
  schedule_code: string
  asset_id: string
  asset_code: string
  work_order_id: string
  work_order_no: string
  due_key: string
}

export interface GeneratePMWorkOrdersResponse {
  generated: GeneratedPMWorkOrder[]
  generated_count: number
  skipped_count: number
  checked_count: number
}

export interface MaintenanceScheduleInput {
  code: string
  name: string
  description?: string
  target_type: PMTargetType
  asset_id?: string | null
  category_id?: string | null
  job_template_id: string
  trigger_type: PMTriggerType
  interval_value?: number | null
  interval_unit?: PMIntervalUnit | null
  lead_days?: number
  anchor_date?: string | null
  next_due_date?: string | null
  meter_id?: string | null
  meter_name?: string
  meter_unit?: string
  meter_interval?: string | null
  meter_lead?: string
  last_meter_value?: string | null
  priority?: PMPriority
  assigned_employee_id?: string | null
  vendor_id?: string | null
  is_active?: boolean
}

export interface MaintenanceScheduleUpdateInput extends MaintenanceScheduleInput {
  version: number
}

const base = '/api/v1/maintenance-schedules'
const one = (id: string) => `${base}/${encodeURIComponent(id)}`

function buildListQuery(filter: MaintenanceScheduleListFilter): string {
  const params = new URLSearchParams()
  if (filter.q && filter.q.trim()) params.set('q', filter.q.trim())
  if (filter.target_type) params.set('target_type', filter.target_type)
  if (filter.trigger_type) params.set('trigger_type', filter.trigger_type)
  if (filter.asset_id) params.set('asset_id', filter.asset_id)
  if (filter.category_id) params.set('category_id', filter.category_id)
  if (filter.site_id) params.set('site_id', filter.site_id)
  if (filter.active_only !== undefined) {
    params.set('is_active', filter.active_only ? 'true' : 'false')
  }
  if (filter.limit && filter.limit > 0) params.set('limit', String(filter.limit))
  if (filter.offset && filter.offset > 0) params.set('offset', String(filter.offset))
  const qs = params.toString()
  return qs ? `${base}?${qs}` : base
}

export const pmApi = {
  list(
    token: string,
    filter: MaintenanceScheduleListFilter = {},
    signal?: AbortSignal,
  ): Promise<MaintenanceScheduleListResponse> {
    return call<MaintenanceScheduleListResponse>(token, 'GET', buildListQuery(filter), undefined, signal)
  },

  get(token: string, id: string, signal?: AbortSignal): Promise<MaintenanceSchedule> {
    return call<MaintenanceSchedule>(token, 'GET', one(id), undefined, signal)
  },

  calendar(
    token: string,
    range: { from: string; to: string },
    signal?: AbortSignal,
  ): Promise<MaintenanceScheduleCalendarResponse> {
    const params = new URLSearchParams({ from: range.from, to: range.to })
    return call<MaintenanceScheduleCalendarResponse>(
      token,
      'GET',
      `${base}/calendar?${params.toString()}`,
      undefined,
      signal,
    )
  },

  create(
    token: string,
    body: MaintenanceScheduleInput,
    signal?: AbortSignal,
  ): Promise<MaintenanceSchedule> {
    return call<MaintenanceSchedule>(token, 'POST', base, body, signal)
  },

  update(
    token: string,
    id: string,
    body: MaintenanceScheduleUpdateInput,
    signal?: AbortSignal,
  ): Promise<MaintenanceSchedule> {
    return call<MaintenanceSchedule>(token, 'PATCH', one(id), body, signal)
  },

  setActive(
    token: string,
    id: string,
    version: number,
    isActive: boolean,
    signal?: AbortSignal,
  ): Promise<MaintenanceSchedule> {
    return call<MaintenanceSchedule>(
      token,
      'PATCH',
      `${one(id)}/active`,
      { version, is_active: isActive },
      signal,
    )
  },

  generate(token: string, signal?: AbortSignal): Promise<GeneratePMWorkOrdersResponse> {
    return call<GeneratePMWorkOrdersResponse>(token, 'POST', `${base}/generate`, undefined, signal)
  },
}

export function formatTriggerType(type: PMTriggerType, locale: Locale = 'id'): string {
  const en = locale === 'en'
  switch (type) {
    case 'TIME_FIXED':
      return en ? 'Time · Fixed' : 'Waktu · Tetap'
    case 'TIME_FLOATING':
      return en ? 'Time · Floating' : 'Waktu · Mengambang'
    case 'METER':
      return en ? 'Meter-based' : 'Berbasis Meter'
  }
}

export function formatTargetType(type: PMTargetType, locale: Locale = 'id'): string {
  const en = locale === 'en'
  switch (type) {
    case 'ASSET':
      return en ? 'Per Asset' : 'Per Aset'
    case 'CATEGORY':
      return en ? 'Per Category' : 'Per Kategori'
  }
}

export function formatIntervalUnit(unit: PMIntervalUnit, count: number, locale: Locale = 'id'): string {
  if (locale === 'en') {
    if (unit === 'DAY') return count === 1 ? 'day' : 'days'
    return count === 1 ? 'month' : 'months'
  }
  return unit === 'DAY' ? 'hari' : 'bulan'
}

export function formatInterval(schedule: Pick<
  MaintenanceSchedule,
  'trigger_type' | 'interval_value' | 'interval_unit' | 'meter_interval' | 'meter_unit'
>, locale: Locale = 'id'): string {
  const en = locale === 'en'
  if (schedule.trigger_type === 'METER') {
    if (!schedule.meter_interval) return '—'
    const formatted = formatMeterValue(schedule.meter_interval, locale)
    const unit = schedule.meter_unit ? ` ${schedule.meter_unit}` : ''
    return en ? `Every ${formatted}${unit}` : `Setiap ${formatted}${unit}`
  }
  if (schedule.interval_value == null || !schedule.interval_unit) return '—'
  const unitLabel = formatIntervalUnit(schedule.interval_unit, schedule.interval_value, locale)
  return en
    ? `Every ${schedule.interval_value} ${unitLabel}`
    : `Setiap ${schedule.interval_value} ${unitLabel}`
}

export function formatPMPriority(priority: PMPriority, locale: Locale = 'id'): string {
  const en = locale === 'en'
  switch (priority) {
    case 'LOW':
      return en ? 'Low' : 'Rendah'
    case 'MEDIUM':
      return en ? 'Medium' : 'Sedang'
    case 'HIGH':
      return en ? 'High' : 'Tinggi'
    case 'CRITICAL':
      return en ? 'Critical' : 'Kritis'
  }
}

export function pmPriorityBadgeVariant(
  priority: PMPriority,
): 'neutral' | 'info' | 'warning' | 'danger' {
  switch (priority) {
    case 'LOW':
      return 'neutral'
    case 'MEDIUM':
      return 'info'
    case 'HIGH':
      return 'warning'
    case 'CRITICAL':
      return 'danger'
  }
}

/** Computes progress ratio (0..100) for meter-based schedules when current & next due meter exist. */
export function computeMeterProgress(schedule: Pick<
  MaintenanceSchedule,
  'trigger_type' | 'current_meter_value' | 'last_meter_value' | 'next_due_meter' | 'meter_interval'
>): number | null {
  if (schedule.trigger_type !== 'METER') return null
  if (!schedule.current_meter_value || !schedule.next_due_meter) return null
  const current = Number(schedule.current_meter_value)
  const nextDue = Number(schedule.next_due_meter)
  const interval = schedule.meter_interval ? Number(schedule.meter_interval) : NaN
  const baseline =
    schedule.last_meter_value !== null && schedule.last_meter_value !== ''
      ? Number(schedule.last_meter_value)
      : Number.isFinite(interval)
        ? nextDue - interval
        : 0
  if (!Number.isFinite(current) || !Number.isFinite(nextDue) || !Number.isFinite(baseline)) {
    return null
  }
  const span = nextDue - baseline
  if (span <= 0) return current >= nextDue ? 100 : 0
  const raw = ((current - baseline) / span) * 100
  return Math.max(0, Math.min(100, Math.round(raw)))
}

export function pmFieldMessage(
  field: string,
  code: string | undefined,
  locale: Locale = 'id',
): string | undefined {
  if (!code) return undefined
  const en = locale === 'en'

  switch (field) {
    case 'code':
      if (code === 'required') return en ? 'Schedule code is required.' : 'Kode jadwal wajib diisi.'
      if (code === 'too_long') return en ? 'Schedule code must be at most 64 characters.' : 'Kode jadwal maksimal 64 karakter.'
      if (code === 'taken' || code === 'code_taken' || code === 'duplicate') {
        return en ? 'This schedule code is already in use.' : 'Kode jadwal sudah digunakan.'
      }
      return en ? 'Invalid schedule code.' : 'Kode jadwal tidak valid.'
    case 'name':
      if (code === 'required') return en ? 'Schedule name is required.' : 'Nama jadwal wajib diisi.'
      if (code === 'too_long') return en ? 'Schedule name must be at most 200 characters.' : 'Nama jadwal maksimal 200 karakter.'
      return en ? 'Invalid schedule name.' : 'Nama jadwal tidak valid.'
    case 'description':
      if (code === 'too_long') return en ? 'Description is too long.' : 'Deskripsi terlalu panjang.'
      return en ? 'Invalid description.' : 'Deskripsi tidak valid.'
    case 'target_type':
      return en ? 'Invalid target type.' : 'Tipe target tidak valid.'
    case 'asset_id':
      if (code === 'required') return en ? 'Select an asset.' : 'Pilih aset terlebih dahulu.'
      if (code === 'not_found') return en ? 'Selected asset was not found.' : 'Aset yang dipilih tidak ditemukan.'
      return en ? 'Selected asset is invalid.' : 'Aset yang dipilih tidak valid.'
    case 'category_id':
      if (code === 'required') return en ? 'Select an asset category.' : 'Pilih kategori aset terlebih dahulu.'
      if (code === 'not_found') return en ? 'Selected category was not found.' : 'Kategori aset yang dipilih tidak ditemukan.'
      if (code === 'inactive') return en ? 'Selected category is inactive.' : 'Kategori aset yang dipilih sudah tidak aktif.'
      return en ? 'Selected category is invalid.' : 'Kategori aset yang dipilih tidak valid.'
    case 'job_template_id':
      if (code === 'required') return en ? 'Select a job template.' : 'Pilih template pekerjaan terlebih dahulu.'
      if (code === 'not_found') return en ? 'Selected job template was not found.' : 'Template pekerjaan tidak ditemukan.'
      if (code === 'inactive') return en ? 'Selected job template is inactive.' : 'Template pekerjaan sudah nonaktif.'
      return en ? 'Selected job template is invalid.' : 'Template pekerjaan tidak valid.'
    case 'trigger_type':
      return en ? 'Invalid trigger type.' : 'Tipe pemicu tidak valid.'
    case 'interval_value':
      if (code === 'required') return en ? 'Interval value is required.' : 'Nilai interval wajib diisi.'
      if (code === 'out_of_range') return en ? 'Interval must be between 1 and 3,650.' : 'Interval harus antara 1 sampai 3.650.'
      return en ? 'Invalid interval value.' : 'Nilai interval tidak valid.'
    case 'interval_unit':
      if (code === 'required') return en ? 'Interval unit is required.' : 'Satuan interval wajib dipilih.'
      return en ? 'Invalid interval unit.' : 'Satuan interval tidak valid.'
    case 'anchor_date':
      if (code === 'required') return en ? 'Anchor date is required.' : 'Tanggal acuan wajib dipilih.'
      return en ? 'Invalid anchor date.' : 'Tanggal acuan tidak valid.'
    case 'lead_days':
      if (code === 'out_of_range') return en ? 'Lead days must be between 0 and 365.' : 'Hari persiapan harus antara 0 sampai 365.'
      return en ? 'Invalid lead days.' : 'Hari persiapan tidak valid.'
    case 'meter_id':
      if (code === 'required') return en ? 'Select a meter for this asset.' : 'Pilih meter aset terlebih dahulu.'
      if (code === 'not_found' || code === 'mismatch') {
        return en ? 'Selected meter does not belong to this asset.' : 'Meter tidak ditemukan pada aset ini.'
      }
      return en ? 'Invalid meter.' : 'Meter tidak valid.'
    case 'meter_name':
      if (code === 'required') return en ? 'Meter name is required.' : 'Nama meter wajib diisi.'
      if (code === 'too_long') return en ? 'Meter name must be at most 60 characters.' : 'Nama meter maksimal 60 karakter.'
      return en ? 'Invalid meter name.' : 'Nama meter tidak valid.'
    case 'meter_unit':
      if (code === 'required') return en ? 'Meter unit is required.' : 'Satuan meter wajib diisi.'
      if (code === 'too_long') return en ? 'Meter unit must be at most 12 characters.' : 'Satuan meter maksimal 12 karakter.'
      return en ? 'Invalid meter unit.' : 'Satuan meter tidak valid.'
    case 'meter_interval':
      if (code === 'required') return en ? 'Meter interval is required.' : 'Interval meter wajib diisi.'
      return en
        ? 'Enter a positive number with up to 2 decimals (e.g. 500).'
        : 'Masukkan angka positif dengan maksimal 2 desimal (contoh: 500).'
    case 'meter_lead':
      return en
        ? 'Enter a non-negative number with up to 2 decimals.'
        : 'Masukkan angka 0 atau lebih dengan maksimal 2 desimal.'
    case 'last_meter_value':
      return en
        ? 'Enter a non-negative number with up to 2 decimals.'
        : 'Masukkan angka 0 atau lebih dengan maksimal 2 desimal.'
    case 'priority':
      return en ? 'Invalid priority.' : 'Prioritas tidak valid.'
    case 'assigned_employee_id':
      return en ? 'Selected employee is invalid.' : 'Pegawai yang dipilih tidak valid.'
    case 'vendor_id':
      return en ? 'Selected vendor is invalid.' : 'Vendor yang dipilih tidak valid.'
    default:
      return undefined
  }
}

export function pmErrorMessage(err: unknown, locale: Locale = 'id'): string {
  if (err instanceof ApiError) {
    const en = locale === 'en'
    if (err.code === 'code_taken' || err.code === 'duplicate_code') {
      return en
        ? 'A maintenance schedule with this code already exists.'
        : 'Jadwal perawatan dengan kode tersebut sudah ada.'
    }
    if (err.code === 'version_conflict') {
      return en
        ? 'This schedule was updated by another user. Please review the latest data.'
        : 'Jadwal perawatan ini baru saja diperbarui oleh pengguna lain. Silakan tinjau data terbaru.'
    }
    if (err.code === 'not_found') {
      return en ? 'Maintenance schedule not found.' : 'Jadwal perawatan tidak ditemukan.'
    }
    if (err.code === 'forbidden') {
      return en
        ? 'You do not have permission for this maintenance schedule action.'
        : 'Anda tidak memiliki izin untuk tindakan jadwal perawatan ini.'
    }
    if (err.code === 'busy') {
      return en
        ? 'The service is currently busy. Please try again shortly.'
        : 'Layanan sedang sibuk. Silakan coba lagi sebentar.'
    }
    if (err.code === 'validation_failed') {
      const ordered = [
        'code',
        'name',
        'target_type',
        'asset_id',
        'category_id',
        'job_template_id',
        'trigger_type',
        'interval_value',
        'interval_unit',
        'anchor_date',
        'lead_days',
        'meter_id',
        'meter_name',
        'meter_unit',
        'meter_interval',
        'meter_lead',
        'last_meter_value',
        'priority',
        'assigned_employee_id',
        'vendor_id',
        'description',
      ]
      for (const f of ordered) {
        const msg = pmFieldMessage(f, err.fields[f], locale)
        if (msg) return msg
      }
      for (const [f, code] of Object.entries(err.fields)) {
        const msg = pmFieldMessage(f, code, locale)
        if (msg) return msg
      }
    }
  }
  return errorMessage(err, locale)
}
