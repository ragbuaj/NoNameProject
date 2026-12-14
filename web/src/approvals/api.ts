// Client for /api/v1/approval-rules, /api/v1/approval-delegations, and /api/v1/approvals/*.

import type { Locale } from '@/i18n'
import { ApiError, call, errorMessage } from '@/org/api'

export type DocumentType = 'WORK_ORDER' | 'EMERGENCY_WO' | 'TRANSFER' | 'STOCKTAKE_ADJUSTMENT' | 'DISPOSAL'
export type ApprovalPriority = 'LOW' | 'MEDIUM' | 'HIGH' | 'CRITICAL'
export type ApproverType = 'ROLE' | 'USER'
export type SiteMode = 'DOCUMENT_SITE' | 'DESTINATION_SITE' | 'PARENT_SITE' | 'SPECIFIC_SITE'
export type EscalationType = 'NEXT_STEP' | 'ROLE' | 'USER' | 'TENANT_ADMIN'
export type DelegationStatus = 'ACTIVE' | 'REVOKED'
export type RequestStatus = 'PENDING' | 'APPROVED' | 'REJECTED' | 'ESCALATED' | 'CANCELLED'
export type StepStatus = 'WAITING' | 'PENDING' | 'APPROVED' | 'REJECTED' | 'ESCALATED' | 'SKIPPED_CANCELLED'
export type ActionType = 'SUBMITTED' | 'APPROVED' | 'REJECTED' | 'ESCALATED' | 'REMINDED' | 'CANCELLED'

export const DOCUMENT_TYPES: readonly DocumentType[] = [
  'WORK_ORDER',
  'EMERGENCY_WO',
  'TRANSFER',
  'STOCKTAKE_ADJUSTMENT',
  'DISPOSAL',
]

export const APPROVAL_PRIORITIES: readonly ApprovalPriority[] = ['LOW', 'MEDIUM', 'HIGH', 'CRITICAL']
export const SITE_MODES: readonly SiteMode[] = ['DOCUMENT_SITE', 'DESTINATION_SITE', 'PARENT_SITE', 'SPECIFIC_SITE']
export const ESCALATION_TYPES: readonly EscalationType[] = ['NEXT_STEP', 'ROLE', 'USER', 'TENANT_ADMIN']
export const REQUEST_STATUSES: readonly RequestStatus[] = ['PENDING', 'APPROVED', 'REJECTED', 'ESCALATED', 'CANCELLED']

export interface ApprovalRuleStep {
  id: string
  step_no: number
  approver_type: ApproverType
  role_id: string | null
  site_mode: SiteMode | null
  parent_levels: number | null
  specific_site_id: string | null
  user_id: string | null
  reminder_hours: number | null
  timeout_hours: number | null
  escalation_type: EscalationType
  escalation_role_id: string | null
  escalation_user_id: string | null
}

export interface ApprovalRule {
  id: string
  name: string
  document_type: DocumentType
  min_cost: string | null
  max_cost: string | null
  site_id: string | null
  category_id: string | null
  priority: ApprovalPriority | null
  priority_order: number
  is_active: boolean
  version: number
  created_by: string
  created_at: string
  updated_at: string
  steps: ApprovalRuleStep[]
}

export interface ApprovalRuleStepInput {
  step_no?: number
  approver_type: ApproverType
  role_id?: string | null
  site_mode?: SiteMode | null
  parent_levels?: number | null
  specific_site_id?: string | null
  user_id?: string | null
  reminder_hours?: number | null
  timeout_hours?: number | null
  escalation_type: EscalationType
  escalation_role_id?: string | null
  escalation_user_id?: string | null
}

export interface ApprovalRuleInput {
  name: string
  document_type: DocumentType
  min_cost?: string | null
  max_cost?: string | null
  site_id?: string | null
  category_id?: string | null
  priority?: ApprovalPriority | null
  priority_order?: number
  is_active: boolean
  steps: ApprovalRuleStepInput[]
}

