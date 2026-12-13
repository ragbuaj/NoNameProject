import type { BadgeProps } from '@/components/ui/badge'
import type { Locale } from '@/i18n'
import { ApiError, call, errorMessage } from '@/org/api'

export const WORK_ORDER_TYPES = ['REPAIR', 'MAINTENANCE', 'INSPECTION', 'CALIBRATION'] as const
export type WorkOrderType = (typeof WORK_ORDER_TYPES)[number]

export const WORK_ORDER_PRIORITIES = ['LOW', 'MEDIUM', 'HIGH', 'CRITICAL'] as const
export type WorkOrderPriority = (typeof WORK_ORDER_PRIORITIES)[number]

export const WORK_ORDER_STATUSES = [
  'DRAFT',
  'MENUNGGU_APPROVAL',
  'DISETUJUI',
  'DIJADWALKAN',
  'DIKERJAKAN',
  'DITUNDA',
  'SELESAI',
  'DITUTUP',
] as const
export type WorkOrderStatus = (typeof WORK_ORDER_STATUSES)[number]

export const WORK_ORDER_STEPPER_STAGES: readonly WorkOrderStatus[] = [
  'DRAFT',
  'MENUNGGU_APPROVAL',
  'DISETUJUI',
  'DIJADWALKAN',
  'DIKERJAKAN',
  'SELESAI',
  'DITUTUP',
] as const

export const EXECUTOR_TYPES = ['INTERNAL', 'VENDOR'] as const
export type ExecutorType = (typeof EXECUTOR_TYPES)[number]

export const RETROACTIVE_APPROVAL_STATUSES = [
  'REQUIRED',
  'PENDING',
  'APPROVED',
  'REJECTED',
] as const
export type RetroactiveApprovalStatus = (typeof RETROACTIVE_APPROVAL_STATUSES)[number]

export interface WorkOrderTask {
  id: string
  seq: number
  title: string
  description: string
  is_completed: boolean
}

export interface WorkOrderPart {
  id: string
  part_name: string
  part_code: string
  asset_component_id: string | null
  planned_qty: string
  unit: string
  unit_cost: string
  notes: string
}

export interface WorkOrderTool {
  id: string
  tool_name: string
  tool_asset_id: string | null
  planned_qty: number
  notes: string
}

export interface WorkOrderLabor {
  id: string
  employee_id: string | null
  employee_name?: string | null
  role_label: string
  planned_minutes: number
  hourly_rate: string
  notes: string
}

export interface WorkOrderStatusHistoryItem {
  id: string
  from_status: WorkOrderStatus | null
  to_status: WorkOrderStatus
  actor_user_id: string | null
  actor_name?: string | null
  reason: string
  created_at: string
}

export interface WorkOrderSummary {
  id: string
  wo_no: string
  work_request_id: string | null
  job_template_id?: string | null
  job_template_code?: string
  job_template_name?: string
  asset_id: string
  asset_code: string
  asset_name: string
  company_id: string
  site_id: string
  site_name: string
  department_id: string | null
  department_name?: string | null
  title: string
  description: string
  wo_type: WorkOrderType
  priority: WorkOrderPriority
  is_emergency: boolean
  emergency_reason: string
  retroactive_approval_status: RetroactiveApprovalStatus | null
  retroactive_submitted_at: string | null
  retroactive_approved_at: string | null
  status: WorkOrderStatus
  executor_type: ExecutorType
  assigned_employee_id: string | null
  assigned_employee_name: string | null
  vendor_id: string | null
  vendor_name: string | null
  scheduled_start: string | null
  scheduled_end: string | null
  estimated_duration_minutes: number | null
  estimated_cost: string
  approved_estimated_cost: string | null
  current_approval_request_id: string | null
  hold_reason: string | null
  hold_timeout_hours: number | null
  hold_due_at: string | null
  hold_escalated_at: string | null
  created_by: string
  created_by_name: string | null
  version: number
  created_at: string
  updated_at: string
}

