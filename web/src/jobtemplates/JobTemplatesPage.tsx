import { useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import {
  ClipboardList,
  Pencil,
  Plus,
  Power,
  RefreshCw,
  Search,
  Wrench,
  X,
} from 'lucide-react'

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
import { useT } from '@/i18n'
import { ApiError } from '@/org/api'
import { BottomSheet } from '@/shell/BottomSheet'
import { useIsMobile } from '@/shell/hooks'
import { usePermissions } from '@/shell/permState'
import { RouterContext } from '@/shell/routerContext'
import {
  formatWOPriority,
  formatWOType,
  WORK_ORDER_TYPES,
  woPriorityBadgeVariant,
  type WorkOrderType,
} from '@/workorders/api'

import {
  jobTemplateApi,
  jobTemplateErrorMessage,
  type JobTemplateDetail,
  type JobTemplateSummary,
} from './api'
import { JobTemplateFormModal } from './JobTemplateFormModal'

const PAGE_SIZE = 25

function formatCurrency(
  value: string | null | undefined,
  formatNumber: (v: number, opts?: Intl.NumberFormatOptions) => string,
): string {
  if (value === null || value === undefined || value === '') return '—'
  const num = Number(value)
  if (!Number.isFinite(num)) return value
  return `Rp ${formatNumber(num, { maximumFractionDigits: 0 })}`
}

interface DetailModalProps {
  templateId: string
  initialSummary?: JobTemplateSummary | null
  token: string
  canManagePM: boolean
  canCreateWO: boolean
  onClose: () => void
  onEdit: (detail: JobTemplateDetail) => void
  onChanged: (updated: JobTemplateDetail) => void
  onCreateWorkOrder: (templateId: string) => void
}

function JobTemplateDetailModal({
  templateId,
  initialSummary,
  token,
  canManagePM,
  canCreateWO,
  onClose,
  onEdit,
  onChanged,
  onCreateWorkOrder,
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

  const [detail, setDetail] = useState<JobTemplateDetail | null>(null)
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [toggling, setToggling] = useState(false)

  const actionAbortRef = useRef<AbortController | null>(null)
  useEffect(() => {
    return () => {
      actionAbortRef.current?.abort()
    }
  }, [])

  const handleClose = useCallback(() => {
    if (toggling) return
    onClose()
  }, [toggling, onClose])

  useEffect(() => {
    const ctrl = new AbortController()
    jobTemplateApi
      .get(getToken(), templateId, ctrl.signal)
      .then((fresh) => {
        if (ctrl.signal.aborted) return
        setDetail(fresh)
        setLoadError(null)
      })
      .catch((err: unknown) => {
        if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
        setLoadError(jobTemplateErrorMessage(err, localeRef.current))
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false)
      })
    return () => ctrl.abort()
  }, [getToken, templateId])

  const handleToggleActive = async () => {
    if (!detail || toggling) return
    actionAbortRef.current?.abort()
    const ctrl = new AbortController()
    actionAbortRef.current = ctrl
    const nextActive = !detail.is_active
    setToggling(true)
    try {
      const updated = await jobTemplateApi.setActive(
        getToken(),
        detail.id,
        { version: detail.version, is_active: nextActive },
        ctrl.signal,
      )
      if (ctrl.signal.aborted) return
      setDetail(updated)
      onChanged(updated)
      toast({
        title: updated.is_active
          ? t('jt.toast.activatedTitle')
          : t('jt.toast.deactivatedTitle'),
        description: updated.is_active
          ? t('jt.toast.activatedDesc', { code: updated.code })
          : t('jt.toast.deactivatedDesc', { code: updated.code }),
        variant: 'success',
      })
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      if (err instanceof ApiError && err.status === 409 && err.code === 'version_conflict') {
        try {
          const fresh = await jobTemplateApi.get(getToken(), detail.id, ctrl.signal)
          if (ctrl.signal.aborted) return
          setDetail(fresh)
          onChanged(fresh)
          toast({
            title: t('jt.form.conflictTitle'),
            description: jobTemplateErrorMessage(err, localeRef.current),
            variant: 'warning',
          })
        } catch (reloadErr) {
          if (
            ctrl.signal.aborted ||
            (reloadErr instanceof DOMException && reloadErr.name === 'AbortError')
          ) {
            return
          }
          toast({
            title: t('jt.toast.statusFailTitle'),
            description: jobTemplateErrorMessage(reloadErr, localeRef.current),
            variant: 'danger',
          })
        }
      } else {
        toast({
          title: t('jt.toast.statusFailTitle'),
          description: jobTemplateErrorMessage(err, localeRef.current),
          variant: 'danger',
        })
      }
    } finally {
      if (!ctrl.signal.aborted) setToggling(false)
    }
  }

  const tpl = detail ?? initialSummary
  const canUseForWO = Boolean(detail && detail.is_active && canCreateWO)
  const hasActions = Boolean(detail && (canUseForWO || canManagePM))

  const actionButtons = detail ? (
    <>
      {canManagePM && (
        <>
          <Button
            type="button"
            variant="outline"
            size={isMobile ? 'default' : 'sm'}
            className={isMobile ? 'min-h-11 flex-1' : undefined}
            disabled={toggling}
            onClick={() => void handleToggleActive()}
          >
            <Power className="size-4" aria-hidden="true" />
            {toggling
              ? t('jt.action.processing')
              : detail.is_active
                ? t('jt.action.deactivate')
                : t('jt.action.activate')}
          </Button>
          <Button
            type="button"
            variant="outline"
            size={isMobile ? 'default' : 'sm'}
            className={isMobile ? 'min-h-11 flex-1' : undefined}
            disabled={toggling}
            onClick={() => onEdit(detail)}
          >
            <Pencil className="size-4" aria-hidden="true" />
            {t('jt.action.edit')}
          </Button>
        </>
      )}
      {canUseForWO && (
        <Button
          type="button"
          size={isMobile ? 'default' : 'sm'}
          className={isMobile ? 'min-h-11 flex-1' : undefined}
          disabled={toggling}
          onClick={() => onCreateWorkOrder(detail.id)}
        >
          <Wrench className="size-4" aria-hidden="true" />
          {t('jt.action.createWo')}
        </Button>
      )}
    </>
  ) : null

  const body =
    loading && !detail ? (
      <div className="space-y-3" role="status" aria-label={t('jt.detail.loading')}>
        <Skeleton className="h-6 w-48" />
        <Skeleton className="h-24 w-full" />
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
              {detail.code}
            </span>
            <Badge variant={detail.is_active ? 'success' : 'neutral'} dot>
              {detail.is_active ? t('jt.status.active') : t('jt.status.inactive')}
            </Badge>
            <Badge variant="outline">{formatWOType(detail.wo_type, locale)}</Badge>
            <Badge variant={woPriorityBadgeVariant(detail.default_priority)}>
              {formatWOPriority(detail.default_priority, locale)}
            </Badge>
          </div>
          <h3 className="text-base font-semibold text-foreground">{detail.name}</h3>
        </div>

        {/* Summary metadata */}
        <dl className="divide-y divide-border rounded-lg border border-border bg-muted/20 px-3.5">
          <div className="grid gap-0.5 py-2.5 sm:grid-cols-[9rem_1fr] sm:gap-3">
            <dt className="text-xs font-medium text-muted-foreground">{t('jt.detail.category')}</dt>
            <dd className="text-sm text-foreground">
              {detail.category_name ? (
                <>
                  {detail.category_code && (
                    <span className="mr-1.5 font-mono text-xs text-muted-foreground tabular-nums">
                      {detail.category_code}
                    </span>
                  )}
                  <span className="font-medium">{detail.category_name}</span>
                </>
              ) : (
                <span className="text-muted-foreground">{t('jt.categoryAll')}</span>
              )}
            </dd>
          </div>
          <div className="grid gap-0.5 py-2.5 sm:grid-cols-[9rem_1fr] sm:gap-3">
            <dt className="text-xs font-medium text-muted-foreground">{t('jt.detail.duration')}</dt>
            <dd className="text-sm text-foreground">
              {detail.estimated_duration_minutes != null && detail.estimated_duration_minutes > 0
                ? t('jt.durationMinutes', { minutes: detail.estimated_duration_minutes })
                : '—'}
            </dd>
          </div>
          <div className="grid gap-0.5 py-2.5 sm:grid-cols-[9rem_1fr] sm:gap-3">
            <dt className="text-xs font-medium text-muted-foreground">
              {t('jt.detail.createdBy')}
            </dt>
            <dd className="text-sm text-foreground">
              {detail.created_by_name || detail.created_by || '—'}
            </dd>
          </div>
        </dl>

        <div className="space-y-1">
          <p className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
            {t('jt.detail.description')}
          </p>
          <p className="text-sm whitespace-pre-wrap text-foreground">
            {detail.description?.trim() ? detail.description : t('jt.detail.noDescription')}
          </p>
        </div>

        {/* Detail tabs */}
        <Tabs defaultValue="tasks">
          <TabList aria-label={t('jt.detail.tabsAria')} className="min-h-11 md:min-h-10">
            <TabButton
              value="tasks"
              badge={detail.tasks.length}
              className="min-h-11 self-stretch md:min-h-10"
            >
              {t('jt.detail.tabTasks')}
            </TabButton>
            <TabButton
              value="parts"
              badge={detail.parts.length}
              className="min-h-11 self-stretch md:min-h-10"
            >
              {t('jt.detail.tabParts')}
            </TabButton>
            <TabButton
              value="tools"
              badge={detail.tools.length}
              className="min-h-11 self-stretch md:min-h-10"
            >
              {t('jt.detail.tabTools')}
            </TabButton>
          </TabList>

          <TabPanel value="tasks">
            {detail.tasks.length === 0 ? (
              <p className="py-4 text-sm text-muted-foreground">{t('jt.detail.tasksEmpty')}</p>
            ) : (
              <ol className="divide-y divide-border rounded-lg border border-border bg-card">
                {detail.tasks.map((task) => (
                  <li key={task.id} className="px-3.5 py-2.5">
                    <p className="text-sm font-medium text-foreground">
                      <span className="mr-1.5 font-mono text-xs text-muted-foreground tabular-nums">
                        {task.seq}.
                      </span>
                      {task.title}
                    </p>
                    {task.description && (
                      <p className="mt-0.5 text-xs text-muted-foreground">{task.description}</p>
                    )}
                  </li>
                ))}
              </ol>
            )}
          </TabPanel>

          <TabPanel value="parts">
            {detail.parts.length === 0 ? (
              <p className="py-4 text-sm text-muted-foreground">{t('jt.detail.partsEmpty')}</p>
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
                      {part.notes && (
                        <p className="text-xs text-muted-foreground">{part.notes}</p>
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
          </TabPanel>

          <TabPanel value="tools">
            {detail.tools.length === 0 ? (
              <p className="py-4 text-sm text-muted-foreground">{t('jt.detail.toolsEmpty')}</p>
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
                      {t('jt.detail.toolQty', { qty: tool.planned_qty })}
                    </Badge>
                  </li>
                ))}
              </ul>
            )}
          </TabPanel>
        </Tabs>

        {/* Desktop footer */}
        {!isMobile && (
          <DialogFooter className="flex-wrap items-center gap-2 pt-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={toggling}
              onClick={handleClose}
            >
              {t('common.close')}
            </Button>
            {actionButtons}
          </DialogFooter>
        )}

        {/* Mobile sticky bottom CTA */}
        {isMobile && hasActions && (
          <div className="sticky -bottom-3 z-10 -mx-3 -mb-3 flex flex-wrap gap-2 border-t border-border bg-card px-3 py-3">
            {actionButtons}
          </div>
        )}
      </div>
    ) : null

  const sheetTitle = tpl ? `${tpl.code} · ${t('jt.detail.title')}` : t('jt.detail.title')

  if (isMobile) {
    return (
      <BottomSheet open title={sheetTitle} onClose={handleClose}>
        {body}
      </BottomSheet>
    )
  }

  return (
    <Dialog
      open
      onOpenChange={(next) => {
        if (!next) handleClose()
      }}
    >
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{t('jt.detail.title')}</DialogTitle>
          <DialogDescription>
            {tpl ? `${tpl.code} — ${tpl.name}` : ''}
          </DialogDescription>
        </DialogHeader>
        {body}
      </DialogContent>
    </Dialog>
  )
}

export function JobTemplatesPage({ token }: { token: string }) {
  const { locale, t, l } = useT()
  const isMobile = useIsMobile()
  const perms = usePermissions()
  const router = useContext(RouterContext)

  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const canManagePM = perms.status === 'ready' && perms.held.has('pm.manage')
  const canCreateWO = perms.status === 'ready' && perms.held.has('wo.create')

  const [woTypeFilter, setWoTypeFilter] = useState<WorkOrderType | 'ALL'>('ALL')
  const [activeFilter, setActiveFilter] = useState<'ALL' | 'ACTIVE'>('ALL')
  const [searchInput, setSearchInput] = useState('')
  const [debouncedSearch, setDebouncedSearch] = useState('')
  const [offset, setOffset] = useState(0)

  const [formOpen, setFormOpen] = useState(false)
  const [editingTemplate, setEditingTemplate] = useState<JobTemplateDetail | null>(null)
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [selectedSummary, setSelectedSummary] = useState<JobTemplateSummary | null>(null)
  const [detailRefreshKey, setDetailRefreshKey] = useState(0)
  const pendingDetailRefreshRef = useRef<string | null>(null)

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
      jobTemplateApi.list(
        getToken(),
        {
          search: debouncedSearch,
          wo_type: woTypeFilter === 'ALL' ? '' : woTypeFilter,
          active_only: activeFilter === 'ACTIVE' ? true : undefined,
          limit: PAGE_SIZE,
          offset,
        },
        signal,
      ),
    [getToken, debouncedSearch, woTypeFilter, activeFilter, offset],
  )

  const [state, reload] = useLoad(fetcher)

  const rows = state.kind === 'ok' ? state.data.items : undefined
  const totalCount = state.kind === 'ok' ? state.data.total : 0
  const hasFilters =
    woTypeFilter !== 'ALL' || activeFilter !== 'ALL' || searchInput.trim() !== ''

  const resetFilters = () => {
    setWoTypeFilter('ALL')
    setActiveFilter('ALL')
    setSearchInput('')
    setDebouncedSearch('')
    setOffset(0)
  }

  const openDetail = useCallback((row: JobTemplateSummary) => {
    setSelectedSummary(row)
    setSelectedId(row.id)
  }, [])

  const closeDetail = useCallback(() => {
    setSelectedId(null)
    setSelectedSummary(null)
  }, [])

  const handleOpenCreate = () => {
    setEditingTemplate(null)
    setFormOpen(true)
  }

  const handleCreateWorkOrder = useCallback(
    (templateId: string) => {
      setSelectedId(null)
      setSelectedSummary(null)
      const next = `/wo?templateId=${encodeURIComponent(templateId)}`
      if (router) router.go(next)
      else window.location.assign(next)
    },
    [router],
  )

  const columns: Column<JobTemplateSummary>[] = useMemo(
    () => [
      {
        id: 'code',
        header: t('jt.col.code'),
        cell: (row) => (
          <button
            type="button"
            className="cursor-pointer font-mono text-xs font-semibold text-primary tabular-nums underline-offset-2 hover:underline"
            onClick={() => openDetail(row)}
          >
            {row.code}
          </button>
        ),
      },
      {
        id: 'name',
        header: t('jt.col.name'),
        cell: (row) => (
          <button
            type="button"
            className="max-w-xs cursor-pointer truncate text-left font-medium text-foreground underline-offset-2 hover:text-primary hover:underline"
            onClick={() => openDetail(row)}
          >
            {row.name}
          </button>
        ),
      },
      {
        id: 'category',
        header: t('jt.col.category'),
        cell: (row) => (
          <span className="text-sm text-foreground">
            {row.category_name || (
              <span className="text-muted-foreground">{t('jt.categoryAll')}</span>
            )}
          </span>
        ),
      },
      {
        id: 'woType',
        header: t('jt.col.woType'),
        cell: (row) => <Badge variant="outline">{formatWOType(row.wo_type, locale)}</Badge>,
      },
      {
        id: 'duration',
        header: t('jt.col.duration'),
        align: 'right',
        cell: (row) => (
          <span className="font-mono text-xs text-foreground tabular-nums">
            {row.estimated_duration_minutes != null && row.estimated_duration_minutes > 0
              ? t('jt.durationMinutes', { minutes: row.estimated_duration_minutes })
              : '—'}
          </span>
        ),
      },
      {
        id: 'items',
        header: t('jt.col.items'),
        cell: (row) => (
          <span className="text-xs text-muted-foreground tabular-nums">
            {t('jt.counts.summary', {
              tasks: row.task_count,
              parts: row.part_count,
              tools: row.tool_count,
            })}
          </span>
        ),
      },
      {
        id: 'status',
        header: t('jt.col.status'),
        cell: (row) => (
          <Badge variant={row.is_active ? 'success' : 'neutral'} dot>
            {row.is_active ? t('jt.status.active') : t('jt.status.inactive')}
          </Badge>
        ),
      },
      {
        id: 'action',
        header: t('jt.col.action'),
        align: 'right',
        cell: (row) => (
          <Button type="button" variant="outline" size="sm" onClick={() => openDetail(row)}>
            {t('jt.col.viewDetail')}
          </Button>
        ),
      },
    ],
    [locale, t, openDetail],
  )

  const renderCard = (row: JobTemplateSummary) => (
    <button
      type="button"
      onClick={() => openDetail(row)}
      className="w-full rounded-lg border border-border bg-card p-3.5 text-left shadow-[0_1px_2px_rgba(17,24,39,0.04)] transition-colors hover:bg-muted/40 focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
    >
      <div className="flex items-start justify-between gap-2">
        <span className="font-mono text-xs font-semibold text-primary tabular-nums">
          {row.code}
        </span>
        <Badge variant={row.is_active ? 'success' : 'neutral'} dot>
          {row.is_active ? t('jt.status.active') : t('jt.status.inactive')}
        </Badge>
      </div>
      <span className="mt-1.5 block line-clamp-2 text-sm font-semibold text-foreground">
        {row.name}
      </span>
      <span className="mt-1 block truncate text-xs text-muted-foreground">
        {row.category_name || t('jt.categoryAll')} · {formatWOType(row.wo_type, locale)}
      </span>
      <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2">
        <span className="text-xs text-muted-foreground tabular-nums">
          {t('jt.counts.summary', {
            tasks: row.task_count,
            parts: row.part_count,
            tools: row.tool_count,
          })}
        </span>
        <span className="font-mono text-xs font-medium text-foreground tabular-nums">
          {row.estimated_duration_minutes != null && row.estimated_duration_minutes > 0
            ? t('jt.durationMinutes', { minutes: row.estimated_duration_minutes })
            : '—'}
        </span>
      </div>
    </button>
  )

  const toolbar = (
    <div className="flex flex-col gap-2.5 sm:flex-row sm:flex-wrap sm:items-center">
      <div className="relative min-w-0 flex-1 sm:max-w-xs">
        <Search
          className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
          aria-hidden="true"
        />
        <Input
          type="search"
          aria-label={t('jt.filter.searchAria')}
          placeholder={t('jt.filter.searchPlaceholder')}
          value={searchInput}
          className="min-h-11 pl-9 text-base sm:min-h-9 sm:text-sm"
          onChange={(e) => setSearchInput(e.target.value)}
        />
      </div>

      <div className="grid grid-cols-2 gap-2 sm:flex sm:items-center">
        <Select
          value={woTypeFilter}
          onValueChange={(v) => {
            setWoTypeFilter(v as WorkOrderType | 'ALL')
            setOffset(0)
          }}
        >
          <SelectTrigger
            aria-label={t('jt.filter.woType')}
            className="min-h-11 w-full text-base sm:min-h-9 sm:w-[160px] sm:text-sm"
          >
            <SelectValue placeholder={t('jt.filter.woType')} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="ALL">{t('jt.filter.woTypeAll')}</SelectItem>
            {WORK_ORDER_TYPES.map((wt) => (
              <SelectItem key={wt} value={wt}>
                {formatWOType(wt, locale)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>

        <Select
          value={activeFilter}
          onValueChange={(v) => {
            setActiveFilter(v as 'ALL' | 'ACTIVE')
            setOffset(0)
          }}
        >
          <SelectTrigger
            aria-label={t('jt.filter.status')}
            className="min-h-11 w-full text-base sm:min-h-9 sm:w-[155px] sm:text-sm"
          >
            <SelectValue placeholder={t('jt.filter.status')} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="ALL">{t('jt.filter.statusAll')}</SelectItem>
            <SelectItem value="ACTIVE">{t('jt.filter.statusActive')}</SelectItem>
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
          {t('jt.filter.reset')}
        </Button>
      )}
    </div>
  )

  return (
    <div className="space-y-5">
      {isMobile ? (
        <div className="flex items-center justify-between gap-2">
          <h1 className="sr-only">{t('jt.page.title')}</h1>
          <p className="text-xs font-medium text-muted-foreground tabular-nums">
            {rows ? t('jt.page.count', { count: totalCount }) : ''}
          </p>
          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="icon"
              className="min-h-11 min-w-11"
              aria-label={t('jt.page.refresh')}
              onClick={reload}
            >
              <RefreshCw className="size-4" aria-hidden="true" />
            </Button>
            {canManagePM && (
              <Button type="button" className="min-h-11" onClick={handleOpenCreate}>
                <Plus className="size-4" aria-hidden="true" />
                {t('jt.page.createCta')}
              </Button>
            )}
          </div>
        </div>
      ) : (
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-1">
            <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">
              {t('jt.page.title')}
            </h1>
            <p className="text-sm text-muted-foreground">{t('jt.page.subtitle')}</p>
          </div>
          <div className="flex items-center gap-2">
            <Button type="button" variant="outline" size="sm" onClick={reload}>
              <RefreshCw className="size-4" aria-hidden="true" />
              {t('jt.page.refresh')}
            </Button>
            {canManagePM && (
              <Button type="button" size="sm" onClick={handleOpenCreate}>
                <ClipboardList className="size-4" aria-hidden="true" />
                {t('jt.page.createCta')}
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
            caption={t('jt.page.tableCaption')}
            columns={columns}
            rows={rows}
            rowKey={(row) => row.id}
            loading={state.kind === 'loading'}
            loadingText={t('jt.page.loading')}
            emptyText={hasFilters ? t('jt.page.emptyFiltered') : t('jt.page.empty')}
            toolbar={toolbar}
            renderCard={renderCard}
          />
          {state.kind === 'ok' && totalCount > PAGE_SIZE && (
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p role="status" className="text-sm text-muted-foreground tabular-nums">
                {l(
                  `${offset + 1}–${Math.min(offset + PAGE_SIZE, totalCount)} dari ${totalCount} template`,
                  `${offset + 1}–${Math.min(offset + PAGE_SIZE, totalCount)} of ${totalCount} templates`,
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

      {selectedId !== null && (
        <JobTemplateDetailModal
          key={`${selectedId}-${detailRefreshKey}`}
          templateId={selectedId}
          initialSummary={selectedSummary}
          token={token}
          canManagePM={canManagePM}
          canCreateWO={canCreateWO}
          onClose={closeDetail}
          onEdit={(detail) => {
            setEditingTemplate(detail)
            setFormOpen(true)
          }}
          onChanged={(updated) => {
            setSelectedSummary(updated)
            reload()
          }}
          onCreateWorkOrder={handleCreateWorkOrder}
        />
      )}

      {canManagePM && (
        <JobTemplateFormModal
          open={formOpen}
          onOpenChange={(next) => {
            setFormOpen(next)
            if (!next) {
              setEditingTemplate(null)
              if (pendingDetailRefreshRef.current && pendingDetailRefreshRef.current === selectedId) {
                pendingDetailRefreshRef.current = null
                setDetailRefreshKey((n) => n + 1)
              }
            }
          }}
          token={token}
          editing={editingTemplate}
          onSaved={(saved) => {
            reload()
            if (selectedId === saved.id) {
              setSelectedSummary(saved)
              pendingDetailRefreshRef.current = null
              setDetailRefreshKey((n) => n + 1)
            }
          }}
          onConflictReloaded={(fresh) => {
            setEditingTemplate(fresh)
            reload()
            if (selectedId === fresh.id) {
              setSelectedSummary(fresh)
              pendingDetailRefreshRef.current = fresh.id
            }
          }}
        />
      )}
    </div>
  )
}