export interface ApprovalDelegation {
  id: string
  delegator_user_id: string
  delegate_user_id: string
  document_type: DocumentType | null
  starts_at: string
  ends_at: string
  reason: string
  status: DelegationStatus
  revoked_at: string | null
  revoked_by: string | null
  created_at: string
}

export interface ApprovalDelegationInput {
  delegate_user_id: string
  document_type?: DocumentType | null
  starts_at: string
  ends_at: string
  reason?: string
}

export interface ApprovalRequestStep {
  id: string
  step_no: number
  approver_type: ApproverType
  role_id: string | null
  site_mode: SiteMode | null
  parent_levels: number | null
  specific_site_id: string | null
  user_id: string | null
  reminder_hours: number | null
  timeout_hours: number | null
  escalation_type: EscalationType
  escalation_role_id: string | null
  escalation_user_id: string | null
  resolved_site_id: string | null
  status: StepStatus
  activated_at: string | null
  reminded_at: string | null
  due_at: string | null
  decided_at: string | null
}

export interface ApprovalAction {
  id: string
  step_no: number
  action: ActionType
  actor_user_id: string | null
  on_behalf_of_user_id: string | null
  note: string
  created_at: string
}

export interface ApprovalRequest {
  id: string
  document_type: DocumentType
  document_id: string
  document_ref: string
  round: number
  rule_id: string | null
  rule_name: string
  company_id: string
  site_id: string
  department_id: string | null
  category_id: string | null
  cost: string | null
  priority: ApprovalPriority | null
  requester_user_id: string
  status: RequestStatus
  current_step_no: number
  total_steps: number
  version: number
  submitted_at: string
  decided_at: string | null
  steps: ApprovalRequestStep[]
  actions: ApprovalAction[]
}

export interface ApprovalInboxItem {
  request: ApprovalRequest
  on_behalf_of_user_id: string | null
}

export interface RuleListFilter {
  document_type?: DocumentType | ''
  is_active?: boolean | ''
}

export interface RequestListFilter {
  status?: RequestStatus | ''
  document_type?: DocumentType | ''
  limit?: number
}

const rulesBase = '/api/v1/approval-rules'
const delegationsBase = '/api/v1/approval-delegations'
const approvalsBase = '/api/v1/approvals'

function buildQuery(params: Record<string, string | number | boolean | undefined | null>): string {
  const qs = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && v !== '') {
      qs.set(k, String(v))
    }
  }
  const s = qs.toString()
  return s ? `?${s}` : ''
}