export interface WorkOrderDetail extends WorkOrderSummary {
  allowed_transitions: WorkOrderStatus[]
  tasks: WorkOrderTask[]
  parts: WorkOrderPart[]
  tools: WorkOrderTool[]
  labor: WorkOrderLabor[]
  status_history: WorkOrderStatusHistoryItem[]
}

export interface WorkOrderListResponse {
  items: WorkOrderSummary[]
  total: number
}

export interface WorkOrderFilter {
  status?: WorkOrderStatus | ''
  priority?: WorkOrderPriority | ''
  wo_type?: WorkOrderType | ''
  is_emergency?: 'true' | 'false' | ''
  retroactive_approval_status?: RetroactiveApprovalStatus | ''
  asset_id?: string
  site_id?: string
  work_request_id?: string
  search?: string
  limit?: number
  offset?: number
}

export type WorkOrderListFilter = WorkOrderFilter

export interface EmergencyReportSummary {
  total_emergency: number
  total_all_wo: number
  emergency_ratio_pct: number
  required_retroactive: number
  pending_retroactive: number
  approved_retroactive: number
  rejected_retroactive: number
}

export interface EmergencySiteSummary {
  site_id: string
  site_name: string
  emergency_count: number
  total_wo_count: number
  emergency_ratio_pct: number
  required_retroactive: number
  pending_retroactive: number
  approved_retroactive: number
  rejected_retroactive: number
}

export interface EmergencyReport {
  summary: EmergencyReportSummary
  by_site: EmergencySiteSummary[]
  items: WorkOrderSummary[]
  total: number
}

export interface EmergencyReportFilter {
  site_id?: string
  from?: string
  to?: string
  retroactive_approval_status?: RetroactiveApprovalStatus | ''
  limit?: number
  offset?: number
}

export interface WorkOrderTaskInput {
  seq?: number
  title: string
  description?: string
}

export interface WorkOrderPartInput {
  part_name: string
  part_code?: string
  asset_component_id?: string | null
  planned_qty: string
  unit?: string
  unit_cost: string
  notes?: string
}

export interface WorkOrderToolInput {
  tool_name: string
  tool_asset_id?: string | null
  planned_qty: number
  notes?: string
}

export interface WorkOrderLaborInput {
  employee_id?: string | null
  role_label?: string
  planned_minutes: number
  hourly_rate: string
  notes?: string
}

export interface WorkOrderPlanFields {
  title: string
  description?: string
  wo_type: WorkOrderType
  priority: WorkOrderPriority
  is_emergency?: boolean
  executor_type: ExecutorType
  assigned_employee_id?: string | null
  vendor_id?: string | null
  scheduled_start?: string | null
  scheduled_end?: string | null
  estimated_duration_minutes?: number | null
  estimated_cost?: string
  tasks?: WorkOrderTaskInput[]
  parts?: WorkOrderPartInput[]
  tools?: WorkOrderToolInput[]
  labor?: WorkOrderLaborInput[]
}

export interface CreateWorkOrderInput extends WorkOrderPlanFields {
  asset_id: string
  work_request_id?: string | null
  job_template_id?: string | null
  emergency_reason?: string
}

export type WorkOrderCreateInput = CreateWorkOrderInput

export interface UpdateWorkOrderInput extends WorkOrderPlanFields {
  version: number
}

export interface UpdateWorkOrderResponse {
  work_order: WorkOrderDetail
  reapproval_triggered: boolean
}

export interface TransitionWorkOrderInput {
  target_status: WorkOrderStatus
  version: number
  reason?: string
  scheduled_start?: string | null
  scheduled_end?: string | null
  hold_timeout_hours?: number | null
}

const base = '/api/v1/work-orders'
const one = (id: string) => `${base}/${encodeURIComponent(id)}`

