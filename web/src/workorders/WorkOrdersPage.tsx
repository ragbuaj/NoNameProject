import { useCallback, useContext, useEffect, useId, useMemo, useRef, useState } from 'react'
import {
  AlertTriangle,
  CalendarClock,
  Check,
  CheckCircle2,
  ChevronRight,
  Circle,
  ExternalLink,
  PackageCheck,
  PauseCircle,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  Send,
  ShieldAlert,
  Wrench,
  X,
} from 'lucide-react'

import { DataTable, Pager, type Column } from '@/components/DataTable'
import { LoadStatus } from '@/components/load'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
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
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { TabButton, TabList, TabPanel, Tabs } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { useToast } from '@/components/ui/toast'
import { useLoad } from '@/components/useLoad'
import { useT, type Locale } from '@/i18n'
import { cn } from '@/lib/utils'
import { ApiError } from '@/org/api'
import { BottomSheet } from '@/shell/BottomSheet'
import { useIsMobile } from '@/shell/hooks'
import { usePermissions } from '@/shell/permState'
import { RouterContext } from '@/shell/routerContext'
import { workRequestApi, type WorkRequest } from '@/workrequests/api'

import {
  formatExecutorType,
  formatRetroactiveStatus,
  formatToolStatus,
  formatWOPriority,
  formatWOStatus,
  formatWOType,
  RETROACTIVE_APPROVAL_STATUSES,
  retroactiveStatusVariant,
  toolStatusBadgeVariant,
  WORK_ORDER_PRIORITIES,
  WORK_ORDER_STATUSES,
  WORK_ORDER_STEPPER_STAGES,
  WORK_ORDER_TYPES,
  woPriorityBadgeVariant,
  workOrderApi,
  workOrderErrorMessage,
  woStatusBadgeVariant,
  type EmergencySiteSummary,
  type RetroactiveApprovalStatus,
  type ToolLoanItem,
  type ToolStatus,
  type WorkOrderDetail,
  type WorkOrderPriority,
  type WorkOrderStatus,
  type WorkOrderSummary,
  type WorkOrderTool,
  type WorkOrderToolResult,
  type WorkOrderType,
} from './api'
import { ReserveToolDialog, ReturnToolDialog } from './ToolLoanDialogs'
import { WorkOrderExecuteView } from './WorkOrderExecuteView'
import { WorkOrderFormModal } from './WorkOrderFormModal'

function formatDateTime(iso: string | null | undefined, locale: Locale): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString(locale === 'en' ? 'en-US' : 'id-ID', {
    dateStyle: 'medium',
    timeStyle: 'short',
  })
}

function formatDateRange(
  start: string | null | undefined,
  end: string | null | undefined,
  locale: Locale,
): string {
  if (!start && !end) return '—'
  const fmt = (iso: string) => {
    const d = new Date(iso)
    if (Number.isNaN(d.getTime())) return iso
    return d.toLocaleDateString(locale === 'en' ? 'en-US' : 'id-ID', { dateStyle: 'medium' })
  }
  if (start && end) return `${fmt(start)} – ${fmt(end)}`
  if (start) return fmt(start)
  return fmt(end!)
}

function formatCurrency(
  value: string | null | undefined,
  formatNumber: (v: number, opts?: Intl.NumberFormatOptions) => string,
): string {
  if (value === null || value === undefined || value === '') return '—'
  const num = Number(value)
  if (!Number.isFinite(num)) return value
  return `Rp ${formatNumber(num, { maximumFractionDigits: 0 })}`
}

function isoDateOnly(iso: string | null | undefined): string {
  if (!iso) return ''
  const match = /^(\d{4}-\d{2}-\d{2})/.exec(iso.trim())
  return match ? match[1] : ''
}

function WorkOrderStepper({
  status,
  locale,
  ariaLabel,
}: {
  status: WorkOrderStatus
  locale: Locale
  ariaLabel: string
}) {
  const isOnHold = status === 'DITUNDA'
  const activeStageIndex = isOnHold
    ? WORK_ORDER_STEPPER_STAGES.indexOf('DIKERJAKAN')
    : WORK_ORDER_STEPPER_STAGES.indexOf(status)

  return (
    <ol
      aria-label={ariaLabel}
      className="flex flex-wrap items-center gap-1.5 rounded-lg border border-border bg-muted/40 p-3"
    >
      {WORK_ORDER_STEPPER_STAGES.map((stage, idx) => {
        const isDone = activeStageIndex > idx
        const isCurrent = !isOnHold && activeStageIndex === idx
        const isPausedHere = isOnHold && stage === 'DIKERJAKAN'

        return (
          <li key={stage} className="inline-flex items-center gap-1.5">
            <span
              aria-current={isCurrent || isPausedHere ? 'step' : undefined}
              className={cn(
                'inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium',
                isDone &&
                  'border-[var(--status-success-border)] bg-[var(--status-success-bg)] text-[var(--status-success-fg)]',
                isCurrent && 'border-primary bg-accent font-semibold text-primary',
                isPausedHere &&
                  'border-[var(--status-danger-border)] bg-[var(--status-danger-bg)] font-semibold text-[var(--status-danger-fg)]',
                !isDone && !isCurrent && !isPausedHere && 'border-border bg-card text-muted-foreground',
              )}
            >
              {isDone ? (
                <Check className="size-3 shrink-0" aria-hidden="true" />
              ) : isPausedHere ? (
                <PauseCircle className="size-3 shrink-0" aria-hidden="true" />
              ) : (
                <Circle className="size-2.5 shrink-0" aria-hidden="true" />
              )}
              <span className="leading-snug break-words">{formatWOStatus(stage, locale)}</span>
            </span>
            {idx < WORK_ORDER_STEPPER_STAGES.length - 1 && (
              <ChevronRight className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
            )}
          </li>
        )
      })}

      {isOnHold && (
        <li className="inline-flex items-center">
          <Badge variant="danger" dot className="ml-1">
            {formatWOStatus('DITUNDA', locale)}
          </Badge>
        </li>
      )}
    </ol>
  )
}

interface HoldDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  submitting: boolean
  onConfirm: (reason: string, timeoutHours: number | null) => void
}

