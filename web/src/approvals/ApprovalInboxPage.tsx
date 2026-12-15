import { useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react'
import {
  Check,
  Clock,
  Eye,
  FileText,
  Plus,
  RefreshCw,
  ShieldCheck,
  UserCheck,
  X,
} from 'lucide-react'

import { accessApi, type User } from '@/access/api'
import { DataTable, type Column } from '@/components/DataTable'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge, type BadgeProps } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { DatePicker } from '@/components/ui/date-picker'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { FieldRequirement, Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { TabButton, TabList, TabPanel, Tabs } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { useToast } from '@/components/ui/toast'
import { useT } from '@/i18n'
import { ApiError } from '@/org/api'
import { BottomSheet } from '@/shell/BottomSheet'
import { useIsMobile } from '@/shell/hooks'
import { usePermissions } from '@/shell/permState'

import {
  approvalApi,
  approvalErrorMessage,
  DOCUMENT_TYPES,
  formatActionType,
  formatApprovalStatus,
  formatDocumentType,
  formatPriority,
  formatSiteMode,
  REQUEST_STATUSES,
  type ApprovalDelegation,
  type ApprovalInboxItem,
  type ApprovalPriority,
  type ApprovalRequest,
  type DelegationStatus,
  type DocumentType,
  type RequestStatus,
  type StepStatus,
} from './api'

type Load<T> = { kind: 'loading' } | { kind: 'ok'; data: T } | { kind: 'error'; error: unknown }

function useLoad<T>(fetcher: (signal: AbortSignal) => Promise<T>) {
  const [attempt, setAttempt] = useState(0)
  const [state, setState] = useState<Load<T>>({ kind: 'loading' })
  useEffect(() => {
    const ctrl = new AbortController()
    fetcher(ctrl.signal)
      .then((data) => {
        if (ctrl.signal.aborted) return
        setState({ kind: 'ok', data })
      })
      .catch((err: unknown) => {
        if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
        setState({ kind: 'error', error: err })
      })
    return () => ctrl.abort()
  }, [fetcher, attempt])
  const reload = useCallback(() => {
    setState((prev) => (prev.kind === 'error' ? { kind: 'loading' } : prev))
    setAttempt((n) => n + 1)
  }, [])
  return [state, reload] as const
}

const UUID_RE = /^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$/

const UTC_DATE_FORMAT: Intl.DateTimeFormatOptions = {
  day: 'numeric',
  month: 'short',
  year: 'numeric',
  timeZone: 'UTC',
}

function delegationFieldErrorMessage(code: string, locale: 'id' | 'en'): string {
  if (locale === 'en') {
    switch (code) {
      case 'cannot_delegate_to_self':
        return 'You cannot delegate approvals to yourself.'
      case 'invalid_id':
        return 'Invalid user UUID format.'
      case 'not_found':
        return 'User not found.'
      case 'inactive':
        return 'Selected user is inactive.'
      case 'too_long':
        return 'Value is too long (maximum 500 characters).'
      case 'required':
        return 'This field is required.'
      case 'must_be_after_start':
      case 'invalid_range':
        return 'End date must be after start date.'
      case 'overlap':
      case 'overlapping':
        return 'Delegation period overlaps with an existing active delegation.'
      case 'invalid_value':
      case 'invalid':
        return 'Invalid value.'
      default:
        return code || 'Invalid value.'
    }
  }
  switch (code) {
    case 'cannot_delegate_to_self':
      return 'Anda tidak dapat mendelegasikan persetujuan ke diri sendiri.'
    case 'invalid_id':
      return 'Format UUID pengguna tidak valid.'
    case 'not_found':
      return 'Pengguna tidak ditemukan.'
    case 'inactive':
      return 'Pengguna yang dipilih tidak aktif.'
    case 'too_long':
      return 'Teks terlalu panjang (maksimal 500 karakter).'
    case 'required':
      return 'Kolom ini wajib diisi.'
    case 'must_be_after_start':
    case 'invalid_range':
      return 'Tanggal berakhir harus setelah tanggal mulai.'
    case 'overlap':
    case 'overlapping':
      return 'Periode delegasi bertumpuk dengan delegasi aktif lainnya.'
    case 'invalid_value':
    case 'invalid':
      return 'Nilai tidak valid.'
    default:
      return code || 'Nilai tidak valid.'
  }
}

function statusBadgeVariant(status: RequestStatus | StepStatus | DelegationStatus): BadgeProps['variant'] {
  switch (status) {
    case 'APPROVED':
    case 'ACTIVE':
      return 'success'
    case 'PENDING':
      return 'warning'
    case 'REJECTED':
      return 'danger'
    case 'ESCALATED':
      return 'info'
    default:
      return 'neutral'
  }
}

function priorityBadgeVariant(priority: ApprovalPriority): BadgeProps['variant'] {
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

function shortId(id: string | null | undefined): string {
  if (!id) return '—'
  return id.length > 12 ? `${id.slice(0, 8)}…` : id
}

function formatCost(cost: string | null, formatNumber: (v: number, opts?: Intl.NumberFormatOptions) => string): string {
  if (!cost) return '—'
  const num = Number(cost)
  if (!Number.isFinite(num)) return cost
  return `Rp ${formatNumber(num, { maximumFractionDigits: 0 })}`
}

function activeStepDueAt(req: ApprovalRequest): string | null {
  const step = req.steps?.find((s) => s.step_no === req.current_step_no)
  return step?.due_at ?? null
}

type InboxTab = 'inbox' | 'requests' | 'delegations'

interface DetailTarget {
  id: string
  onBehalfOf: string | null
  canDecide: boolean
}

interface DecisionTarget {
  request: ApprovalRequest
  mode: 'approve' | 'reject'
}

export function ApprovalInboxPage({ token }: { token: string }) {
  const { locale, t, l, formatDate, formatNumber } = useT()
  const { toast } = useToast()
  const isMobile = useIsMobile()
  const perms = usePermissions()

  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const canManageRules = perms.status === 'ready' && perms.held.has('approval_rule.manage')
  const canReadUsers = perms.status === 'ready' && perms.held.has('role.manage')

  const [tab, setTab] = useState<InboxTab>('inbox')

  // Request filters
  const [reqStatusFilter, setReqStatusFilter] = useState<RequestStatus | 'ALL'>('ALL')
  const [reqDocFilter, setReqDocFilter] = useState<DocumentType | 'ALL'>('ALL')

  // Delegation scope filter
  const [showAllDelegations, setShowAllDelegations] = useState(false)

  // Data loaders
  const fetchInbox = useCallback((signal: AbortSignal) => approvalApi.listInbox(getToken(), signal), [getToken])
  const [inboxState, reloadInbox] = useLoad(fetchInbox)

  const fetchRequests = useCallback(
    (signal: AbortSignal) =>
      approvalApi.listRequests(
        getToken(),
        {
          status: reqStatusFilter === 'ALL' ? undefined : reqStatusFilter,
          document_type: reqDocFilter === 'ALL' ? undefined : reqDocFilter,
        },
        signal,
      ),
    [getToken, reqStatusFilter, reqDocFilter],
  )
  const [requestsState, reloadRequests] = useLoad(fetchRequests)

  const fetchDelegations = useCallback(
    (signal: AbortSignal) => approvalApi.listDelegations(getToken(), canManageRules && showAllDelegations, signal),
    [getToken, canManageRules, showAllDelegations],
  )
  const [delegationsState, reloadDelegations] = useLoad(fetchDelegations)

  // Optional users lookup for delegation picker & display names
  const [loadedUsers, setLoadedUsers] = useState<User[] | null>(null)
  useEffect(() => {
    if (!canReadUsers) return
    const ctrl = new AbortController()
    accessApi
      .listUsers(getToken(), ctrl.signal)
      .then((list) => {
        if (!ctrl.signal.aborted) setLoadedUsers(list)
      })
      .catch(() => {
        // Gracefully fall back to UUID input when user listing is unavailable or 403.
        if (!ctrl.signal.aborted) setLoadedUsers(null)
      })
    return () => ctrl.abort()
  }, [canReadUsers, getToken])

  const users = canReadUsers ? loadedUsers : null

  const userMap = useMemo(() => {
    const m = new Map<string, User>()
    if (users) {
      for (const u of users) m.set(u.id, u)
    }
    return m
  }, [users])

  const formatUser = useCallback(
    (id: string | null | undefined) => {
      if (!id) return '—'
      const u = userMap.get(id)
      return u ? u.display_name || u.email : shortId(id)
    },
    [userMap],
  )

  const inboxIds = useMemo(() => {
    const s = new Set<string>()
    if (inboxState.kind === 'ok') {
      for (const item of inboxState.data) s.add(item.request.id)
    }
    return s
  }, [inboxState])

  // Detail & Decision modals
  const [detailTarget, setDetailTarget] = useState<DetailTarget | null>(null)
  const [decisionTarget, setDecisionTarget] = useState<DecisionTarget | null>(null)
  const [delegationOpen, setDelegationOpen] = useState(false)
  const [revokingId, setRevokingId] = useState<string | null>(null)

  const refreshAll = useCallback(() => {
    reloadInbox()
    reloadRequests()
    reloadDelegations()
  }, [reloadInbox, reloadRequests, reloadDelegations])

  const handleOpenDetail = useCallback(
    (req: ApprovalRequest, onBehalfOf: string | null = null, fromInbox = false) => {
      setDetailTarget({
        id: req.id,
        onBehalfOf,
        canDecide: fromInbox || inboxIds.has(req.id),
      })
    },
    [inboxIds],
  )

  const handleOpenDecision = useCallback((request: ApprovalRequest, mode: 'approve' | 'reject') => {
    setDetailTarget(null)
    setDecisionTarget({ request, mode })
  }, [])

  const handleRevokeDelegation = useCallback(
    async (d: ApprovalDelegation) => {
      setRevokingId(d.id)
      try {
        await approvalApi.revokeDelegation(getToken(), d.id)
        toast({
          variant: 'success',
          title: t('approvals.delegation.revokedToast'),
        })
        reloadDelegations()
      } catch (err) {
        toast({
          variant: 'danger',
          title: approvalErrorMessage(err, locale),
        })
      } finally {
        setRevokingId(null)
      }
    },
    [getToken, toast, t, locale, reloadDelegations],
  )

  // Desktop columns for Inbox
  const inboxColumns = useMemo<Column<ApprovalInboxItem>[]>(
    () => [
      {
        id: 'document',
        header: t('approvals.detail.document'),
        cell: (item) => {
          const req = item.request
          return (
            <div className="flex flex-col gap-1">
              <div className="flex flex-wrap items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => handleOpenDetail(req, item.on_behalf_of_user_id, true)}
                  className="cursor-pointer font-mono text-xs font-semibold text-primary hover:underline"
                >
                  {req.document_ref || shortId(req.document_id)}
                </button>
                <Badge variant="outline">{formatDocumentType(req.document_type, locale)}</Badge>
                {item.on_behalf_of_user_id && (
                  <Badge variant="accent">
                    <UserCheck className="size-3" aria-hidden="true" />
                    {t('approvals.detail.onBehalfOf')}
                  </Badge>
                )}
              </div>
              <span className="text-xs text-muted-foreground">{req.rule_name}</span>
            </div>
          )
        },
      },
      {
        id: 'priority',
        header: t('approvals.detail.priority'),
        cell: (item) =>
          item.request.priority ? (
            <Badge variant={priorityBadgeVariant(item.request.priority)}>
              {formatPriority(item.request.priority, locale)}
            </Badge>
          ) : (
            <span className="text-muted-foreground">—</span>
          ),
      },
      {
        id: 'cost',
        header: t('approvals.detail.cost'),
        align: 'right',
        cell: (item) => formatCost(item.request.cost, formatNumber),
      },
      {
        id: 'progress',
        header: l('Tahap', 'Step'),
        cell: (item) => {
          const req = item.request
          const due = activeStepDueAt(req)
          return (
            <div className="flex flex-col gap-0.5 text-xs">
              <span className="font-medium text-foreground">
                {t('approvals.detail.stepProgress', {
                  current: req.current_step_no,
                  total: req.total_steps,
                })}
              </span>
              {due && (
                <span className="inline-flex items-center gap-1 text-muted-foreground">
                  <Clock className="size-3" aria-hidden="true" />
                  {formatDate(due)}
                </span>
              )}
            </div>
          )
        },
      },
      {
        id: 'actions',
        header: t('common.actions'),
        align: 'right',
        cell: (item) => (
          <div className="flex items-center justify-end gap-1.5">
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => handleOpenDetail(item.request, item.on_behalf_of_user_id, true)}
            >
              <Eye className="size-3.5" aria-hidden="true" />
              {t('approvals.action.detail')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="default"
              onClick={() => handleOpenDecision(item.request, 'approve')}
            >
              <Check className="size-3.5" aria-hidden="true" />
              {t('approvals.action.approve')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="destructive"
              onClick={() => handleOpenDecision(item.request, 'reject')}
            >
              <X className="size-3.5" aria-hidden="true" />
              {t('approvals.action.reject')}
            </Button>
          </div>
        ),
      },
    ],
    [t, l, locale, formatDate, formatNumber, handleOpenDetail, handleOpenDecision],
  )

  // Desktop columns for All Requests
  const requestColumns = useMemo<Column<ApprovalRequest>[]>(
    () => [
      {
        id: 'document',
        header: t('approvals.detail.document'),
        cell: (req) => (
          <div className="flex flex-col gap-1">
            <div className="flex flex-wrap items-center gap-1.5">
              <button
                type="button"
                onClick={() => handleOpenDetail(req)}
                className="cursor-pointer font-mono text-xs font-semibold text-primary hover:underline"
              >
                {req.document_ref || shortId(req.document_id)}
              </button>
              <Badge variant="outline">{formatDocumentType(req.document_type, locale)}</Badge>
            </div>
            <span className="text-xs text-muted-foreground">{req.rule_name}</span>
          </div>
        ),
      },
      {
        id: 'status',
        header: l('Status', 'Status'),
        cell: (req) => (
          <Badge variant={statusBadgeVariant(req.status)} dot>
            {formatApprovalStatus(req.status, locale)}
          </Badge>
        ),
      },
      {
        id: 'priority',
        header: t('approvals.detail.priority'),
        cell: (req) =>
          req.priority ? (
            <Badge variant={priorityBadgeVariant(req.priority)}>
              {formatPriority(req.priority, locale)}
            </Badge>
          ) : (
            <span className="text-muted-foreground">—</span>
          ),
      },
      {
        id: 'cost',
        header: t('approvals.detail.cost'),
        align: 'right',
        cell: (req) => formatCost(req.cost, formatNumber),
      },
      {
        id: 'progress',
        header: l('Tahap', 'Step'),
        cell: (req) => (
          <span className="text-xs text-foreground">
            {t('approvals.detail.stepProgress', {
              current: req.current_step_no,
              total: req.total_steps,
            })}
          </span>
        ),
      },
      {
        id: 'submitted',
        header: l('Diajukan', 'Submitted'),
        cell: (req) => <span className="text-xs text-muted-foreground">{formatDate(req.submitted_at)}</span>,
      },
      {
        id: 'actions',
        header: t('common.actions'),
        align: 'right',
        cell: (req) => (
          <Button type="button" size="sm" variant="outline" onClick={() => handleOpenDetail(req)}>
            <Eye className="size-3.5" aria-hidden="true" />
            {t('approvals.action.detail')}
          </Button>
        ),
      },
    ],
    [t, l, locale, formatDate, formatNumber, handleOpenDetail],
  )

  // Desktop columns for Delegations
  const delegationColumns = useMemo<Column<ApprovalDelegation>[]>(
    () => [
      {
        id: 'delegate',
        header: t('approvals.delegation.delegateUser'),
        cell: (d) => (
          <div className="flex flex-col gap-0.5">
            <span className="font-medium text-foreground">{formatUser(d.delegate_user_id)}</span>
            {showAllDelegations && (
              <span className="text-xs text-muted-foreground">
                {l('Dari:', 'From:')} {formatUser(d.delegator_user_id)}
              </span>
            )}
          </div>
        ),
      },
      {
        id: 'documentType',
        header: t('approvals.delegation.documentType'),
        cell: (d) =>
          d.document_type ? (
            <Badge variant="outline">{formatDocumentType(d.document_type, locale)}</Badge>
          ) : (
            <span className="text-xs text-muted-foreground">{t('approvals.delegation.allDocuments')}</span>
          ),
      },
      {
        id: 'period',
        header: l('Periode', 'Period'),
        cell: (d) => (
          <span className="font-mono text-xs tabular-nums">
            {formatDate(d.starts_at, UTC_DATE_FORMAT)} – {formatDate(d.ends_at, UTC_DATE_FORMAT)}
          </span>
        ),
      },
      {
        id: 'reason',
        header: t('approvals.delegation.reason'),
        cell: (d) => <span className="text-xs text-foreground">{d.reason || '—'}</span>,
      },
      {
        id: 'status',
        header: l('Status', 'Status'),
        cell: (d) => (
          <Badge variant={statusBadgeVariant(d.status)} dot>
            {formatApprovalStatus(d.status, locale)}
          </Badge>
        ),
      },
      {
        id: 'actions',
        header: t('common.actions'),
        align: 'right',
        cell: (d) =>
          d.status === 'ACTIVE' ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={revokingId === d.id}
              onClick={() => handleRevokeDelegation(d)}
            >
              {t('approvals.action.revoke')}
            </Button>
          ) : (
            <span className="text-xs text-muted-foreground">—</span>
          ),
      },
    ],
    [t, l, locale, formatDate, formatUser, showAllDelegations, revokingId, handleRevokeDelegation],
  )

  const inboxCount = inboxState.kind === 'ok' ? inboxState.data.length : undefined

  return (
    <div className="mx-auto flex w-full max-w-6xl flex-col gap-4 overflow-x-hidden">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 space-y-1">
          <h1 className="text-xl font-semibold tracking-tight text-foreground">
            {t('approvals.inbox.title')}
          </h1>
          <p className="text-sm text-muted-foreground">{t('approvals.inbox.subtitle')}</p>
        </div>
        <Button type="button" variant="outline" size="sm" className="min-h-11 md:min-h-8" onClick={refreshAll}>
          <RefreshCw className="size-4" aria-hidden="true" />
          {t('approvals.action.refresh')}
        </Button>
      </div>

      <Tabs value={tab} onValueChange={(v) => setTab(v as InboxTab)}>
        <TabList>
          <TabButton value="inbox" badge={inboxCount}>
            {t('approvals.tabs.inbox')}
          </TabButton>
          <TabButton value="requests">{t('approvals.tabs.requests')}</TabButton>
          <TabButton value="delegations">{t('approvals.tabs.delegations')}</TabButton>
        </TabList>

        {/* TAB 1: INBOX */}
        <TabPanel value="inbox">
          {inboxState.kind === 'loading' ? (
            <LoadingCards />
          ) : inboxState.kind === 'error' ? (
            <ErrorPanel message={approvalErrorMessage(inboxState.error, locale)} onRetry={reloadInbox} />
          ) : inboxState.data.length === 0 ? (
            <EmptyPanel
              icon={<ShieldCheck className="size-6 text-muted-foreground" aria-hidden="true" />}
              title={t('approvals.inbox.emptyTitle')}
              description={t('approvals.inbox.emptyDesc')}
            />
          ) : isMobile ? (
            <ul className="space-y-3" aria-label={t('approvals.tabs.inbox')}>
              {inboxState.data.map((item) => {
                const req = item.request
                const due = activeStepDueAt(req)
                return (
                  <li key={req.id}>
                    <Card className="gap-3 py-4">
                      <CardHeader className="gap-2 px-4">
                        <div className="flex items-start justify-between gap-2">
                          <button
                            type="button"
                            onClick={() => handleOpenDetail(req, item.on_behalf_of_user_id, true)}
                            className="min-h-11 min-w-0 flex-1 cursor-pointer text-left"
                          >
                            <div className="flex flex-wrap items-center gap-1.5">
                              <span className="font-mono text-sm font-semibold text-primary">
                                {req.document_ref || shortId(req.document_id)}
                              </span>
                              <Badge variant="outline">{formatDocumentType(req.document_type, locale)}</Badge>
                              {req.priority && (
                                <Badge variant={priorityBadgeVariant(req.priority)}>
                                  {formatPriority(req.priority, locale)}
                                </Badge>
                              )}
                            </div>
                            <p className="mt-1 text-xs text-muted-foreground">{req.rule_name}</p>
                          </button>
                        </div>
                        {item.on_behalf_of_user_id && (
                          <Badge variant="accent">
                            <UserCheck className="size-3" aria-hidden="true" />
                            {t('approvals.detail.onBehalfOf')}
                          </Badge>
                        )}
                      </CardHeader>
                      <CardContent className="space-y-3 px-4">
                        <div className="grid grid-cols-2 gap-2 rounded-md bg-muted/50 px-3 py-2 text-xs">
                          <div>
                            <span className="block text-muted-foreground">{t('approvals.detail.cost')}</span>
                            <span className="font-mono font-semibold text-foreground tabular-nums">
                              {formatCost(req.cost, formatNumber)}
                            </span>
                          </div>
                          <div>
                            <span className="block text-muted-foreground">{l('Tahap', 'Step')}</span>
                            <span className="font-medium text-foreground">
                              {t('approvals.detail.stepProgress', {
                                current: req.current_step_no,
                                total: req.total_steps,
                              })}
                            </span>
                          </div>
                          {due && (
                            <div className="col-span-2 flex items-center gap-1 text-muted-foreground">
                              <Clock className="size-3.5 shrink-0" aria-hidden="true" />
                              <span>
                                {t('approvals.detail.dueAt')}: {formatDate(due)}
                              </span>
                            </div>
                          )}
                        </div>
                        <div className="flex flex-col gap-2">
                          <Button
                            type="button"
                            variant="outline"
                            className="min-h-11 w-full"
                            onClick={() => handleOpenDetail(req, item.on_behalf_of_user_id, true)}
                          >
                            <Eye className="size-4" aria-hidden="true" />
                            {t('approvals.action.detail')}
                          </Button>
                          <div className="grid grid-cols-2 gap-2">
                            <Button
                              type="button"
                              variant="destructive"
                              className="min-h-11 w-full"
                              onClick={() => handleOpenDecision(req, 'reject')}
                            >
                              <X className="size-4" aria-hidden="true" />
                              {t('approvals.action.reject')}
                            </Button>
                            <Button
                              type="button"
                              variant="default"
                              className="min-h-11 w-full"
                              onClick={() => handleOpenDecision(req, 'approve')}
                            >
                              <Check className="size-4" aria-hidden="true" />
                              {t('approvals.action.approve')}
                            </Button>
                          </div>
                        </div>
                      </CardContent>
                    </Card>
                  </li>
                )
              })}
            </ul>
          ) : (
            <DataTable
              caption={t('approvals.tabs.inbox')}
              columns={inboxColumns}
              rows={inboxState.data}
              rowKey={(item) => item.request.id}
            />
          )}
        </TabPanel>

        {/* TAB 2: ALL REQUESTS */}
        <TabPanel value="requests">
          <div className="mb-3 flex flex-wrap items-center gap-2">
            <div className="w-full sm:w-48">
              <Select
                value={reqStatusFilter}
                onValueChange={(v) => setReqStatusFilter(v as RequestStatus | 'ALL')}
              >
                <SelectTrigger className="min-h-11 w-full md:min-h-9" aria-label={l('Filter status', 'Filter status')}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="ALL">{l('Semua status', 'All statuses')}</SelectItem>
                  {REQUEST_STATUSES.map((st) => (
                    <SelectItem key={st} value={st}>
                      {formatApprovalStatus(st, locale)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="w-full sm:w-56">
              <Select
                value={reqDocFilter}
                onValueChange={(v) => setReqDocFilter(v as DocumentType | 'ALL')}
              >
                <SelectTrigger
                  className="min-h-11 w-full md:min-h-9"
                  aria-label={l('Filter jenis dokumen', 'Filter document type')}
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="ALL">{t('approvals.delegation.allDocuments')}</SelectItem>
                  {DOCUMENT_TYPES.map((dt) => (
                    <SelectItem key={dt} value={dt}>
                      {formatDocumentType(dt, locale)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          {requestsState.kind === 'loading' ? (
            <LoadingCards />
          ) : requestsState.kind === 'error' ? (
            <ErrorPanel message={approvalErrorMessage(requestsState.error, locale)} onRetry={reloadRequests} />
          ) : requestsState.data.length === 0 ? (
            <EmptyPanel
              icon={<FileText className="size-6 text-muted-foreground" aria-hidden="true" />}
              title={t('approvals.requests.emptyTitle')}
              description={t('approvals.requests.emptyDesc')}
            />
          ) : isMobile ? (
            <ul className="space-y-2.5" aria-label={t('approvals.tabs.requests')}>
              {requestsState.data.map((req) => (
                <li key={req.id}>
                  <button
                    type="button"
                    onClick={() => handleOpenDetail(req)}
                    className="w-full cursor-pointer rounded-lg border border-border bg-card p-4 text-left shadow-[0_1px_2px_rgba(17,24,39,0.05)] transition-colors hover:bg-muted/30"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="font-mono text-sm font-semibold text-primary">
                        {req.document_ref || shortId(req.document_id)}
                      </span>
                      <Badge variant={statusBadgeVariant(req.status)} dot>
                        {formatApprovalStatus(req.status, locale)}
                      </Badge>
                    </div>
                    <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
                      <Badge variant="outline">{formatDocumentType(req.document_type, locale)}</Badge>
                      {req.priority && (
                        <Badge variant={priorityBadgeVariant(req.priority)}>
                          {formatPriority(req.priority, locale)}
                        </Badge>
                      )}
                    </div>
                    <p className="mt-1.5 text-xs text-muted-foreground">{req.rule_name}</p>
                    <div className="mt-2 flex items-center justify-between text-xs text-muted-foreground">
                      <span>
                        {t('approvals.detail.stepProgress', {
                          current: req.current_step_no,
                          total: req.total_steps,
                        })}
                      </span>
                      <span className="font-mono font-medium text-foreground tabular-nums">
                        {formatCost(req.cost, formatNumber)}
                      </span>
                    </div>
                  </button>
                </li>
              ))}
            </ul>
          ) : (
            <DataTable
              caption={t('approvals.tabs.requests')}
              columns={requestColumns}
              rows={requestsState.data}
              rowKey={(r) => r.id}
            />
          )}
        </TabPanel>

        {/* TAB 3: DELEGATIONS */}
        <TabPanel value="delegations">
          <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
            {canManageRules ? (
              <label className="inline-flex min-h-11 cursor-pointer items-center gap-2.5 text-sm text-foreground md:min-h-8">
                <Switch checked={showAllDelegations} onCheckedChange={setShowAllDelegations} />
                <span>{t('approvals.delegation.scopeAll')}</span>
              </label>
            ) : (
              <span />
            )}
            <Button
              type="button"
              size="sm"
              className="min-h-11 md:min-h-9"
              onClick={() => setDelegationOpen(true)}
            >
              <Plus className="size-4" aria-hidden="true" />
              {t('approvals.action.addDelegation')}
            </Button>
          </div>

          {delegationsState.kind === 'loading' ? (
            <LoadingCards />
          ) : delegationsState.kind === 'error' ? (
            <ErrorPanel
              message={approvalErrorMessage(delegationsState.error, locale)}
              onRetry={reloadDelegations}
            />
          ) : delegationsState.data.length === 0 ? (
            <EmptyPanel
              icon={<UserCheck className="size-6 text-muted-foreground" aria-hidden="true" />}
              title={t('approvals.delegations.emptyTitle')}
              description={t('approvals.delegations.emptyDesc')}
            />
          ) : isMobile ? (
            <ul className="space-y-3" aria-label={t('approvals.tabs.delegations')}>
              {delegationsState.data.map((d) => (
                <li key={d.id}>
                  <Card className="gap-3 py-4">
                    <CardHeader className="gap-1.5 px-4">
                      <div className="flex items-start justify-between gap-2">
                        <CardTitle className="text-sm">{formatUser(d.delegate_user_id)}</CardTitle>
                        <Badge variant={statusBadgeVariant(d.status)} dot>
                          {formatApprovalStatus(d.status, locale)}
                        </Badge>
                      </div>
                      <CardDescription className="font-mono text-xs tabular-nums">
                        {formatDate(d.starts_at, UTC_DATE_FORMAT)} – {formatDate(d.ends_at, UTC_DATE_FORMAT)}
                      </CardDescription>
                    </CardHeader>
                    <CardContent className="space-y-2.5 px-4 text-xs">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <Badge variant="outline">
                          {d.document_type
                            ? formatDocumentType(d.document_type, locale)
                            : t('approvals.delegation.allDocuments')}
                        </Badge>
                      </div>
                      {d.reason && <p className="text-muted-foreground">{d.reason}</p>}
                      {d.status === 'ACTIVE' && (
                        <Button
                          type="button"
                          variant="outline"
                          className="min-h-11 w-full"
                          disabled={revokingId === d.id}
                          onClick={() => handleRevokeDelegation(d)}
                        >
                          {t('approvals.action.revoke')}
                        </Button>
                      )}
                    </CardContent>
                  </Card>
                </li>
              ))}
            </ul>
          ) : (
            <DataTable
              caption={t('approvals.tabs.delegations')}
              columns={delegationColumns}
              rows={delegationsState.data}
              rowKey={(d) => d.id}
            />
          )}
        </TabPanel>
      </Tabs>

      {/* REQUEST DETAIL SHEET / DIALOG */}
      {detailTarget && (
        <RequestDetailModal
          target={detailTarget}
          getToken={getToken}
          isMobile={isMobile}
          formatUser={formatUser}
          onClose={() => setDetailTarget(null)}
          onDecide={handleOpenDecision}
        />
      )}

      {/* APPROVE / REJECT DECISION SHEET / DIALOG */}
      {decisionTarget && (
        <DecisionModal
          key={`${decisionTarget.request.id}-${decisionTarget.mode}`}
          target={decisionTarget}
          getToken={getToken}
          isMobile={isMobile}
          onClose={() => setDecisionTarget(null)}
          onReloadRequest={(fresh) =>
            setDecisionTarget((prev) => (prev && prev.request.id === fresh.id ? { ...prev, request: fresh } : prev))
          }
          onRefreshLists={() => {
            reloadInbox()
            reloadRequests()
          }}
          onDone={() => {
            setDecisionTarget(null)
            reloadInbox()
            reloadRequests()
          }}
        />
      )}

      {/* ADD DELEGATION SHEET / DIALOG */}
      {delegationOpen && (
        <AddDelegationModal
          getToken={getToken}
          users={users}
          isMobile={isMobile}
          onClose={() => setDelegationOpen(false)}
          onCreated={() => {
            setDelegationOpen(false)
            reloadDelegations()
          }}
        />
      )}
    </div>
  )
}

function LoadingCards() {
  return (
    <div className="space-y-3" aria-busy="true">
      <Skeleton className="h-24 w-full" />
      <Skeleton className="h-24 w-full" />
      <Skeleton className="h-24 w-full" />
    </div>
  )
}

function ErrorPanel({ message, onRetry }: { message: string; onRetry: () => void }) {
  const { t } = useT()
  return (
    <Alert variant="destructive">
      <AlertDescription className="flex flex-col gap-3">
        <span>{message}</span>
        <Button type="button" size="sm" variant="outline" className="min-h-11 w-fit md:min-h-8" onClick={onRetry}>
          {t('common.retry')}
        </Button>
      </AlertDescription>
    </Alert>
  )
}

function EmptyPanel({
  icon,
  title,
  description,
}: {
  icon: React.ReactNode
  title: string
  description: string
}) {
  return (
    <Card>
      <CardContent className="flex flex-col items-center justify-center gap-2 py-10 text-center">
        <div className="flex size-11 items-center justify-center rounded-full bg-muted">{icon}</div>
        <h2 className="text-sm font-semibold text-foreground">{title}</h2>
        <p className="max-w-md text-xs text-muted-foreground">{description}</p>
      </CardContent>
    </Card>
  )
}

function RequestDetailModal({
  target,
  getToken,
  isMobile,
  formatUser,
  onClose,
  onDecide,
}: {
  target: DetailTarget
  getToken: () => string
  isMobile: boolean
  formatUser: (id: string | null | undefined) => string
  onClose: () => void
  onDecide: (req: ApprovalRequest, mode: 'approve' | 'reject') => void
}) {
  const { locale, t, l, formatDate, formatNumber } = useT()
  const fetchDetail = useCallback(
    (signal: AbortSignal) => approvalApi.getRequest(getToken(), target.id, signal),
    [getToken, target.id],
  )
  const [state, reload] = useLoad(fetchDetail)

  const canAct = target.canDecide && state.kind === 'ok' && state.data.status === 'PENDING'

  const body = (
    <div className="flex flex-col gap-4">
      {state.kind === 'loading' ? (
        <LoadingCards />
      ) : state.kind === 'error' ? (
        <ErrorPanel message={approvalErrorMessage(state.error, locale)} onRetry={reload} />
      ) : (
        <>
          <div className="space-y-3">
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="font-mono text-sm font-semibold text-foreground">
                {state.data.document_ref || shortId(state.data.document_id)}
              </span>
              <Badge variant="outline">{formatDocumentType(state.data.document_type, locale)}</Badge>
              <Badge variant={statusBadgeVariant(state.data.status)} dot>
                {formatApprovalStatus(state.data.status, locale)}
              </Badge>
              {state.data.priority && (
                <Badge variant={priorityBadgeVariant(state.data.priority)}>
                  {formatPriority(state.data.priority, locale)}
                </Badge>
              )}
              {target.onBehalfOf && (
                <Badge variant="accent">
                  <UserCheck className="size-3" aria-hidden="true" />
                  {t('approvals.detail.onBehalfOf')}
                </Badge>
              )}
            </div>

            <dl className="grid grid-cols-2 gap-3 rounded-lg border border-border bg-muted/40 p-3 text-xs">
              <div>
                <dt className="text-muted-foreground">{t('approvals.detail.rule')}</dt>
                <dd className="mt-0.5 font-medium text-foreground">{state.data.rule_name}</dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{t('approvals.detail.cost')}</dt>
                <dd className="mt-0.5 font-mono font-medium text-foreground tabular-nums">
                  {formatCost(state.data.cost, formatNumber)}
                </dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{l('Tahap', 'Step')}</dt>
                <dd className="mt-0.5 font-medium text-foreground">
                  {t('approvals.detail.stepProgress', {
                    current: state.data.current_step_no,
                    total: state.data.total_steps,
                  })}
                </dd>
              </div>
              <div>
                <dt className="text-muted-foreground">{l('Putaran', 'Round')}</dt>
                <dd className="mt-0.5 font-medium text-foreground">
                  {t('approvals.detail.round', { round: state.data.round })}
                </dd>
              </div>
            </dl>
          </div>

          <Separator />

          <section aria-label={t('approvals.detail.steps')} className="space-y-2">
            <h3 className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
              {t('approvals.detail.steps')}
            </h3>
            <ol className="space-y-2">
              {state.data.steps.map((step) => (
                <li
                  key={step.id}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-card px-3 py-2 text-xs"
                >
                  <div className="min-w-0 space-y-0.5">
                    <div className="flex items-center gap-1.5 font-medium text-foreground">
                      <span className="font-mono text-muted-foreground">#{step.step_no}</span>
                      <span>
                        {step.approver_type === 'ROLE'
                          ? l('Berdasarkan Role', 'By Role')
                          : `${l('Pengguna', 'User')}: ${formatUser(step.user_id)}`}
                      </span>
                    </div>
                    {step.site_mode && (
                      <p className="text-muted-foreground">{formatSiteMode(step.site_mode, locale)}</p>
                    )}
                    {step.due_at && (
                      <p className="inline-flex items-center gap-1 text-muted-foreground">
                        <Clock className="size-3" aria-hidden="true" />
                        {t('approvals.detail.dueAt')}: {formatDate(step.due_at)}
                      </p>
                    )}
                  </div>
                  <Badge variant={statusBadgeVariant(step.status)} dot>
                    {formatApprovalStatus(step.status, locale)}
                  </Badge>
                </li>
              ))}
            </ol>
          </section>

          <Separator />

          <section aria-label={t('approvals.detail.history')} className="space-y-2">
            <h3 className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
              {t('approvals.detail.history')}
            </h3>
            {state.data.actions.length === 0 ? (
              <p className="text-xs text-muted-foreground">{t('common.noData')}</p>
            ) : (
              <ol className="space-y-2">
                {state.data.actions.map((act) => (
                  <li
                    key={act.id}
                    className="space-y-1 rounded-md border border-border bg-card px-3 py-2 text-xs"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="font-semibold text-foreground">
                          {formatActionType(act.action, locale)}
                        </span>
                        <span className="text-muted-foreground">· {formatUser(act.actor_user_id)}</span>
                        {act.on_behalf_of_user_id && (
                          <Badge variant="accent">
                            {t('approvals.detail.onBehalfOf')}: {formatUser(act.on_behalf_of_user_id)}
                          </Badge>
                        )}
                      </div>
                      <span className="font-mono text-[11px] text-muted-foreground tabular-nums">
                        {formatDate(act.created_at, {
                          day: 'numeric',
                          month: 'short',
                          year: 'numeric',
                          hour: '2-digit',
                          minute: '2-digit',
                        })}
                      </span>
                    </div>
                    {act.note && <p className="text-foreground">{act.note}</p>}
                  </li>
                ))}
              </ol>
            )}
          </section>

          {canAct && isMobile && (
            <div
              data-testid="mobile-detail-cta"
              className="sticky right-0 bottom-0 left-0 z-10 -mx-3 -mb-3 flex gap-2 border-t border-border bg-card/95 px-3 py-3 backdrop-blur-xs"
            >
              <Button
                type="button"
                variant="destructive"
                className="min-h-11 flex-1"
                onClick={() => onDecide(state.data, 'reject')}
              >
                <X className="size-4" aria-hidden="true" />
                {t('approvals.action.reject')}
              </Button>
              <Button
                type="button"
                variant="default"
                className="min-h-11 flex-1"
                onClick={() => onDecide(state.data, 'approve')}
              >
                <Check className="size-4" aria-hidden="true" />
                {t('approvals.action.approve')}
              </Button>
            </div>
          )}
        </>
      )}
    </div>
  )

  if (isMobile) {
    return (
      <BottomSheet open title={t('approvals.detail.title')} onClose={onClose}>
        {body}
      </BottomSheet>
    )
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{t('approvals.detail.title')}</DialogTitle>
          <DialogDescription>
            {state.kind === 'ok'
              ? `${state.data.document_ref || shortId(state.data.document_id)} · ${formatDocumentType(state.data.document_type, locale)}`
              : t('common.loading')}
          </DialogDescription>
        </DialogHeader>
        {body}
        {canAct && (
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t('common.close')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              onClick={() => onDecide(state.data, 'reject')}
            >
              <X className="size-4" aria-hidden="true" />
              {t('approvals.action.reject')}
            </Button>
            <Button
              type="button"
              variant="default"
              onClick={() => onDecide(state.data, 'approve')}
            >
              <Check className="size-4" aria-hidden="true" />
              {t('approvals.action.approve')}
            </Button>
          </DialogFooter>
        )}
      </DialogContent>
    </Dialog>
  )
}

function DecisionModal({
  target,
  getToken,
  isMobile,
  onClose,
  onReloadRequest,
  onRefreshLists,
  onDone,
}: {
  target: DecisionTarget
  getToken: () => string
  isMobile: boolean
  onClose: () => void
  onReloadRequest: (fresh: ApprovalRequest) => void
  onRefreshLists: () => void
  onDone: () => void
}) {
  const { locale, t } = useT()
  const { toast } = useToast()
  const noteId = useId()
  const errId = `${noteId}-error`

  const formRef = useRef<HTMLFormElement>(null)
  const conflictAbortRef = useRef<AbortController | null>(null)

  const [note, setNote] = useState('')
  const [noteError, setNoteError] = useState<string | null>(null)
  const [conflictNotice, setConflictNotice] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const [focusInvalidSeq, setFocusInvalidSeq] = useState(0)

  useEffect(() => () => conflictAbortRef.current?.abort(), [])

  useEffect(() => {
    if (focusInvalidSeq === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [focusInvalidSeq])

  const handleClose = useCallback(() => {
    if (submitting) return
    onClose()
  }, [submitting, onClose])

  const isReject = target.mode === 'reject'
  const isClosed = target.request.status !== 'PENDING'
  const title = isReject ? t('approvals.decision.rejectTitle') : t('approvals.decision.approveTitle')

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (submitting || isClosed) return
    if (isReject && !note.trim()) {
      setNoteError(t('approvals.decision.rejectNoteRequired'))
      setFocusInvalidSeq((n) => n + 1)
      return
    }
    setNoteError(null)
    setConflictNotice(null)
    setSubmitting(true)
    try {
      if (isReject) {
        await approvalApi.reject(getToken(), target.request.id, target.request.version, note)
        toast({ variant: 'success', title: t('approvals.decision.rejectedToast') })
      } else {
        await approvalApi.approve(getToken(), target.request.id, target.request.version, note)
        toast({ variant: 'success', title: t('approvals.decision.approvedToast') })
      }
      onDone()
    } catch (err) {
      if (err instanceof ApiError && (err.status === 409 || err.code === 'version_conflict')) {
        const msg = approvalErrorMessage(err, locale)
        setConflictNotice(msg)
        toast({ variant: 'warning', title: msg })
        onRefreshLists()
        conflictAbortRef.current?.abort()
        const ctrl = new AbortController()
        conflictAbortRef.current = ctrl
        try {
          const fresh = await approvalApi.getRequest(getToken(), target.request.id, ctrl.signal)
          if (!ctrl.signal.aborted) {
            onReloadRequest(fresh)
          }
        } catch {
          // Ignore follow-up reload error; user already saw conflict notice and toast.
        }
      } else {
        toast({ variant: 'danger', title: approvalErrorMessage(err, locale) })
      }
    } finally {
      setSubmitting(false)
    }
  }

  const formContent = (
    <form ref={formRef} noValidate onSubmit={handleSubmit} className="flex flex-col gap-4">
      {conflictNotice && (
        <Alert variant="destructive">
          <AlertDescription>{conflictNotice}</AlertDescription>
        </Alert>
      )}

      <div className="rounded-md border border-border bg-muted/40 px-3 py-2 text-xs">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="font-mono font-semibold text-foreground">
            {target.request.document_ref || shortId(target.request.document_id)}
          </span>
          <Badge variant="outline">{formatDocumentType(target.request.document_type, locale)}</Badge>
          {isClosed && (
            <Badge variant={statusBadgeVariant(target.request.status)} dot>
              {formatApprovalStatus(target.request.status, locale)}
            </Badge>
          )}
        </div>
        <p className="mt-1 text-muted-foreground">
          {target.request.rule_name} ·{' '}
          {t('approvals.detail.stepProgress', {
            current: target.request.current_step_no,
            total: target.request.total_steps,
          })}
        </p>
      </div>

      <div className="space-y-1.5">
        <Label htmlFor={noteId}>
          {isReject ? t('approvals.decision.rejectReasonLabel') : t('approvals.decision.noteLabel')}
          <FieldRequirement required={isReject} />
        </Label>
        <Textarea
          id={noteId}
          value={note}
          disabled={submitting || isClosed}
          onChange={(e) => {
            setNote(e.target.value)
            if (noteError) setNoteError(null)
          }}
          placeholder={
            isReject
              ? t('approvals.decision.rejectReasonPlaceholder')
              : t('approvals.decision.notePlaceholder')
          }
          aria-invalid={Boolean(noteError)}
          aria-describedby={noteError ? errId : undefined}
          className="min-h-24 text-base md:text-sm"
        />
        {noteError && (
          <p id={errId} role="alert" className="text-xs font-medium text-destructive">
            {noteError}
          </p>
        )}
      </div>

      {isMobile ? (
        <div
          data-testid="mobile-decision-cta"
          className="sticky right-0 bottom-0 left-0 z-10 -mx-3 -mb-3 flex gap-2 border-t border-border bg-card/95 px-3 py-3 backdrop-blur-xs"
        >
          <Button
            type="button"
            variant="outline"
            className="min-h-11 flex-1"
            disabled={submitting}
            onClick={handleClose}
          >
            {t('common.cancel')}
          </Button>
          <Button
            type="submit"
            variant={isReject ? 'destructive' : 'default'}
            className="min-h-11 flex-1"
            disabled={submitting || isClosed}
          >
            {isReject ? t('approvals.action.reject') : t('approvals.action.approve')}
          </Button>
        </div>
      ) : (
        <DialogFooter>
          <Button type="button" variant="outline" disabled={submitting} onClick={handleClose}>
            {t('common.cancel')}
          </Button>
          <Button
            type="submit"
            variant={isReject ? 'destructive' : 'default'}
            disabled={submitting || isClosed}
          >
            {isReject ? t('approvals.action.reject') : t('approvals.action.approve')}
          </Button>
        </DialogFooter>
      )}
    </form>
  )

  if (isMobile) {
    return (
      <BottomSheet open title={title} onClose={handleClose}>
        {formContent}
      </BottomSheet>
    )
  }

  return (
    <Dialog open onOpenChange={(open) => !open && handleClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>
            {target.request.document_ref || shortId(target.request.document_id)}
          </DialogDescription>
        </DialogHeader>
        {formContent}
      </DialogContent>
    </Dialog>
  )
}

interface DelegationFieldErrors {
  delegateUserId?: string
  documentType?: string
  startsDate?: string
  endsDate?: string
  reason?: string
}

function AddDelegationModal({
  getToken,
  users,
  isMobile,
  onClose,
  onCreated,
}: {
  getToken: () => string
  users: User[] | null
  isMobile: boolean
  onClose: () => void
  onCreated: () => void
}) {
  const { locale, t, l } = useT()
  const { toast } = useToast()

  const userFieldId = useId()
  const docTypeFieldId = useId()
  const startsFieldId = useId()
  const endsFieldId = useId()
  const reasonFieldId = useId()

  const userErrId = `${userFieldId}-error`
  const docTypeErrId = `${docTypeFieldId}-error`
  const startsErrId = `${startsFieldId}-error`
  const endsErrId = `${endsFieldId}-error`
  const reasonErrId = `${reasonFieldId}-error`

  const formRef = useRef<HTMLFormElement>(null)

  const [delegateUserId, setDelegateUserId] = useState('')
  const [documentType, setDocumentType] = useState<DocumentType | 'ALL'>('ALL')
  const [startsDate, setStartsDate] = useState('')
  const [endsDate, setEndsDate] = useState('')
  const [reason, setReason] = useState('')
  const [errors, setErrors] = useState<DelegationFieldErrors>({})
  const [submitting, setSubmitting] = useState(false)
  const [focusInvalidSeq, setFocusInvalidSeq] = useState(0)

  useEffect(() => {
    if (focusInvalidSeq === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [focusInvalidSeq])

  const handleClose = useCallback(() => {
    if (submitting) return
    onClose()
  }, [submitting, onClose])

  const usingFallbackInput = !users || users.length === 0

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (submitting) return
    const nextErrors: DelegationFieldErrors = {}
    const trimmedUser = delegateUserId.trim()
    if (!trimmedUser) {
      nextErrors.delegateUserId = l('Penerima delegasi wajib diisi.', 'Delegate user is required.')
    } else if (usingFallbackInput && !UUID_RE.test(trimmedUser)) {
      nextErrors.delegateUserId = l('Format UUID pengguna tidak valid.', 'Invalid user UUID format.')
    }
    if (!startsDate) {
      nextErrors.startsDate = l('Tanggal mulai wajib diisi.', 'Start date is required.')
    }
    if (!endsDate) {
      nextErrors.endsDate = l('Tanggal berakhir wajib diisi.', 'End date is required.')
    }
    if (startsDate && endsDate) {
      const startsAt = `${startsDate}T00:00:00Z`
      const endsAt = `${endsDate}T23:59:59Z`
      if (new Date(endsAt).getTime() <= new Date(startsAt).getTime()) {
        nextErrors.endsDate = l(
          'Tanggal berakhir harus setelah tanggal mulai.',
          'End date must be after start date.',
        )
      }
    }
    if (reason.trim().length > 500) {
      nextErrors.reason = l('Alasan maksimal 500 karakter.', 'Reason must be at most 500 characters.')
    }

    if (Object.keys(nextErrors).length > 0) {
      setErrors(nextErrors)
      setFocusInvalidSeq((n) => n + 1)
      return
    }

    setErrors({})
    setSubmitting(true)
    try {
      await approvalApi.createDelegation(getToken(), {
        delegate_user_id: trimmedUser,
        document_type: documentType === 'ALL' ? null : documentType,
        starts_at: `${startsDate}T00:00:00Z`,
        ends_at: `${endsDate}T23:59:59Z`,
        reason: reason.trim() || undefined,
      })
      toast({
        variant: 'success',
        title: t('approvals.delegation.createdToast'),
      })
      onCreated()
    } catch (err) {
      if (err instanceof ApiError && Object.keys(err.fields).length > 0) {
        const serverErrors: DelegationFieldErrors = {}
        if (err.fields.delegate_user_id) {
          serverErrors.delegateUserId = delegationFieldErrorMessage(err.fields.delegate_user_id, locale)
        }
        if (err.fields.document_type) {
          serverErrors.documentType = delegationFieldErrorMessage(err.fields.document_type, locale)
        }
        if (err.fields.starts_at) {
          serverErrors.startsDate = delegationFieldErrorMessage(err.fields.starts_at, locale)
        }
        if (err.fields.ends_at) {
          serverErrors.endsDate = delegationFieldErrorMessage(err.fields.ends_at, locale)
        }
        if (err.fields.reason) {
          serverErrors.reason = delegationFieldErrorMessage(err.fields.reason, locale)
        }
        if (Object.keys(serverErrors).length > 0) {
          setErrors(serverErrors)
          setFocusInvalidSeq((n) => n + 1)
          return
        }
      }
      toast({
        variant: 'danger',
        title: approvalErrorMessage(err, locale),
      })
    } finally {
      setSubmitting(false)
    }
  }

  const formContent = (
    <form ref={formRef} noValidate onSubmit={handleSubmit} className="flex flex-col gap-4">
      <div className="space-y-1.5">
        <Label htmlFor={userFieldId}>
          {t('approvals.delegation.delegateUser')}
          <FieldRequirement required />
        </Label>
        {!usingFallbackInput ? (
          <Select
            value={delegateUserId}
            onValueChange={(v) => {
              setDelegateUserId(v)
              if (errors.delegateUserId) setErrors((prev) => ({ ...prev, delegateUserId: undefined }))
            }}
          >
            <SelectTrigger
              id={userFieldId}
              className="min-h-11 w-full text-base md:min-h-9 md:text-sm"
              aria-invalid={Boolean(errors.delegateUserId)}
              aria-describedby={errors.delegateUserId ? userErrId : undefined}
            >
              <SelectValue placeholder={l('Pilih pengguna…', 'Select user…')} />
            </SelectTrigger>
            <SelectContent>
              {users.map((u) => (
                <SelectItem key={u.id} value={u.id}>
                  {u.display_name ? `${u.display_name} (${u.email})` : u.email}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : (
          <Input
            id={userFieldId}
            value={delegateUserId}
            onChange={(e) => {
              setDelegateUserId(e.target.value)
              if (errors.delegateUserId) setErrors((prev) => ({ ...prev, delegateUserId: undefined }))
            }}
            placeholder={l('Masukkan UUID pengguna…', 'Enter user UUID…')}
            aria-invalid={Boolean(errors.delegateUserId)}
            aria-describedby={errors.delegateUserId ? userErrId : undefined}
            className="min-h-11 text-base md:min-h-9 md:text-sm"
          />
        )}
        {errors.delegateUserId && (
          <p id={userErrId} role="alert" className="text-xs font-medium text-destructive">
            {errors.delegateUserId}
          </p>
        )}
      </div>

      <div className="space-y-1.5">
        <Label htmlFor={docTypeFieldId}>
          {t('approvals.delegation.documentType')}
          <FieldRequirement />
        </Label>
        <Select
          value={documentType}
          onValueChange={(v) => {
            setDocumentType(v as DocumentType | 'ALL')
            if (errors.documentType) setErrors((prev) => ({ ...prev, documentType: undefined }))
          }}
        >
          <SelectTrigger
            id={docTypeFieldId}
            aria-invalid={Boolean(errors.documentType)}
            aria-describedby={errors.documentType ? docTypeErrId : undefined}
            className="min-h-11 w-full text-base md:min-h-9 md:text-sm"
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="ALL">{t('approvals.delegation.allDocuments')}</SelectItem>
            {DOCUMENT_TYPES.map((dt) => (
              <SelectItem key={dt} value={dt}>
                {formatDocumentType(dt, locale)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {errors.documentType && (
          <p id={docTypeErrId} role="alert" className="text-xs font-medium text-destructive">
            {errors.documentType}
          </p>
        )}
      </div>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label htmlFor={startsFieldId}>
            {t('approvals.delegation.startsAt')}
            <FieldRequirement required />
          </Label>
          <DatePicker
            id={startsFieldId}
            value={startsDate}
            onChange={(v) => {
              setStartsDate(v)
              if (errors.startsDate) setErrors((prev) => ({ ...prev, startsDate: undefined }))
            }}
            aria-invalid={Boolean(errors.startsDate)}
            aria-describedby={errors.startsDate ? startsErrId : undefined}
            className="min-h-11 text-base md:min-h-9 md:text-sm"
          />
          {errors.startsDate && (
            <p id={startsErrId} role="alert" className="text-xs font-medium text-destructive">
              {errors.startsDate}
            </p>
          )}
        </div>

        <div className="space-y-1.5">
          <Label htmlFor={endsFieldId}>
            {t('approvals.delegation.endsAt')}
            <FieldRequirement required />
          </Label>
          <DatePicker
            id={endsFieldId}
            value={endsDate}
            onChange={(v) => {
              setEndsDate(v)
              if (errors.endsDate) setErrors((prev) => ({ ...prev, endsDate: undefined }))
            }}
            aria-invalid={Boolean(errors.endsDate)}
            aria-describedby={errors.endsDate ? endsErrId : undefined}
            className="min-h-11 text-base md:min-h-9 md:text-sm"
          />
          {errors.endsDate && (
            <p id={endsErrId} role="alert" className="text-xs font-medium text-destructive">
              {errors.endsDate}
            </p>
          )}
        </div>
      </div>

      <div className="space-y-1.5">
        <Label htmlFor={reasonFieldId}>
          {t('approvals.delegation.reason')}
          <FieldRequirement />
        </Label>
        <Input
          id={reasonFieldId}
          value={reason}
          onChange={(e) => {
            setReason(e.target.value)
            if (errors.reason) setErrors((prev) => ({ ...prev, reason: undefined }))
          }}
          placeholder={t('approvals.delegation.reasonPlaceholder')}
          aria-invalid={Boolean(errors.reason)}
          aria-describedby={errors.reason ? reasonErrId : undefined}
          className="min-h-11 text-base md:min-h-9 md:text-sm"
        />
        {errors.reason && (
          <p id={reasonErrId} role="alert" className="text-xs font-medium text-destructive">
            {errors.reason}
          </p>
        )}
      </div>

      {isMobile ? (
        <div className="sticky right-0 bottom-0 left-0 z-10 -mx-3 -mb-3 flex gap-2 border-t border-border bg-card/95 px-3 py-3 backdrop-blur-xs">
          <Button
            type="button"
            variant="outline"
            className="min-h-11 flex-1"
            disabled={submitting}
            onClick={handleClose}
          >
            {t('common.cancel')}
          </Button>
          <Button type="submit" className="min-h-11 flex-1" disabled={submitting}>
            {submitting ? t('common.saving') : t('common.save')}
          </Button>
        </div>
      ) : (
        <DialogFooter>
          <Button type="button" variant="outline" disabled={submitting} onClick={handleClose}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" disabled={submitting}>
            {submitting ? t('common.saving') : t('common.save')}
          </Button>
        </DialogFooter>
      )}
    </form>
  )

  if (isMobile) {
    return (
      <BottomSheet open title={t('approvals.delegation.dialogTitle')} onClose={handleClose}>
        {formContent}
      </BottomSheet>
    )
  }

  return (
    <Dialog open onOpenChange={(open) => !open && handleClose()}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('approvals.delegation.dialogTitle')}</DialogTitle>
          <DialogDescription>{t('approvals.delegations.emptyDesc')}</DialogDescription>
        </DialogHeader>
        {formContent}
      </DialogContent>
    </Dialog>
  )
}