function buildListQuery(filter: WorkOrderFilter): string {
  const params = new URLSearchParams()
  if (filter.status) params.set('status', filter.status)
  if (filter.priority) params.set('priority', filter.priority)
  if (filter.wo_type) params.set('wo_type', filter.wo_type)
  if (filter.is_emergency) params.set('is_emergency', filter.is_emergency)
  if (filter.retroactive_approval_status) {
    params.set('retroactive_approval_status', filter.retroactive_approval_status)
  }
  if (filter.asset_id) params.set('asset_id', filter.asset_id)
  if (filter.site_id) params.set('site_id', filter.site_id)
  if (filter.work_request_id) params.set('work_request_id', filter.work_request_id)
  if (filter.search && filter.search.trim()) params.set('search', filter.search.trim())
  if (filter.limit && filter.limit > 0) params.set('limit', String(filter.limit))
  if (filter.offset && filter.offset > 0) params.set('offset', String(filter.offset))
  const qs = params.toString()
  return qs ? `${base}?${qs}` : base
}

function buildEmergencyReportQuery(filter: EmergencyReportFilter): string {
  const params = new URLSearchParams()
  if (filter.site_id) params.set('site_id', filter.site_id)
  if (filter.from) params.set('from', filter.from)
  if (filter.to) params.set('to', filter.to)
  if (filter.retroactive_approval_status) {
    params.set('retroactive_approval_status', filter.retroactive_approval_status)
  }
  if (filter.limit && filter.limit > 0) params.set('limit', String(filter.limit))
  if (filter.offset && filter.offset > 0) params.set('offset', String(filter.offset))
  const qs = params.toString()
  return qs ? `${base}/emergency-report?${qs}` : `${base}/emergency-report`
}

export function listWorkOrders(
  token: string,
  filter: WorkOrderFilter = {},
  signal?: AbortSignal,
): Promise<WorkOrderListResponse> {
  return call<WorkOrderListResponse>(token, 'GET', buildListQuery(filter), undefined, signal)
}

export function getWorkOrder(
  token: string,
  id: string,
  signal?: AbortSignal,
): Promise<WorkOrderDetail> {
  return call<WorkOrderDetail>(token, 'GET', one(id), undefined, signal)
}

export function createWorkOrder(
  token: string,
  input: CreateWorkOrderInput,
  signal?: AbortSignal,
): Promise<WorkOrderDetail> {
  return call<WorkOrderDetail>(token, 'POST', base, input, signal)
}

export function updateWorkOrder(
  token: string,
  id: string,
  input: UpdateWorkOrderInput,
  signal?: AbortSignal,
): Promise<UpdateWorkOrderResponse> {
  return call<UpdateWorkOrderResponse>(token, 'PATCH', one(id), input, signal)
}

export function submitWorkOrder(
  token: string,
  id: string,
  version: number,
  signal?: AbortSignal,
): Promise<WorkOrderDetail> {
  return call<WorkOrderDetail>(token, 'POST', `${one(id)}/submit`, { version }, signal)
}

export function transitionWorkOrder(
  token: string,
  id: string,
  input: TransitionWorkOrderInput,
  signal?: AbortSignal,
): Promise<WorkOrderDetail> {
  return call<WorkOrderDetail>(token, 'POST', `${one(id)}/transition`, input, signal)
}

export function getEmergencyReport(
  token: string,
  filter: EmergencyReportFilter = {},
  signal?: AbortSignal,
): Promise<EmergencyReport> {
  return call<EmergencyReport>(token, 'GET', buildEmergencyReportQuery(filter), undefined, signal)
}

export const workOrderApi = {
  list: listWorkOrders,
  get: getWorkOrder,
  create: createWorkOrder,
  update: updateWorkOrder,
  submit: submitWorkOrder,
  transition: transitionWorkOrder,
  emergencyReport: getEmergencyReport,
}

const statusLabels: Record<WorkOrderStatus, { id: string; en: string }> = {
  DRAFT: { id: 'Draft', en: 'Draft' },
  MENUNGGU_APPROVAL: { id: 'Menunggu approval', en: 'Pending approval' },
  DISETUJUI: { id: 'Disetujui', en: 'Approved' },
  DIJADWALKAN: { id: 'Dijadwalkan', en: 'Scheduled' },
  DIKERJAKAN: { id: 'Dikerjakan', en: 'In progress' },
  DITUNDA: { id: 'Ditunda', en: 'On hold' },
  SELESAI: { id: 'Selesai', en: 'Completed' },
  DITUTUP: { id: 'Ditutup', en: 'Closed' },
}