export const approvalApi = {
  listRules: (t: string, filter: RuleListFilter = {}, signal?: AbortSignal) =>
    call<{ items: ApprovalRule[] }>(
      t,
      'GET',
      `${rulesBase}${buildQuery({
        document_type: filter.document_type || undefined,
        is_active: filter.is_active === '' ? undefined : filter.is_active,
      })}`,
      undefined,
      signal,
    ).then((r) => r.items),

  getRule: (t: string, id: string, signal?: AbortSignal) =>
    call<ApprovalRule>(t, 'GET', `${rulesBase}/${encodeURIComponent(id)}`, undefined, signal),

  createRule: (t: string, input: ApprovalRuleInput) =>
    call<ApprovalRule>(t, 'POST', rulesBase, input),

  updateRule: (t: string, id: string, version: number, input: ApprovalRuleInput) =>
    call<ApprovalRule>(t, 'PATCH', `${rulesBase}/${encodeURIComponent(id)}`, { ...input, version }),

  deleteRule: (t: string, id: string) =>
    call<void>(t, 'DELETE', `${rulesBase}/${encodeURIComponent(id)}`),

  listDelegations: (t: string, all = false, signal?: AbortSignal) =>
    call<{ items: ApprovalDelegation[] }>(
      t,
      'GET',
      `${delegationsBase}${buildQuery({ all: all ? 'true' : undefined })}`,
      undefined,
      signal,
    ).then((r) => r.items),

  createDelegation: (t: string, input: ApprovalDelegationInput) =>
    call<ApprovalDelegation>(t, 'POST', delegationsBase, input),

  revokeDelegation: (t: string, id: string) =>
    call<ApprovalDelegation>(t, 'POST', `${delegationsBase}/${encodeURIComponent(id)}/revoke`, {}),

  listInbox: (t: string, signal?: AbortSignal) =>
    call<{ items: ApprovalInboxItem[] }>(t, 'GET', `${approvalsBase}/inbox`, undefined, signal).then((r) => r.items),

  listRequests: (t: string, filter: RequestListFilter = {}, signal?: AbortSignal) =>
    call<{ items: ApprovalRequest[] }>(
      t,
      'GET',
      `${approvalsBase}/requests${buildQuery({
        status: filter.status || undefined,
        document_type: filter.document_type || undefined,
        limit: filter.limit,
      })}`,
      undefined,
      signal,
    ).then((r) => r.items),

  getRequest: (t: string, id: string, signal?: AbortSignal) =>
    call<ApprovalRequest>(t, 'GET', `${approvalsBase}/requests/${encodeURIComponent(id)}`, undefined, signal),

  approve: (t: string, id: string, version: number, note?: string) =>
    call<ApprovalRequest>(t, 'POST', `${approvalsBase}/requests/${encodeURIComponent(id)}/approve`, {
      version,
      note: note?.trim() ? note.trim() : undefined,
    }),

  reject: (t: string, id: string, version: number, note: string) =>
    call<ApprovalRequest>(t, 'POST', `${approvalsBase}/requests/${encodeURIComponent(id)}/reject`, {
      version,
      note: note.trim(),
    }),
}

export function formatDocumentType(type: DocumentType, locale: Locale = 'id'): string {
  const idMap: Record<DocumentType, string> = {
    WORK_ORDER: 'Work Order',
    EMERGENCY_WO: 'WO Darurat',
    TRANSFER: 'Mutasi Aset',
    STOCKTAKE_ADJUSTMENT: 'Penyesuaian Opname',
    DISPOSAL: 'Penghapusan Aset',
  }
  const enMap: Record<DocumentType, string> = {
    WORK_ORDER: 'Work Order',
    EMERGENCY_WO: 'Emergency WO',
    TRANSFER: 'Asset Transfer',
    STOCKTAKE_ADJUSTMENT: 'Stocktake Adjustment',
    DISPOSAL: 'Asset Disposal',
  }
  return (locale === 'en' ? enMap : idMap)[type] ?? type
}

export function formatApprovalStatus(status: RequestStatus | StepStatus | DelegationStatus, locale: Locale = 'id'): string {
  const idMap: Record<string, string> = {
    PENDING: 'Menunggu',
    WAITING: 'Belum giliran',
    APPROVED: 'Disetujui',
    REJECTED: 'Ditolak',
    ESCALATED: 'Dieskalasi',
    CANCELLED: 'Dibatalkan',
    SKIPPED_CANCELLED: 'Dibatalkan',
    ACTIVE: 'Aktif',
    REVOKED: 'Dicabut',
  }
  const enMap: Record<string, string> = {
    PENDING: 'Pending',
    WAITING: 'Waiting',
    APPROVED: 'Approved',
    REJECTED: 'Rejected',
    ESCALATED: 'Escalated',
    CANCELLED: 'Cancelled',
    SKIPPED_CANCELLED: 'Cancelled',
    ACTIVE: 'Active',
    REVOKED: 'Revoked',
  }
  return (locale === 'en' ? enMap : idMap)[status] ?? status
}

