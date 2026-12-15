import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  AlertTriangle,
  Calendar as CalendarIcon,
  CalendarClock,
  ChevronLeft,
  ChevronRight,
  Clock,
  Eye,
  Gauge,
  List,
  Pencil,
  Play,
  Plus,
  Power,
  RefreshCw,
  Search,
  X,
} from 'lucide-react'

import { formatMeterValue } from '@/assets/api'
import { DataTable, Pager, type Column } from '@/components/DataTable'
import { LoadStatus } from '@/components/load'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { TabButton, TabList, TabPanel, Tabs } from '@/components/ui/tabs'
import { useToast } from '@/components/ui/toast'
import { useLoad } from '@/components/useLoad'
import { useT, type Locale } from '@/i18n'
import { cn } from '@/lib/utils'
import { ApiError } from '@/org/api'
import { useIsMobile } from '@/shell/hooks'
import { usePermissions } from '@/shell/permState'

import {
  computeMeterProgress,
  formatInterval,
  formatPMPriority,
  formatTargetType,
  formatTriggerType,
  PM_TRIGGER_TYPES,
  pmApi,
  pmErrorMessage,
  pmPriorityBadgeVariant,
  type MaintenanceSchedule,
  type MaintenanceScheduleCalendarEvent,
  type MaintenanceScheduleSummary,
  type PMTriggerType,
} from './api'
import { MaintenanceScheduleFormModal } from './MaintenanceScheduleFormModal'

const PAGE_SIZE = 25

const WEEKDAYS_BY_LOCALE: Record<Locale, readonly string[]> = {
  id: ['Sn', 'Sl', 'Rb', 'Km', 'Jm', 'Sb', 'Mg'],
  en: ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'],
}

const MONTHS_BY_LOCALE: Record<Locale, readonly string[]> = {
  id: [
    'Januari',
    'Februari',
    'Maret',
    'April',
    'Mei',
    'Juni',
    'Juli',
    'Agustus',
    'September',
    'Oktober',
    'November',
    'Desember',
  ],
  en: [
    'January',
    'February',
    'March',
    'April',
    'May',
    'June',
    'July',
    'August',
    'September',
    'October',
    'November',
    'December',
  ],
}

function toIsoDate(d: Date): string {
  const y = String(d.getFullYear()).padStart(4, '0')
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
}

function monthRange(year: number, month: number): { from: string; to: string } {
  const first = new Date(year, month, 1)
  const last = new Date(year, month + 1, 0)
  return { from: toIsoDate(first), to: toIsoDate(last) }
}

interface CalendarDayCell {
  iso: string
  day: number
  outside: boolean
}

function buildMonthGrid(year: number, month: number): CalendarDayCell[] {
  const first = new Date(year, month, 1)
  const startOffset = (first.getDay() + 6) % 7
  const daysInMonth = new Date(year, month + 1, 0).getDate()
  const daysInPrevMonth = new Date(year, month, 0).getDate()

  const cells: CalendarDayCell[] = []
  for (let i = startOffset - 1; i >= 0; i--) {
    const d = new Date(year, month - 1, daysInPrevMonth - i)
    cells.push({ iso: toIsoDate(d), day: d.getDate(), outside: true })
  }
  for (let day = 1; day <= daysInMonth; day++) {
    const d = new Date(year, month, day)
    cells.push({ iso: toIsoDate(d), day, outside: false })
  }
  const trailing = (7 - (cells.length % 7)) % 7
  for (let day = 1; day <= trailing; day++) {
    const d = new Date(year, month + 1, day)
    cells.push({ iso: toIsoDate(d), day, outside: true })
  }
  return cells
}

function MeterProgressBar({
  schedule,
  locale,
  t,
}: {
  schedule: MaintenanceSchedule
  locale: Locale
  t: (key: string, vars?: Record<string, string | number>) => string
}) {
  const progress = computeMeterProgress(schedule)
  const fillClass = schedule.is_overdue
    ? 'bg-[var(--status-danger-fg)]'
    : schedule.is_due_soon || (progress !== null && progress >= 85)
      ? 'bg-[var(--status-warning-fg)]'
      : 'bg-primary'

  if (!schedule.current_meter_value || !schedule.next_due_meter) {
    return (
      <span className="text-xs text-muted-foreground">
        {schedule.meter_name ? `${schedule.meter_name} · ` : ''}
        {t('pm.meter.noReading')}
      </span>
    )
  }

  const currentStr = formatMeterValue(schedule.current_meter_value, locale)
  const targetStr = formatMeterValue(schedule.next_due_meter, locale)
  const remainingNum = schedule.remaining_meter != null ? Number(schedule.remaining_meter) : null
  const remainingLabel =
    remainingNum !== null && Number.isFinite(remainingNum)
      ? remainingNum <= 0
        ? t('pm.meter.exceeded')
        : t('pm.meter.remaining', {
            remaining: formatMeterValue(schedule.remaining_meter!, locale),
            unit: schedule.meter_unit,
          })
      : null

  return (
    <div className="space-y-1">
      <div
        className="h-1.5 w-full max-w-[190px] overflow-hidden rounded-full bg-muted"
        role="progressbar"
        aria-valuenow={progress ?? 0}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-label={t('pm.detail.meterProgress')}
      >
        <div
          className={cn('h-full rounded-full transition-all', fillClass)}
          style={{ width: `${progress ?? 0}%` }}
        />
      </div>
      <p className="font-mono text-[11px] text-muted-foreground tabular-nums">
        {t('pm.meter.progressText', {
          current: currentStr,
          target: targetStr,
          unit: schedule.meter_unit,
        })}
        {remainingLabel ? ` (${remainingLabel})` : ''}
      </p>
    </div>
  )
}

