import { useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react'
import { AlertTriangle, CalendarCheck2, CheckCircle2, RotateCcw, Wrench } from 'lucide-react'

import type { Asset, AssetPage } from '@/assets/api'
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
import { FieldRequirement, Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { useToast } from '@/components/ui/toast'
import { employeeApi, type Employee } from '@/employees/api'
import { useT, type Locale } from '@/i18n'
import { ApiError, call } from '@/org/api'
import { configApi, type Condition } from '@/tenantconfig/api'

import {
  formatToolStatus,
  workOrderApi,
  workOrderErrorMessage,
  type ToolScheduleEntry,
  type WorkOrderTool,
  type WorkOrderToolResult,
} from './api'

const NONE_VALUE = '__none__'

const TIME_SLOTS: readonly string[] = Array.from({ length: 48 }, (_, i) => {
  const hh = String(Math.floor(i / 2)).padStart(2, '0')
  const mm = i % 2 === 0 ? '00' : '30'
  return `${hh}:${mm}`
})

function todayLocalIso(): string {
  const d = new Date()
  const y = String(d.getFullYear()).padStart(4, '0')
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
}

function parseIsoDatePart(iso?: string | null): string {
  if (!iso) return ''
  const match = /^(\d{4}-\d{2}-\d{2})/.exec(iso.trim())
  return match ? match[1] : ''
}

function combineDateTimeIso(dateStr: string, timeStr: string): string | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(dateStr.trim())
  const tm = /^(\d{2}):(\d{2})$/.exec(timeStr.trim())
  if (!m || !tm) return null
  const dt = new Date(
    Number(m[1]),
    Number(m[2]) - 1,
    Number(m[3]),
    Number(tm[1]),
    Number(tm[2]),
    0,
    0,
  )
  return Number.isNaN(dt.getTime()) ? null : dt.toISOString()
}

function formatSlotWindow(fromIso: string, untilIso: string, locale: Locale): string {
  const loc = locale === 'en' ? 'en-US' : 'id-ID'
  const start = new Date(fromIso)
  const end = new Date(untilIso)
  if (Number.isNaN(start.getTime()) || Number.isNaN(end.getTime())) {
    return `${fromIso} – ${untilIso}`
  }
  const startStr = start.toLocaleString(loc, { dateStyle: 'medium', timeStyle: 'short' })
  const sameDay =
    start.getFullYear() === end.getFullYear() &&
    start.getMonth() === end.getMonth() &&
    start.getDate() === end.getDate()
  const endStr = sameDay
    ? end.toLocaleTimeString(loc, { timeStyle: 'short' })
    : end.toLocaleString(loc, { dateStyle: 'medium', timeStyle: 'short' })
  return `${startStr} – ${endStr}`
}

export interface ReserveToolDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  token: string
  woId: string
  woNo: string
  companyId?: string
  defaultBorrowerId?: string | null
  initialTool?: WorkOrderTool | null
  defaultStartIso?: string | null
  defaultEndIso?: string | null
  onReserved: (result: WorkOrderToolResult) => void
}

