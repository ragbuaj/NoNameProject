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

export const COMPONENT_ACTIONS = ['INSTALL', 'REMOVE'] as const
export type ComponentAction = (typeof COMPONENT_ACTIONS)[number]

export const WORK_ORDER_PHOTO_PHASES = ['BEFORE', 'AFTER'] as const
export type WorkOrderPhotoPhase = (typeof WORK_ORDER_PHOTO_PHASES)[number]

export type WorkOrderPhotoStatus = 'PENDING' | 'READY'

export const ALLOWED_WO_PHOTO_TYPES = ['image/jpeg', 'image/png', 'image/webp'] as const
export const MAX_WO_PHOTO_BYTES = 10 * 1024 * 1024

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
  actual_qty?: string
  unit: string
  unit_cost: string
  component_action?: ComponentAction | null
  component_event_recorded?: boolean
  notes: string
}

export const TOOL_STATUSES = [
  'RENCANA',
  'DIPESAN',
  'DIPINJAM',
  'DIKEMBALIKAN',
  'DIBATALKAN',
] as const
export type ToolStatus = (typeof TOOL_STATUSES)[number]

export interface WorkOrderTool {
  id: string
  tool_name: string
  tool_asset_id: string | null
  tool_asset_code?: string
  tool_asset_name?: string
  planned_qty: number
  status?: ToolStatus
  reserved_from?: string | null
  reserved_until?: string | null
  borrower_employee_id?: string | null
  borrower_name?: string
  checked_out_at?: string | null
  checked_out_by?: string | null
  returned_at?: string | null
  returned_by?: string | null
  return_condition_id?: string | null
  return_condition_name?: string
  return_notes?: string
  notes: string
}

export interface WorkOrderToolResult {
  tool: WorkOrderTool
  version: number
}

export interface ToolLoanSummary {
  total_loaned: number
  total_overdue: number
  total_reserved: number
}

export interface ToolLoanItem extends WorkOrderTool {
  work_order_id: string
  work_order_no: string
  work_order_title: string
  work_order_status: WorkOrderStatus
  site_id: string
  site_name: string
  is_overdue: boolean
}

export interface ToolLoanListResponse {
  summary: ToolLoanSummary
  items: ToolLoanItem[]
  total: number
}

export interface ToolLoanFilter {
  status?: ToolStatus | 'ALL' | ''
  tool_asset_id?: string
  site_id?: string
  overdue_only?: boolean
  q?: string
  limit?: number
  offset?: number
}

export interface ToolScheduleEntry {
  id: string
  work_order_id: string
  work_order_no: string
  status: ToolStatus
  reserved_from: string
  reserved_until: string
}

export interface ToolScheduleResponse {
  tool_asset_id?: string
  items: ToolScheduleEntry[]
}

export interface ReserveWorkOrderToolInput {
  tool_id?: string
  tool_asset_id: string
  reserved_from: string
  reserved_until: string
  borrower_employee_id?: string | null
  notes?: string
}

export interface CheckoutWorkOrderToolInput {
  borrower_employee_id?: string | null
  notes?: string
}

export interface ReturnWorkOrderToolInput {
  return_condition_id?: string | null
  return_notes?: string
}

export interface WorkOrderLabor {
  id: string
  employee_id: string | null
  employee_name?: string | null
  role_label: string
  planned_minutes: number
  actual_minutes?: number
  timer_started_at?: string | null
  hourly_rate: string
  notes: string
}