function DueStatusBadge({
  schedule,
  formatDate,
  t,
}: {
  schedule: MaintenanceSchedule
  formatDate: (v: Date | string | number) => string
  t: (key: string, vars?: Record<string, string | number>) => string
}) {
  if (schedule.is_overdue) {
    return (
      <Badge variant="danger" dot>
        {t('pm.due.overdue')}
      </Badge>
    )
  }
  if (schedule.is_due_soon) {
    return (
      <Badge variant="warning" dot>
        {t('pm.due.dueSoon')}
      </Badge>
    )
  }
  if (schedule.next_due_date) {
    return (
      <Badge variant="neutral">
        {t('pm.due.scheduled', { date: formatDate(schedule.next_due_date) })}
      </Badge>
    )
  }
  return <Badge variant="info">{t('pm.due.meterTracking')}</Badge>
}

interface DetailModalProps {
  scheduleId: string
  initialSchedule?: MaintenanceSchedule | null
  token: string
  canManagePM: boolean
  onClose: () => void
  onEdit: (schedule: MaintenanceSchedule) => void
  onChanged: (updated: MaintenanceSchedule) => void
}

function MaintenanceScheduleDetailModal({
  scheduleId,
  initialSchedule,
  token,
  canManagePM,
  onClose,
  onEdit,
  onChanged,
}: DetailModalProps) {
  const { locale, t, formatDate } = useT()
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

  const [detail, setDetail] = useState<MaintenanceSchedule | null>(() => initialSchedule ?? null)
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [toggling, setToggling] = useState(false)

  useEffect(() => {
    const ctrl = new AbortController()
    pmApi
      .get(getToken(), scheduleId, ctrl.signal)
      .then((fresh) => {
        if (ctrl.signal.aborted) return
        setDetail(fresh)
        setLoadError(null)
      })
      .catch((err: unknown) => {
        if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
        setLoadError(pmErrorMessage(err, localeRef.current))
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false)
      })
    return () => ctrl.abort()
  }, [getToken, scheduleId])

  const handleToggleActive = async () => {
    if (!detail || toggling) return
    setToggling(true)
    try {
      const updated = await pmApi.setActive(getToken(), detail.id, detail.version, !detail.is_active)
      setDetail(updated)
      onChanged(updated)
      toast({
        title: updated.is_active
          ? t('pm.toast.activatedTitle')
          : t('pm.toast.deactivatedTitle'),
        description: updated.is_active
          ? t('pm.toast.activatedDesc', { code: updated.code })
          : t('pm.toast.deactivatedDesc', { code: updated.code }),
        variant: 'success',
      })
    } catch (err) {
      if (err instanceof ApiError && err.status === 409 && err.code === 'version_conflict') {
        try {
          const fresh = await pmApi.get(getToken(), detail.id)
          setDetail(fresh)
          onChanged(fresh)
          toast({
            title: t('pm.form.conflictTitle'),
            description: pmErrorMessage(err, localeRef.current),
            variant: 'warning',
          })
          return
        } catch {
          // Fall through to generic failure toast
        }
      }
      toast({
        title: t('pm.toast.statusFailTitle'),
        description: pmErrorMessage(err, localeRef.current),
        variant: 'danger',
      })
    } finally {
      setToggling(false)
    }
  }

  return (
    <Dialog open onOpenChange={(next) => !next && !toggling && onClose()}>
      <DialogContent className="flex max-h-[90dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-3xl">
        <DialogHeader className="border-b border-border px-6 py-4">
          <DialogTitle>{t('pm.detail.title')}</DialogTitle>
          <DialogDescription>
            {detail ? `${detail.code} · ${detail.name}` : t('pm.detail.loading')}
          </DialogDescription>
        </DialogHeader>

        <div className="flex-1 space-y-4 overflow-y-auto px-6 py-5">
          {loading && !detail ? (
            <div className="space-y-3" role="status" aria-label={t('pm.detail.loading')}>
              <Skeleton className="h-6 w-48" />
              <Skeleton className="h-24 w-full" />
              <Skeleton className="h-24 w-full" />
            </div>
          ) : loadError && !detail ? (
            <Alert variant="destructive">
              <AlertDescription>{loadError}</AlertDescription>
            </Alert>
          ) : detail ? (
            <>
              <div className="space-y-2">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold text-foreground tabular-nums">
                    {detail.code}
                  </span>
                  <Badge variant={detail.is_active ? 'success' : 'neutral'} dot>
                    {detail.is_active ? t('pm.status.active') : t('pm.status.inactive')}
                  </Badge>
                  <Badge variant="outline">{formatTriggerType(detail.trigger_type, locale)}</Badge>
                  <Badge variant={pmPriorityBadgeVariant(detail.priority)}>
                    {formatPMPriority(detail.priority, locale)}
                  </Badge>
                </div>
                <h3 className="text-base font-semibold text-foreground">{detail.name}</h3>
              </div>

              <dl className="divide-y divide-border rounded-lg border border-border bg-muted/20 px-3.5 text-sm">
                <div className="grid gap-0.5 py-2.5 sm:grid-cols-[10rem_1fr] sm:gap-3">
                  <dt className="text-xs font-medium text-muted-foreground">
                    {t('pm.detail.target')}
                  </dt>
                  <dd className="text-foreground">
                    {detail.target_type === 'ASSET' ? (
                      <span>
                        <span className="font-mono text-xs font-semibold tabular-nums">
                          {detail.asset_code}
                        </span>{' '}
                        · {detail.asset_name}
                      </span>
                    ) : (
                      <span className="inline-flex items-center gap-2">
                        <Badge variant="accent">{formatTargetType('CATEGORY', locale)}</Badge>
                        <span>{detail.category_name}</span>
                      </span>
                    )}
                  </dd>
                </div>

                {(detail.site_name || detail.department_name) && (
                  <div className="grid gap-0.5 py-2.5 sm:grid-cols-[10rem_1fr] sm:gap-3">
                    <dt className="text-xs font-medium text-muted-foreground">
                      {t('pm.detail.siteDept')}
                    </dt>
                    <dd className="text-foreground">
                      {[detail.site_name, detail.department_name].filter(Boolean).join(' › ')}
                    </dd>
                  </div>
                )}

                <div className="grid gap-0.5 py-2.5 sm:grid-cols-[10rem_1fr] sm:gap-3">
                  <dt className="text-xs font-medium text-muted-foreground">
                    {t('pm.detail.template')}
                  </dt>
                  <dd className="text-foreground">
                    {detail.job_template_code && (
                      <span className="mr-1.5 font-mono text-xs text-muted-foreground tabular-nums">
                        {detail.job_template_code}
                      </span>
                    )}
                    {detail.job_template_name || detail.job_template_id}
                  </dd>
                </div>

                <div className="grid gap-0.5 py-2.5 sm:grid-cols-[10rem_1fr] sm:gap-3">
                  <dt className="text-xs font-medium text-muted-foreground">
                    {t('pm.detail.interval')}
                  </dt>
                  <dd className="text-foreground">{formatInterval(detail, locale)}</dd>
                </div>

                {detail.trigger_type !== 'METER' ? (
                  <>
                    <div className="grid gap-0.5 py-2.5 sm:grid-cols-[10rem_1fr] sm:gap-3">
                      <dt className="text-xs font-medium text-muted-foreground">
                        {t('pm.detail.anchorDate')}
                      </dt>
                      <dd className="font-mono text-xs text-foreground tabular-nums">
                        {detail.anchor_date ? formatDate(detail.anchor_date) : '—'}
                      </dd>
                    </div>
                    <div className="grid gap-0.5 py-2.5 sm:grid-cols-[10rem_1fr] sm:gap-3">
                      <dt className="text-xs font-medium text-muted-foreground">
                        {t('pm.detail.nextDueDate')}
                      </dt>
                      <dd>
                        <DueStatusBadge schedule={detail} formatDate={formatDate} t={t} />
                      </dd>
                    </div>
                    <div className="grid gap-0.5 py-2.5 sm:grid-cols-[10rem_1fr] sm:gap-3">
                      <dt className="text-xs font-medium text-muted-foreground">
                        {t('pm.detail.leadDays')}
                      </dt>
                      <dd className="text-foreground">
                        {t('pm.detail.leadDaysValue', { days: detail.lead_days })}
                      </dd>
                    </div>
                  </>
                ) : (
                  <>
                    <div className="grid gap-0.5 py-2.5 sm:grid-cols-[10rem_1fr] sm:gap-3">
                      <dt className="text-xs font-medium text-muted-foreground">
                        {t('pm.detail.meter')}
                      </dt>
                      <dd className="text-foreground">
                        {detail.meter_name} ({detail.meter_unit})
                      </dd>
                    </div>
                    <div className="grid gap-0.5 py-2.5 sm:grid-cols-[10rem_1fr] sm:gap-3">
                      <dt className="text-xs font-medium text-muted-foreground">
                        {t('pm.detail.meterProgress')}
                      </dt>
                      <dd>
                        <MeterProgressBar schedule={detail} locale={locale} t={t} />
                      </dd>
                    </div>
                    <div className="grid gap-0.5 py-2.5 sm:grid-cols-[10rem_1fr] sm:gap-3">
                      <dt className="text-xs font-medium text-muted-foreground">
                        {t('pm.detail.meterLead')}
                      </dt>
                      <dd className="font-mono text-xs text-foreground tabular-nums">
                        {formatMeterValue(detail.meter_lead || '0', locale)} {detail.meter_unit}
                      </dd>
                    </div>
                  </>
                )}

                <div className="grid gap-0.5 py-2.5 sm:grid-cols-[10rem_1fr] sm:gap-3">
                  <dt className="text-xs font-medium text-muted-foreground">
                    {t('pm.detail.assignee')}
                  </dt>
                  <dd className="text-foreground">
                    {detail.assigned_employee_name || t('pm.detail.unassigned')}
                  </dd>
                </div>

                <div className="grid gap-0.5 py-2.5 sm:grid-cols-[10rem_1fr] sm:gap-3">
                  <dt className="text-xs font-medium text-muted-foreground">
                    {t('pm.detail.vendor')}
                  </dt>
                  <dd className="text-foreground">
                    {detail.vendor_name || t('pm.detail.unassigned')}
                  </dd>
                </div>

                <div className="grid gap-0.5 py-2.5 sm:grid-cols-[10rem_1fr] sm:gap-3">
                  <dt className="text-xs font-medium text-muted-foreground">
                    {t('pm.detail.description')}
                  </dt>
                  <dd className="whitespace-pre-line text-foreground">
                    {detail.description || t('pm.detail.noDescription')}
                  </dd>
                </div>
              </dl>
            </>
          ) : null}
        </div>

        <DialogFooter className="border-t border-border px-6 py-4">
          {canManagePM && detail && (
            <>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={toggling}
                onClick={() => void handleToggleActive()}
                className="min-h-11 sm:min-h-9"
              >
                <Power className="size-4" aria-hidden="true" />
                {toggling
                  ? t('pm.action.processing')
                  : detail.is_active
                    ? t('pm.action.deactivate')
                    : t('pm.action.activate')}
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={toggling}
                onClick={() => onEdit(detail)}
                className="min-h-11 sm:min-h-9"
              >
                <Pencil className="size-4" aria-hidden="true" />
                {t('pm.action.edit')}
              </Button>
            </>
          )}
          <Button
            type="button"
            size="sm"
            variant={canManagePM ? 'secondary' : 'default'}
            onClick={onClose}
            className="min-h-11 sm:min-h-9"
          >
            {t('common.close')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function eventChipStyle(event: MaintenanceScheduleCalendarEvent): string {
  if (event.is_overdue) {
    return 'border-[var(--status-danger-border)] bg-[var(--status-danger-bg)] text-[var(--status-danger-fg)] hover:brightness-95'
  }
  if (event.is_due_soon) {
    return 'border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] text-[var(--status-warning-fg)] hover:brightness-95'
  }
  return 'border-[var(--accent-border)] bg-[var(--accent)] text-[var(--primary)] hover:brightness-95'
}

function CalendarTab({
  token,
  revision,
  onSelectSchedule,
}: {
  token: string
  revision: number
  onSelectSchedule: (scheduleId: string) => void
}) {
  const { locale, t, formatDate } = useT()
  const isMobile = useIsMobile()

  const [today] = useState(() => new Date())
  const todayIso = useMemo(() => toIsoDate(today), [today])

  const [view, setView] = useState(() => ({
    year: today.getFullYear(),
    month: today.getMonth(),
  }))

  const range = useMemo(() => monthRange(view.year, view.month), [view.year, view.month])
  const cells = useMemo(() => buildMonthGrid(view.year, view.month), [view.year, view.month])
  const weekdays = WEEKDAYS_BY_LOCALE[locale]
  const monthHeading = `${MONTHS_BY_LOCALE[locale][view.month]} ${view.year}`

  const loadCalendar = useCallback(
    (signal: AbortSignal) => pmApi.calendar(token, range, signal),
    [token, range],
  )
  const [state, reload] = useLoad(loadCalendar)

  useEffect(() => {
    if (revision > 0) reload()
  }, [revision, reload])

  const eventsByDate = useMemo(() => {
    const map = new Map<string, MaintenanceScheduleCalendarEvent[]>()
    if (state.kind !== 'ok') return map
    for (const ev of state.data.items) {
      const key = ev.date.slice(0, 10)
      const list = map.get(key)
      if (list) list.push(ev)
      else map.set(key, [ev])
    }
    return map
  }, [state])

  const sortedAgendaDates = useMemo(() => {
    return Array.from(eventsByDate.keys()).sort()
  }, [eventsByDate])

  const goPrevMonth = () => {
    setView((prev) =>
      prev.month === 0
        ? { year: prev.year - 1, month: 11 }
        : { year: prev.year, month: prev.month - 1 },
    )
  }

  const goNextMonth = () => {
    setView((prev) =>
      prev.month === 11
        ? { year: prev.year + 1, month: 0 }
        : { year: prev.year, month: prev.month + 1 },
    )
  }

  const goToday = () => {
    setView({ year: today.getFullYear(), month: today.getMonth() })
  }

  return (
    <div className="space-y-4">
      {/* Calendar controls */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-card px-4 py-3">
        <div className="flex items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="icon"
            onClick={goPrevMonth}
            aria-label={t('pm.calendar.prevMonth')}
            className="size-11 sm:size-9"
          >
            <ChevronLeft className="size-4" aria-hidden="true" />
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={goToday}
            className="min-h-11 sm:min-h-9"
          >
            {t('pm.calendar.today')}
          </Button>
          <Button
            type="button"
            variant="outline"
            size="icon"
            onClick={goNextMonth}
            aria-label={t('pm.calendar.nextMonth')}
            className="size-11 sm:size-9"
          >
            <ChevronRight className="size-4" aria-hidden="true" />
          </Button>
          <h2 className="ml-2 text-base font-semibold text-foreground">{monthHeading}</h2>
        </div>

        <div className="flex flex-wrap items-center gap-2 text-xs">
          <Badge variant="danger" dot>
            {t('pm.calendar.legendOverdue')}
          </Badge>
          <Badge variant="warning" dot>
            {t('pm.calendar.legendDueSoon')}
          </Badge>
          <Badge variant="accent" dot>
            {t('pm.calendar.legendNormal')}
          </Badge>
        </div>
      </div>

      {state.kind === 'loading' ? (
        <div className="space-y-2" role="status" aria-label={t('pm.calendar.loading')}>
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-64 w-full" />
        </div>
      ) : state.kind === 'error' ? (
        <LoadStatus state={state} onRetry={reload} />
      ) : isMobile ? (
        /* Mobile chronological agenda list */
        sortedAgendaDates.length === 0 ? (
          <div className="rounded-lg border border-border bg-card px-4 py-10 text-center text-sm text-muted-foreground">
            {t('pm.calendar.empty')}
          </div>
        ) : (
          <div className="space-y-3" data-testid="pm-calendar-agenda">
            {sortedAgendaDates.map((iso) => {
              const items = eventsByDate.get(iso) ?? []
              const isToday = iso === todayIso
              return (
                <section
                  key={iso}
                  aria-label={formatDate(iso)}
                  className="overflow-hidden rounded-lg border border-border bg-card"
                >
                  <header
                    className={cn(
                      'flex items-center justify-between border-b border-border px-4 py-2.5 text-xs font-semibold',
                      isToday
                        ? 'bg-[var(--accent)] text-[var(--primary)]'
                        : 'bg-muted/40 text-foreground',
                    )}
                  >
                    <span>{formatDate(iso)}</span>
                    <span className="font-mono tabular-nums">{items.length}</span>
                  </header>
                  <ul className="divide-y divide-border">
                    {items.map((ev) => (
                      <li key={`${ev.schedule_id}-${ev.date}`}>
                        <button
                          type="button"
                          onClick={() => onSelectSchedule(ev.schedule_id)}
                          className="flex min-h-11 w-full cursor-pointer items-center justify-between gap-3 px-4 py-3 text-left transition-colors hover:bg-muted/40 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                        >
                          <div className="min-w-0 space-y-0.5">
                            <div className="flex flex-wrap items-center gap-1.5">
                              <span className="font-mono text-xs font-semibold text-foreground tabular-nums">
                                {ev.schedule_code}
                              </span>
                              {ev.is_projected && (
                                <Badge variant="neutral">{t('pm.calendar.projected')}</Badge>
                              )}
                            </div>
                            <p className="truncate text-sm font-medium text-foreground">
                              {ev.schedule_name}
                            </p>
                            <p className="truncate text-xs text-muted-foreground">
                              {ev.target_type === 'ASSET'
                                ? `${ev.asset_code ?? ''} · ${ev.asset_name ?? ''}`
                                : ev.category_name}
                            </p>
                          </div>
                          <Badge
                            variant={
                              ev.is_overdue ? 'danger' : ev.is_due_soon ? 'warning' : 'accent'
                            }
                            dot
                          >
                            {ev.is_overdue
                              ? t('pm.due.overdue')
                              : ev.is_due_soon
                                ? t('pm.due.dueSoon')
                                : formatTriggerType(ev.trigger_type, locale)}
                          </Badge>
                        </button>
                      </li>
                    ))}
                  </ul>
                </section>
              )
            })}
          </div>
        )
      ) : (
        /* Desktop 7-column monthly grid */
        <div
          className="overflow-hidden rounded-lg border border-border bg-card"
          data-testid="pm-calendar-grid"
        >
          <div className="grid grid-cols-7 border-b border-border bg-muted/40">
            {weekdays.map((dow) => (
              <div
                key={dow}
                className="border-r border-border px-2 py-2 text-center text-xs font-semibold text-muted-foreground last:border-r-0"
              >
                {dow}
              </div>
            ))}
          </div>
          <div className="grid grid-cols-7">
            {cells.map((cell) => {
              const items = eventsByDate.get(cell.iso) ?? []
              const visible = items.slice(0, 3)
              const overflowCount = items.length - visible.length
              const isToday = cell.iso === todayIso

              return (
                <div
                  key={cell.iso}
                  className={cn(
                    'min-h-[112px] border-r border-b border-border p-1.5 [&:nth-child(7n)]:border-r-0',
                    cell.outside && 'bg-muted/25 text-muted-foreground',
                    isToday && 'bg-[var(--accent)]/40',
                  )}
                >
                  <div className="mb-1 flex items-center justify-between">
                    <span
                      className={cn(
                        'inline-flex size-6 items-center justify-center rounded-full font-mono text-xs tabular-nums',
                        isToday
                          ? 'bg-primary font-semibold text-primary-foreground'
                          : cell.outside
                            ? 'text-muted-foreground/70'
                            : 'font-medium text-foreground',
                      )}
                    >
                      {cell.day}
                    </span>
                  </div>

                  <div className="space-y-1">
                    {visible.map((ev) => (
                      <button
                        key={`${ev.schedule_id}-${ev.date}`}
                        type="button"
                        onClick={() => onSelectSchedule(ev.schedule_id)}
                        title={`${ev.schedule_code} · ${ev.schedule_name}`}
                        className={cn(
                          'block w-full cursor-pointer truncate rounded-sm border px-1.5 py-0.5 text-left text-[11px] font-medium transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
                          eventChipStyle(ev),
                        )}
                      >
                        <span className="font-mono font-semibold tabular-nums">
                          {ev.schedule_code}
                        </span>{' '}
                        {ev.schedule_name}
                      </button>
                    ))}

                    {overflowCount > 0 && (
                      <Popover>
                        <PopoverTrigger asChild>
                          <button
                            type="button"
                            className="w-full cursor-pointer rounded-sm px-1.5 py-0.5 text-left text-[11px] font-semibold text-primary hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                          >
                            {t('pm.calendar.moreEvents', { count: overflowCount })}
                          </button>
                        </PopoverTrigger>
                        <PopoverContent align="start" className="w-72 space-y-2 p-3">
                          <p className="text-xs font-semibold text-foreground">
                            {t('pm.calendar.dayEventsTitle', { date: formatDate(cell.iso) })}
                          </p>
                          <div className="space-y-1.5">
                            {items.map((ev) => (
                              <button
                                key={`${ev.schedule_id}-${ev.date}-pop`}
                                type="button"
                                onClick={() => onSelectSchedule(ev.schedule_id)}
                                className={cn(
                                  'block w-full cursor-pointer truncate rounded-sm border px-2 py-1 text-left text-xs font-medium transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
                                  eventChipStyle(ev),
                                )}
                              >
                                <span className="font-mono font-semibold tabular-nums">
                                  {ev.schedule_code}
                                </span>{' '}
                                {ev.schedule_name}
                              </button>
                            ))}
                          </div>
                        </PopoverContent>
                      </Popover>
                    )}
                  </div>
                </div>
              )
            })}
          </div>
        </div>
      )}
    </div>
  )
}

export function MaintenanceSchedulesPage({ token }: { token: string }) {
  const { locale, t, formatDate } = useT()
  const { toast } = useToast()
  const isMobile = useIsMobile()
  const perms = usePermissions()
  const canManagePM = perms.status === 'ready' && perms.held.has('pm.manage')

  const [activeTab, setActiveTab] = useState<'list' | 'calendar'>('list')
  const [searchInput, setSearchInput] = useState('')
  const [debouncedQuery, setDebouncedQuery] = useState('')
  const [triggerFilter, setTriggerFilter] = useState<PMTriggerType | ''>('')
  const [statusFilter, setStatusFilter] = useState<'all' | 'active' | 'inactive'>('all')
  const [offset, setOffset] = useState(0)
  const [revision, setRevision] = useState(0)

  const [formOpen, setFormOpen] = useState(false)
  const [editingSchedule, setEditingSchedule] = useState<MaintenanceSchedule | null>(null)
  const [detailTarget, setDetailTarget] = useState<{
    id: string
    initial?: MaintenanceSchedule | null
  } | null>(null)
  const [togglingId, setTogglingId] = useState<string | null>(null)
  const [generating, setGenerating] = useState(false)

  const prevSearchRef = useRef('')
  useEffect(() => {
    const timer = window.setTimeout(() => {
      const trimmed = searchInput.trim()
      if (prevSearchRef.current !== trimmed) {
        prevSearchRef.current = trimmed
        setOffset(0)
      }
      setDebouncedQuery(trimmed)
    }, 250)
    return () => window.clearTimeout(timer)
  }, [searchInput])

  const activeOnlyParam =
    statusFilter === 'active' ? true : statusFilter === 'inactive' ? false : undefined

  const loadList = useCallback(
    (signal: AbortSignal) =>
      pmApi.list(
        token,
        {
          q: debouncedQuery || undefined,
          trigger_type: triggerFilter || undefined,
          active_only: activeOnlyParam,
          limit: PAGE_SIZE,
          offset,
        },
        signal,
      ),
    [token, debouncedQuery, triggerFilter, activeOnlyParam, offset],
  )

  const [state, reload] = useLoad(loadList)

  const summary: MaintenanceScheduleSummary =
    state.kind === 'ok'
      ? state.data.summary
      : { total_active: 0, due_within_7_days: 0, overdue: 0, meter_based: 0 }

  const items = state.kind === 'ok' ? state.data.items : []
  const total = state.kind === 'ok' ? state.data.total : 0
  const hasFilters = Boolean(searchInput.trim() || triggerFilter || statusFilter !== 'all')

  const resetFilters = () => {
    setSearchInput('')
    setDebouncedQuery('')
    setTriggerFilter('')
    setStatusFilter('all')
    setOffset(0)
  }

  const refreshAll = useCallback(() => {
    reload()
    setRevision((n) => n + 1)
  }, [reload])

  const handleRunGenerator = useCallback(async () => {
    if (generating) return
    setGenerating(true)
    try {
      const res = await pmApi.generate(token)
      toast({
        title: t('pm.toast.generateSuccessTitle'),
        description:
          res.generated_count > 0
            ? t('pm.toast.generateSuccessDesc', {
                generated: res.generated_count,
                skipped: res.skipped_count,
                checked: res.checked_count,
              })
            : t('pm.toast.generateNoneDesc', { checked: res.checked_count }),
        variant: 'success',
      })
      refreshAll()
    } catch (err) {
      toast({
        title: t('pm.toast.generateFailTitle'),
        description: pmErrorMessage(err, locale),
        variant: 'danger',
      })
    } finally {
      setGenerating(false)
    }
  }, [generating, locale, refreshAll, t, toast, token])

  const handleRowToggleActive = useCallback(
    async (schedule: MaintenanceSchedule) => {
      if (togglingId) return
      setTogglingId(schedule.id)
      try {
        const updated = await pmApi.setActive(
          token,
          schedule.id,
          schedule.version,
          !schedule.is_active,
        )
        toast({
          title: updated.is_active
            ? t('pm.toast.activatedTitle')
            : t('pm.toast.deactivatedTitle'),
          description: updated.is_active
            ? t('pm.toast.activatedDesc', { code: updated.code })
            : t('pm.toast.deactivatedDesc', { code: updated.code }),
          variant: 'success',
        })
        refreshAll()
      } catch (err) {
        toast({
          title: t('pm.toast.statusFailTitle'),
          description: pmErrorMessage(err, locale),
          variant: 'danger',
        })
      } finally {
        setTogglingId(null)
      }
    },
    [togglingId, token, toast, t, locale, refreshAll],
  )

  const columns: Column<MaintenanceSchedule>[] = useMemo(
    () => [
      {
        id: 'code',
        header: t('pm.col.code'),
        cell: (row) => (
          <span className="inline-flex rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold text-foreground tabular-nums">
            {row.code}
          </span>
        ),
      },
      {
        id: 'target',
        header: t('pm.col.target'),
        cell: (row) =>
          row.target_type === 'ASSET' ? (
            <div className="min-w-0 space-y-0.5">
              <p className="truncate font-medium text-foreground">
                <span className="font-mono text-xs font-semibold tabular-nums">
                  {row.asset_code}
                </span>{' '}
                · {row.asset_name}
              </p>
              <p className="truncate text-xs text-muted-foreground">
                {[row.site_name, row.department_name].filter(Boolean).join(' › ')}
              </p>
            </div>
          ) : (
            <div className="space-y-1">
              <Badge variant="accent">{formatTargetType('CATEGORY', locale)}</Badge>
              <p className="text-sm font-medium text-foreground">{row.category_name}</p>
            </div>
          ),
      },
      {
        id: 'trigger',
        header: t('pm.col.trigger'),
        cell: (row) =>
          row.trigger_type === 'METER' ? (
            <div className="space-y-1">
              <p className="text-xs font-medium text-foreground">
                <strong>{formatTriggerType('METER', locale)}</strong> ·{' '}
                <span className="font-mono tabular-nums">{formatInterval(row, locale)}</span>
              </p>
              <MeterProgressBar schedule={row} locale={locale} t={t} />
            </div>
          ) : (
            <div className="space-y-0.5">
              <p className="text-xs font-semibold text-foreground">
                {formatTriggerType(row.trigger_type, locale)}
              </p>
              <p className="text-xs text-muted-foreground">
                <span className="font-mono tabular-nums">{formatInterval(row, locale)}</span> ·{' '}
                {row.trigger_type === 'TIME_FIXED'
                  ? t('pm.trigger.fixedHint')
                  : t('pm.trigger.floatingHint')}
              </p>
            </div>
          ),
      },
      {
        id: 'template',
        header: t('pm.col.template'),
        cell: (row) => (
          <div className="min-w-0 space-y-0.5">
            <p className="truncate text-sm text-foreground">{row.job_template_name}</p>
            {row.job_template_code && (
              <p className="font-mono text-xs text-muted-foreground tabular-nums">
                {row.job_template_code}
              </p>
            )}
          </div>
        ),
      },
      {
        id: 'due',
        header: t('pm.col.due'),
        cell: (row) => <DueStatusBadge schedule={row} formatDate={formatDate} t={t} />,
      },
      {
        id: 'status',
        header: t('pm.col.status'),
        cell: (row) => (
          <Badge variant={row.is_active ? 'success' : 'neutral'} dot>
            {row.is_active ? t('pm.status.active') : t('pm.status.inactive')}
          </Badge>
        ),
      },
      {
        id: 'action',
        header: t('pm.col.action'),
        align: 'right',
        cell: (row) => (
          <div className="flex items-center justify-end gap-1">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => setDetailTarget({ id: row.id, initial: row })}
              aria-label={`${t('pm.action.detail')} ${row.code}`}
            >
              <Eye className="size-3.5" aria-hidden="true" />
              {t('pm.action.detail')}
            </Button>
            {canManagePM && (
              <>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    setEditingSchedule(row)
                    setFormOpen(true)
                  }}
                  aria-label={`${t('pm.action.edit')} ${row.code}`}
                >
                  <Pencil className="size-3.5" aria-hidden="true" />
                  {t('pm.action.edit')}
                </Button>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  disabled={togglingId === row.id}
                  onClick={() => void handleRowToggleActive(row)}
                  aria-label={`${row.is_active ? t('pm.action.deactivate') : t('pm.action.activate')} ${row.code}`}
                >
                  <Power className="size-3.5" aria-hidden="true" />
                  {row.is_active ? t('pm.action.deactivate') : t('pm.action.activate')}
                </Button>
              </>
            )}
          </div>
        ),
      },
    ],
    [t, locale, formatDate, canManagePM, togglingId, handleRowToggleActive],
  )

  const warnTinted = summary.due_within_7_days > 0
  const dangerTinted = summary.overdue > 0

  return (
    <div className="space-y-5">
      {/* Page Header */}
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-1">
          <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">
            {t('pm.page.title')}
          </h1>
          <p className="text-sm text-muted-foreground">{t('pm.page.subtitle')}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={refreshAll}
            className="min-h-11 sm:min-h-9"
          >
            <RefreshCw className="size-4" aria-hidden="true" />
            {t('pm.page.refresh')}
          </Button>
          {canManagePM && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={generating}
              onClick={() => void handleRunGenerator()}
              className="min-h-11 sm:min-h-9"
            >
              <Play className="size-4" aria-hidden="true" />
              {generating ? t('pm.page.generating') : t('pm.page.generateCta')}
            </Button>
          )}
          {canManagePM && (
            <Button
              type="button"
              size="sm"
              onClick={() => {
                setEditingSchedule(null)
                setFormOpen(true)
              }}
              className="min-h-11 sm:min-h-9"
            >
              <Plus className="size-4" aria-hidden="true" />
              {t('pm.page.createCta')}
            </Button>
          )}
        </div>
      </div>

      {/* 4 KPI Summary Cards */}
      <section
        aria-label={t('pm.kpi.groupAria')}
        className="grid grid-cols-2 gap-3 lg:grid-cols-4"
      >
        <div className="rounded-lg border border-border bg-card p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-medium text-muted-foreground">
              {t('pm.kpi.totalActive')}
            </span>
            <CalendarClock className="size-4 text-primary" aria-hidden="true" />
          </div>
          <p
            className="mt-2 font-mono text-2xl font-bold text-foreground tabular-nums"
            data-testid="kpi-total-active"
          >
            {summary.total_active}
          </p>
        </div>

        <div
          className={cn(
            'rounded-lg border p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]',
            warnTinted
              ? 'border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] text-[var(--status-warning-fg)]'
              : 'border-border bg-card text-foreground',
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className={cn(
                'text-xs font-medium',
                warnTinted ? 'text-[var(--status-warning-fg)]' : 'text-muted-foreground',
              )}
            >
              {t('pm.kpi.dueSoon')}
            </span>
            <Clock
              className={cn(
                'size-4',
                warnTinted ? 'text-[var(--status-warning-fg)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p
            className="mt-2 font-mono text-2xl font-bold tabular-nums"
            data-testid="kpi-due-soon"
          >
            {summary.due_within_7_days}
          </p>
        </div>

        <div className="rounded-lg border border-border bg-card p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-medium text-muted-foreground">
              {t('pm.kpi.meterBased')}
            </span>
            <Gauge className="size-4 text-primary" aria-hidden="true" />
          </div>
          <p
            className="mt-2 font-mono text-2xl font-bold text-foreground tabular-nums"
            data-testid="kpi-meter-based"
          >
            {summary.meter_based}
          </p>
        </div>

        <div
          className={cn(
            'rounded-lg border p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]',
            dangerTinted
              ? 'border-[var(--status-danger-border)] bg-[var(--status-danger-bg)] text-[var(--status-danger-fg)]'
              : 'border-border bg-card text-foreground',
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className={cn(
                'text-xs font-medium',
                dangerTinted ? 'text-[var(--status-danger-fg)]' : 'text-muted-foreground',
              )}
            >
              {t('pm.kpi.overdue')}
            </span>
            <AlertTriangle
              className={cn(
                'size-4',
                dangerTinted ? 'text-[var(--status-danger-fg)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p
            className="mt-2 font-mono text-2xl font-bold tabular-nums"
            data-testid="kpi-overdue"
          >
            {summary.overdue}
          </p>
        </div>
      </section>

      {/* Tabs: List & Calendar */}
      <Tabs
        value={activeTab}
        onValueChange={(v) => setActiveTab(v as 'list' | 'calendar')}
      >
        <TabList aria-label={t('pm.tabs.aria')}>
          <TabButton value="list" badge={total}>
            <List className="size-4" aria-hidden="true" />
            {t('pm.tabs.list')}
          </TabButton>
          <TabButton value="calendar">
            <CalendarIcon className="size-4" aria-hidden="true" />
            {t('pm.tabs.calendar')}
          </TabButton>
        </TabList>

        <TabPanel value="list" className="space-y-4">
          {/* Toolbar */}
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex flex-1 flex-wrap items-center gap-2">
              <div className="relative min-w-[220px] flex-1 sm:max-w-xs">
                <Search
                  className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
                  aria-hidden="true"
                />
                <Input
                  type="search"
                  value={searchInput}
                  onChange={(e) => setSearchInput(e.target.value)}
                  placeholder={t('pm.filter.searchPlaceholder')}
                  aria-label={t('pm.filter.searchAria')}
                  className="min-h-11 pl-9 text-base sm:min-h-9 sm:text-sm"
                />
              </div>

              <Select
                value={triggerFilter || '__all__'}
                onValueChange={(v) => {
                  setTriggerFilter(v === '__all__' ? '' : (v as PMTriggerType))
                  setOffset(0)
                }}
              >
                <SelectTrigger
                  aria-label={t('pm.filter.triggerLabel')}
                  className="min-h-11 w-[170px] sm:min-h-9"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="__all__">{t('pm.filter.triggerAll')}</SelectItem>
                  {PM_TRIGGER_TYPES.map((tr) => (
                    <SelectItem key={tr} value={tr}>
                      {formatTriggerType(tr, locale)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>

              <Select
                value={statusFilter}
                onValueChange={(v) => {
                  setStatusFilter(v as 'all' | 'active' | 'inactive')
                  setOffset(0)
                }}
              >
                <SelectTrigger
                  aria-label={t('pm.filter.statusLabel')}
                  className="min-h-11 w-[145px] sm:min-h-9"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="active">{t('pm.filter.statusActive')}</SelectItem>
                  <SelectItem value="inactive">{t('pm.filter.statusInactive')}</SelectItem>
                  <SelectItem value="all">{t('pm.filter.statusAll')}</SelectItem>
                </SelectContent>
              </Select>

              {hasFilters && (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={resetFilters}
                  className="min-h-11 sm:min-h-9"
                >
                  <X className="size-4" aria-hidden="true" />
                  {t('pm.filter.reset')}
                </Button>
              )}
            </div>

            <span className="text-xs text-muted-foreground">
              {t('pm.page.count', { count: total })}
            </span>
          </div>

          {state.kind === 'loading' ? (
            <div className="space-y-2" role="status" aria-label={t('pm.page.loading')}>
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-16 w-full" />
              <Skeleton className="h-16 w-full" />
            </div>
          ) : state.kind === 'error' ? (
            <LoadStatus state={state} onRetry={reload} />
          ) : isMobile ? (
            /* Mobile Cards */
            items.length === 0 ? (
              <div className="rounded-lg border border-border bg-card px-4 py-10 text-center text-sm text-muted-foreground">
                {hasFilters ? t('pm.page.emptyFiltered') : t('pm.page.empty')}
              </div>
            ) : (
              <div className="space-y-3" data-testid="pm-mobile-list">
                {items.map((row) => (
                  <article
                    key={row.id}
                    className="space-y-3 rounded-lg border border-border bg-card p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold text-foreground tabular-nums">
                        {row.code}
                      </span>
                      <div className="flex items-center gap-1.5">
                        <DueStatusBadge schedule={row} formatDate={formatDate} t={t} />
                        <Badge variant={row.is_active ? 'success' : 'neutral'} dot>
                          {row.is_active ? t('pm.status.active') : t('pm.status.inactive')}
                        </Badge>
                      </div>
                    </div>

                    <div className="space-y-1">
                      <p className="text-sm font-semibold text-foreground">{row.name}</p>
                      <p className="text-xs text-muted-foreground">
                        {row.target_type === 'ASSET'
                          ? `${row.asset_code ?? ''} · ${row.asset_name ?? ''}`
                          : `${formatTargetType('CATEGORY', locale)}: ${row.category_name ?? ''}`}
                      </p>
                    </div>

                    <div className="space-y-1.5 rounded-md bg-muted/30 p-2.5">
                      <p className="text-xs font-medium text-foreground">
                        {formatTriggerType(row.trigger_type, locale)} ·{' '}
                        <span className="font-mono tabular-nums">
                          {formatInterval(row, locale)}
                        </span>
                      </p>
                      {row.trigger_type === 'METER' && (
                        <MeterProgressBar schedule={row} locale={locale} t={t} />
                      )}
                      <p className="text-xs text-muted-foreground">
                        {row.job_template_code ? `${row.job_template_code} · ` : ''}
                        {row.job_template_name}
                      </p>
                    </div>

                    <div className="flex flex-wrap items-center gap-2 pt-1">
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className="min-h-11 flex-1"
                        onClick={() => setDetailTarget({ id: row.id, initial: row })}
                      >
                        <Eye className="size-4" aria-hidden="true" />
                        {t('pm.action.detail')}
                      </Button>
                      {canManagePM && (
                        <>
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            className="min-h-11 flex-1"
                            onClick={() => {
                              setEditingSchedule(row)
                              setFormOpen(true)
                            }}
                          >
                            <Pencil className="size-4" aria-hidden="true" />
                            {t('pm.action.edit')}
                          </Button>
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            className="min-h-11 flex-1"
                            disabled={togglingId === row.id}
                            onClick={() => void handleRowToggleActive(row)}
                          >
                            <Power className="size-4" aria-hidden="true" />
                            {row.is_active ? t('pm.action.deactivate') : t('pm.action.activate')}
                          </Button>
                        </>
                      )}
                    </div>
                  </article>
                ))}
              </div>
            )
          ) : items.length === 0 ? (
            <div className="rounded-lg border border-border bg-card px-4 py-10 text-center text-sm text-muted-foreground">
              {hasFilters ? t('pm.page.emptyFiltered') : t('pm.page.empty')}
            </div>
          ) : (
            /* Desktop DataTable */
            <DataTable
              caption={t('pm.page.tableCaption')}
              rows={items}
              rowKey={(r) => r.id}
              columns={columns}
            />
          )}

          {total > PAGE_SIZE && (
            <Pager
              offset={offset}
              pageSize={PAGE_SIZE}
              total={total}
              onChange={setOffset}
            />
          )}
        </TabPanel>

        <TabPanel value="calendar">
          <CalendarTab
            token={token}
            revision={revision}
            onSelectSchedule={(scheduleId) => setDetailTarget({ id: scheduleId })}
          />
        </TabPanel>
      </Tabs>

      {/* Form Modal */}
      <MaintenanceScheduleFormModal
        open={formOpen}
        onOpenChange={(next) => {
          setFormOpen(next)
          if (!next) setEditingSchedule(null)
        }}
        token={token}
        editing={editingSchedule}
        onSaved={() => refreshAll()}
        onConflictReloaded={() => refreshAll()}
      />

      {/* Detail Modal */}
      {detailTarget && (
        <MaintenanceScheduleDetailModal
          key={detailTarget.id}
          scheduleId={detailTarget.id}
          initialSchedule={detailTarget.initial}
          token={token}
          canManagePM={canManagePM}
          onClose={() => setDetailTarget(null)}
          onEdit={(schedule) => {
            setDetailTarget(null)
            setEditingSchedule(schedule)
            setFormOpen(true)
          }}
          onChanged={() => refreshAll()}
        />
      )}
    </div>
  )
}