export function ReserveToolDialog({
  open,
  onOpenChange,
  token,
  woId,
  woNo,
  companyId = '',
  defaultBorrowerId = null,
  initialTool = null,
  defaultStartIso = null,
  defaultEndIso = null,
  onReserved,
}: ReserveToolDialogProps) {
  const { locale, t } = useT()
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

  const formRef = useRef<HTMLFormElement>(null)
  const assetSelectId = useId()
  const assetErrId = useId()
  const startDateId = useId()
  const startTimeId = useId()
  const endDateId = useId()
  const endTimeId = useId()
  const rangeErrId = useId()
  const borrowerSelectId = useId()
  const notesId = useId()

  const initialStartDate =
    parseIsoDatePart(initialTool?.reserved_from) ||
    parseIsoDatePart(defaultStartIso) ||
    todayLocalIso()
  const initialEndDate =
    parseIsoDatePart(initialTool?.reserved_until) ||
    parseIsoDatePart(defaultEndIso) ||
    initialStartDate

  const [toolAssetId, setToolAssetId] = useState(initialTool?.tool_asset_id ?? '')
  const [startDate, setStartDate] = useState(initialStartDate)
  const [startTime, setStartTime] = useState('08:00')
  const [endDate, setEndDate] = useState(initialEndDate)
  const [endTime, setEndTime] = useState('17:00')
  const [borrowerId, setBorrowerId] = useState(
    initialTool?.borrower_employee_id ?? defaultBorrowerId ?? '',
  )
  const [notes, setNotes] = useState(initialTool?.notes ?? '')

  const [toolAssets, setToolAssets] = useState<Asset[]>([])
  const [toolsLoaded, setToolsLoaded] = useState(false)
  const [employees, setEmployees] = useState<Employee[]>([])

  const [scheduleState, setScheduleState] = useState<{
    assetId: string
    items: ToolScheduleEntry[]
    error: boolean
  } | null>(null)

  const loadingTools = open && !toolsLoaded
  const scheduleLoading = Boolean(open && toolAssetId && scheduleState?.assetId !== toolAssetId)
  const scheduleError = Boolean(
    toolAssetId && scheduleState?.assetId === toolAssetId && scheduleState.error,
  )
  const schedule = useMemo(
    () => (toolAssetId && scheduleState?.assetId === toolAssetId ? scheduleState.items : []),
    [scheduleState, toolAssetId],
  )

  const [assetError, setAssetError] = useState<string | null>(null)
  const [rangeError, setRangeError] = useState<string | null>(null)
  const [submitConflictError, setSubmitConflictError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const [validationTick, setValidationTick] = useState(0)

  useEffect(() => {
    if (validationTick === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [validationTick])

  // Load tool assets and active employees when dialog opens
  useEffect(() => {
    if (!open) return
    const ctrl = new AbortController()
    Promise.all([
      call<AssetPage>(
        getToken(),
        'GET',
        '/api/v1/assets?is_tool=true&sort=name&limit=100',
        undefined,
        ctrl.signal,
      ),
      employeeApi
        .list(getToken(), { companyId, active: 'true', query: '' }, null, ctrl.signal)
        .catch(() => ({ items: [] as Employee[], next_cursor: null })),
    ])
      .then(([assetPage, empPage]) => {
        if (ctrl.signal.aborted) return
        const available = assetPage.items.filter(
          (a) => a.status !== 'DIHAPUSKAN' && a.status !== 'HILANG',
        )
        setToolAssets(available)
        setEmployees(empPage.items)
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setToolAssets([])
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setToolsLoaded(true)
      })
    return () => ctrl.abort()
  }, [companyId, getToken, open])

  // Fetch tool schedule whenever a tool asset is chosen
  useEffect(() => {
    if (!open || !toolAssetId) return
    const ctrl = new AbortController()
    workOrderApi
      .listToolSchedule(getToken(), toolAssetId, {}, ctrl.signal)
      .then((res) => {
        if (ctrl.signal.aborted) return
        setScheduleState({ assetId: toolAssetId, items: res.items ?? [], error: false })
      })
      .catch((err: unknown) => {
        if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
        setScheduleState({ assetId: toolAssetId, items: [], error: true })
      })
    return () => ctrl.abort()
  }, [getToken, open, toolAssetId])

  const chosenRange = useMemo(() => {
    const startIso = combineDateTimeIso(startDate, startTime)
    const endIso = combineDateTimeIso(endDate, endTime)
    if (!startIso || !endIso) return null
    const startMs = Date.parse(startIso)
    const endMs = Date.parse(endIso)
    if (!Number.isFinite(startMs) || !Number.isFinite(endMs) || endMs <= startMs) return null
    return { startIso, endIso, startMs, endMs }
  }, [startDate, startTime, endDate, endTime])

  const activeScheduleSlots = useMemo(
    () =>
      schedule.filter(
        (slot) =>
          slot.id !== initialTool?.id &&
          (slot.status === 'DIPESAN' || slot.status === 'DIPINJAM'),
      ),
    [initialTool?.id, schedule],
  )

  const conflicts = useMemo(() => {
    if (!chosenRange) return []
    return activeScheduleSlots.filter((slot) => {
      const slotStart = Date.parse(slot.reserved_from)
      const slotEnd = Date.parse(slot.reserved_until)
      if (!Number.isFinite(slotStart) || !Number.isFinite(slotEnd)) return false
      return slotStart < chosenRange.endMs && chosenRange.startMs < slotEnd
    })
  }, [activeScheduleSlots, chosenRange])

  const nonConflictingSlots = useMemo(() => {
    if (conflicts.length === 0) return activeScheduleSlots
    const conflictIds = new Set(conflicts.map((c) => c.id))
    return activeScheduleSlots.filter((s) => !conflictIds.has(s.id))
  }, [activeScheduleSlots, conflicts])

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (submitting) return
    setSubmitConflictError(null)

    let valid = true
    if (!toolAssetId) {
      setAssetError(t('wo.tools.assetRequired'))
      valid = false
    } else {
      setAssetError(null)
    }

    const startIso = combineDateTimeIso(startDate, startTime)
    const endIso = combineDateTimeIso(endDate, endTime)
    if (!startDate || !endDate || !startIso || !endIso) {
      setRangeError(t('wo.tools.dateRequired'))
      valid = false
    } else if (Date.parse(endIso) <= Date.parse(startIso)) {
      setRangeError(t('wo.tools.endMustBeAfterStart'))
      valid = false
    } else {
      setRangeError(null)
    }

    if (!valid || !startIso || !endIso) {
      setValidationTick((n) => n + 1)
      return
    }

    setSubmitting(true)
    try {
      const res = await workOrderApi.reserveTool(getToken(), woId, {
        tool_id: initialTool?.id,
        tool_asset_id: toolAssetId,
        reserved_from: startIso,
        reserved_until: endIso,
        borrower_employee_id: borrowerId || null,
        notes: notes.trim() || undefined,
      })
      const pickedAsset = toolAssets.find((a) => a.id === toolAssetId)
      const displayName =
        res.tool.tool_asset_name ||
        res.tool.tool_name ||
        pickedAsset?.name ||
        initialTool?.tool_name ||
        'Alat'
      toast({
        title: t('wo.tools.toast.reserveSuccessTitle'),
        description: t('wo.tools.toast.reserveSuccessDesc', { name: displayName, woNo }),
        variant: 'success',
      })
      onReserved(res)
      onOpenChange(false)
    } catch (err) {
      const msg = workOrderErrorMessage(err, localeRef.current)
      if (err instanceof ApiError && err.status === 409 && err.code === 'tool_reservation_conflict') {
        setSubmitConflictError(msg)
      }
      toast({
        title: t('wo.tools.toast.reserveFailTitle'),
        description: msg,
        variant: 'danger',
      })
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(next) => !submitting && onOpenChange(next)}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Wrench className="size-4 text-primary" aria-hidden="true" />
            {t('wo.tools.reserveDialogTitle')}
          </DialogTitle>
          <DialogDescription>
            {woNo} · {t('wo.tools.reserveDialogDesc')}
          </DialogDescription>
        </DialogHeader>

        <form ref={formRef} noValidate onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
          {submitConflictError && (
            <Alert variant="destructive">
              <AlertTriangle className="size-4" aria-hidden="true" />
              <AlertDescription>{submitConflictError}</AlertDescription>
            </Alert>
          )}

          {/* Tool asset selector */}
          <div className="space-y-1.5">
            <Label htmlFor={assetSelectId}>
              {t('wo.tools.assetLabel')}
              <FieldRequirement required />
            </Label>
            <Select
              value={toolAssetId}
              disabled={submitting || loadingTools}
              onValueChange={(v) => {
                setToolAssetId(v)
                setSubmitConflictError(null)
                if (assetError) setAssetError(null)
              }}
            >
              <SelectTrigger
                id={assetSelectId}
                aria-invalid={assetError ? 'true' : undefined}
                aria-describedby={assetError ? assetErrId : undefined}
                className="min-h-11 w-full text-base sm:min-h-9 sm:text-sm"
              >
                <SelectValue
                  placeholder={
                    loadingTools ? t('wo.tools.assetLoading') : t('wo.tools.assetPlaceholder')
                  }
                />
              </SelectTrigger>
              <SelectContent>
                {toolAssets.length === 0 ? (
                  <div className="px-2.5 py-2 text-xs text-muted-foreground">
                    {loadingTools ? t('wo.tools.assetLoading') : t('wo.tools.assetEmpty')}
                  </div>
                ) : (
                  toolAssets.map((asset) => (
                    <SelectItem key={asset.id} value={asset.id}>
                      {asset.asset_code} · {asset.name}
                    </SelectItem>
                  ))
                )}
              </SelectContent>
            </Select>
            {assetError && (
              <p id={assetErrId} role="alert" className="text-sm text-destructive">
                {assetError}
              </p>
            )}
          </div>

          {/* Start date + time */}
          <div className="grid gap-3 sm:grid-cols-[1fr_7.5rem]">
            <div className="space-y-1.5">
              <Label htmlFor={startDateId}>
                {t('wo.tools.startDateLabel')}
                <FieldRequirement required />
              </Label>
              <DatePicker
                id={startDateId}
                className="min-h-11 sm:min-h-9"
                value={startDate}
                disabled={submitting}
                ariaLabel={t('wo.tools.startDateLabel')}
                aria-required
                aria-invalid={Boolean(rangeError)}
                onChange={(v) => {
                  setStartDate(v)
                  if (v && endDate && endDate < v) setEndDate(v)
                  if (rangeError) setRangeError(null)
                  setSubmitConflictError(null)
                }}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor={startTimeId}>
                {t('wo.tools.startTimeLabel')}
                <FieldRequirement required />
              </Label>
              <Select
                value={startTime}
                disabled={submitting}
                onValueChange={(v) => {
                  setStartTime(v)
                  if (rangeError) setRangeError(null)
                  setSubmitConflictError(null)
                }}
              >
                <SelectTrigger
                  id={startTimeId}
                  aria-label={t('wo.tools.startTimeLabel')}
                  className="min-h-11 w-full font-mono text-base tabular-nums sm:min-h-9 sm:text-sm"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {TIME_SLOTS.map((slot) => (
                    <SelectItem key={slot} value={slot} className="font-mono tabular-nums">
                      {slot}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          {/* End date + time */}
          <div className="grid gap-3 sm:grid-cols-[1fr_7.5rem]">
            <div className="space-y-1.5">
              <Label htmlFor={endDateId}>
                {t('wo.tools.endDateLabel')}
                <FieldRequirement required />
              </Label>
              <DatePicker
                id={endDateId}
                className="min-h-11 sm:min-h-9"
                value={endDate}
                minDate={startDate || undefined}
                disabled={submitting}
                ariaLabel={t('wo.tools.endDateLabel')}
                aria-required
                aria-invalid={Boolean(rangeError)}
                aria-describedby={rangeError ? rangeErrId : undefined}
                onChange={(v) => {
                  setEndDate(v)
                  if (rangeError) setRangeError(null)
                  setSubmitConflictError(null)
                }}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor={endTimeId}>
                {t('wo.tools.endTimeLabel')}
                <FieldRequirement required />
              </Label>
              <Select
                value={endTime}
                disabled={submitting}
                onValueChange={(v) => {
                  setEndTime(v)
                  if (rangeError) setRangeError(null)
                  setSubmitConflictError(null)
                }}
              >
                <SelectTrigger
                  id={endTimeId}
                  aria-label={t('wo.tools.endTimeLabel')}
                  className="min-h-11 w-full font-mono text-base tabular-nums sm:min-h-9 sm:text-sm"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {TIME_SLOTS.map((slot) => (
                    <SelectItem key={slot} value={slot} className="font-mono tabular-nums">
                      {slot}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          {rangeError && (
            <p id={rangeErrId} role="alert" className="text-sm text-destructive">
              {rangeError}
            </p>
          )}

          {/* Live schedule availability box */}
          {toolAssetId && (
            <div
              aria-live="polite"
              className="space-y-2 rounded-lg border border-border bg-muted/30 p-3 text-sm"
            >
              {scheduleLoading ? (
                <p className="text-xs text-muted-foreground">{t('wo.tools.checkingSchedule')}</p>
              ) : scheduleError ? (
                <p className="text-xs text-muted-foreground">{t('wo.tools.scheduleLoadFail')}</p>
              ) : !chosenRange ? (
                <p className="text-xs text-muted-foreground">{t('wo.tools.endMustBeAfterStart')}</p>
              ) : conflicts.length > 0 ? (
                <div className="space-y-2">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-[var(--status-danger-fg)]">
                      <AlertTriangle className="size-3.5 shrink-0" aria-hidden="true" />
                      {t('wo.tools.scheduleConflictTitle')}
                    </span>
                    <Badge variant="danger">{t('wo.tools.conflictDetectedBadge')}</Badge>
                  </div>
                  <ul className="space-y-1">
                    {conflicts.map((slot) => (
                      <li
                        key={slot.id}
                        className="flex flex-wrap items-center justify-between gap-1 rounded border border-[var(--status-danger-border)] bg-[var(--status-danger-bg)] px-2.5 py-1.5 text-xs text-[var(--status-danger-fg)]"
                      >
                        <span className="font-mono font-semibold tabular-nums">
                          {slot.work_order_no || 'WO'} ({formatToolStatus(slot.status, locale)})
                        </span>
                        <span className="font-mono tabular-nums">
                          {formatSlotWindow(slot.reserved_from, slot.reserved_until, locale)}
                        </span>
                      </li>
                    ))}
                  </ul>
                </div>
              ) : (
                <div className="space-y-1.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="inline-flex items-center gap-1.5 text-xs font-medium text-[var(--status-success-fg)]">
                      <CheckCircle2 className="size-3.5 shrink-0" aria-hidden="true" />
                      {t('wo.tools.scheduleFreeHint')}
                    </span>
                    <Badge variant="success">{t('wo.tools.conflictFreeBadge')}</Badge>
                  </div>
                  {nonConflictingSlots.length > 0 && (
                    <div className="space-y-1 border-t border-border/70 pt-1.5 text-xs text-muted-foreground">
                      <p className="font-medium">{t('wo.tools.scheduleOtherSlots')}</p>
                      <ul className="space-y-0.5">
                        {nonConflictingSlots.slice(0, 3).map((slot) => (
                          <li key={slot.id} className="font-mono tabular-nums">
                            {formatSlotWindow(slot.reserved_from, slot.reserved_until, locale)}
                            {slot.work_order_no ? ` (${slot.work_order_no})` : ''}
                          </li>
                        ))}
                      </ul>
                    </div>
                  )}
                </div>
              )}
            </div>
          )}

          {/* Optional borrower */}
          <div className="space-y-1.5">
            <Label htmlFor={borrowerSelectId}>
              {t('wo.tools.borrowerLabel')}
              <FieldRequirement />
            </Label>
            <Select
              value={borrowerId || NONE_VALUE}
              disabled={submitting}
              onValueChange={(v) => setBorrowerId(v === NONE_VALUE ? '' : v)}
            >
              <SelectTrigger
                id={borrowerSelectId}
                className="min-h-11 w-full text-base sm:min-h-9 sm:text-sm"
              >
                <SelectValue placeholder={t('wo.tools.borrowerPlaceholder')} />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NONE_VALUE}>{t('wo.tools.borrowerNone')}</SelectItem>
                {employees.map((emp) => (
                  <SelectItem key={emp.id} value={emp.id}>
                    {emp.name}
                    {emp.position ? ` — ${emp.position}` : ''}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          {/* Optional notes */}
          <div className="space-y-1.5">
            <Label htmlFor={notesId}>
              {t('wo.tools.notesLabel')}
              <FieldRequirement />
            </Label>
            <Textarea
              id={notesId}
              rows={2}
              disabled={submitting}
              value={notes}
              placeholder={t('wo.tools.notesPlaceholder')}
              className="text-base sm:text-sm"
              onChange={(e) => setNotes(e.target.value)}
            />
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
              <CalendarCheck2 className="size-4" aria-hidden="true" />
              {submitting ? t('wo.tools.reserving') : t('wo.tools.reserveSubmit')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export interface ReturnToolDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  token: string
  woId: string
  tool: {
    id: string
    tool_name: string
    tool_asset_code?: string
    tool_asset_name?: string
  }
  conditions?: Condition[]
  onReturned: (result: WorkOrderToolResult) => void
}

export function ReturnToolDialog({
  open,
  onOpenChange,
  token,
  woId,
  tool,
  conditions: externalConditions,
  onReturned,
}: ReturnToolDialogProps) {
  const { locale, t } = useT()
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

  const conditionSelectId = useId()
  const notesId = useId()

  const [fetchedConditions, setFetchedConditions] = useState<Condition[]>([])
  const [conditionId, setConditionId] = useState('')
  const [returnNotes, setReturnNotes] = useState('')
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    if (!open || externalConditions) return
    const ctrl = new AbortController()
    configApi
      .listConditions(getToken(), ctrl.signal)
      .then((list) => {
        if (!ctrl.signal.aborted) setFetchedConditions(list)
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setFetchedConditions([])
      })
    return () => ctrl.abort()
  }, [externalConditions, getToken, open])

  const conditionOptions = useMemo(
    () => (externalConditions ?? fetchedConditions).filter((c) => c.is_active),
    [externalConditions, fetchedConditions],
  )

  const displayName = tool.tool_asset_name || tool.tool_name

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (submitting) return
    setSubmitting(true)
    try {
      const res = await workOrderApi.returnTool(getToken(), woId, tool.id, {
        return_condition_id: conditionId || null,
        return_notes: returnNotes.trim() || undefined,
      })
      toast({
        title: t('wo.tools.toast.returnSuccessTitle'),
        description: t('wo.tools.toast.returnSuccessDesc', { name: displayName }),
        variant: 'success',
      })
      onReturned(res)
      onOpenChange(false)
    } catch (err) {
      toast({
        title: t('wo.tools.toast.returnFailTitle'),
        description: workOrderErrorMessage(err, localeRef.current),
        variant: 'danger',
      })
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(next) => !submitting && onOpenChange(next)}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <RotateCcw className="size-4 text-primary" aria-hidden="true" />
            {t('wo.tools.returnDialogTitle')}
          </DialogTitle>
          <DialogDescription>
            {tool.tool_asset_code ? `${tool.tool_asset_code} · ` : ''}
            {displayName} — {t('wo.tools.returnDialogDesc')}
          </DialogDescription>
        </DialogHeader>

        <form noValidate onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
          <div className="space-y-1.5">
            <Label htmlFor={conditionSelectId}>
              {t('wo.tools.returnConditionLabel')}
              <FieldRequirement />
            </Label>
            <Select
              value={conditionId || NONE_VALUE}
              disabled={submitting}
              onValueChange={(v) => setConditionId(v === NONE_VALUE ? '' : v)}
            >
              <SelectTrigger
                id={conditionSelectId}
                className="min-h-11 w-full text-base sm:min-h-9 sm:text-sm"
              >
                <SelectValue placeholder={t('wo.tools.returnConditionPlaceholder')} />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NONE_VALUE}>{t('wo.tools.returnConditionNone')}</SelectItem>
                {conditionOptions.map((c) => (
                  <SelectItem key={c.id} value={c.id}>
                    {c.code} — {c.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <div className="space-y-1.5">
            <Label htmlFor={notesId}>
              {t('wo.tools.returnNotesLabel')}
              <FieldRequirement />
            </Label>
            <Textarea
              id={notesId}
              rows={3}
              disabled={submitting}
              value={returnNotes}
              placeholder={t('wo.tools.returnNotesPlaceholder')}
              className="text-base sm:text-sm"
              onChange={(e) => setReturnNotes(e.target.value)}
            />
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
              <RotateCcw className="size-4" aria-hidden="true" />
              {submitting ? t('wo.tools.returning') : t('wo.tools.returnSubmit')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