export function formatWOStatus(status: WorkOrderStatus, locale: Locale = 'id'): string {
  const entry = statusLabels[status]
  return entry ? entry[locale] : status.replace(/_/g, ' ')
}

const typeLabels: Record<WorkOrderType, { id: string; en: string }> = {
  REPAIR: { id: 'Perbaikan', en: 'Repair' },
  MAINTENANCE: { id: 'Perawatan', en: 'Maintenance' },
  INSPECTION: { id: 'Inspeksi', en: 'Inspection' },
  CALIBRATION: { id: 'Kalibrasi', en: 'Calibration' },
}

export function formatWOType(woType: WorkOrderType, locale: Locale = 'id'): string {
  const entry = typeLabels[woType]
  return entry ? entry[locale] : woType
}

const priorityLabels: Record<WorkOrderPriority, { id: string; en: string }> = {
  LOW: { id: 'Rendah', en: 'Low' },
  MEDIUM: { id: 'Sedang', en: 'Medium' },
  HIGH: { id: 'Tinggi', en: 'High' },
  CRITICAL: { id: 'Kritis', en: 'Critical' },
}

export function formatWOPriority(priority: WorkOrderPriority, locale: Locale = 'id'): string {
  const entry = priorityLabels[priority]
  return entry ? entry[locale] : priority
}

const executorLabels: Record<ExecutorType, { id: string; en: string }> = {
  INTERNAL: { id: 'Teknisi internal', en: 'Internal technician' },
  VENDOR: { id: 'Vendor eksternal', en: 'External vendor' },
}

export function formatExecutorType(executorType: ExecutorType, locale: Locale = 'id'): string {
  const entry = executorLabels[executorType]
  return entry ? entry[locale] : executorType
}

export function woStatusBadgeVariant(status: WorkOrderStatus): BadgeProps['variant'] {
  switch (status) {
    case 'DRAFT':
      return 'neutral'
    case 'MENUNGGU_APPROVAL':
      return 'warning'
    case 'DISETUJUI':
      return 'info'
    case 'DIJADWALKAN':
      return 'accent'
    case 'DIKERJAKAN':
      return 'default'
    case 'DITUNDA':
      return 'danger'
    case 'SELESAI':
      return 'success'
    case 'DITUTUP':
      return 'secondary'
  }
}

export function woPriorityBadgeVariant(priority: WorkOrderPriority): BadgeProps['variant'] {
  switch (priority) {
    case 'CRITICAL':
      return 'danger'
    case 'HIGH':
      return 'warning'
    case 'MEDIUM':
      return 'info'
    case 'LOW':
      return 'neutral'
  }
}

const retroactiveStatusLabels: Record<RetroactiveApprovalStatus, { id: string; en: string }> = {
  REQUIRED: { id: 'Perlu approval retroaktif', en: 'Retroactive required' },
  PENDING: { id: 'Menunggu approval retroaktif', en: 'Retroactive pending' },
  APPROVED: { id: 'Retroaktif disetujui', en: 'Retroactive approved' },
  REJECTED: { id: 'Retroaktif ditolak', en: 'Retroactive rejected' },
}

export function formatRetroactiveStatus(
  status: RetroactiveApprovalStatus,
  locale: Locale = 'id',
): string {
  const entry = retroactiveStatusLabels[status]
  return entry ? entry[locale] : status.replace(/_/g, ' ')
}

export function retroactiveStatusVariant(
  status: RetroactiveApprovalStatus,
): BadgeProps['variant'] {
  switch (status) {
    case 'REQUIRED':
      return 'warning'
    case 'PENDING':
      return 'info'
    case 'APPROVED':
      return 'success'
    case 'REJECTED':
      return 'danger'
  }
}