export function formatPriority(priority: ApprovalPriority, locale: Locale = 'id'): string {
  const idMap: Record<ApprovalPriority, string> = {
    LOW: 'Rendah',
    MEDIUM: 'Sedang',
    HIGH: 'Tinggi',
    CRITICAL: 'Kritis',
  }
  const enMap: Record<ApprovalPriority, string> = {
    LOW: 'Low',
    MEDIUM: 'Medium',
    HIGH: 'High',
    CRITICAL: 'Critical',
  }
  return (locale === 'en' ? enMap : idMap)[priority] ?? priority
}

export function formatSiteMode(mode: SiteMode, locale: Locale = 'id'): string {
  const idMap: Record<SiteMode, string> = {
    DOCUMENT_SITE: 'Site dokumen',
    DESTINATION_SITE: 'Site tujuan',
    PARENT_SITE: 'Kantor induk (naik N tingkat)',
    SPECIFIC_SITE: 'Site tertentu',
  }
  const enMap: Record<SiteMode, string> = {
    DOCUMENT_SITE: 'Document site',
    DESTINATION_SITE: 'Destination site',
    PARENT_SITE: 'Parent office (up N levels)',
    SPECIFIC_SITE: 'Specific site',
  }
  return (locale === 'en' ? enMap : idMap)[mode] ?? mode
}

export function formatEscalationType(esc: EscalationType, locale: Locale = 'id'): string {
  const idMap: Record<EscalationType, string> = {
    NEXT_STEP: 'Langkah berikutnya',
    ROLE: 'Role eskalasi',
    USER: 'Pengguna tertentu',
    TENANT_ADMIN: 'Admin Tenant',
  }
  const enMap: Record<EscalationType, string> = {
    NEXT_STEP: 'Next step',
    ROLE: 'Escalation role',
    USER: 'Specific user',
    TENANT_ADMIN: 'Tenant Admin',
  }
  return (locale === 'en' ? enMap : idMap)[esc] ?? esc
}

export function formatActionType(action: ActionType, locale: Locale = 'id'): string {
  const idMap: Record<ActionType, string> = {
    SUBMITTED: 'Diajukan',
    APPROVED: 'Disetujui',
    REJECTED: 'Ditolak',
    ESCALATED: 'Dieskalasi',
    REMINDED: 'Pengingat dikirim',
    CANCELLED: 'Dibatalkan',
  }
  const enMap: Record<ActionType, string> = {
    SUBMITTED: 'Submitted',
    APPROVED: 'Approved',
    REJECTED: 'Rejected',
    ESCALATED: 'Escalated',
    REMINDED: 'Reminder sent',
    CANCELLED: 'Cancelled',
  }
  return (locale === 'en' ? enMap : idMap)[action] ?? action
}

export function approvalErrorMessage(err: unknown, locale: Locale = 'id'): string {
  if (err instanceof ApiError) {
    if (locale === 'en') {
      if (err.code === 'self_approval_forbidden') return 'You cannot approve or reject your own document.'
      if (err.code === 'not_pending') return 'This approval request is no longer pending.'
      if (err.code === 'already_pending') return 'This document already has an active approval request.'
      if (err.code === 'version_conflict') return 'This record was updated by someone else. The latest data has been loaded.'
      if (err.code === 'busy') return 'The approval service is busy. Please try again shortly.'
      if (err.code === 'forbidden') return 'You are not an eligible approver for this step.'
    } else {
      if (err.code === 'self_approval_forbidden') return 'Anda tidak boleh menyetujui atau menolak dokumen sendiri.'
      if (err.code === 'not_pending') return 'Pengajuan ini sudah tidak dalam status menunggu.'
      if (err.code === 'already_pending') return 'Dokumen ini sudah memiliki pengajuan approval yang aktif.'
      if (err.code === 'version_conflict') return 'Data sudah diubah oleh pengguna lain. Data terbaru telah dimuat ulang.'
      if (err.code === 'busy') return 'Layanan sedang sibuk. Coba lagi sebentar.'
      if (err.code === 'forbidden') return 'Anda bukan approver yang berhak untuk langkah ini.'
    }
  }
  return errorMessage(err, locale)
}