function HoldWorkOrderDialog({ open, onOpenChange, submitting, onConfirm }: HoldDialogProps) {
  const { t } = useT()
  const formRef = useRef<HTMLFormElement>(null)
  const reasonId = useId()
  const reasonErrId = useId()
  const timeoutId = useId()
  const timeoutErrId = useId()

  const [reason, setReason] = useState('')
  const [timeoutHours, setTimeoutHours] = useState('')
  const [reasonError, setReasonError] = useState<string | null>(null)
  const [timeoutError, setTimeoutError] = useState<string | null>(null)
  const [validationTick, setValidationTick] = useState(0)

  useEffect(() => {
    if (validationTick === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [validationTick])

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    const trimmed = reason.trim()
    let valid = true
    if (!trimmed) {
      setReasonError(t('wo.hold.reasonRequired'))
      valid = false
    } else {
      setReasonError(null)
    }

    let parsedTimeout: number | null = null
    if (timeoutHours.trim()) {
      const n = Number(timeoutHours.trim())
      if (!Number.isFinite(n) || n <= 0) {
        setTimeoutError(t('wo.hold.timeoutInvalid'))
        valid = false
      } else {
        parsedTimeout = Math.round(n)
        setTimeoutError(null)
      }
    } else {
      setTimeoutError(null)
    }

    if (!valid) {
      setValidationTick((n) => n + 1)
      return
    }
    onConfirm(trimmed, parsedTimeout)
  }

  return (
    <Dialog open={open} onOpenChange={(next) => !submitting && onOpenChange(next)}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t('wo.hold.dialogTitle')}</DialogTitle>
          <DialogDescription>{t('wo.hold.dialogDesc')}</DialogDescription>
        </DialogHeader>
        <form ref={formRef} noValidate onSubmit={handleSubmit} className="space-y-4">
          <div className="space-y-1.5">
            <Label htmlFor={reasonId}>
              {t('wo.hold.reasonInput')}
              <FieldRequirement required />
            </Label>
            <Textarea
              id={reasonId}
              rows={3}
              className="text-base sm:text-sm"
              placeholder={t('wo.hold.reasonPlaceholder')}
              value={reason}
              disabled={submitting}
              aria-invalid={reasonError ? 'true' : undefined}
              aria-describedby={reasonError ? reasonErrId : undefined}
              onChange={(e) => {
                setReason(e.target.value)
                if (reasonError) setReasonError(null)
              }}
            />
            {reasonError && (
              <p id={reasonErrId} role="alert" className="text-sm text-destructive">
                {reasonError}
              </p>
            )}
          </div>

          <div className="space-y-1.5">
            <Label htmlFor={timeoutId}>
              {t('wo.hold.timeoutLabel')}
              <FieldRequirement />
            </Label>
            <Input
              id={timeoutId}
              type="number"
              min={1}
              inputMode="numeric"
              className="min-h-11 text-base sm:min-h-9 sm:text-sm"
              placeholder={t('wo.hold.timeoutPlaceholder')}
              value={timeoutHours}
              disabled={submitting}
              aria-invalid={timeoutError ? 'true' : undefined}
              aria-describedby={timeoutError ? timeoutErrId : undefined}
              onChange={(e) => {
                setTimeoutHours(e.target.value)
                if (timeoutError) setTimeoutError(null)
              }}
            />
            {timeoutError && (
              <p id={timeoutErrId} role="alert" className="text-sm text-destructive">
                {timeoutError}
              </p>
            )}
          </div>

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              className="min-h-11 sm:min-h-9"
              disabled={submitting}
              onClick={() => onOpenChange(false)}
            >
              {t('common.cancel')}
            </Button>
            <Button type="submit" variant="destructive" className="min-h-11 sm:min-h-9" disabled={submitting}>
              {submitting ? t('wo.action.processing') : t('wo.hold.confirm')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

interface ScheduleDialogProps {
  open: boolean
  initialStart: string | null
  initialEnd: string | null
  submitting: boolean
  onOpenChange: (open: boolean) => void
  onConfirm: (startRfc3339: string | null, endRfc3339: string | null) => void
}

function ScheduleWorkOrderDialog({
  open,
  initialStart,
  initialEnd,
  submitting,
  onOpenChange,
  onConfirm,
}: ScheduleDialogProps) {
  const { t } = useT()
  const formRef = useRef<HTMLFormElement>(null)
  const startId = useId()
  const endId = useId()
  const errId = useId()
  const [start, setStart] = useState(() => isoDateOnly(initialStart))
  const [end, setEnd] = useState(() => isoDateOnly(initialEnd))
  const [error, setError] = useState<string | null>(null)
  const [validationTick, setValidationTick] = useState(0)

  useEffect(() => {
    if (validationTick === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [validationTick])

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    if (start && end && end < start) {
      setError(t('wo.schedule.endBeforeStart'))
      setValidationTick((n) => n + 1)
      return
    }
    setError(null)
    onConfirm(
      start ? `${start}T00:00:00Z` : null,
      end ? `${end}T23:59:59Z` : null,
    )
  }

  return (
    <Dialog open={open} onOpenChange={(next) => !submitting && onOpenChange(next)}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t('wo.schedule.dialogTitle')}</DialogTitle>
          <DialogDescription>{t('wo.schedule.dialogDesc')}</DialogDescription>
        </DialogHeader>
        <form ref={formRef} noValidate onSubmit={handleSubmit} className="space-y-4">
          <div className="space-y-1.5">
            <Label htmlFor={startId}>
              {t('wo.schedule.startLabel')}
              <FieldRequirement />
            </Label>
            <DatePicker
              id={startId}
              className="min-h-11 sm:min-h-9"
              value={start}
              onChange={(v) => {
                setStart(v)
                if (error) setError(null)
              }}
              clearable
              disabled={submitting}
              ariaLabel={t('wo.schedule.startLabel')}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor={endId}>
              {t('wo.schedule.endLabel')}
              <FieldRequirement />
            </Label>
            <DatePicker
              id={endId}
              className="min-h-11 sm:min-h-9"
              value={end}
              onChange={(v) => {
                setEnd(v)
                if (error) setError(null)
              }}
              minDate={start || undefined}
              clearable
              disabled={submitting}
              ariaLabel={t('wo.schedule.endLabel')}
              aria-invalid={Boolean(error)}
              aria-describedby={error ? errId : undefined}
            />
            {error && (
              <p id={errId} role="alert" className="text-sm text-destructive">
                {error}
              </p>
            )}
          </div>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              className="min-h-11 sm:min-h-9"
              disabled={submitting}
              onClick={() => onOpenChange(false)}
            >
              {t('common.cancel')}
            </Button>
            <Button type="submit" className="min-h-11 sm:min-h-9" disabled={submitting}>
              {submitting ? t('wo.action.processing') : t('wo.schedule.confirm')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

interface DetailModalProps {
  woId: string
  initialSummary?: WorkOrderSummary | null
  token: string
  canCreate: boolean
  canExecute: boolean
  onClose: () => void
  onEdit: (detail: WorkOrderDetail) => void
  onExecute: (detail: WorkOrderDetail) => void
  onChanged: (updated: WorkOrderDetail) => void
  onNavigateApproval: () => void
}

function WorkOrderDetailModal({
  woId,
  initialSummary,
  token,
  canCreate,
  canExecute,
  onClose,
  onEdit,
  onExecute,
  onChanged,
  onNavigateApproval,
}: DetailModalProps) {
  const { locale, t, formatNumber } = useT()
  const { toast } = useToast()
  const isMobile = useIsMobile()

  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const localeRef = useRef(locale)
  useEffect(() => {
    localeRef.current = locale
  }, [locale])

  const [detail, setDetail] = useState<WorkOrderDetail | null>(null)
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [actionBusy, setActionBusy] = useState<string | null>(null)
  const [holdOpen, setHoldOpen] = useState(false)
  const [scheduleOpen, setScheduleOpen] = useState(false)
  const [reserveOpen, setReserveOpen] = useState(false)
  const [reservingTool, setReservingTool] = useState<WorkOrderTool | null>(null)
  const [returningTool, setReturningTool] = useState<WorkOrderTool | null>(null)
  const [toolActionBusyId, setToolActionBusyId] = useState<string | null>(null)
  const closeGateId = useId()

  const actionAbortRef = useRef<AbortController | null>(null)
  useEffect(() => {
    return () => {
      actionAbortRef.current?.abort()
    }
  }, [])

  const handleClose = useCallback(() => {
    if (actionBusy !== null) return
    onClose()
  }, [actionBusy, onClose])

  useEffect(() => {
    const ctrl = new AbortController()
    workOrderApi
      .get(getToken(), woId, ctrl.signal)
      .then((fresh) => {
        if (ctrl.signal.aborted) return
        setDetail(fresh)
        setLoadError(null)
      })
      .catch((err: unknown) => {
        if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
        setLoadError(workOrderErrorMessage(err, localeRef.current))
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false)
      })
    return () => ctrl.abort()
  }, [getToken, woId])

  const handleConflict = async (ctrl: AbortController) => {
    try {
      const fresh = await workOrderApi.get(getToken(), woId, ctrl.signal)
      if (ctrl.signal.aborted) return
      setDetail(fresh)
      setLoadError(null)
      if (fresh.status !== 'DIKERJAKAN' || !fresh.allowed_transitions.includes('DITUNDA')) {
        setHoldOpen(false)
      }
      if (fresh.status !== 'DISETUJUI' || !fresh.allowed_transitions.includes('DIJADWALKAN')) {
        setScheduleOpen(false)
      }
      onChanged(fresh)
      toast({
        title: t('wo.detail.conflictTitle'),
        description: t('wo.detail.conflictNotice'),
        variant: 'warning',
      })
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      const reloadMsg = t('wo.detail.conflictReloadFailed')
      setLoadError(reloadMsg)
      toast({
        title: t('wo.detail.conflictTitle'),
        description: reloadMsg,
        variant: 'danger',
      })
    }
  }

  const handleSubmitForApproval = async () => {
    if (!detail || actionBusy) return
    const isRetroactiveSubmit = detail.is_emergency && detail.status !== 'DRAFT'
    actionAbortRef.current?.abort()
    const ctrl = new AbortController()
    actionAbortRef.current = ctrl
    setActionBusy('submit')
    try {
      const updated = await workOrderApi.submit(getToken(), detail.id, detail.version, ctrl.signal)
      if (ctrl.signal.aborted) return
      setDetail(updated)
      onChanged(updated)
      toast({
        title: isRetroactiveSubmit
          ? t('wo.toast.retroSubmitSuccessTitle')
          : t('wo.toast.submitSuccessTitle'),
        description: isRetroactiveSubmit
          ? t('wo.toast.retroSubmitSuccessDesc', { woNo: updated.wo_no })
          : t('wo.toast.submitSuccessDesc', {
              woNo: updated.wo_no,
              status: formatWOStatus(updated.status, localeRef.current),
            }),
        variant: 'success',
      })
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      if (err instanceof ApiError && err.status === 409 && err.code === 'version_conflict') {
        await handleConflict(ctrl)
      } else {
        toast({
          title: t('wo.toast.submitFailTitle'),
          description: workOrderErrorMessage(err, localeRef.current),
          variant: 'danger',
        })
      }
    } finally {
      if (!ctrl.signal.aborted) setActionBusy(null)
    }
  }

  const handleTransition = async (
    targetStatus: WorkOrderStatus,
    extra: {
      reason?: string
      scheduled_start?: string | null
      scheduled_end?: string | null
      hold_timeout_hours?: number | null
    } = {},
  ) => {
    if (!detail || actionBusy) return
    actionAbortRef.current?.abort()
    const ctrl = new AbortController()
    actionAbortRef.current = ctrl
    setActionBusy(targetStatus)
    try {
      const updated = await workOrderApi.transition(
        getToken(),
        detail.id,
        {
          target_status: targetStatus,
          version: detail.version,
          ...extra,
        },
        ctrl.signal,
      )
      if (ctrl.signal.aborted) return
      setDetail(updated)
      onChanged(updated)
      setHoldOpen(false)
      setScheduleOpen(false)
      toast({
        title: t('wo.toast.transitionSuccessTitle'),
        description: t('wo.toast.transitionSuccessDesc', {
          woNo: updated.wo_no,
          status: formatWOStatus(updated.status, localeRef.current),
        }),
        variant: 'success',
      })
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      if (err instanceof ApiError && err.status === 409 && err.code === 'version_conflict') {
        await handleConflict(ctrl)
      } else {
        toast({
          title: t('wo.toast.transitionFailTitle'),
          description: workOrderErrorMessage(err, localeRef.current),
          variant: 'danger',
        })
      }
    } finally {
      if (!ctrl.signal.aborted) setActionBusy(null)
    }
  }

  const detailRef = useRef(detail)
  useEffect(() => {
    detailRef.current = detail
  }, [detail])

  const handleToolMutationResult = useCallback(
    (res: WorkOrderToolResult) => {
      const cur = detailRef.current
      if (!cur) return
      const exists = cur.tools.some((item) => item.id === res.tool.id)
      const nextTools = exists
        ? cur.tools.map((item) => (item.id === res.tool.id ? res.tool : item))
        : [...cur.tools, res.tool]
      const nextDetail: WorkOrderDetail = {
        ...cur,
        version: Math.max(cur.version, res.version),
        tools: nextTools,
      }
      detailRef.current = nextDetail
      setDetail(nextDetail)
      onChanged(nextDetail)
    },
    [onChanged],
  )

  const handleCheckoutTool = async (tool: WorkOrderTool) => {
    if (!detail || toolActionBusyId) return
    setToolActionBusyId(tool.id)
    try {
      const res = await workOrderApi.checkoutTool(getToken(), detail.id, tool.id, {})
      handleToolMutationResult(res)
      toast({
        title: t('wo.tools.toast.checkoutSuccessTitle'),
        description: t('wo.tools.toast.checkoutSuccessDesc', {
          name: res.tool.tool_asset_name || res.tool.tool_name,
        }),
        variant: 'success',
      })
    } catch (err) {
      toast({
        title: t('wo.tools.toast.checkoutFailTitle'),
        description: workOrderErrorMessage(err, localeRef.current),
        variant: 'danger',
      })
    } finally {
      setToolActionBusyId(null)
    }
  }

  const handleCancelTool = async (tool: WorkOrderTool) => {
    if (!detail || toolActionBusyId) return
    setToolActionBusyId(tool.id)
    try {
      const res = await workOrderApi.cancelTool(getToken(), detail.id, tool.id)
      handleToolMutationResult(res)
      toast({
        title: t('wo.tools.toast.cancelSuccessTitle'),
        description: t('wo.tools.toast.cancelSuccessDesc', {
          name: res.tool.tool_asset_name || res.tool.tool_name,
        }),
        variant: 'success',
      })
    } catch (err) {
      toast({
        title: t('wo.tools.toast.cancelFailTitle'),
        description: workOrderErrorMessage(err, localeRef.current),
        variant: 'danger',
      })
    } finally {
      setToolActionBusyId(null)
    }
  }

  const wo = detail ?? initialSummary
  const allowed = detail?.allowed_transitions ?? []

  const canRetroactiveAction =
    Boolean(detail) &&
    canCreate &&
    detail!.is_emergency &&
    (detail!.status === 'DIKERJAKAN' ||
      detail!.status === 'DITUNDA' ||
      detail!.status === 'SELESAI') &&
    (detail!.retroactive_approval_status === 'REQUIRED' ||
      detail!.retroactive_approval_status === 'REJECTED')

  const canEditPlan =
    Boolean(detail) &&
    canCreate &&
    (detail!.status === 'DRAFT' ||
      detail!.status === 'DISETUJUI' ||
      detail!.status === 'DIJADWALKAN' ||
      canRetroactiveAction)

  const canSubmit = Boolean(detail) && canCreate && detail!.status === 'DRAFT'
  const canSubmitRetroactive = canRetroactiveAction
  const canSchedule =
    Boolean(detail) &&
    canCreate &&
    detail!.status === 'DISETUJUI' &&
    allowed.includes('DIJADWALKAN')
  const canStart =
    Boolean(detail) &&
    canExecute &&
    detail!.status === 'DIJADWALKAN' &&
    allowed.includes('DIKERJAKAN')
  const canHold =
    Boolean(detail) &&
    canExecute &&
    detail!.status === 'DIKERJAKAN' &&
    allowed.includes('DITUNDA')
  const canOpenExecute =
    Boolean(detail) &&
    canExecute &&
    detail!.status === 'DIKERJAKAN'
  const canComplete =
    Boolean(detail) &&
    canExecute &&
    detail!.status === 'DIKERJAKAN' &&
    allowed.includes('SELESAI')
  const canResume =
    Boolean(detail) &&
    canExecute &&
    detail!.status === 'DITUNDA' &&
    allowed.includes('DIKERJAKAN')
  const closeBlockedByRetroactive =
    Boolean(detail) &&
    detail!.status === 'SELESAI' &&
    detail!.is_emergency &&
    detail!.retroactive_approval_status !== 'APPROVED'
  const canCloseWo =
    Boolean(detail) &&
    canCreate &&
    detail!.status === 'SELESAI' &&
    (allowed.includes('DITUTUP') || closeBlockedByRetroactive)

  const hasActions =
    canEditPlan ||
    canSubmit ||
    canSubmitRetroactive ||
    canSchedule ||
    canStart ||
    canOpenExecute ||
    canHold ||
    canComplete ||
    canResume ||
    canCloseWo

  const executorDisplay = wo
    ? wo.executor_type === 'VENDOR'
      ? wo.vendor_name || formatExecutorType('VENDOR', locale)
      : wo.assigned_employee_name || t('wo.unassigned')
    : '—'

  const actionButtons = detail ? (
    <>
      {canEditPlan && (
        <Button
          type="button"
          variant="outline"
          size={isMobile ? 'default' : 'sm'}
          className={isMobile ? 'min-h-11 flex-1' : undefined}
          disabled={actionBusy !== null}
          onClick={() => onEdit(detail)}
        >
          <Pencil className="size-4" aria-hidden="true" />
          {t('wo.action.edit')}
        </Button>
      )}
      {canSubmit && (
        <Button
          type="button"
          size={isMobile ? 'default' : 'sm'}
          className={isMobile ? 'min-h-11 flex-1' : undefined}
          disabled={actionBusy !== null}
          onClick={() => void handleSubmitForApproval()}
        >
          <Send className="size-4" aria-hidden="true" />
          {actionBusy === 'submit' ? t('wo.action.submitting') : t('wo.action.submit')}
        </Button>
      )}
      {canSubmitRetroactive && (
        <Button
          type="button"
          size={isMobile ? 'default' : 'sm'}
          className={isMobile ? 'min-h-11 flex-1' : undefined}
          disabled={actionBusy !== null}
          onClick={() => void handleSubmitForApproval()}
        >
          <Send className="size-4" aria-hidden="true" />
          {actionBusy === 'submit' ? t('wo.action.submitting') : t('wo.action.submitRetroactive')}
        </Button>
      )}
      {canSchedule && (
        <Button
          type="button"
          size={isMobile ? 'default' : 'sm'}
          className={isMobile ? 'min-h-11 flex-1' : undefined}
          disabled={actionBusy !== null}
          onClick={() => setScheduleOpen(true)}
        >
          <CalendarClock className="size-4" aria-hidden="true" />
          {t('wo.action.schedule')}
        </Button>
      )}
      {canStart && (
        <Button
          type="button"
          size={isMobile ? 'default' : 'sm'}
          className={isMobile ? 'min-h-11 flex-1' : undefined}
          disabled={actionBusy !== null}
          onClick={() => void handleTransition('DIKERJAKAN')}
        >
          <Play className="size-4" aria-hidden="true" />
          {actionBusy === 'DIKERJAKAN' ? t('wo.action.processing') : t('wo.action.start')}
        </Button>
      )}
      {canOpenExecute && (
        <Button
          type="button"
          size={isMobile ? 'default' : 'sm'}
          className={isMobile ? 'min-h-11 flex-1' : undefined}
          disabled={actionBusy !== null}
          onClick={() => onExecute(detail)}
        >
          <Wrench className="size-4" aria-hidden="true" />
          {t('wo.action.execute')}
        </Button>
      )}
      {canHold && (
        <Button
          type="button"
          variant="outline"
          size={isMobile ? 'default' : 'sm'}
          className={isMobile ? 'min-h-11 flex-1' : undefined}
          disabled={actionBusy !== null}
          onClick={() => setHoldOpen(true)}
        >
          <PauseCircle className="size-4" aria-hidden="true" />
          {t('wo.action.hold')}
        </Button>
      )}
      {canComplete && (
        <Button
          type="button"
          size={isMobile ? 'default' : 'sm'}
          className={isMobile ? 'min-h-11 flex-1' : undefined}
          disabled={actionBusy !== null}
          onClick={() => void handleTransition('SELESAI')}
        >
          <CheckCircle2 className="size-4" aria-hidden="true" />
          {actionBusy === 'SELESAI' ? t('wo.action.processing') : t('wo.action.complete')}
        </Button>
      )}
      {canResume && (
        <Button
          type="button"
          size={isMobile ? 'default' : 'sm'}
          className={isMobile ? 'min-h-11 flex-1' : undefined}
          disabled={actionBusy !== null}
          onClick={() => void handleTransition('DIKERJAKAN')}
        >
          <Play className="size-4" aria-hidden="true" />
          {actionBusy === 'DIKERJAKAN' ? t('wo.action.processing') : t('wo.action.resume')}
        </Button>
      )}
      {canCloseWo && (
        <Button
          type="button"
          size={isMobile ? 'default' : 'sm'}
          className={isMobile ? 'min-h-11 flex-1' : undefined}
          disabled={actionBusy !== null || closeBlockedByRetroactive}
          aria-describedby={closeBlockedByRetroactive ? closeGateId : undefined}
          title={closeBlockedByRetroactive ? t('wo.closeGate.retroactiveRequired') : undefined}
          onClick={() => void handleTransition('DITUTUP')}
        >
          <Check className="size-4" aria-hidden="true" />
          {actionBusy === 'DITUTUP' ? t('wo.action.processing') : t('wo.action.close')}
        </Button>
      )}
    </>
  ) : null

  const body =
    loading && !detail ? (
      <div className="space-y-3" role="status" aria-label={t('wo.detail.loading')}>
        <Skeleton className="h-6 w-48" />
        <Skeleton className="h-14 w-full" />
        <Skeleton className="h-32 w-full" />
      </div>
    ) : loadError && !detail ? (
      <Alert variant="destructive">
        <AlertDescription>{loadError}</AlertDescription>
      </Alert>
    ) : detail ? (
      <div className="space-y-4">
        {/* Header badges */}
        <div className="space-y-2">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-mono text-xs font-semibold text-muted-foreground tabular-nums">
              {detail.wo_no}
            </span>
            <Badge variant={woStatusBadgeVariant(detail.status)} dot>
              {formatWOStatus(detail.status, locale)}
            </Badge>
            <Badge variant={woPriorityBadgeVariant(detail.priority)}>
              {formatWOPriority(detail.priority, locale)}
            </Badge>
            <Badge variant="outline">{formatWOType(detail.wo_type, locale)}</Badge>
            {detail.is_emergency && (
              <Badge variant="danger">{t('wo.badge.emergency')}</Badge>
            )}
          </div>
          <h3 className="text-base font-semibold text-foreground">{detail.title}</h3>
        </div>

        {/* 7-stage stepper */}
        <WorkOrderStepper
          status={detail.status}
          locale={locale}
          ariaLabel={t('wo.stepper.aria')}
        />

        {/* Emergency WO banner */}
        {detail.is_emergency && (
          <Alert className="border-[var(--status-danger-border)] bg-[var(--status-danger-bg)] text-[var(--status-danger-fg)]">
            <AlertTriangle className="size-4" aria-hidden="true" />
            <AlertDescription className="space-y-1.5">
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-semibold">{t('wo.emergency.bannerTitle')}</span>
                {detail.retroactive_approval_status && (
                  <Badge variant={retroactiveStatusVariant(detail.retroactive_approval_status)}>
                    {formatRetroactiveStatus(detail.retroactive_approval_status, locale)}
                  </Badge>
                )}
              </div>
              {detail.emergency_reason && (
                <p>
                  <span className="font-medium">{t('wo.emergency.reasonLabel')}:</span>{' '}
                  {detail.emergency_reason}
                </p>
              )}
              {(detail.retroactive_submitted_at || detail.retroactive_approved_at) && (
                <div className="flex flex-wrap gap-x-4 gap-y-0.5 font-mono text-xs tabular-nums">
                  {detail.retroactive_submitted_at && (
                    <span>
                      {t('wo.emergency.submittedAt', {
                        at: formatDateTime(detail.retroactive_submitted_at, locale),
                      })}
                    </span>
                  )}
                  {detail.retroactive_approved_at && (
                    <span>
                      {t('wo.emergency.approvedAt', {
                        at: formatDateTime(detail.retroactive_approved_at, locale),
                      })}
                    </span>
                  )}
                </div>
              )}
            </AlertDescription>
          </Alert>
        )}

        {/* Closing gate notice for emergency WOs without approved retroactive approval */}
        {closeBlockedByRetroactive && (
          <Alert
            id={closeGateId}
            className="border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] text-[var(--status-warning-fg)]"
          >
            <ShieldAlert className="size-4" aria-hidden="true" />
            <AlertDescription>{t('wo.closeGate.retroactiveRequired')}</AlertDescription>
          </Alert>
        )}

        {/* Escalation / Hold alert */}
        {detail.hold_escalated_at && (
          <Alert variant="destructive">
            <ShieldAlert className="size-4" aria-hidden="true" />
            <AlertDescription className="space-y-1">
              <p className="font-semibold">{t('wo.hold.escalatedTitle')}</p>
              {detail.hold_reason && (
                <p>
                  {t('wo.hold.reasonLabel')}: {detail.hold_reason}
                </p>
              )}
              <p className="font-mono text-xs tabular-nums">
                {t('wo.hold.escalatedAt', {
                  at: formatDateTime(detail.hold_escalated_at, locale),
                })}
              </p>
            </AlertDescription>
          </Alert>
        )}

        {detail.status === 'DITUNDA' && !detail.hold_escalated_at && (
          <Alert className="border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] text-[var(--status-warning-fg)]">
            <AlertTriangle className="size-4" aria-hidden="true" />
            <AlertDescription className="space-y-1">
              <p className="font-semibold">{t('wo.hold.bannerTitle')}</p>
              {detail.hold_reason && (
                <p>
                  {t('wo.hold.reasonLabel')}: {detail.hold_reason}
                </p>
              )}
              {detail.hold_due_at && (
                <p className="font-mono text-xs tabular-nums">
                  {t('wo.hold.dueAt', { due: formatDateTime(detail.hold_due_at, locale) })}
                </p>
              )}
            </AlertDescription>
          </Alert>
        )}

        {/* Linked approval request banner */}
        {detail.current_approval_request_id && (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-muted/30 px-3.5 py-2.5 text-sm">
            <span className="text-muted-foreground">{t('wo.approval.linkedBanner')}</span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="min-h-11 sm:min-h-8"
              onClick={onNavigateApproval}
            >
              <ExternalLink className="size-3.5" aria-hidden="true" />
              {t('wo.approval.openLink')}
            </Button>
          </div>
        )}

        {/* Plan tabs */}
        <Tabs defaultValue="summary">
          <TabList aria-label={t('wo.tabs.aria')} className="min-h-11 md:min-h-10">
            <TabButton value="summary" className="min-h-11 self-stretch md:min-h-10">
              {t('wo.tab.summary')}
            </TabButton>
            <TabButton value="tasks" badge={detail.tasks.length} className="min-h-11 self-stretch md:min-h-10">
              {t('wo.tab.tasks')}
            </TabButton>
            <TabButton
              value="parts"
              badge={detail.parts.length + detail.tools.length}
              className="min-h-11 self-stretch md:min-h-10"
            >
              {t('wo.tab.partsTools')}
            </TabButton>
            <TabButton value="labor" badge={detail.labor.length} className="min-h-11 self-stretch md:min-h-10">
              {t('wo.tab.labor')}
            </TabButton>
            <TabButton
              value="history"
              badge={detail.status_history.length}
              className="min-h-11 self-stretch md:min-h-10"
            >
              {t('wo.tab.history')}
            </TabButton>
          </TabList>

          <TabPanel value="summary" className="space-y-4">
            <dl className="divide-y divide-border rounded-lg border border-border bg-muted/20 px-3.5">
              <div className="grid gap-0.5 py-2.5 sm:grid-cols-[9rem_1fr] sm:gap-3">
                <dt className="text-xs font-medium text-muted-foreground">{t('wo.detail.asset')}</dt>
                <dd className="text-sm text-foreground">
                  <span className="font-mono text-xs text-muted-foreground tabular-nums">
                    {detail.asset_code}
                  </span>
                  {' — '}
                  <span className="font-medium">{detail.asset_name}</span>
                </dd>
              </div>
              {detail.job_template_code && (
                <div className="grid gap-0.5 py-2.5 sm:grid-cols-[9rem_1fr] sm:gap-3">
                  <dt className="text-xs font-medium text-muted-foreground">
                    {t('wo.detail.template')}
                  </dt>
                  <dd className="text-sm text-foreground">
                    <span className="font-mono text-xs text-muted-foreground tabular-nums">
                      {detail.job_template_code}
                    </span>
                    {detail.job_template_name ? (
                      <>
                        {' — '}
                        <span className="font-medium">{detail.job_template_name}</span>
                      </>
                    ) : null}
                  </dd>
                </div>
              )}
              <div className="grid gap-0.5 py-2.5 sm:grid-cols-[9rem_1fr] sm:gap-3">
                <dt className="text-xs font-medium text-muted-foreground">{t('wo.detail.site')}</dt>
                <dd className="text-sm text-foreground">{detail.site_name || '—'}</dd>
              </div>
              <div className="grid gap-0.5 py-2.5 sm:grid-cols-[9rem_1fr] sm:gap-3">
                <dt className="text-xs font-medium text-muted-foreground">
                  {t('wo.detail.executor')}
                </dt>
                <dd className="text-sm text-foreground">
                  <span className="font-medium">{executorDisplay}</span>
                  <span className="ml-2 text-xs text-muted-foreground">
                    ({formatExecutorType(detail.executor_type, locale)})
                  </span>
                </dd>
              </div>
              <div className="grid gap-0.5 py-2.5 sm:grid-cols-[9rem_1fr] sm:gap-3">
                <dt className="text-xs font-medium text-muted-foreground">
                  {t('wo.detail.schedule')}
                </dt>
                <dd className="text-sm text-foreground">
                  {formatDateRange(detail.scheduled_start, detail.scheduled_end, locale)}
                </dd>
              </div>
              <div className="grid gap-0.5 py-2.5 sm:grid-cols-[9rem_1fr] sm:gap-3">
                <dt className="text-xs font-medium text-muted-foreground">
                  {t('wo.detail.duration')}
                </dt>
                <dd className="text-sm text-foreground">
                  {detail.estimated_duration_minutes != null && detail.estimated_duration_minutes > 0
                    ? t('wo.detail.durationMinutes', {
                        minutes: detail.estimated_duration_minutes,
                      })
                    : '—'}
                </dd>
              </div>
              <div className="grid gap-0.5 py-2.5 sm:grid-cols-[9rem_1fr] sm:gap-3">
                <dt className="text-xs font-medium text-muted-foreground">
                  {t('wo.detail.estimatedCost')}
                </dt>
                <dd className="font-mono text-sm font-semibold text-foreground tabular-nums">
                  {formatCurrency(detail.estimated_cost, formatNumber)}
                </dd>
              </div>
              {detail.approved_estimated_cost && (
                <div className="grid gap-0.5 py-2.5 sm:grid-cols-[9rem_1fr] sm:gap-3">
                  <dt className="text-xs font-medium text-muted-foreground">
                    {t('wo.detail.approvedCost')}
                  </dt>
                  <dd className="font-mono text-sm text-foreground tabular-nums">
                    {formatCurrency(detail.approved_estimated_cost, formatNumber)}
                  </dd>
                </div>
              )}
              <div className="grid gap-0.5 py-2.5 sm:grid-cols-[9rem_1fr] sm:gap-3">
                <dt className="text-xs font-medium text-muted-foreground">
                  {t('wo.detail.createdBy')}
                </dt>
                <dd className="text-sm text-foreground">
                  {detail.created_by_name || detail.created_by}
                  <span className="ml-2 font-mono text-xs text-muted-foreground tabular-nums">
                    {formatDateTime(detail.created_at, locale)}
                  </span>
                </dd>
              </div>
            </dl>

            <div className="space-y-1">
              <p className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
                {t('wo.detail.description')}
              </p>
              <p className="text-sm whitespace-pre-wrap text-foreground">
                {detail.description?.trim() ? detail.description : t('wo.detail.noDescription')}
              </p>
            </div>
          </TabPanel>

          <TabPanel value="tasks">
            {detail.tasks.length === 0 ? (
              <p className="py-4 text-sm text-muted-foreground">{t('wo.detail.tasksEmpty')}</p>
            ) : (
              <ol className="divide-y divide-border rounded-lg border border-border bg-card">
                {detail.tasks.map((task) => (
                  <li key={task.id} className="flex items-start justify-between gap-3 px-3.5 py-2.5">
                    <div className="min-w-0">
                      <p className="text-sm font-medium text-foreground">
                        <span className="mr-1.5 font-mono text-xs text-muted-foreground tabular-nums">
                          {task.seq}.
                        </span>
                        {task.title}
                      </p>
                      {task.description && (
                        <p className="mt-0.5 text-xs text-muted-foreground">{task.description}</p>
                      )}
                    </div>
                    <Badge variant={task.is_completed ? 'success' : 'neutral'}>
                      {task.is_completed ? t('wo.detail.taskCompleted') : t('wo.detail.taskPending')}
                    </Badge>
                  </li>
                ))}
              </ol>
            )}
          </TabPanel>

          <TabPanel value="parts" className="space-y-4">
            <div className="space-y-2">
              <h4 className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
                {t('wo.detail.partsTitle')}
              </h4>
              {detail.parts.length === 0 ? (
                <p className="text-sm text-muted-foreground">{t('wo.detail.partsEmpty')}</p>
              ) : (
                <ul className="divide-y divide-border rounded-lg border border-border bg-card">
                  {detail.parts.map((part) => (
                    <li
                      key={part.id}
                      className="flex flex-wrap items-center justify-between gap-2 px-3.5 py-2.5 text-sm"
                    >
                      <div className="min-w-0">
                        <p className="font-medium text-foreground">{part.part_name}</p>
                        {part.part_code && (
                          <p className="font-mono text-xs text-muted-foreground tabular-nums">
                            {part.part_code}
                          </p>
                        )}
                      </div>
                      <div className="text-right font-mono text-xs tabular-nums">
                        <p className="font-semibold text-foreground">
                          {part.planned_qty} {part.unit || 'pcs'}
                        </p>
                        <p className="text-muted-foreground">
                          {formatCurrency(part.unit_cost, formatNumber)}
                        </p>
                      </div>
                    </li>
                  ))}
                </ul>
              )}
            </div>

            <div className="space-y-2.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h4 className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
                  {t('wo.detail.toolsTitle')}
                </h4>
                {(canCreate || canExecute) &&
                  detail.status !== 'SELESAI' &&
                  detail.status !== 'DITUTUP' && (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="min-h-11 sm:min-h-8"
                      onClick={() => {
                        setReservingTool(null)
                        setReserveOpen(true)
                      }}
                    >
                      <Plus className="size-3.5" aria-hidden="true" />
                      {t('wo.tools.reserveCta')}
                    </Button>
                  )}
              </div>
              {detail.tools.length === 0 ? (
                <p className="text-sm text-muted-foreground">{t('wo.detail.toolsEmpty')}</p>
              ) : (
                <ul className="divide-y divide-border rounded-lg border border-border bg-card">
                  {detail.tools.map((tool) => {
                    const toolStatus = tool.status ?? 'RENCANA'
                    const canReturnTool = (canCreate || canExecute) && toolStatus === 'DIPINJAM'
                    const canManageTool =
                      (canCreate || canExecute) &&
                      detail.status !== 'SELESAI' &&
                      detail.status !== 'DITUTUP'
                    const canCheckoutHere =
                      canManageTool &&
                      toolStatus === 'DIPESAN' &&
                      (detail.status === 'DIJADWALKAN' ||
                        detail.status === 'DIKERJAKAN' ||
                        detail.status === 'DITUNDA')
                    const busy = toolActionBusyId === tool.id

                    return (
                      <li
                        key={tool.id}
                        className="flex flex-col gap-2 px-3.5 py-3 text-sm sm:flex-row sm:items-start sm:justify-between"
                      >
                        <div className="min-w-0 space-y-1">
                          <div className="flex flex-wrap items-center gap-1.5">
                            {tool.tool_asset_code && (
                              <span className="font-mono text-xs font-semibold text-primary tabular-nums">
                                {tool.tool_asset_code}
                              </span>
                            )}
                            <p className="font-medium text-foreground">
                              {tool.tool_asset_name || tool.tool_name}
                            </p>
                            <Badge variant={toolStatusBadgeVariant(toolStatus)} dot>
                              {formatToolStatus(toolStatus, locale)}
                            </Badge>
                            {toolStatus === 'RENCANA' && (
                              <Badge variant="neutral">
                                {t('wo.detail.toolQty', { qty: tool.planned_qty })}
                              </Badge>
                            )}
                          </div>
                          {(tool.reserved_from || tool.reserved_until) && (
                            <p className="font-mono text-xs text-muted-foreground tabular-nums">
                              {formatDateTime(tool.reserved_from, locale)} –{' '}
                              {formatDateTime(tool.reserved_until, locale)}
                            </p>
                          )}
                          {tool.borrower_name && (
                            <p className="text-xs text-muted-foreground">
                              {t('wo.tools.borrowerPrefix', { name: tool.borrower_name })}
                            </p>
                          )}
                          {tool.return_condition_name && (
                            <p className="text-xs text-muted-foreground">
                              {t('wo.tools.returnConditionPrefix', {
                                name: tool.return_condition_name,
                              })}
                            </p>
                          )}
                          {tool.notes && (
                            <p className="text-xs text-muted-foreground">{tool.notes}</p>
                          )}
                        </div>

                        {(canManageTool || canReturnTool) && (
                          <div className="flex flex-wrap items-center gap-1.5 sm:shrink-0">
                            {canManageTool && toolStatus === 'RENCANA' && (
                              <Button
                                type="button"
                                size="sm"
                                variant="outline"
                                className="min-h-11 sm:min-h-8"
                                disabled={busy}
                                onClick={() => {
                                  setReservingTool(tool)
                                  setReserveOpen(true)
                                }}
                              >
                                {t('wo.tools.reserveAction')}
                              </Button>
                            )}
                            {canCheckoutHere && (
                              <Button
                                type="button"
                                size="sm"
                                className="min-h-11 sm:min-h-8"
                                disabled={busy}
                                onClick={() => void handleCheckoutTool(tool)}
                              >
                                <PackageCheck className="size-3.5" aria-hidden="true" />
                                {t('wo.tools.checkoutAction')}
                              </Button>
                            )}
                            {canManageTool && toolStatus === 'DIPESAN' && (
                              <Button
                                type="button"
                                size="sm"
                                variant="outline"
                                className="min-h-11 sm:min-h-8"
                                disabled={busy}
                                onClick={() => void handleCancelTool(tool)}
                              >
                                {t('wo.tools.cancelAction')}
                              </Button>
                            )}
                            {canReturnTool && (
                              <Button
                                type="button"
                                size="sm"
                                variant="outline"
                                className="min-h-11 sm:min-h-8"
                                disabled={busy}
                                onClick={() => setReturningTool(tool)}
                              >
                                <RotateCcw className="size-3.5" aria-hidden="true" />
                                {t('wo.tools.returnAction')}
                              </Button>
                            )}
                          </div>
                        )}
                      </li>
                    )
                  })}
                </ul>
              )}
            </div>
          </TabPanel>

          <TabPanel value="labor">
            {detail.labor.length === 0 ? (
              <p className="py-4 text-sm text-muted-foreground">{t('wo.detail.laborEmpty')}</p>
            ) : (
              <ul className="divide-y divide-border rounded-lg border border-border bg-card">
                {detail.labor.map((entry) => (
                  <li
                    key={entry.id}
                    className="flex flex-wrap items-center justify-between gap-2 px-3.5 py-2.5 text-sm"
                  >
                    <div className="min-w-0">
                      <p className="font-medium text-foreground">
                        {entry.employee_name || entry.role_label || t('wo.unassigned')}
                      </p>
                      {entry.employee_name && entry.role_label && (
                        <p className="text-xs text-muted-foreground">{entry.role_label}</p>
                      )}
                    </div>
                    <span className="font-mono text-xs text-muted-foreground tabular-nums">
                      {t('wo.detail.laborRate', {
                        minutes: entry.planned_minutes,
                        rate: formatCurrency(entry.hourly_rate, formatNumber),
                      })}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </TabPanel>

          <TabPanel value="history">
            {detail.status_history.length === 0 ? (
              <p className="py-4 text-sm text-muted-foreground">{t('wo.detail.historyEmpty')}</p>
            ) : (
              <ol className="divide-y divide-border rounded-lg border border-border bg-card">
                {detail.status_history.map((item) => (
                  <li key={item.id} className="space-y-1 px-3.5 py-2.5 text-sm">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex flex-wrap items-center gap-1.5">
                        {item.from_status && (
                          <>
                            <Badge variant={woStatusBadgeVariant(item.from_status)}>
                              {formatWOStatus(item.from_status, locale)}
                            </Badge>
                            <ChevronRight className="size-3.5 text-muted-foreground" aria-hidden="true" />
                          </>
                        )}
                        <Badge variant={woStatusBadgeVariant(item.to_status)} dot>
                          {formatWOStatus(item.to_status, locale)}
                        </Badge>
                      </div>
                      <span className="font-mono text-xs text-muted-foreground tabular-nums">
                        {formatDateTime(item.created_at, locale)}
                      </span>
                    </div>
                    <p className="text-xs text-muted-foreground">
                      {item.actor_name || item.actor_user_id || t('wo.detail.systemActor')}
                      {item.reason ? ` · ${item.reason}` : ''}
                    </p>
                  </li>
                ))}
              </ol>
            )}
          </TabPanel>
        </Tabs>

        {/* Desktop footer */}
        {!isMobile && (
          <DialogFooter className="flex-wrap items-center gap-2 pt-2">
            {closeBlockedByRetroactive && canCloseWo && (
              <p className="mr-auto text-xs text-[var(--status-warning-fg)]">
                {t('wo.closeGate.retroactiveRequired')}
              </p>
            )}
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={actionBusy !== null}
              onClick={handleClose}
            >
              {t('common.close')}
            </Button>
            {actionButtons}
          </DialogFooter>
        )}

        {/* Mobile sticky bottom action bar */}
        {isMobile && hasActions && (
          <div className="sticky -bottom-3 z-10 -mx-3 -mb-3 space-y-2 border-t border-border bg-card px-3 py-3">
            {closeBlockedByRetroactive && canCloseWo && (
              <p className="text-xs text-[var(--status-warning-fg)]">
                {t('wo.closeGate.retroactiveRequired')}
              </p>
            )}
            <div className="flex flex-wrap gap-2">{actionButtons}</div>
          </div>
        )}
      </div>
    ) : null

  const sheetTitle = wo ? `${wo.wo_no} · ${t('wo.detail.title')}` : t('wo.detail.title')

  return (
    <>
      {isMobile ? (
        <BottomSheet open title={sheetTitle} onClose={handleClose}>
          {body}
        </BottomSheet>
      ) : (
        <Dialog
          open
          onOpenChange={(next) => {
            if (!next) handleClose()
          }}
        >
          <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-4xl">
            <DialogHeader>
              <DialogTitle>{t('wo.detail.title')}</DialogTitle>
              <DialogDescription>
                {wo ? `${wo.wo_no} · ${wo.asset_code} — ${wo.asset_name}` : ''}
              </DialogDescription>
            </DialogHeader>
            {body}
          </DialogContent>
        </Dialog>
      )}

      {holdOpen && (
        <HoldWorkOrderDialog
          open={holdOpen}
          onOpenChange={setHoldOpen}
          submitting={actionBusy === 'DITUNDA'}
          onConfirm={(reason, timeoutHours) => {
            void handleTransition('DITUNDA', {
              reason,
              hold_timeout_hours: timeoutHours,
            })
          }}
        />
      )}

      {scheduleOpen && detail && (
        <ScheduleWorkOrderDialog
          open={scheduleOpen}
          initialStart={detail.scheduled_start}
          initialEnd={detail.scheduled_end}
          submitting={actionBusy === 'DIJADWALKAN'}
          onOpenChange={setScheduleOpen}
          onConfirm={(start, end) => {
            void handleTransition('DIJADWALKAN', {
              scheduled_start: start,
              scheduled_end: end,
            })
          }}
        />
      )}

      {reserveOpen && detail && (
        <ReserveToolDialog
          key={reservingTool?.id ?? 'new'}
          open={reserveOpen}
          onOpenChange={(next) => {
            setReserveOpen(next)
            if (!next) setReservingTool(null)
          }}
          token={token}
          woId={detail.id}
          woNo={detail.wo_no}
          companyId={detail.company_id}
          defaultBorrowerId={detail.assigned_employee_id}
          initialTool={reservingTool}
          defaultStartIso={detail.scheduled_start}
          defaultEndIso={detail.scheduled_end}
          onReserved={handleToolMutationResult}
        />
      )}

      {returningTool && detail && (
        <ReturnToolDialog
          key={returningTool.id}
          open={Boolean(returningTool)}
          onOpenChange={(next) => {
            if (!next) setReturningTool(null)
          }}
          token={token}
          woId={detail.id}
          tool={returningTool}
          onReturned={handleToolMutationResult}
        />
      )}
    </>
  )
}

const PAGE_SIZE = 25

function localDateBoundToRFC3339(dateStr: string, endOfDay: boolean): string | undefined {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(dateStr.trim())
  if (!m) return undefined
  const year = Number(m[1])
  const month = Number(m[2]) - 1
  const day = Number(m[3])
  const dt = endOfDay
    ? new Date(year, month, day, 23, 59, 59, 999)
    : new Date(year, month, day, 0, 0, 0, 0)
  return Number.isNaN(dt.getTime()) ? undefined : dt.toISOString()
}

function EmergencyAuditReportTab({
  token,
  refreshTick,
  onSelectWo,
}: {
  token: string
  refreshTick: number
  onSelectWo: (row: WorkOrderSummary) => void
}) {
  const { locale, t, l, formatNumber } = useT()
  const isMobile = useIsMobile()

  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const retroFilterId = useId()
  const fromId = useId()
  const toId = useId()

  const [retroFilter, setRetroFilter] = useState<RetroactiveApprovalStatus | 'ALL'>('ALL')
  const [fromDate, setFromDate] = useState('')
  const [toDate, setToDate] = useState('')
  const [offset, setOffset] = useState(0)

  const invalidDateRange = Boolean(fromDate && toDate && fromDate > toDate)

  const fetcher = useCallback(
    (signal: AbortSignal) => {
      if (invalidDateRange) {
        return Promise.resolve({
          summary: {
            total_emergency: 0,
            total_all_wo: 0,
            emergency_ratio_pct: 0,
            required_retroactive: 0,
            pending_retroactive: 0,
            approved_retroactive: 0,
            rejected_retroactive: 0,
          },
          by_site: [],
          items: [],
          total: 0,
        })
      }
      return workOrderApi.emergencyReport(
        getToken(),
        {
          retroactive_approval_status: retroFilter === 'ALL' ? '' : retroFilter,
          from: fromDate ? localDateBoundToRFC3339(fromDate, false) : undefined,
          to: toDate ? localDateBoundToRFC3339(toDate, true) : undefined,
          limit: PAGE_SIZE,
          offset,
        },
        signal,
      )
    },
    [getToken, retroFilter, fromDate, toDate, offset, invalidDateRange],
  )

  const [state, reload] = useLoad(fetcher)

  const prevTickRef = useRef(refreshTick)
  useEffect(() => {
    if (prevTickRef.current !== refreshTick) {
      prevTickRef.current = refreshTick
      reload()
    }
  }, [refreshTick, reload])

  const hasFilters = retroFilter !== 'ALL' || fromDate !== '' || toDate !== ''
  const resetFilters = () => {
    setRetroFilter('ALL')
    setFromDate('')
    setToDate('')
    setOffset(0)
  }

  const report = state.kind === 'ok' ? state.data : undefined
  const summary = report?.summary
  const bySite: EmergencySiteSummary[] = report?.by_site ?? []
  const items = report?.items
  const totalCount = report?.total ?? 0

  const columns: Column<WorkOrderSummary>[] = useMemo(
    () => [
      {
        id: 'woNo',
        header: t('wo.col.woNo'),
        cell: (row) => (
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              className="cursor-pointer font-mono text-xs font-semibold text-primary tabular-nums underline-offset-2 hover:underline"
              onClick={() => onSelectWo(row)}
            >
              {row.wo_no}
            </button>
            <Badge variant="danger">{t('wo.badge.emergency')}</Badge>
          </div>
        ),
      },
      {
        id: 'title',
        header: t('wo.col.title'),
        cell: (row) => (
          <div className="min-w-0">
            <button
              type="button"
              className="max-w-xs cursor-pointer truncate text-left font-medium text-foreground underline-offset-2 hover:text-primary hover:underline"
              onClick={() => onSelectWo(row)}
            >
              {row.title}
            </button>
            <p className="truncate text-xs text-muted-foreground">
              {row.site_name} · {row.asset_name}
            </p>
          </div>
        ),
      },
      {
        id: 'reason',
        header: t('wo.report.colReason'),
        cell: (row) => (
          <p className="max-w-xs line-clamp-2 text-xs text-foreground">
            {row.emergency_reason || '—'}
          </p>
        ),
      },
      {
        id: 'status',
        header: t('wo.col.status'),
        cell: (row) => (
          <Badge variant={woStatusBadgeVariant(row.status)} dot>
            {formatWOStatus(row.status, locale)}
          </Badge>
        ),
      },
      {
        id: 'retroStatus',
        header: t('wo.report.colRetroStatus'),
        cell: (row) =>
          row.retroactive_approval_status ? (
            <Badge variant={retroactiveStatusVariant(row.retroactive_approval_status)}>
              {formatRetroactiveStatus(row.retroactive_approval_status, locale)}
            </Badge>
          ) : (
            <span className="text-xs text-muted-foreground">—</span>
          ),
      },
      {
        id: 'action',
        header: t('wo.col.action'),
        align: 'right',
        cell: (row) => (
          <Button type="button" variant="outline" size="sm" onClick={() => onSelectWo(row)}>
            {t('wo.col.viewDetail')}
          </Button>
        ),
      },
    ],
    [locale, t, onSelectWo],
  )

  const renderCard = (row: WorkOrderSummary) => (
    <button
      type="button"
      onClick={() => onSelectWo(row)}
      className="w-full rounded-lg border border-border bg-card p-3.5 text-left shadow-[0_1px_2px_rgba(17,24,39,0.04)] transition-colors hover:bg-muted/40 focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
    >
      <div className="flex items-start justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="font-mono text-xs font-semibold text-primary tabular-nums">
            {row.wo_no}
          </span>
          <Badge variant="danger">{t('wo.badge.emergency')}</Badge>
        </div>
        <Badge variant={woStatusBadgeVariant(row.status)} dot>
          {formatWOStatus(row.status, locale)}
        </Badge>
      </div>
      <span className="mt-1.5 block line-clamp-2 text-sm font-semibold text-foreground">
        {row.title}
      </span>
      {row.emergency_reason && (
        <span className="mt-1 block line-clamp-2 text-xs text-muted-foreground">
          {row.emergency_reason}
        </span>
      )}
      <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2">
        {row.retroactive_approval_status ? (
          <Badge variant={retroactiveStatusVariant(row.retroactive_approval_status)}>
            {formatRetroactiveStatus(row.retroactive_approval_status, locale)}
          </Badge>
        ) : (
          <span />
        )}
        <span className="text-xs text-muted-foreground">{row.site_name}</span>
      </div>
    </button>
  )

  const filterBar = (
    <div className="flex flex-col gap-2.5 sm:flex-row sm:flex-wrap sm:items-end">
      <div className="space-y-1 sm:w-[220px]">
        <Label htmlFor={retroFilterId} className="text-xs text-muted-foreground">
          {t('wo.report.retroFilter')}
        </Label>
        <Select
          value={retroFilter}
          onValueChange={(v) => {
            setRetroFilter(v as RetroactiveApprovalStatus | 'ALL')
            setOffset(0)
          }}
        >
          <SelectTrigger
            id={retroFilterId}
            aria-label={t('wo.report.retroFilter')}
            className="min-h-11 w-full text-base sm:min-h-9 sm:text-sm"
          >
            <SelectValue placeholder={t('wo.report.retroFilter')} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="ALL">{t('wo.report.retroAll')}</SelectItem>
            {RETROACTIVE_APPROVAL_STATUSES.map((st) => (
              <SelectItem key={st} value={st}>
                {formatRetroactiveStatus(st, locale)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      <div className="grid grid-cols-1 gap-2 sm:flex sm:items-end">
        <div className="space-y-1 sm:w-[175px]">
          <Label htmlFor={fromId} className="text-xs text-muted-foreground">
            {t('wo.report.fromLabel')}
          </Label>
          <DatePicker
            id={fromId}
            className="min-h-11 sm:min-h-9"
            value={fromDate}
            onChange={(v) => {
              setFromDate(v)
              setOffset(0)
            }}
            maxDate={toDate || undefined}
            clearable
            ariaLabel={t('wo.report.fromLabel')}
          />
        </div>
        <div className="space-y-1 sm:w-[175px]">
          <Label htmlFor={toId} className="text-xs text-muted-foreground">
            {t('wo.report.toLabel')}
          </Label>
          <DatePicker
            id={toId}
            className="min-h-11 sm:min-h-9"
            value={toDate}
            onChange={(v) => {
              setToDate(v)
              setOffset(0)
            }}
            minDate={fromDate || undefined}
            clearable
            ariaLabel={t('wo.report.toLabel')}
          />
        </div>
      </div>

      {hasFilters && (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="min-h-11 sm:min-h-9"
          onClick={resetFilters}
        >
          <X className="size-4" aria-hidden="true" />
          {t('wo.filter.reset')}
        </Button>
      )}
    </div>
  )

  if (state.kind === 'error') {
    return (
      <div className="space-y-4">
        {filterBar}
        <LoadStatus state={state} onRetry={reload} />
      </div>
    )
  }

  const pendingOrRequired = summary
    ? summary.required_retroactive + summary.pending_retroactive + summary.rejected_retroactive
    : 0

  return (
    <div className="space-y-5">
      {filterBar}

      {/* 4 KPI summary cards */}
      {state.kind === 'loading' && !summary ? (
        <div
          className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4"
          role="status"
          aria-label={t('wo.report.loading')}
        >
          <Skeleton className="h-24 w-full" />
          <Skeleton className="h-24 w-full" />
          <Skeleton className="h-24 w-full" />
          <Skeleton className="h-24 w-full" />
        </div>
      ) : summary ? (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <div className="rounded-lg border border-border bg-card p-4">
            <p className="text-xs font-medium text-muted-foreground">
              {t('wo.report.kpiTotalEmergency')}
            </p>
            <p className="mt-1 font-mono text-2xl font-bold text-foreground tabular-nums">
              {formatNumber(summary.total_emergency)}
            </p>
            <p className="mt-0.5 text-xs text-muted-foreground tabular-nums">
              {t('wo.report.kpiTotalAllSub', { total: formatNumber(summary.total_all_wo) })}
            </p>
          </div>

          <div className="rounded-lg border border-border bg-card p-4">
            <p className="text-xs font-medium text-muted-foreground">{t('wo.report.kpiRatio')}</p>
            <p className="mt-1 font-mono text-2xl font-bold text-foreground tabular-nums">
              {formatNumber(summary.emergency_ratio_pct, { maximumFractionDigits: 1 })}%
            </p>
          </div>

          <div className="rounded-lg border border-[var(--status-warning-border)] bg-[var(--status-warning-bg)]/40 p-4">
            <p className="text-xs font-medium text-muted-foreground">
              {t('wo.report.kpiPendingRetro')}
            </p>
            <p className="mt-1 font-mono text-2xl font-bold text-foreground tabular-nums">
              {formatNumber(pendingOrRequired)}
            </p>
            <p className="mt-0.5 text-xs text-muted-foreground tabular-nums">
              {t('wo.report.kpiPendingSub', {
                required: formatNumber(summary.required_retroactive),
                pending: formatNumber(summary.pending_retroactive),
                rejected: formatNumber(summary.rejected_retroactive),
              })}
            </p>
          </div>

          <div className="rounded-lg border border-[var(--status-success-border)] bg-[var(--status-success-bg)]/40 p-4">
            <p className="text-xs font-medium text-muted-foreground">
              {t('wo.report.kpiApprovedRetro')}
            </p>
            <p className="mt-1 font-mono text-2xl font-bold text-foreground tabular-nums">
              {formatNumber(summary.approved_retroactive)}
            </p>
          </div>
        </div>
      ) : null}

      {/* Breakdown per Site */}
      {summary && (
        <section className="space-y-2.5" aria-label={t('wo.report.bySiteTitle')}>
          <h2 className="text-sm font-semibold text-foreground">{t('wo.report.bySiteTitle')}</h2>
          {bySite.length === 0 ? (
            <p className="rounded-lg border border-border bg-card px-4 py-3 text-sm text-muted-foreground">
              {t('wo.report.bySiteEmpty')}
            </p>
          ) : isMobile ? (
            <div className="space-y-2">
              {bySite.map((site) => (
                <div
                  key={site.site_id}
                  className="rounded-lg border border-border bg-card p-3.5 text-sm"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-semibold text-foreground">{site.site_name}</span>
                    <Badge variant="outline" className="font-mono tabular-nums">
                      {formatNumber(site.emergency_ratio_pct, { maximumFractionDigits: 1 })}%
                    </Badge>
                  </div>
                  <p className="mt-1 font-mono text-xs text-muted-foreground tabular-nums">
                    {t('wo.report.colEmergencyCount')}: {formatNumber(site.emergency_count)} /{' '}
                    {formatNumber(site.total_wo_count)}
                  </p>
                  <div className="mt-2 flex flex-wrap gap-1.5">
                    <Badge variant="warning">
                      {t('wo.report.colRequired')}: {formatNumber(site.required_retroactive)}
                    </Badge>
                    <Badge variant="info">
                      {t('wo.report.colPending')}: {formatNumber(site.pending_retroactive)}
                    </Badge>
                    <Badge variant="success">
                      {t('wo.report.colApproved')}: {formatNumber(site.approved_retroactive)}
                    </Badge>
                    {site.rejected_retroactive > 0 && (
                      <Badge variant="danger">
                        {t('wo.report.colRejected')}: {formatNumber(site.rejected_retroactive)}
                      </Badge>
                    )}
                  </div>
                </div>
              ))}
            </div>
          ) : (
            <div className="overflow-x-auto rounded-lg border border-border bg-card">
              <table className="w-full text-sm">
                <caption className="sr-only">{t('wo.report.bySiteCaption')}</caption>
                <thead className="border-b border-border bg-muted/40 text-xs text-muted-foreground">
                  <tr>
                    <th className="px-3.5 py-2.5 text-left font-medium">{t('wo.report.colSite')}</th>
                    <th className="px-3.5 py-2.5 text-right font-medium">
                      {t('wo.report.colEmergencyCount')}
                    </th>
                    <th className="px-3.5 py-2.5 text-right font-medium">
                      {t('wo.report.colTotalCount')}
                    </th>
                    <th className="px-3.5 py-2.5 text-right font-medium">{t('wo.report.colRatio')}</th>
                    <th className="px-3.5 py-2.5 text-right font-medium">
                      {t('wo.report.colRequired')}
                    </th>
                    <th className="px-3.5 py-2.5 text-right font-medium">
                      {t('wo.report.colPending')}
                    </th>
                    <th className="px-3.5 py-2.5 text-right font-medium">
                      {t('wo.report.colApproved')}
                    </th>
                    <th className="px-3.5 py-2.5 text-right font-medium">
                      {t('wo.report.colRejected')}
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border">
                  {bySite.map((site) => (
                    <tr key={site.site_id} className="hover:bg-muted/30">
                      <td className="px-3.5 py-2.5 font-medium text-foreground">{site.site_name}</td>
                      <td className="px-3.5 py-2.5 text-right font-mono tabular-nums">
                        {formatNumber(site.emergency_count)}
                      </td>
                      <td className="px-3.5 py-2.5 text-right font-mono tabular-nums">
                        {formatNumber(site.total_wo_count)}
                      </td>
                      <td className="px-3.5 py-2.5 text-right font-mono tabular-nums">
                        {formatNumber(site.emergency_ratio_pct, { maximumFractionDigits: 1 })}%
                      </td>
                      <td className="px-3.5 py-2.5 text-right font-mono tabular-nums">
                        {formatNumber(site.required_retroactive)}
                      </td>
                      <td className="px-3.5 py-2.5 text-right font-mono tabular-nums">
                        {formatNumber(site.pending_retroactive)}
                      </td>
                      <td className="px-3.5 py-2.5 text-right font-mono tabular-nums">
                        {formatNumber(site.approved_retroactive)}
                      </td>
                      <td className="px-3.5 py-2.5 text-right font-mono tabular-nums">
                        {formatNumber(site.rejected_retroactive)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>
      )}

      {/* Paginated Emergency WOs list */}
      <section className="space-y-2.5" aria-label={t('wo.report.listTitle')}>
        <h2 className="text-sm font-semibold text-foreground">{t('wo.report.listTitle')}</h2>
        <DataTable
          caption={t('wo.report.listCaption')}
          columns={columns}
          rows={items}
          rowKey={(row) => row.id}
          loading={state.kind === 'loading'}
          loadingText={t('wo.report.loading')}
          emptyText={t('wo.report.empty')}
          renderCard={renderCard}
        />
        {state.kind === 'ok' && totalCount > PAGE_SIZE && (
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p role="status" className="text-sm text-muted-foreground tabular-nums">
              {l(
                `${offset + 1}–${Math.min(offset + PAGE_SIZE, totalCount)} dari ${totalCount} Work Order`,
                `${offset + 1}–${Math.min(offset + PAGE_SIZE, totalCount)} of ${totalCount} Work Orders`,
              )}
            </p>
            <Pager offset={offset} pageSize={PAGE_SIZE} total={totalCount} onChange={setOffset} />
          </div>
        )}
      </section>
    </div>
  )
}

function ToolLoansTab({
  token,
  refreshTick,
  canManage,
  onOpenWoById,
  onMutated,
}: {
  token: string
  refreshTick: number
  canManage: boolean
  onOpenWoById: (woId: string) => void
  onMutated: () => void
}) {
  const { locale, t, l, formatNumber } = useT()
  const { toast } = useToast()

  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const localeRef = useRef(locale)
  useEffect(() => {
    localeRef.current = locale
  }, [locale])

  const overdueSwitchId = useId()
  const [statusFilter, setStatusFilter] = useState<ToolStatus | 'ALL'>('DIPINJAM')
  const [overdueOnly, setOverdueOnly] = useState(false)
  const [searchInput, setSearchInput] = useState('')
  const [debouncedSearch, setDebouncedSearch] = useState('')
  const [offset, setOffset] = useState(0)
  const [busyId, setBusyId] = useState<string | null>(null)
  const [returningItem, setReturningItem] = useState<ToolLoanItem | null>(null)

  const prevSearchRef = useRef('')
  useEffect(() => {
    const timer = setTimeout(() => {
      const trimmed = searchInput.trim()
      if (prevSearchRef.current !== trimmed) {
        prevSearchRef.current = trimmed
        setOffset(0)
      }
      setDebouncedSearch(trimmed)
    }, 250)
    return () => clearTimeout(timer)
  }, [searchInput])

  const fetcher = useCallback(
    (signal: AbortSignal) =>
      workOrderApi.listToolLoans(
        getToken(),
        {
          status: statusFilter,
          overdue_only: overdueOnly || undefined,
          q: debouncedSearch || undefined,
          limit: PAGE_SIZE,
          offset,
        },
        signal,
      ),
    [getToken, statusFilter, overdueOnly, debouncedSearch, offset],
  )

  const [state, reload] = useLoad(fetcher)

  const prevTickRef = useRef(refreshTick)
  useEffect(() => {
    if (prevTickRef.current !== refreshTick) {
      prevTickRef.current = refreshTick
      reload()
    }
  }, [refreshTick, reload])

  const data = state.kind === 'ok' ? state.data : undefined
  const summary = data?.summary
  const items = data?.items
  const totalCount = data?.total ?? 0

  const handleCheckout = useCallback(
    async (item: ToolLoanItem) => {
      if (busyId) return
      setBusyId(item.id)
      try {
        await workOrderApi.checkoutTool(getToken(), item.work_order_id, item.id, {})
        toast({
          title: t('wo.tools.toast.checkoutSuccessTitle'),
          description: t('wo.tools.toast.checkoutSuccessDesc', {
            name: item.tool_asset_name || item.tool_name,
          }),
          variant: 'success',
        })
        reload()
        onMutated()
      } catch (err) {
        toast({
          title: t('wo.tools.toast.checkoutFailTitle'),
          description: workOrderErrorMessage(err, localeRef.current),
          variant: 'danger',
        })
      } finally {
        setBusyId(null)
      }
    },
    [busyId, getToken, onMutated, reload, t, toast],
  )

  const handleCancel = useCallback(
    async (item: ToolLoanItem) => {
      if (busyId) return
      setBusyId(item.id)
      try {
        await workOrderApi.cancelTool(getToken(), item.work_order_id, item.id)
        toast({
          title: t('wo.tools.toast.cancelSuccessTitle'),
          description: t('wo.tools.toast.cancelSuccessDesc', {
            name: item.tool_asset_name || item.tool_name,
          }),
          variant: 'success',
        })
        reload()
        onMutated()
      } catch (err) {
        toast({
          title: t('wo.tools.toast.cancelFailTitle'),
          description: workOrderErrorMessage(err, localeRef.current),
          variant: 'danger',
        })
      } finally {
        setBusyId(null)
      }
    },
    [busyId, getToken, onMutated, reload, t, toast],
  )

  const canCheckoutItem = (item: ToolLoanItem) =>
    canManage &&
    item.status === 'DIPESAN' &&
    (item.work_order_status === 'DIJADWALKAN' ||
      item.work_order_status === 'DIKERJAKAN' ||
      item.work_order_status === 'DITUNDA')

  const columns: Column<ToolLoanItem>[] = useMemo(
    () => [
      {
        id: 'tool',
        header: t('wo.tools.loans.colTool'),
        cell: (row) => (
          <div className="min-w-0">
            {row.tool_asset_code && (
              <p className="font-mono text-xs font-semibold text-primary tabular-nums">
                {row.tool_asset_code}
              </p>
            )}
            <p className="max-w-[14rem] truncate text-sm font-medium text-foreground">
              {row.tool_asset_name || row.tool_name}
            </p>
          </div>
        ),
      },
      {
        id: 'wo',
        header: t('wo.tools.loans.colWo'),
        cell: (row) => (
          <div className="min-w-0">
            <button
              type="button"
              className="cursor-pointer font-mono text-xs font-semibold text-primary tabular-nums underline-offset-2 hover:underline"
              onClick={() => onOpenWoById(row.work_order_id)}
            >
              {row.work_order_no}
            </button>
            <p className="max-w-[14rem] truncate text-xs text-muted-foreground">
              {row.work_order_title}
            </p>
          </div>
        ),
      },
      {
        id: 'borrower',
        header: t('wo.tools.loans.colBorrower'),
        cell: (row) => (
          <span className="text-sm text-foreground">{row.borrower_name || '—'}</span>
        ),
      },
      {
        id: 'window',
        header: t('wo.tools.loans.colWindow'),
        cell: (row) => (
          <span className="font-mono text-xs text-muted-foreground tabular-nums">
            {row.reserved_from || row.reserved_until
              ? `${formatDateTime(row.reserved_from, locale)} – ${formatDateTime(row.reserved_until, locale)}`
              : '—'}
          </span>
        ),
      },
      {
        id: 'status',
        header: t('wo.tools.loans.colStatus'),
        cell: (row) => (
          <div className="flex flex-wrap items-center gap-1.5">
            <Badge variant={toolStatusBadgeVariant(row.status)} dot>
              {formatToolStatus(row.status, locale)}
            </Badge>
            {row.is_overdue && <Badge variant="danger">{t('wo.tools.overdueBadge')}</Badge>}
          </div>
        ),
      },
      {
        id: 'action',
        header: t('wo.tools.loans.colAction'),
        align: 'right',
        cell: (row) => {
          const busy = busyId === row.id
          return (
            <div className="flex flex-wrap justify-end gap-1.5">
              {canCheckoutItem(row) && (
                <Button
                  type="button"
                  size="sm"
                  disabled={busy}
                  onClick={() => void handleCheckout(row)}
                >
                  <PackageCheck className="size-3.5" aria-hidden="true" />
                  {t('wo.tools.checkoutAction')}
                </Button>
              )}
              {canManage && row.status === 'DIPESAN' && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={busy}
                  onClick={() => void handleCancel(row)}
                >
                  {t('wo.tools.cancelAction')}
                </Button>
              )}
              {canManage && row.status === 'DIPINJAM' && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={busy}
                  onClick={() => setReturningItem(row)}
                >
                  <RotateCcw className="size-3.5" aria-hidden="true" />
                  {t('wo.tools.returnAction')}
                </Button>
              )}
            </div>
          )
        },
      },
    ],
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [busyId, canManage, handleCancel, handleCheckout, locale, onOpenWoById, t],
  )

  const renderCard = (row: ToolLoanItem) => {
    const busy = busyId === row.id
    return (
      <div className="space-y-2.5 rounded-lg border border-border bg-card p-3.5 shadow-[0_1px_2px_rgba(17,24,39,0.04)]">
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            {row.tool_asset_code && (
              <p className="font-mono text-xs font-semibold text-primary tabular-nums">
                {row.tool_asset_code}
              </p>
            )}
            <p className="text-sm font-semibold text-foreground">
              {row.tool_asset_name || row.tool_name}
            </p>
          </div>
          <div className="flex flex-wrap justify-end gap-1">
            <Badge variant={toolStatusBadgeVariant(row.status)} dot>
              {formatToolStatus(row.status, locale)}
            </Badge>
            {row.is_overdue && <Badge variant="danger">{t('wo.tools.overdueBadge')}</Badge>}
          </div>
        </div>

        <div className="space-y-1 text-xs text-muted-foreground">
          <p>
            <button
              type="button"
              className="cursor-pointer font-mono font-semibold text-primary tabular-nums underline-offset-2 hover:underline"
              onClick={() => onOpenWoById(row.work_order_id)}
            >
              {row.work_order_no}
            </button>
            {' · '}
            <span className="text-foreground">{row.work_order_title}</span>
          </p>
          {row.borrower_name && (
            <p>{t('wo.tools.borrowerPrefix', { name: row.borrower_name })}</p>
          )}
          {(row.reserved_from || row.reserved_until) && (
            <p className="font-mono tabular-nums">
              {formatDateTime(row.reserved_from, locale)} –{' '}
              {formatDateTime(row.reserved_until, locale)}
            </p>
          )}
        </div>

        {canManage && (row.status === 'DIPESAN' || row.status === 'DIPINJAM') && (
          <div className="flex flex-wrap gap-2 pt-1">
            {canCheckoutItem(row) && (
              <Button
                type="button"
                size="sm"
                className="min-h-11 flex-1"
                disabled={busy}
                onClick={() => void handleCheckout(row)}
              >
                <PackageCheck className="size-4" aria-hidden="true" />
                {t('wo.tools.checkoutAction')}
              </Button>
            )}
            {row.status === 'DIPESAN' && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="min-h-11 flex-1"
                disabled={busy}
                onClick={() => void handleCancel(row)}
              >
                {t('wo.tools.cancelAction')}
              </Button>
            )}
            {row.status === 'DIPINJAM' && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="min-h-11 flex-1"
                disabled={busy}
                onClick={() => setReturningItem(row)}
              >
                <RotateCcw className="size-4" aria-hidden="true" />
                {t('wo.tools.returnAction')}
              </Button>
            )}
          </div>
        )}
      </div>
    )
  }

  const hasNonDefaultFilters =
    statusFilter !== 'DIPINJAM' || overdueOnly || searchInput.trim() !== ''

  const toolbar = (
    <div className="flex flex-col gap-2.5 sm:flex-row sm:flex-wrap sm:items-center">
      <div className="relative min-w-0 flex-1 sm:max-w-xs">
        <Search
          className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
          aria-hidden="true"
        />
        <Input
          type="search"
          aria-label={t('wo.tools.loans.searchAria')}
          placeholder={t('wo.tools.loans.searchPlaceholder')}
          value={searchInput}
          className="min-h-11 pl-9 text-base sm:min-h-9 sm:text-sm"
          onChange={(e) => setSearchInput(e.target.value)}
        />
      </div>

      <Select
        value={statusFilter}
        onValueChange={(v) => {
          const next = v as ToolStatus | 'ALL'
          setStatusFilter(next)
          if (next !== 'DIPINJAM') setOverdueOnly(false)
          setOffset(0)
        }}
      >
        <SelectTrigger
          aria-label={t('wo.tools.loans.statusFilter')}
          className="min-h-11 w-full text-base sm:min-h-9 sm:w-[175px] sm:text-sm"
        >
          <SelectValue placeholder={t('wo.tools.loans.statusFilter')} />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="DIPINJAM">{formatToolStatus('DIPINJAM', locale)}</SelectItem>
          <SelectItem value="DIPESAN">{formatToolStatus('DIPESAN', locale)}</SelectItem>
          <SelectItem value="DIKEMBALIKAN">{formatToolStatus('DIKEMBALIKAN', locale)}</SelectItem>
          <SelectItem value="ALL">{t('wo.tools.loans.statusAll')}</SelectItem>
        </SelectContent>
      </Select>

      <div className="flex min-h-11 items-center gap-2 rounded-md border border-border bg-card px-3 sm:min-h-9">
        <Switch
          id={overdueSwitchId}
          checked={overdueOnly}
          onCheckedChange={(checked) => {
            setOverdueOnly(checked)
            if (checked) setStatusFilter('DIPINJAM')
            setOffset(0)
          }}
        />
        <Label htmlFor={overdueSwitchId} className="cursor-pointer text-sm font-normal">
          {t('wo.tools.loans.overdueOnly')}
        </Label>
      </div>

      {hasNonDefaultFilters && (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="min-h-11 sm:min-h-9"
          onClick={() => {
            setStatusFilter('DIPINJAM')
            setOverdueOnly(false)
            setSearchInput('')
            setDebouncedSearch('')
            setOffset(0)
          }}
        >
          <X className="size-4" aria-hidden="true" />
          {t('wo.filter.reset')}
        </Button>
      )}
    </div>
  )

  return (
    <div className="space-y-5">
      {/* 3 KPI Summary Cards */}
      {state.kind === 'loading' && !summary ? (
        <div
          className="grid grid-cols-1 gap-3 sm:grid-cols-3"
          role="status"
          aria-label={t('wo.tools.loans.loading')}
        >
          <Skeleton className="h-24 w-full" />
          <Skeleton className="h-24 w-full" />
          <Skeleton className="h-24 w-full" />
        </div>
      ) : summary ? (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
          <div className="rounded-lg border border-border bg-card p-4">
            <p className="text-xs font-medium text-muted-foreground">
              {t('wo.tools.loans.kpiLoaned')}
            </p>
            <p className="mt-1 font-mono text-2xl font-bold text-foreground tabular-nums">
              {formatNumber(summary.total_loaned)}
            </p>
          </div>

          <div
            className={cn(
              'rounded-lg border p-4',
              summary.total_overdue > 0
                ? 'border-[var(--status-danger-border)] bg-[var(--status-danger-bg)]/40'
                : 'border-border bg-card',
            )}
          >
            <p
              className={cn(
                'text-xs font-medium',
                summary.total_overdue > 0
                  ? 'text-[var(--status-danger-fg)]/85'
                  : 'text-muted-foreground',
              )}
            >
              {t('wo.tools.loans.kpiOverdue')}
            </p>
            <p
              className={cn(
                'mt-1 font-mono text-2xl font-bold tabular-nums',
                summary.total_overdue > 0 ? 'text-[var(--status-danger-fg)]' : 'text-foreground',
              )}
            >
              {formatNumber(summary.total_overdue)}
            </p>
          </div>

          <div
            className={cn(
              'rounded-lg border p-4',
              summary.total_reserved > 0
                ? 'border-[var(--status-warning-border)] bg-[var(--status-warning-bg)]/40'
                : 'border-border bg-card',
            )}
          >
            <p
              className={cn(
                'text-xs font-medium',
                summary.total_reserved > 0
                  ? 'text-[var(--status-warning-fg)]/85'
                  : 'text-muted-foreground',
              )}
            >
              {t('wo.tools.loans.kpiReserved')}
            </p>
            <p className="mt-1 font-mono text-2xl font-bold text-foreground tabular-nums">
              {formatNumber(summary.total_reserved)}
            </p>
          </div>
        </div>
      ) : null}

      {state.kind === 'error' ? (
        <div className="space-y-3">
          {toolbar}
          <LoadStatus state={state} onRetry={reload} />
        </div>
      ) : (
        <>
          <DataTable
            caption={t('wo.tools.loans.tableCaption')}
            columns={columns}
            rows={items}
            rowKey={(row) => row.id}
            loading={state.kind === 'loading'}
            loadingText={t('wo.tools.loans.loading')}
            emptyText={t('wo.tools.loans.empty')}
            toolbar={toolbar}
            renderCard={renderCard}
          />
          {state.kind === 'ok' && totalCount > PAGE_SIZE && (
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p role="status" className="text-sm text-muted-foreground tabular-nums">
                {l(
                  `${offset + 1}–${Math.min(offset + PAGE_SIZE, totalCount)} dari ${totalCount} alat`,
                  `${offset + 1}–${Math.min(offset + PAGE_SIZE, totalCount)} of ${totalCount} tools`,
                )}
              </p>
              <Pager offset={offset} pageSize={PAGE_SIZE} total={totalCount} onChange={setOffset} />
            </div>
          )}
        </>
      )}

      {returningItem && (
        <ReturnToolDialog
          key={returningItem.id}
          open={Boolean(returningItem)}
          onOpenChange={(next) => {
            if (!next) setReturningItem(null)
          }}
          token={token}
          woId={returningItem.work_order_id}
          tool={returningItem}
          onReturned={() => {
            reload()
            onMutated()
          }}
        />
      )}
    </div>
  )
}

export function WorkOrdersPage({ token }: { token: string }) {
  const { locale, t, l, formatNumber } = useT()
  const { toast } = useToast()
  const isMobile = useIsMobile()
  const perms = usePermissions()
  const router = useContext(RouterContext)

  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const localeRef = useRef(locale)
  useEffect(() => {
    localeRef.current = locale
  }, [locale])

  const canCreate = perms.status === 'ready' && perms.held.has('wo.create')
  const canExecute = perms.status === 'ready' && perms.held.has('wo.execute')

  const [activeView, setActiveView] = useState<'list' | 'emergency-report' | 'tools'>('list')
  const [statusFilter, setStatusFilter] = useState<WorkOrderStatus | 'ALL'>('ALL')
  const [priorityFilter, setPriorityFilter] = useState<WorkOrderPriority | 'ALL'>('ALL')
  const [typeFilter, setTypeFilter] = useState<WorkOrderType | 'ALL'>('ALL')
  const [emergencyFilter, setEmergencyFilter] = useState<'ALL' | 'true' | 'false'>('ALL')
  const [searchInput, setSearchInput] = useState('')
  const [debouncedSearch, setDebouncedSearch] = useState('')
  const [offset, setOffset] = useState(0)
  const [reportRefreshTick, setReportRefreshTick] = useState(0)

  const currentSearch = router?.search ?? window.location.search

  const [formOpen, setFormOpen] = useState(false)
  const [editingWo, setEditingWo] = useState<WorkOrderDetail | null>(null)
  const [prefillRequest, setPrefillRequest] = useState<WorkRequest | null>(null)
  const [dismissedTemplateId, setDismissedTemplateId] = useState<string | null>(null)
  const urlTemplateId = useMemo(
    () => new URLSearchParams(currentSearch).get('templateId'),
    [currentSearch],
  )
  const activeUrlTemplateId =
    canCreate && urlTemplateId && urlTemplateId !== dismissedTemplateId ? urlTemplateId : null
  const [selectedId, setSelectedId] = useState<string | null>(() =>
    new URLSearchParams(currentSearch).get('id'),
  )
  const [selectedSummary, setSelectedSummary] = useState<WorkOrderSummary | null>(null)
  const [detailRefreshKey, setDetailRefreshKey] = useState(0)
  const [executingWoId, setExecutingWoId] = useState<string | null>(() =>
    new URLSearchParams(currentSearch).get('execute'),
  )
  const [executingWoDetail, setExecutingWoDetail] = useState<WorkOrderDetail | null>(null)

  const clearQueryParam = useCallback(
    (param: string) => {
      const params = new URLSearchParams(router?.search ?? window.location.search)
      if (!params.has(param)) return
      params.delete(param)
      const qs = params.toString()
      const next = qs ? `/wo?${qs}` : '/wo'
      if (router) router.go(next, { replace: true })
      else window.history.replaceState({}, '', next)
    },
    [router],
  )

  const handleTemplateLoadError = useCallback(() => {
    if (urlTemplateId) setDismissedTemplateId(urlTemplateId)
    clearQueryParam('templateId')
  }, [urlTemplateId, clearQueryParam])

  // Keep selectedId and executingWoId in sync with URL ?id= and ?execute= (supports browser Back/Forward and external links)
  useEffect(() => {
    const syncFromSearch = (searchStr: string) => {
      const params = new URLSearchParams(searchStr)
      const urlId = params.get('id')
      setSelectedId((prev) => {
        if (prev === urlId) return prev
        if (!urlId) setSelectedSummary(null)
        return urlId
      })
      const urlExec = params.get('execute')
      setExecutingWoId((prev) => {
        if (prev === urlExec) return prev
        if (!urlExec) setExecutingWoDetail(null)
        return urlExec
      })
    }

    syncFromSearch(currentSearch)

    if (!router) {
      const onPopState = () => syncFromSearch(window.location.search)
      window.addEventListener('popstate', onPopState)
      return () => window.removeEventListener('popstate', onPopState)
    }
  }, [currentSearch, router])

  // Handle ?createFromRequest=<wr_id> deep link
  useEffect(() => {
    const params = new URLSearchParams(currentSearch)
    const createFromReqId = params.get('createFromRequest')
    if (!createFromReqId || !canCreate) return

    const ctrl = new AbortController()
    workRequestApi
      .get(getToken(), createFromReqId, ctrl.signal)
      .then((wr) => {
        if (ctrl.signal.aborted) return
        if (wr.status !== 'VERIFIED') {
          toast({
            title: t('wo.prefill.invalidTitle'),
            description: t('wo.prefill.notVerified'),
            variant: 'danger',
          })
          clearQueryParam('createFromRequest')
          return
        }
        if (wr.work_order_id) {
          toast({
            title: t('wo.prefill.invalidTitle'),
            description: t('wo.prefill.alreadyLinked'),
            variant: 'warning',
          })
          clearQueryParam('createFromRequest')
          return
        }
        setEditingWo(null)
        setPrefillRequest(wr)
        setFormOpen(true)
      })
      .catch((err: unknown) => {
        if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
        toast({
          title: t('wo.prefill.invalidTitle'),
          description: workOrderErrorMessage(err, localeRef.current) || t('wo.prefill.loadFailed'),
          variant: 'danger',
        })
        clearQueryParam('createFromRequest')
      })
    return () => ctrl.abort()
  }, [currentSearch, canCreate, getToken, toast, t, clearQueryParam])

  const prevDebouncedSearchRef = useRef('')
  useEffect(() => {
    const timer = setTimeout(() => {
      const trimmed = searchInput.trim()
      if (prevDebouncedSearchRef.current !== trimmed) {
        prevDebouncedSearchRef.current = trimmed
        setOffset(0)
      }
      setDebouncedSearch(trimmed)
    }, 250)
    return () => clearTimeout(timer)
  }, [searchInput])

  const fetcher = useCallback(
    (signal: AbortSignal) =>
      workOrderApi.list(
        getToken(),
        {
          status: statusFilter === 'ALL' ? '' : statusFilter,
          priority: priorityFilter === 'ALL' ? '' : priorityFilter,
          wo_type: typeFilter === 'ALL' ? '' : typeFilter,
          is_emergency: emergencyFilter === 'ALL' ? '' : emergencyFilter,
          search: debouncedSearch,
          limit: PAGE_SIZE,
          offset,
        },
        signal,
      ),
    [getToken, statusFilter, priorityFilter, typeFilter, emergencyFilter, debouncedSearch, offset],
  )

  const [state, reload] = useLoad(fetcher)

  const refreshAll = useCallback(() => {
    reload()
    setReportRefreshTick((n) => n + 1)
  }, [reload])

  const rows = state.kind === 'ok' ? state.data.items : undefined
  const totalCount = state.kind === 'ok' ? state.data.total : 0
  const hasFilters =
    statusFilter !== 'ALL' ||
    priorityFilter !== 'ALL' ||
    typeFilter !== 'ALL' ||
    emergencyFilter !== 'ALL' ||
    searchInput.trim() !== ''

  const resetFilters = () => {
    setStatusFilter('ALL')
    setPriorityFilter('ALL')
    setTypeFilter('ALL')
    setEmergencyFilter('ALL')
    setSearchInput('')
    setDebouncedSearch('')
    setOffset(0)
  }

  const openDetail = useCallback(
    (row: WorkOrderSummary) => {
      setSelectedSummary(row)
      setSelectedId(row.id)
      const params = new URLSearchParams(router?.search ?? window.location.search)
      if (params.get('id') !== row.id) {
        params.set('id', row.id)
        const next = `/wo?${params.toString()}`
        if (router) router.go(next)
        else window.history.pushState({}, '', next)
      }
    },
    [router],
  )

  const openDetailById = useCallback(
    (id: string) => {
      setSelectedSummary(null)
      setSelectedId(id)
      const params = new URLSearchParams(router?.search ?? window.location.search)
      if (params.get('id') !== id) {
        params.set('id', id)
        const next = `/wo?${params.toString()}`
        if (router) router.go(next)
        else window.history.pushState({}, '', next)
      }
    },
    [router],
  )

  const closeDetail = useCallback(() => {
    setSelectedId(null)
    setSelectedSummary(null)
    clearQueryParam('id')
  }, [clearQueryParam])

  const openExecute = useCallback(
    (detail: WorkOrderDetail) => {
      setSelectedId(null)
      setSelectedSummary(null)
      setExecutingWoDetail(detail)
      setExecutingWoId(detail.id)
      const params = new URLSearchParams(router?.search ?? window.location.search)
      params.delete('id')
      params.set('execute', detail.id)
      const next = `/wo?${params.toString()}`
      if (router) router.go(next)
      else window.history.pushState({}, '', next)
    },
    [router],
  )

  const closeExecute = useCallback(() => {
    setExecutingWoId(null)
    setExecutingWoDetail(null)
    clearQueryParam('execute')
    refreshAll()
  }, [clearQueryParam, refreshAll])

  const handleOpenCreate = () => {
    setEditingWo(null)
    setPrefillRequest(null)
    setFormOpen(true)
  }

  const handleNavigateApproval = () => {
    setSelectedId(null)
    setSelectedSummary(null)
    if (router) router.go('/approval')
    else window.location.assign('/approval')
  }

  const columns: Column<WorkOrderSummary>[] = useMemo(
    () => [
      {
        id: 'woNo',
        header: t('wo.col.woNo'),
        cell: (row) => (
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              className="cursor-pointer font-mono text-xs font-semibold text-primary tabular-nums underline-offset-2 hover:underline"
              onClick={() => openDetail(row)}
            >
              {row.wo_no}
            </button>
            {row.is_emergency && (
              <Badge variant="danger">{t('wo.badge.emergency')}</Badge>
            )}
          </div>
        ),
      },
      {
        id: 'title',
        header: t('wo.col.title'),
        cell: (row) => (
          <button
            type="button"
            className="max-w-xs cursor-pointer truncate text-left font-medium text-foreground underline-offset-2 hover:text-primary hover:underline"
            onClick={() => openDetail(row)}
          >
            {row.title}
          </button>
        ),
      },
      {
        id: 'asset',
        header: t('wo.col.asset'),
        cell: (row) => (
          <div className="min-w-0">
            <p className="font-mono text-xs text-muted-foreground tabular-nums">{row.asset_code}</p>
            <p className="max-w-[13rem] truncate text-sm text-foreground">{row.asset_name}</p>
          </div>
        ),
      },
      {
        id: 'type',
        header: t('wo.col.type'),
        cell: (row) => <Badge variant="outline">{formatWOType(row.wo_type, locale)}</Badge>,
      },
      {
        id: 'priority',
        header: t('wo.col.priority'),
        cell: (row) => (
          <Badge variant={woPriorityBadgeVariant(row.priority)}>
            {formatWOPriority(row.priority, locale)}
          </Badge>
        ),
      },
      {
        id: 'executor',
        header: t('wo.col.executor'),
        cell: (row) => (
          <span className="text-sm text-foreground">
            {row.executor_type === 'VENDOR'
              ? row.vendor_name || formatExecutorType('VENDOR', locale)
              : row.assigned_employee_name || t('wo.unassigned')}
          </span>
        ),
      },
      {
        id: 'estimatedCost',
        header: t('wo.col.estimatedCost'),
        align: 'right',
        cell: (row) => (
          <span className="font-mono text-xs text-foreground tabular-nums">
            {formatCurrency(row.estimated_cost, formatNumber)}
          </span>
        ),
      },
      {
        id: 'status',
        header: t('wo.col.status'),
        cell: (row) => (
          <div className="flex flex-col items-start gap-1">
            <Badge variant={woStatusBadgeVariant(row.status)} dot>
              {formatWOStatus(row.status, locale)}
            </Badge>
            {row.is_emergency && row.retroactive_approval_status && (
              <Badge variant={retroactiveStatusVariant(row.retroactive_approval_status)}>
                {formatRetroactiveStatus(row.retroactive_approval_status, locale)}
              </Badge>
            )}
          </div>
        ),
      },
      {
        id: 'action',
        header: t('wo.col.action'),
        align: 'right',
        cell: (row) => (
          <Button type="button" variant="outline" size="sm" onClick={() => openDetail(row)}>
            {t('wo.col.viewDetail')}
          </Button>
        ),
      },
    ],
    [locale, t, formatNumber, openDetail],
  )

  const renderCard = (row: WorkOrderSummary) => (
    <button
      type="button"
      onClick={() => openDetail(row)}
      className="w-full rounded-lg border border-border bg-card p-3.5 text-left shadow-[0_1px_2px_rgba(17,24,39,0.04)] transition-colors hover:bg-muted/40 focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
    >
      <div className="flex items-start justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="font-mono text-xs font-semibold text-primary tabular-nums">
            {row.wo_no}
          </span>
          {row.is_emergency && <Badge variant="danger">{t('wo.badge.emergency')}</Badge>}
        </div>
        <Badge variant={woPriorityBadgeVariant(row.priority)}>
          {formatWOPriority(row.priority, locale)}
        </Badge>
      </div>
      <span className="mt-1.5 block line-clamp-2 text-sm font-semibold text-foreground">
        {row.title}
      </span>
      <span className="mt-1 block truncate text-xs text-muted-foreground">
        <span className="font-mono tabular-nums">{row.asset_code}</span> · {row.asset_name}
      </span>
      <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1.5">
          <Badge variant={woStatusBadgeVariant(row.status)} dot>
            {formatWOStatus(row.status, locale)}
          </Badge>
          {row.is_emergency && row.retroactive_approval_status && (
            <Badge variant={retroactiveStatusVariant(row.retroactive_approval_status)}>
              {formatRetroactiveStatus(row.retroactive_approval_status, locale)}
            </Badge>
          )}
        </div>
        <span className="font-mono text-xs font-medium text-foreground tabular-nums">
          {formatCurrency(row.estimated_cost, formatNumber)}
        </span>
      </div>
    </button>
  )

  const toolbar = (
    <div className="space-y-2.5">
      {/* Mobile horizontal scrollable status filter chips */}
      {isMobile && (
        <div
          role="group"
          aria-label={t('wo.filter.status')}
          className="flex flex-nowrap gap-1.5 overflow-x-auto overflow-y-hidden pb-1 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
        >
          <button
            type="button"
            aria-pressed={statusFilter === 'ALL'}
            onClick={() => {
              setStatusFilter('ALL')
              setOffset(0)
            }}
            className={cn(
              'min-h-11 shrink-0 rounded-full border px-3 text-xs font-medium whitespace-nowrap transition-colors',
              statusFilter === 'ALL'
                ? 'border-primary bg-accent font-semibold text-primary'
                : 'border-border bg-card text-muted-foreground',
            )}
          >
            {t('wo.filter.statusAll')}
          </button>
          {WORK_ORDER_STATUSES.map((st) => (
            <button
              key={st}
              type="button"
              aria-pressed={statusFilter === st}
              onClick={() => {
                setStatusFilter(st)
                setOffset(0)
              }}
              className={cn(
                'min-h-11 shrink-0 rounded-full border px-3 text-xs font-medium whitespace-nowrap transition-colors',
                statusFilter === st
                  ? 'border-primary bg-accent font-semibold text-primary'
                  : 'border-border bg-card text-muted-foreground',
              )}
            >
              {formatWOStatus(st, locale)}
            </button>
          ))}
        </div>
      )}

      <div className="flex flex-col gap-2.5 sm:flex-row sm:flex-wrap sm:items-center">
        <div className="relative min-w-0 flex-1 sm:max-w-xs">
          <Search
            className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
            aria-hidden="true"
          />
          <Input
            type="search"
            aria-label={t('wo.filter.searchAria')}
            placeholder={t('wo.filter.searchPlaceholder')}
            value={searchInput}
            className="min-h-11 pl-9 text-base sm:min-h-9 sm:text-sm"
            onChange={(e) => setSearchInput(e.target.value)}
          />
        </div>

        <div className="grid grid-cols-2 gap-2 sm:flex sm:items-center">
          {!isMobile && (
            <Select
              value={statusFilter}
              onValueChange={(v) => {
                setStatusFilter(v as WorkOrderStatus | 'ALL')
                setOffset(0)
              }}
            >
              <SelectTrigger
                aria-label={t('wo.filter.status')}
                className="min-h-9 w-[185px] text-sm"
              >
                <SelectValue placeholder={t('wo.filter.status')} />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="ALL">{t('wo.filter.statusAll')}</SelectItem>
                {WORK_ORDER_STATUSES.map((st) => (
                  <SelectItem key={st} value={st}>
                    {formatWOStatus(st, locale)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}

          <Select
            value={priorityFilter}
            onValueChange={(v) => {
              setPriorityFilter(v as WorkOrderPriority | 'ALL')
              setOffset(0)
            }}
          >
            <SelectTrigger
              aria-label={t('wo.filter.priority')}
              className="min-h-11 w-full text-base sm:min-h-9 sm:w-[155px] sm:text-sm"
            >
              <SelectValue placeholder={t('wo.filter.priority')} />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="ALL">{t('wo.filter.priorityAll')}</SelectItem>
              {WORK_ORDER_PRIORITIES.map((p) => (
                <SelectItem key={p} value={p}>
                  {formatWOPriority(p, locale)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <Select
            value={typeFilter}
            onValueChange={(v) => {
              setTypeFilter(v as WorkOrderType | 'ALL')
              setOffset(0)
            }}
          >
            <SelectTrigger
              aria-label={t('wo.filter.type')}
              className="min-h-11 w-full text-base sm:min-h-9 sm:w-[155px] sm:text-sm"
            >
              <SelectValue placeholder={t('wo.filter.type')} />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="ALL">{t('wo.filter.typeAll')}</SelectItem>
              {WORK_ORDER_TYPES.map((wt) => (
                <SelectItem key={wt} value={wt}>
                  {formatWOType(wt, locale)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <Select
            value={emergencyFilter}
            onValueChange={(v) => {
              setEmergencyFilter(v as 'ALL' | 'true' | 'false')
              setOffset(0)
            }}
          >
            <SelectTrigger
              aria-label={t('wo.filter.emergency')}
              className="col-span-2 min-h-11 w-full text-base sm:col-span-1 sm:min-h-9 sm:w-[155px] sm:text-sm"
            >
              <SelectValue placeholder={t('wo.filter.emergency')} />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="ALL">{t('wo.filter.emergencyAll')}</SelectItem>
              <SelectItem value="true">{t('wo.filter.emergencyOnly')}</SelectItem>
              <SelectItem value="false">{t('wo.filter.emergencyRegular')}</SelectItem>
            </SelectContent>
          </Select>
        </div>

        {hasFilters && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="min-h-11 sm:min-h-9"
            onClick={resetFilters}
          >
            <X className="size-4" aria-hidden="true" />
            {t('wo.filter.reset')}
          </Button>
        )}
      </div>
    </div>
  )

  if (executingWoId) {
    return (
      <WorkOrderExecuteView
        key={executingWoId}
        woId={executingWoId}
        token={token}
        initialDetail={executingWoDetail}
        onBack={closeExecute}
        onUpdated={(updated) => {
          setExecutingWoDetail(updated)
          setSelectedSummary(updated)
        }}
        onCompleted={closeExecute}
      />
    )
  }

  return (
    <div className="space-y-5">
      {isMobile ? (
        <div className="flex items-center justify-between gap-2">
          <h1 className="sr-only">{t('wo.page.title')}</h1>
          <p className="text-xs font-medium text-muted-foreground tabular-nums">
            {rows ? t('wo.page.count', { count: totalCount }) : ''}
          </p>
          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="icon"
              className="min-h-11 min-w-11"
              aria-label={t('wo.page.refresh')}
              onClick={refreshAll}
            >
              <RefreshCw className="size-4" aria-hidden="true" />
            </Button>
            {canCreate && (
              <Button type="button" className="min-h-11" onClick={handleOpenCreate}>
                <Plus className="size-4" aria-hidden="true" />
                {t('wo.page.createCta')}
              </Button>
            )}
          </div>
        </div>
      ) : (
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-1">
            <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">
              {t('wo.page.title')}
            </h1>
            <p className="text-sm text-muted-foreground">{t('wo.page.subtitle')}</p>
          </div>
          <div className="flex items-center gap-2">
            <Button type="button" variant="outline" size="sm" onClick={refreshAll}>
              <RefreshCw className="size-4" aria-hidden="true" />
              {t('wo.page.refresh')}
            </Button>
            {canCreate && (
              <Button type="button" size="sm" onClick={handleOpenCreate}>
                <Wrench className="size-4" aria-hidden="true" />
                {t('wo.page.createCta')}
              </Button>
            )}
          </div>
        </div>
      )}

      <Tabs
        value={activeView}
        onValueChange={(v) => setActiveView(v as 'list' | 'emergency-report' | 'tools')}
      >
        <TabList aria-label={t('wo.view.aria')} className="min-h-11 md:min-h-10">
          <TabButton value="list" className="min-h-11 self-stretch md:min-h-10">
            {t('wo.view.list')}
          </TabButton>
          <TabButton value="emergency-report" className="min-h-11 self-stretch md:min-h-10">
            {t('wo.view.emergencyReport')}
          </TabButton>
          <TabButton value="tools" className="min-h-11 self-stretch md:min-h-10">
            {t('wo.view.tools')}
          </TabButton>
        </TabList>

        <TabPanel value="list" className="space-y-4">
          {state.kind === 'error' ? (
            <div className="space-y-3">
              {toolbar}
              <LoadStatus state={state} onRetry={reload} />
            </div>
          ) : (
            <>
              <DataTable
                caption={t('wo.page.tableCaption')}
                columns={columns}
                rows={rows}
                rowKey={(row) => row.id}
                loading={state.kind === 'loading'}
                loadingText={t('wo.page.loading')}
                emptyText={hasFilters ? t('wo.page.emptyFiltered') : t('wo.page.empty')}
                toolbar={toolbar}
                renderCard={renderCard}
              />
              {state.kind === 'ok' && totalCount > PAGE_SIZE && (
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <p role="status" className="text-sm text-muted-foreground tabular-nums">
                    {l(
                      `${offset + 1}–${Math.min(offset + PAGE_SIZE, totalCount)} dari ${totalCount} Work Order`,
                      `${offset + 1}–${Math.min(offset + PAGE_SIZE, totalCount)} of ${totalCount} Work Orders`,
                    )}
                  </p>
                  <Pager
                    offset={offset}
                    pageSize={PAGE_SIZE}
                    total={totalCount}
                    onChange={setOffset}
                  />
                </div>
              )}
            </>
          )}
        </TabPanel>

        <TabPanel value="emergency-report">
          {activeView === 'emergency-report' && (
            <EmergencyAuditReportTab
              token={token}
              refreshTick={reportRefreshTick}
              onSelectWo={openDetail}
            />
          )}
        </TabPanel>

        <TabPanel value="tools">
          {activeView === 'tools' && (
            <ToolLoansTab
              token={token}
              refreshTick={reportRefreshTick}
              canManage={canCreate || canExecute}
              onOpenWoById={openDetailById}
              onMutated={refreshAll}
            />
          )}
        </TabPanel>
      </Tabs>

      {canCreate && (
        <WorkOrderFormModal
          open={formOpen || Boolean(activeUrlTemplateId)}
          onOpenChange={(next) => {
            setFormOpen(next)
            if (!next) {
              setEditingWo(null)
              setPrefillRequest(null)
              if (urlTemplateId) setDismissedTemplateId(urlTemplateId)
              clearQueryParam('createFromRequest')
              clearQueryParam('templateId')
            }
          }}
          token={token}
          editing={editingWo}
          fromWorkRequest={prefillRequest}
          initialTemplateId={editingWo || prefillRequest ? null : activeUrlTemplateId}
          onTemplateLoadError={handleTemplateLoadError}
          onSaved={(saved) => {
            refreshAll()
            if (selectedId === saved.id) {
              setSelectedSummary(saved)
              setDetailRefreshKey((n) => n + 1)
            }
          }}
          onConflictReloaded={(fresh) => {
            setEditingWo(fresh)
            refreshAll()
            if (selectedId === fresh.id) {
              setSelectedSummary(fresh)
              setDetailRefreshKey((n) => n + 1)
            }
          }}
        />
      )}

      {selectedId !== null && (
        <WorkOrderDetailModal
          key={`${selectedId}-${detailRefreshKey}`}
          woId={selectedId}
          initialSummary={selectedSummary}
          token={token}
          canCreate={canCreate}
          canExecute={canExecute}
          onClose={closeDetail}
          onEdit={(detail) => {
            setEditingWo(detail)
            setPrefillRequest(null)
            setFormOpen(true)
          }}
          onExecute={(detail) => {
            openExecute(detail)
          }}
          onChanged={(updated) => {
            setSelectedSummary(updated)
            refreshAll()
          }}
          onNavigateApproval={handleNavigateApproval}
        />
      )}
    </div>
  )
}