export function workOrderFieldMessage(
  field: string,
  code: string | undefined,
  locale: Locale = 'id',
): string | undefined {
  if (!code) return undefined
  const en = locale === 'en'

  if (field === 'asset_id') {
    if (code === 'required') return en ? 'Select an asset.' : 'Pilih aset tujuan.'
    return en ? 'Selected asset is invalid or unavailable.' : 'Aset yang dipilih tidak valid atau tidak tersedia.'
  }
  if (field === 'title') {
    if (code === 'required') return en ? 'Work order title is required.' : 'Judul Work Order wajib diisi.'
    if (code === 'too_long') return en ? 'Title must be at most 200 characters.' : 'Judul maksimal 200 karakter.'
    return en ? 'Invalid work order title.' : 'Judul Work Order tidak valid.'
  }
  if (field === 'vendor_id') {
    if (code === 'required') return en ? 'Select a vendor when executor is Vendor.' : 'Pilih vendor saat pelaksana adalah Vendor.'
    return en ? 'Selected vendor is invalid.' : 'Vendor yang dipilih tidak valid.'
  }
  if (field === 'assigned_employee_id') {
    return en ? 'Selected technician is invalid.' : 'Teknisi yang dipilih tidak valid.'
  }
  if (field === 'scheduled_end') {
    return en ? 'Scheduled end must be on or after start.' : 'Tanggal selesai harus sama atau setelah tanggal mulai.'
  }
  if (field === 'estimated_duration_minutes') {
    return en
      ? 'Estimated duration must be a positive number of minutes.'
      : 'Estimasi durasi harus berupa angka lebih dari 0 menit.'
  }
  if (field === 'description') {
    if (code === 'too_long') return en ? 'Description is too long.' : 'Deskripsi terlalu panjang.'
    return en ? 'Invalid description.' : 'Deskripsi tidak valid.'
  }
  if (field === 'reason') {
    if (code === 'required') return en ? 'Hold reason is required.' : 'Alasan penundaan wajib diisi.'
    return en ? 'Invalid reason.' : 'Alasan tidak valid.'
  }
  if (field === 'emergency_reason') {
    if (code === 'required') {
      return en
        ? 'Emergency reason is required for emergency Work Orders.'
        : 'Alasan darurat wajib diisi untuk Work Order darurat.'
    }
    if (code === 'too_long') {
      return en
        ? 'Emergency reason must be at most 1000 characters.'
        : 'Alasan darurat maksimal 1000 karakter.'
    }
    return en ? 'Invalid emergency reason.' : 'Alasan darurat tidak valid.'
  }
  if (field === 'estimated_cost') {
    if (code === 'below_plan_total') {
      return en
        ? 'Estimated cost cannot be lower than the total of planned parts and labor.'
        : 'Estimasi biaya tidak boleh lebih rendah dari total rencana part dan teknisi.'
    }
    return en ? 'Estimated cost must be a valid non-negative number.' : 'Estimasi biaya harus berupa angka valid (≥ 0).'
  }
  if (field === 'tasks' || field.startsWith('tasks.')) {
    if (code === 'required') return en ? 'Task title is required.' : 'Judul tugas wajib diisi.'
    return en ? 'Check the task checklist items.' : 'Periksa kembali item checklist tugas.'
  }
  if (field === 'parts' || field.startsWith('parts.')) {
    return en ? 'Check the planned spare parts items.' : 'Periksa kembali item rencana spare part.'
  }
  if (field === 'tools' || field.startsWith('tools.')) {
    return en ? 'Check the planned tools items.' : 'Periksa kembali item rencana alat kerja.'
  }
  if (field === 'labor' || field.startsWith('labor.')) {
    return en ? 'Check the planned labor items.' : 'Periksa kembali item estimasi teknisi.'
  }
  return undefined
}

