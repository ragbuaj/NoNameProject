import { useCallback, useContext, useEffect, useId, useMemo, useRef, useState } from 'react'
import {
  AlertTriangle,
  CalendarClock,
  Check,
  CheckCircle2,
  ChevronRight,
  Circle,
  ExternalLink,
  PauseCircle,
  Pencil,
  Play,
  Plus,
  RefreshCw,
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
  formatWOPriority,
  formatWOStatus,
  formatWOType,
  WORK_ORDER_PRIORITIES,
  WORK_ORDER_STATUSES,
  WORK_ORDER_STEPPER_STAGES,
  WORK_ORDER_TYPES,
  woPriorityBadgeVariant,
  workOrderApi,
  workOrderErrorMessage,
  woStatusBadgeVariant,
  type WorkOrderDetail,
  type WorkOrderPriority,
  type WorkOrderStatus,
  type WorkOrderSummary,
  type WorkOrderType,
} from './api'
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
              <span>{formatWOStatus(stage, locale)}</span>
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
        title: t('wo.toast.submitSuccessTitle'),
        description: t('wo.toast.submitSuccessDesc', {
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

  const wo = detail ?? initialSummary
  const allowed = detail?.allowed_transitions ?? []

  const canEditPlan =
    Boolean(detail) &&
    canCreate &&
    (detail!.status === 'DRAFT' ||
      detail!.status === 'DISETUJUI' ||
      detail!.status === 'DIJADWALKAN')

  const canSubmit = Boolean(detail) && canCreate && detail!.status === 'DRAFT'
  const canSchedule =
    Boolean(detail) &&
    (canCreate || canExecute) &&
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
  const canCloseWo =
    Boolean(detail) &&
    (canCreate || canExecute) &&
    detail!.status === 'SELESAI' &&
    allowed.includes('DITUTUP')

  const hasActions =
    canEditPlan ||
    canSubmit ||
    canSchedule ||
    canStart ||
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
          disabled={actionBusy !== null}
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
          <TabList aria-label={t('wo.tabs.aria')}>
            <TabButton value="summary">{t('wo.tab.summary')}</TabButton>
            <TabButton value="tasks" badge={detail.tasks.length}>
              {t('wo.tab.tasks')}
            </TabButton>
            <TabButton value="parts" badge={detail.parts.length + detail.tools.length}>
              {t('wo.tab.partsTools')}
            </TabButton>
            <TabButton value="labor" badge={detail.labor.length}>
              {t('wo.tab.labor')}
            </TabButton>
            <TabButton value="history" badge={detail.status_history.length}>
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

            <div className="space-y-2">
              <h4 className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
                {t('wo.detail.toolsTitle')}
              </h4>
              {detail.tools.length === 0 ? (
                <p className="text-sm text-muted-foreground">{t('wo.detail.toolsEmpty')}</p>
              ) : (
                <ul className="divide-y divide-border rounded-lg border border-border bg-card">
                  {detail.tools.map((tool) => (
                    <li
                      key={tool.id}
                      className="flex items-center justify-between gap-2 px-3.5 py-2.5 text-sm"
                    >
                      <div className="min-w-0">
                        <p className="font-medium text-foreground">{tool.tool_name}</p>
                        {tool.notes && (
                          <p className="text-xs text-muted-foreground">{tool.notes}</p>
                        )}
                      </div>
                      <Badge variant="neutral">
                        {t('wo.detail.toolQty', { qty: tool.planned_qty })}
                      </Badge>
                    </li>
                  ))}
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
          <DialogFooter className="flex-wrap gap-2 pt-2">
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
          <div className="sticky -bottom-3 z-10 -mx-3 -mb-3 flex flex-wrap gap-2 border-t border-border bg-card px-3 py-3">
            {actionButtons}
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
          <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-3xl">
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
    </>
  )
}

const PAGE_SIZE = 25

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

  const [statusFilter, setStatusFilter] = useState<WorkOrderStatus | 'ALL'>('ALL')
  const [priorityFilter, setPriorityFilter] = useState<WorkOrderPriority | 'ALL'>('ALL')
  const [typeFilter, setTypeFilter] = useState<WorkOrderType | 'ALL'>('ALL')
  const [searchInput, setSearchInput] = useState('')
  const [debouncedSearch, setDebouncedSearch] = useState('')
  const [offset, setOffset] = useState(0)

  const currentSearch = router?.search ?? window.location.search

  const [formOpen, setFormOpen] = useState(false)
  const [editingWo, setEditingWo] = useState<WorkOrderDetail | null>(null)
  const [prefillRequest, setPrefillRequest] = useState<WorkRequest | null>(null)
  const [selectedId, setSelectedId] = useState<string | null>(() =>
    new URLSearchParams(currentSearch).get('id'),
  )
  const [selectedSummary, setSelectedSummary] = useState<WorkOrderSummary | null>(null)
  const [detailRefreshKey, setDetailRefreshKey] = useState(0)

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

  // Keep selectedId in sync with URL ?id= (supports browser Back/Forward and external links)
  useEffect(() => {
    const syncFromSearch = (searchStr: string) => {
      const urlId = new URLSearchParams(searchStr).get('id')
      setSelectedId((prev) => {
        if (prev === urlId) return prev
        if (!urlId) setSelectedSummary(null)
        return urlId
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

  useEffect(() => {
    const timer = setTimeout(() => {
      const trimmed = searchInput.trim()
      setDebouncedSearch((prev) => {
        if (prev !== trimmed) setOffset(0)
        return trimmed
      })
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
          search: debouncedSearch,
          limit: PAGE_SIZE,
          offset,
        },
        signal,
      ),
    [getToken, statusFilter, priorityFilter, typeFilter, debouncedSearch, offset],
  )

  const [state, reload] = useLoad(fetcher)

  const rows = state.kind === 'ok' ? state.data.items : undefined
  const totalCount = state.kind === 'ok' ? state.data.total : 0
  const hasFilters =
    statusFilter !== 'ALL' ||
    priorityFilter !== 'ALL' ||
    typeFilter !== 'ALL' ||
    searchInput.trim() !== ''

  const resetFilters = () => {
    setStatusFilter('ALL')
    setPriorityFilter('ALL')
    setTypeFilter('ALL')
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

  const closeDetail = useCallback(() => {
    setSelectedId(null)
    setSelectedSummary(null)
    clearQueryParam('id')
  }, [clearQueryParam])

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
          <Badge variant={woStatusBadgeVariant(row.status)} dot>
            {formatWOStatus(row.status, locale)}
          </Badge>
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
        <Badge variant={woStatusBadgeVariant(row.status)} dot>
          {formatWOStatus(row.status, locale)}
        </Badge>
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
              onClick={reload}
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
            <Button type="button" variant="outline" size="sm" onClick={reload}>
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

      {canCreate && (
        <WorkOrderFormModal
          open={formOpen}
          onOpenChange={(next) => {
            setFormOpen(next)
            if (!next) {
              setEditingWo(null)
              setPrefillRequest(null)
              clearQueryParam('createFromRequest')
            }
          }}
          token={token}
          editing={editingWo}
          fromWorkRequest={prefillRequest}
          onSaved={(saved) => {
            reload()
            if (selectedId === saved.id) {
              setSelectedSummary(saved)
              setDetailRefreshKey((n) => n + 1)
            }
          }}
          onConflictReloaded={(fresh) => {
            setEditingWo(fresh)
            reload()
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
          onChanged={(updated) => {
            setSelectedSummary(updated)
            reload()
          }}
          onNavigateApproval={handleNavigateApproval}
        />
      )}
    </div>
  )
}