export interface WorkOrderPhoto {
  id: string
  phase: WorkOrderPhotoPhase
  file_name: string
  content_type: string
  size_bytes: number
  status: WorkOrderPhotoStatus
  uploaded_by: string
  created_at: string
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
  failure_symptom_id?: string | null
  failure_symptom_code?: string | null
  failure_symptom_name?: string | null
  failure_cause_id?: string | null
  failure_cause_code?: string | null
  failure_cause_name?: string | null
  failure_action_id?: string | null
  failure_action_code?: string | null
  failure_action_name?: string | null
  post_work_condition_id?: string | null
  post_work_condition_code?: string | null
  post_work_condition_name?: string | null
  completion_notes?: string | null
  started_at?: string | null
  completed_at?: string | null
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
  photos?: WorkOrderPhoto[]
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

export interface ToggleTaskResponse {
  task: WorkOrderTask
  version: number
}

export interface RecordActualPartInput {
  part_id?: string | null
  part_name?: string
  part_code?: string
  asset_component_id?: string | null
  actual_qty: string
  unit?: string
  unit_cost?: string
  component_action?: ComponentAction | null
  notes?: string
}

export interface RecordActualPartResponse {
  part: WorkOrderPart
  version: number
}

export interface RecordActualLaborInput {
  labor_id?: string | null
  employee_id?: string | null
  role_label?: string
  actual_minutes: number
  notes?: string
}

export interface RecordActualLaborResponse {
  labor: WorkOrderLabor
  version: number
}

export type LaborTimerAction = 'START' | 'PAUSE'

export interface ControlLaborTimerInput {
  action: LaborTimerAction
  labor_id?: string | null
  employee_id?: string | null
}

export interface ControlLaborTimerResponse {
  labor: WorkOrderLabor
  version: number
}

export interface RequestPhotoUploadInput {
  phase: WorkOrderPhotoPhase
  file_name: string
  content_type: string
  size_bytes: number
}

export interface RequestPhotoUploadResponse {
  photo: WorkOrderPhoto
  upload_url: string
  expires_in: number
}

export interface CompletePhotoUploadResponse {
  photo: WorkOrderPhoto
  version: number
}

export interface PhotoDownloadUrlResponse {
  url: string
  expires_in: number
}

export interface UpdateExecutionInput {
  version: number
  failure_symptom_id?: string | null
  failure_cause_id?: string | null
  failure_action_id?: string | null
  post_work_condition_id?: string | null
  completion_notes?: string
}

export function resolveWoPhotoContentType(file: File): string {
  if (file.type) return file.type
  const lower = file.name.toLowerCase()
  if (lower.endsWith('.jpg') || lower.endsWith('.jpeg')) return 'image/jpeg'
  if (lower.endsWith('.png')) return 'image/png'
  if (lower.endsWith('.webp')) return 'image/webp'
  return ''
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

export function toggleTask(
  token: string,
  woId: string,
  taskId: string,
  isCompleted: boolean,
  signal?: AbortSignal,
): Promise<ToggleTaskResponse> {
  return call<ToggleTaskResponse>(
    token,
    'PATCH',
    `${one(woId)}/tasks/${encodeURIComponent(taskId)}`,
    { is_completed: isCompleted },
    signal,
  )
}

export function recordActualPart(
  token: string,
  woId: string,
  input: RecordActualPartInput,
  signal?: AbortSignal,
): Promise<RecordActualPartResponse> {
  return call<RecordActualPartResponse>(token, 'POST', `${one(woId)}/parts/actual`, input, signal)
}

export function recordActualLabor(
  token: string,
  woId: string,
  input: RecordActualLaborInput,
  signal?: AbortSignal,
): Promise<RecordActualLaborResponse> {
  return call<RecordActualLaborResponse>(token, 'POST', `${one(woId)}/labor/actual`, input, signal)
}

export function controlLaborTimer(
  token: string,
  woId: string,
  input: ControlLaborTimerInput,
  signal?: AbortSignal,
): Promise<ControlLaborTimerResponse> {
  return call<ControlLaborTimerResponse>(token, 'POST', `${one(woId)}/labor/timer`, input, signal)
}

export function requestPhotoUpload(
  token: string,
  woId: string,
  input: RequestPhotoUploadInput,
  signal?: AbortSignal,
): Promise<RequestPhotoUploadResponse> {
  return call<RequestPhotoUploadResponse>(
    token,
    'POST',
    `${one(woId)}/photos/upload`,
    input,
    signal,
  )
}

export function completePhotoUpload(
  token: string,
  woId: string,
  photoId: string,
  signal?: AbortSignal,
): Promise<CompletePhotoUploadResponse> {
  return call<CompletePhotoUploadResponse>(
    token,
    'POST',
    `${one(woId)}/photos/${encodeURIComponent(photoId)}/complete`,
    {},
    signal,
  )
}

export function getPhotoDownloadUrl(
  token: string,
  woId: string,
  photoId: string,
  signal?: AbortSignal,
): Promise<PhotoDownloadUrlResponse> {
  return call<PhotoDownloadUrlResponse>(
    token,
    'GET',
    `${one(woId)}/photos/${encodeURIComponent(photoId)}/download`,
    undefined,
    signal,
  )
}

export async function uploadWorkOrderPhoto(
  token: string,
  woId: string,
  phase: WorkOrderPhotoPhase,
  file: File,
  signal?: AbortSignal,
): Promise<CompletePhotoUploadResponse> {
  const contentType = resolveWoPhotoContentType(file)
  const ticket = await requestPhotoUpload(
    token,
    woId,
    {
      phase,
      file_name: file.name,
      content_type: contentType,
      size_bytes: file.size,
    },
    signal,
  )
  const put = await fetch(ticket.upload_url, {
    method: 'PUT',
    headers: { 'Content-Type': contentType },
    body: file,
    signal,
  })
  if (!put.ok) {
    throw new ApiError(put.status, 'upload_failed')
  }
  return completePhotoUpload(token, woId, ticket.photo.id, signal)
}

export function updateExecution(
  token: string,
  woId: string,
  input: UpdateExecutionInput,
  signal?: AbortSignal,
): Promise<WorkOrderDetail> {
  return call<WorkOrderDetail>(token, 'PATCH', `${one(woId)}/execution`, input, signal)
}

export function listToolLoans(
  token: string,
  params: ToolLoanFilter = {},
  signal?: AbortSignal,
): Promise<ToolLoanListResponse> {
  const qs = new URLSearchParams()
  if (params.status) qs.set('status', params.status)
  if (params.tool_asset_id) qs.set('tool_asset_id', params.tool_asset_id)
  if (params.site_id) qs.set('site_id', params.site_id)
  if (params.overdue_only) qs.set('overdue_only', 'true')
  if (params.q && params.q.trim()) qs.set('q', params.q.trim())
  if (params.limit && params.limit > 0) qs.set('limit', String(params.limit))
  if (params.offset && params.offset > 0) qs.set('offset', String(params.offset))
  const query = qs.toString()
  return call<ToolLoanListResponse>(
    token,
    'GET',
    query ? `${base}/tools/loans?${query}` : `${base}/tools/loans`,
    undefined,
    signal,
  )
}

export function listToolSchedule(
  token: string,
  toolAssetId: string,
  params: { from?: string; to?: string } = {},
  signal?: AbortSignal,
): Promise<ToolScheduleResponse> {
  const qs = new URLSearchParams()
  if (params.from) qs.set('from', params.from)
  if (params.to) qs.set('to', params.to)
  const query = qs.toString()
  const path = `${base}/tools/${encodeURIComponent(toolAssetId)}/schedule`
  return call<ToolScheduleResponse>(token, 'GET', query ? `${path}?${query}` : path, undefined, signal)
}

export function reserveWorkOrderTool(
  token: string,
  woId: string,
  body: ReserveWorkOrderToolInput,
  signal?: AbortSignal,
): Promise<WorkOrderToolResult> {
  return call<WorkOrderToolResult>(token, 'POST', `${one(woId)}/tools/reserve`, body, signal)
}

export function cancelWorkOrderTool(
  token: string,
  woId: string,
  toolId: string,
  signal?: AbortSignal,
): Promise<WorkOrderToolResult> {
  return call<WorkOrderToolResult>(
    token,
    'POST',
    `${one(woId)}/tools/${encodeURIComponent(toolId)}/cancel`,
    {},
    signal,
  )
}

export function checkoutWorkOrderTool(
  token: string,
  woId: string,
  toolId: string,
  body: CheckoutWorkOrderToolInput = {},
  signal?: AbortSignal,
): Promise<WorkOrderToolResult> {
  return call<WorkOrderToolResult>(
    token,
    'POST',
    `${one(woId)}/tools/${encodeURIComponent(toolId)}/checkout`,
    body,
    signal,
  )
}

export function returnWorkOrderTool(
  token: string,
  woId: string,
  toolId: string,
  body: ReturnWorkOrderToolInput = {},
  signal?: AbortSignal,
): Promise<WorkOrderToolResult> {
  return call<WorkOrderToolResult>(
    token,
    'POST',
    `${one(woId)}/tools/${encodeURIComponent(toolId)}/return`,
    body,
    signal,
  )
}

export const workOrderApi = {
  list: listWorkOrders,
  get: getWorkOrder,
  create: createWorkOrder,
  update: updateWorkOrder,
  submit: submitWorkOrder,
  transition: transitionWorkOrder,
  emergencyReport: getEmergencyReport,
  toggleTask,
  recordActualPart,
  recordActualLabor,
  controlLaborTimer,
  requestPhotoUpload,
  completePhotoUpload,
  getPhotoDownloadUrl,
  uploadPhoto: uploadWorkOrderPhoto,
  updateExecution,
  listToolLoans,
  listToolSchedule,
  reserveTool: reserveWorkOrderTool,
  cancelTool: cancelWorkOrderTool,
  checkoutTool: checkoutWorkOrderTool,
  returnTool: returnWorkOrderTool,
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

const toolStatusLabels: Record<ToolStatus, { id: string; en: string }> = {
  RENCANA: { id: 'Rencana', en: 'Planned' },
  DIPESAN: { id: 'Dipesan', en: 'Reserved' },
  DIPINJAM: { id: 'Dipinjam', en: 'Checked Out' },
  DIKEMBALIKAN: { id: 'Dikembalikan', en: 'Returned' },
  DIBATALKAN: { id: 'Dibatalkan', en: 'Cancelled' },
}

export function formatToolStatus(status: ToolStatus | undefined, locale: Locale = 'id'): string {
  const key = status ?? 'RENCANA'
  const entry = toolStatusLabels[key]
  return entry ? entry[locale] : key.replace(/_/g, ' ')
}

export function toolStatusBadgeVariant(status: ToolStatus | undefined): BadgeProps['variant'] {
  switch (status ?? 'RENCANA') {
    case 'RENCANA':
      return 'neutral'
    case 'DIPESAN':
      return 'warning'
    case 'DIPINJAM':
      return 'info'
    case 'DIKEMBALIKAN':
      return 'success'
    case 'DIBATALKAN':
      return 'secondary'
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
  if (field === 'actual_qty') {
    return en
      ? 'Actual quantity must be a positive number (up to 3 decimals).'
      : 'Jumlah aktual harus berupa angka lebih dari 0 (maksimal 3 desimal).'
  }
  if (field === 'part_name') {
    if (code === 'required') return en ? 'Part name is required.' : 'Nama part wajib diisi.'
    if (code === 'too_long') return en ? 'Part name is too long.' : 'Nama part terlalu panjang.'
    return en ? 'Invalid part name.' : 'Nama part tidak valid.'
  }
  if (field === 'asset_component_id' || field === 'component_action') {
    if (code === 'already_installed') {
      return en
        ? 'This component is already installed on an asset.'
        : 'Komponen ini sudah terpasang pada aset.'
    }
    if (code === 'not_installed') {
      return en
        ? 'This component is not currently installed on this asset.'
        : 'Komponen ini tidak sedang terpasang pada aset ini.'
    }
    if (code === 'already_recorded') {
      return en
        ? 'Component install/remove event was already recorded for this part.'
        : 'Riwayat pasang/lepas komponen sudah tercatat untuk part ini.'
    }
    if (code === 'different_site') {
      return en
        ? 'Component asset must belong to the same site as the parent asset.'
        : 'Aset komponen harus berada di site yang sama dengan aset induk.'
    }
    if (code === 'cycle') {
      return en
        ? 'Cannot install this component because it would create a hierarchy cycle.'
        : 'Komponen tidak dapat dipasang karena akan membentuk siklus hierarki aset.'
    }
    if (code === 'required') {
      return en
        ? 'Select a component asset for install/remove action.'
        : 'Pilih aset komponen untuk aksi pasang/lepas.'
    }
    return en ? 'Selected component asset or action is invalid.' : 'Aset komponen atau aksi yang dipilih tidak valid.'
  }
  if (field === 'actual_minutes') {
    return en
      ? 'Actual duration must be a positive number of minutes.'
      : 'Durasi aktual harus berupa angka lebih dari 0 menit.'
  }
  if (field === 'file_name') {
    if (code === 'required') return en ? 'File name is required.' : 'Nama file wajib diisi.'
    if (code === 'too_long') return en ? 'File name is too long.' : 'Nama file terlalu panjang.'
    return en ? 'Invalid file name.' : 'Nama file tidak valid.'
  }
  if (field === 'size_bytes') {
    return en
      ? 'Photo size must be between 1 byte and 10 MB.'
      : 'Ukuran foto harus antara 1 byte hingga 10 MB.'
  }
  if (field === 'content_type') {
    return en
      ? 'Unsupported photo format. Use JPG, PNG, or WebP.'
      : 'Format foto tidak didukung. Gunakan JPG, PNG, atau WebP.'
  }
  if (field === 'file') {
    return en ? 'Photo file is invalid or unreadable.' : 'File foto tidak valid atau tidak dapat dibaca.'
  }
  if (field === 'completion_notes') {
    if (code === 'too_long') return en ? 'Completion notes are too long.' : 'Catatan hasil kerja terlalu panjang.'
    return en ? 'Invalid completion notes.' : 'Catatan hasil kerja tidak valid.'
  }
  if (field === 'tool_asset_id') {
    if (code === 'required') return en ? 'Select a tool asset.' : 'Pilih aset alat kerja.'
    return en ? 'Selected tool asset is invalid.' : 'Aset alat yang dipilih tidak valid.'
  }
  if (field === 'reserved_from') {
    if (code === 'required') return en ? 'Reservation start is required.' : 'Waktu mulai reservasi wajib diisi.'
    return en ? 'Invalid reservation start.' : 'Waktu mulai reservasi tidak valid.'
  }
  if (field === 'reserved_until') {
    if (code === 'required') return en ? 'Reservation end is required.' : 'Waktu selesai reservasi wajib diisi.'
    if (code === 'must_be_after_from') {
      return en
        ? 'Reservation end must be after start.'
        : 'Waktu selesai reservasi harus setelah waktu mulai.'
    }
    return en ? 'Invalid reservation end.' : 'Waktu selesai reservasi tidak valid.'
  }
  if (field === 'borrower_employee_id') {
    return en ? 'Selected borrower is invalid.' : 'Peminjam yang dipilih tidak valid.'
  }
  if (field === 'return_condition_id') {
    return en ? 'Selected return condition is invalid.' : 'Kondisi pengembalian yang dipilih tidak valid.'
  }
  if (field === 'return_notes') {
    if (code === 'too_long') return en ? 'Return notes are too long.' : 'Catatan pengembalian terlalu panjang.'
    return en ? 'Invalid return notes.' : 'Catatan pengembalian tidak valid.'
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
    if (err.code === 'completion_requirements_unmet') {
      if (err.reasons.length > 0) {
        const reasonLabels: Record<string, { id: string; en: string }> = {
          tasks_incomplete: { id: 'masih ada checklist belum selesai', en: 'incomplete checklist tasks' },
          timer_running: { id: 'timer jam kerja masih berjalan', en: 'labor timer is still running' },
          condition_required: { id: 'kondisi aset setelah kerja belum diisi', en: 'post-work asset condition is missing' },
        }
        const mapped = err.reasons.map((r) => reasonLabels[r]?.[locale] ?? r.replace(/_/g, ' '))
        return en
          ? `Cannot complete Work Order yet: ${mapped.join(', ')}.`
          : `Work Order belum bisa diselesaikan: ${mapped.join(', ')}.`
      }
      return en
        ? 'Completion requirements are not met yet. Finish all checklist tasks, pause any running timer, and set the post-work asset condition.'
        : 'Syarat penyelesaian Work Order belum terpenuhi. Selesaikan semua checklist, jeda timer yang berjalan, dan pilih kondisi aset setelah kerja.'
    }
    if (err.code === 'timer_already_running') {
      return en
        ? 'A labor timer is already running for this Work Order.'
        : 'Timer jam kerja sudah sedang berjalan pada Work Order ini.'
    }
    if (err.code === 'timer_not_running') {
      return en
        ? 'No labor timer is currently running.'
        : 'Tidak ada timer jam kerja yang sedang berjalan.'
    }
    if (err.code === 'photo_limit_reached') {
      return en
        ? 'Maximum number of photos for this Work Order has been reached.'
        : 'Batas maksimal jumlah foto untuk Work Order ini sudah tercapai.'
    }
    if (err.code === 'invalid_failure_hierarchy') {
      return en
        ? 'The selected failure codes do not match a valid Symptom → Cause → Action hierarchy.'
        : 'Kombinasi kode kerusakan Gejala → Penyebab → Tindakan tidak valid.'
    }
    if (err.code === 'condition_inactive') {
      return en
        ? 'The selected asset condition is inactive. Choose an active condition.'
        : 'Kondisi aset yang dipilih sudah tidak aktif. Pilih kondisi yang aktif.'
    }
    if (err.code === 'upload_failed') {
      return en
        ? 'Storage rejected this photo upload. Please try again.'
        : 'Penyimpanan menolak unggahan foto ini. Silakan coba lagi.'
    }
    if (err.code === 'file_changed') {
      return en
        ? 'The uploaded file changed before completion. Please upload the photo again.'
        : 'File yang diunggah berubah sebelum selesai. Silakan unggah ulang foto.'
    }
    if (err.code === 'tool_reservation_conflict') {
      return en
        ? 'This tool is already reserved or checked out for an overlapping time window.'
        : 'Alat ini sudah dipesan atau dipinjam pada rentang jadwal yang bentrok.'
    }
    if (err.code === 'asset_not_tool') {
      return en
        ? 'The selected asset is not marked as a tool.'
        : 'Aset yang dipilih bukan termasuk kategori alat kerja.'
    }
    if (err.code === 'tool_asset_unavailable') {
      return en
        ? 'The selected tool asset is currently unavailable for reservation or loan.'
        : 'Aset alat yang dipilih sedang tidak tersedia untuk dipesan atau dipinjam.'
    }
    if (err.code === 'tool_not_found') {
      return en
        ? 'Tool entry was not found on this Work Order.'
        : 'Data alat tidak ditemukan pada Work Order ini.'
    }
    if (err.code === 'tool_already_checked_out') {
      return en
        ? 'This tool is currently checked out on another Work Order.'
        : 'Alat ini sedang dipinjam pada Work Order lain.'
    }
    if (err.code === 'tool_not_reserved') {
      return en
        ? 'Only reserved tools can be checked out.'
        : 'Hanya alat berstatus Dipesan yang dapat dipinjamkan.'
    }
    if (err.code === 'tool_not_checked_out') {
      return en
        ? 'Only checked-out tools can be returned.'
        : 'Hanya alat berstatus Dipinjam yang dapat dikembalikan.'
    }
    if (err.code === 'tool_cannot_cancel') {
      return en
        ? 'This tool reservation can no longer be cancelled.'
        : 'Reservasi alat ini sudah tidak dapat dibatalkan.'
    }
    if (err.code === 'borrower_inactive') {
      return en
        ? 'The selected borrower is inactive.'
        : 'Peminjam yang dipilih sudah tidak aktif.'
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
        'part_name',
        'actual_qty',
        'asset_component_id',
        'component_action',
        'actual_minutes',
        'file_name',
        'content_type',
        'size_bytes',
        'file',
        'completion_notes',
        'tool_asset_id',
        'reserved_from',
        'reserved_until',
        'borrower_employee_id',
        'return_condition_id',
        'return_notes',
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