export function workOrderErrorMessage(err: unknown, locale: Locale = 'id'): string {
  if (err instanceof ApiError) {
    const en = locale === 'en'
    if (err.code === 'version_conflict') {
      return en
        ? 'This Work Order was updated by someone else. Please review the latest data.'
        : 'Work Order ini baru saja diperbarui oleh pengguna lain. Silakan tinjau data terbaru.'
    }
    if (err.code === 'invalid_transition') {
      return en
        ? 'This status transition is not allowed from the current status.'
        : 'Perubahan status ini tidak diizinkan dari status saat ini.'
    }
    if (err.code === 'invalid_status') {
      return en
        ? 'This action is not allowed in the current Work Order status.'
        : 'Aksi ini tidak diizinkan pada status Work Order saat ini.'
    }
    if (err.code === 'approval_controlled') {
      return en
        ? 'This status transition is controlled by the approval workflow.'
        : 'Perubahan status ini dikendalikan oleh alur approval.'
    }
    if (err.code === 'already_submitted') {
      return en
        ? 'This Work Order has already been submitted for approval.'
        : 'Work Order ini sudah diajukan untuk approval.'
    }
    if (err.code === 'approval_already_pending') {
      return en
        ? 'An approval request is already pending for this Work Order.'
        : 'Permintaan approval untuk Work Order ini masih menunggu keputusan.'
    }
    if (err.code === 'no_approval_rule') {
      return en
        ? 'No matching approval rule is configured for this Work Order.'
        : 'Belum ada aturan approval yang sesuai untuk Work Order ini.'
    }
    if (err.code === 'approval_escalated') {
      return en
        ? 'Approval for this Work Order has been escalated and requires supervisor action.'
        : 'Approval untuk Work Order ini telah dieskalasi dan memerlukan tindakan supervisor.'
    }
    if (err.code === 'self_approval') {
      return en
        ? 'You cannot approve a Work Order that you submitted yourself.'
        : 'Anda tidak dapat menyetujui Work Order yang Anda ajukan sendiri.'
    }
    if (err.code === 'work_request_not_verified') {
      return en
        ? 'The linked damage report has not been verified yet.'
        : 'Laporan kerusakan terkait belum diverifikasi.'
    }
    if (err.code === 'work_request_already_linked') {
      return en
        ? 'This damage report is already linked to another Work Order.'
        : 'Laporan kerusakan ini sudah terhubung ke Work Order lain.'
    }
    if (err.code === 'work_request_asset_mismatch') {
      return en
        ? 'The selected asset does not match the linked damage report.'
        : 'Aset yang dipilih tidak sesuai dengan laporan kerusakan terkait.'
    }
    if (err.code === 'employee_inactive') {
      return en
        ? 'The selected technician is inactive.'
        : 'Teknisi yang dipilih sudah tidak aktif.'
    }
    if (err.code === 'vendor_inactive') {
      return en
        ? 'The selected vendor is inactive.'
        : 'Vendor yang dipilih sudah tidak aktif.'
    }
    if (err.code === 'vendor_wrong_role') {
      return en
        ? 'The selected vendor does not have the Service provider role.'
        : 'Vendor yang dipilih tidak memiliki peran penyedia jasa.'
    }
    if (err.code === 'template_not_found') {
      return en
        ? 'The selected job template was not found.'
        : 'Template pekerjaan yang dipilih tidak ditemukan.'
    }
    if (err.code === 'template_inactive') {
      return en
        ? 'The selected job template is inactive. Choose an active template.'
        : 'Template pekerjaan yang dipilih sudah tidak aktif. Pilih template yang aktif.'
    }
    if (err.code === 'reason_required') {
      return en
        ? 'Please provide a reason before putting this Work Order on hold.'
        : 'Masukkan alasan sebelum menunda Work Order ini.'
    }
    if (err.code === 'retroactive_approval_required') {
      return en
        ? 'This emergency Work Order cannot be closed until retroactive approval is approved.'
        : 'Work Order darurat ini tidak dapat ditutup sebelum approval retroaktif disetujui.'
    }
    if (err.code === 'validation_failed') {
      const ordered = [
        'asset_id',
        'title',
        'emergency_reason',
        'vendor_id',
        'assigned_employee_id',
        'scheduled_end',
        'estimated_duration_minutes',
        'description',
        'estimated_cost',
        'reason',
      ]
      for (const f of ordered) {
        const msg = workOrderFieldMessage(f, err.fields[f], locale)
        if (msg) return msg
      }
      for (const [f, code] of Object.entries(err.fields)) {
        const msg = workOrderFieldMessage(f, code, locale)
        if (msg) return msg
      }
    }
  }
  return errorMessage(err, locale)
}
