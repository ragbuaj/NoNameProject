import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  AlertCircle,
  Check,
  CheckCircle2,
  ClipboardCheck,
  Eye,
  FileText,
  Info,
  Play,
  Plus,
  QrCode,
  RefreshCw,
  Scale,
  ScanLine,
  Search,
  Send,
  Users,
  X,
  XCircle,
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
import { useToast } from '@/components/ui/toast'
import { useLoad } from '@/components/useLoad'
import { useT } from '@/i18n'
import { cn } from '@/lib/utils'
import { ApiError, orgApi, type Site } from '@/org/api'
import { useIsMobile } from '@/shell/hooks'
import { usePermissions } from '@/shell/permState'
import { Link } from '@/shell/router'

import {
  formatScanMethod,
  formatStocktakeStatus,
  STOCKTAKE_STATUSES,
  stocktakeApi,
  stocktakeErrorMessage,
  stocktakeStatusBadgeVariant,
  type CountItem,
  type Stocktake,
  type StocktakeDetail,
  type StocktakeStatus,
  type StocktakeSummary,
} from './api'
import { ReconciliationPanel } from './ReconciliationPanel'
import { StocktakeFormModal } from './StocktakeFormModal'

const PAGE_SIZE = 25
const ALL_VALUE = '__all__'

interface StepperStage {
  key: 'DRAFT' | 'BERJALAN' | 'REKONSILIASI' | 'MENUNGGU_APPROVAL' | 'SELESAI'
  labelKey: string
  descKey: string
}

const STEPPER_STAGES: readonly StepperStage[] = [
  { key: 'DRAFT', labelKey: 'stocktakes.stepper.draft', descKey: 'stocktakes.stepper.draftDesc' },
  {
    key: 'BERJALAN',
    labelKey: 'stocktakes.stepper.running',
    descKey: 'stocktakes.stepper.runningDesc',
  },
  {
    key: 'REKONSILIASI',
    labelKey: 'stocktakes.stepper.reconciling',
    descKey: 'stocktakes.stepper.reconcilingDesc',
  },
  {
    key: 'MENUNGGU_APPROVAL',
    labelKey: 'stocktakes.stepper.pendingApproval',
    descKey: 'stocktakes.stepper.pendingApprovalDesc',
  },
  {
    key: 'SELESAI',
    labelKey: 'stocktakes.stepper.completed',
    descKey: 'stocktakes.stepper.completedDesc',
  },
]

function stageIndexForStatus(status: StocktakeStatus): number {
  switch (status) {
    case 'DRAFT':
      return 0
    case 'BERJALAN':
      return 1
    case 'REKONSILIASI':
      return 2
    case 'MENUNGGU_APPROVAL':
      return 3
    case 'SELESAI':
      return 4
    case 'DIBATALKAN':
      return -1
  }
}

function progressPercent(counted: number, expected: number): number {
  if (expected <= 0) return counted > 0 ? 100 : 0
  return Math.min(100, Math.round((counted / expected) * 100))
}

function StocktakeStepper({ status }: { status: StocktakeStatus }) {
  const { locale, t } = useT()
  const activeIdx = stageIndexForStatus(status)
  const isCancelled = status === 'DIBATALKAN'

  return (
    <div className="space-y-2">
      <ol
        aria-label={t('stocktakes.stepper.aria')}
        data-testid="stocktake-stepper"
        className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-5"
      >
        {STEPPER_STAGES.map((stage, idx) => {
          const isDone = !isCancelled && (status === 'SELESAI' ? true : idx < activeIdx)
          const isCurrent = !isCancelled && status !== 'SELESAI' && idx === activeIdx

          return (
            <li
              key={stage.key}
              aria-current={isCurrent ? 'step' : undefined}
              className={cn(
                'flex items-start gap-2.5 rounded-md border px-2.5 py-2 transition-colors lg:flex-col lg:gap-1.5',
                isDone &&
                  'border-[var(--status-success-border)] bg-[var(--status-success-bg)] text-[var(--status-success-fg)]',
                isCurrent && 'border-primary bg-[var(--accent)] text-primary',
                !isDone && !isCurrent && 'border-border bg-muted/30 text-muted-foreground',
              )}
            >
              <span
                className={cn(
                  'inline-flex size-6 shrink-0 items-center justify-center rounded-full font-mono text-xs font-semibold tabular-nums',
                  isDone && 'bg-[var(--status-success-fg)] text-white',
                  isCurrent && 'bg-primary text-primary-foreground',
                  !isDone && !isCurrent && 'border border-border bg-card text-muted-foreground',
                )}
              >
                {isDone ? <Check className="size-3.5" aria-hidden="true" /> : idx + 1}
              </span>
              <div className="min-w-0 flex-1">
                <p className="text-xs leading-snug font-semibold break-words">{t(stage.labelKey)}</p>
                <p className="text-[11px] leading-snug break-words opacity-85">{t(stage.descKey)}</p>
              </div>
            </li>
          )
        })}
      </ol>

      {!isCancelled && (
        <p className="font-mono text-xs text-muted-foreground tabular-nums">
          {t('stocktakes.stepper.progress', {
            current: activeIdx + 1,
            status: formatStocktakeStatus(status, locale),
          })}
        </p>
      )}
    </div>
  )
}

type CountsTab = 'all' | 'registered' | 'unregistered'
type DetailSectionTab = 'counts' | 'reconciliation'

function isReconciledStatus(status: StocktakeStatus | undefined): boolean {
  return status === 'REKONSILIASI' || status === 'MENUNGGU_APPROVAL' || status === 'SELESAI'
}

interface StocktakeDetailModalProps {
  stocktakeId: string | null
  initialStocktake?: Stocktake | null
  token: string
  canManage: boolean
  onClose: () => void
  onChanged: () => void
}

function StocktakeDetailModal({
  stocktakeId,
  initialStocktake,
  token,
  canManage,
  onClose,
  onChanged,
}: StocktakeDetailModalProps) {
  if (!stocktakeId) return null
  return (
    <StocktakeDetailModalInner
      key={stocktakeId}
      stocktakeId={stocktakeId}
      initialStocktake={initialStocktake}
      token={token}
      canManage={canManage}
      onClose={onClose}
      onChanged={onChanged}
    />
  )
}

function StocktakeDetailModalInner({
  stocktakeId,
  initialStocktake,
  token,
  canManage,
  onClose,
  onChanged,
}: Omit<StocktakeDetailModalProps, 'stocktakeId'> & { stocktakeId: string }) {
  const { locale, t, formatDate } = useT()
  const { toast } = useToast()

  const [detailState, setDetailState] = useState<{
    seq: number
    detail: StocktakeDetail | null
    error: unknown
  }>({ seq: -1, detail: null, error: null })
  const [reloadSeq, setReloadSeq] = useState(0)

  const [countsTab, setCountsTab] = useState<CountsTab>('all')
  const [sectionTab, setSectionTab] = useState<DetailSectionTab>(() =>
    isReconciledStatus(initialStocktake?.status) ? 'reconciliation' : 'counts',
  )
  const sectionTabManualRef = useRef(false)
  const [countsState, setCountsState] = useState<{
    loaded: boolean
    items: CountItem[]
    total: number
  }>({ loaded: false, items: [], total: 0 })

  const [confirmCancel, setConfirmCancel] = useState(false)
  const [busy, setBusy] = useState(false)
  const [actionError, setActionError] = useState('')

  const detail = detailState.detail
  const loadError = detailState.error
  const loading = detailState.seq !== reloadSeq

  const setDetail = useCallback((next: StocktakeDetail) => {
    setDetailState((prev) => ({ ...prev, detail: next, error: null }))
  }, [])

  // Fetch session detail
  useEffect(() => {
    const ctrl = new AbortController()
    const currentSeq = reloadSeq
    stocktakeApi
      .get(token, stocktakeId, ctrl.signal)
      .then((d) => {
        if (!ctrl.signal.aborted) {
          setDetailState({ seq: currentSeq, detail: d, error: null })
          if (!sectionTabManualRef.current && isReconciledStatus(d.status)) {
            setSectionTab('reconciliation')
          }
        }
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        if (!ctrl.signal.aborted) {
          setDetailState((prev) => ({ seq: currentSeq, detail: prev.detail, error: err }))
        }
      })
    return () => ctrl.abort()
  }, [stocktakeId, token, reloadSeq])

  // Fetch scanned counts for active tab
  useEffect(() => {
    const ctrl = new AbortController()
    const registeredParam =
      countsTab === 'registered' ? true : countsTab === 'unregistered' ? false : undefined
    stocktakeApi
      .listCounts(token, stocktakeId, { registered: registeredParam, limit: 50, offset: 0 }, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) {
          setCountsState({ loaded: true, items: res.items, total: res.total })
        }
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        if (!ctrl.signal.aborted) {
          setCountsState({ loaded: true, items: [], total: 0 })
        }
      })
    return () => ctrl.abort()
  }, [stocktakeId, token, countsTab, reloadSeq])

  const handleActionError = (err: unknown, failTitleKey: string) => {
    const msg = stocktakeErrorMessage(err, locale)
    setActionError(msg)
    toast({
      title: t(failTitleKey),
      description: msg,
      variant: 'danger',
    })
    if (err instanceof ApiError && err.code === 'version_conflict') {
      setReloadSeq((n) => n + 1)
      onChanged()
    }
  }

  const handleStart = async () => {
    if (!detail || busy) return
    setBusy(true)
    setActionError('')
    try {
      const updated = await stocktakeApi.start(token, detail.id, detail.version)
      setDetail(updated)
      toast({
        title: t('stocktakes.toast.startedTitle'),
        description: t('stocktakes.toast.startedDesc', { code: updated.session_no }),
        variant: 'success',
      })
      onChanged()
    } catch (err) {
      handleActionError(err, 'stocktakes.toast.startFailTitle')
    } finally {
      setBusy(false)
    }
  }

  const handleCancelConfirm = async () => {
    if (!detail || busy) return
    setBusy(true)
    setActionError('')
    try {
      const updated = await stocktakeApi.cancel(token, detail.id, detail.version)
      setDetail(updated)
      setConfirmCancel(false)
      toast({
        title: t('stocktakes.toast.cancelledTitle'),
        description: t('stocktakes.toast.cancelledDesc', { code: updated.session_no }),
        variant: 'success',
      })
      onChanged()
    } catch (err) {
      handleActionError(err, 'stocktakes.toast.cancelFailTitle')
    } finally {
      setBusy(false)
    }
  }

  const handleReconcile = async () => {
    if (!detail || busy) return
    setBusy(true)
    setActionError('')
    try {
      const updated = await stocktakeApi.reconcile(token, detail.id, detail.version)
      setDetail(updated)
      setSectionTab('reconciliation')
      sectionTabManualRef.current = true
      setReloadSeq((n) => n + 1)
      toast({
        title: t('stocktakes.toast.reconciledTitle'),
        description: t('stocktakes.toast.reconciledDesc', { code: updated.session_no }),
        variant: 'success',
      })
      onChanged()
    } catch (err) {
      handleActionError(err, 'stocktakes.toast.reconcileFailTitle')
    } finally {
      setBusy(false)
    }
  }

  const handleSubmitApproval = async () => {
    if (!detail || busy) return
    setBusy(true)
    setActionError('')
    try {
      const updated = await stocktakeApi.submitApproval(token, detail.id, detail.version)
      setDetail(updated)
      setReloadSeq((n) => n + 1)
      const isAutoApproved = updated.status === 'SELESAI'
      toast({
        title: t(
          isAutoApproved
            ? 'stocktakes.toast.autoApprovedTitle'
            : 'stocktakes.toast.submittedTitle',
        ),
        description: t(
          isAutoApproved ? 'stocktakes.toast.autoApprovedDesc' : 'stocktakes.toast.submittedDesc',
          { code: updated.session_no },
        ),
        variant: 'success',
      })
      onChanged()
    } catch (err) {
      handleActionError(err, 'stocktakes.toast.submitFailTitle')
    } finally {
      setBusy(false)
    }
  }

  const headerData = detail ?? initialStocktake
  const canStart = canManage && detail && detail.status === 'DRAFT'
  const canScan = detail && detail.status === 'BERJALAN'
  const canReconcile = canManage && detail && detail.status === 'BERJALAN'
  const canSubmitApproval = canManage && detail && detail.status === 'REKONSILIASI'
  const showReconciliationTab = Boolean(detail && isReconciledStatus(detail.status))
  const activeSectionTab: DetailSectionTab =
    showReconciliationTab && sectionTab === 'reconciliation' ? 'reconciliation' : 'counts'
  const canCancel =
    canManage && detail && (detail.status === 'DRAFT' || detail.status === 'BERJALAN')

  return (
    <Dialog open onOpenChange={(open) => (!open && !busy ? onClose() : undefined)}>
      <DialogContent className="flex max-h-[90vh] flex-col overflow-hidden sm:max-w-4xl">
        <DialogHeader>
          <div className="flex flex-wrap items-center gap-2 pr-6">
            {headerData && (
              <span className="rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold text-foreground tabular-nums">
                {headerData.session_no}
              </span>
            )}
            <DialogTitle className="text-base">
              {headerData ? headerData.title : t('stocktakes.detail.title')}
            </DialogTitle>
            {headerData && (
              <Badge variant={stocktakeStatusBadgeVariant(headerData.status)} dot>
                {formatStocktakeStatus(headerData.status, locale)}
              </Badge>
            )}
          </div>
          <DialogDescription>
            {headerData
              ? `${headerData.site_name}${headerData.location_name ? ` › ${headerData.location_name}` : ''} · ${formatDate(headerData.period_start)} – ${formatDate(headerData.period_end)}`
              : t('stocktakes.detail.loading')}
          </DialogDescription>
        </DialogHeader>

        <div className="flex-1 space-y-5 overflow-y-auto pr-1">
          {loading && !detail ? (
            <div className="space-y-3" role="status" aria-label={t('stocktakes.detail.loading')}>
              <Skeleton className="h-16 w-full" />
              <Skeleton className="h-24 w-full" />
              <Skeleton className="h-32 w-full" />
            </div>
          ) : loadError ? (
            <Alert variant="destructive">
              <AlertCircle className="size-4" aria-hidden="true" />
              <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
                <span>{stocktakeErrorMessage(loadError, locale)}</span>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => setReloadSeq((n) => n + 1)}
                >
                  <RefreshCw className="size-3.5" aria-hidden="true" />
                  {t('common.retry')}
                </Button>
              </AlertDescription>
            </Alert>
          ) : detail ? (
            <>
              <StocktakeStepper status={detail.status} />

              {detail.status === 'DIBATALKAN' && (
                <Alert>
                  <Info className="size-4" aria-hidden="true" />
                  <AlertDescription>{t('stocktakes.detail.cancelledNotice')}</AlertDescription>
                </Alert>
              )}

              {actionError && (
                <Alert variant="destructive">
                  <AlertCircle className="size-4" aria-hidden="true" />
                  <AlertDescription>{actionError}</AlertDescription>
                </Alert>
              )}

              {confirmCancel ? (
                <div className="space-y-3 rounded-lg border border-[var(--status-danger-border)] bg-[var(--status-danger-bg)] p-4 text-[var(--status-danger-fg)]">
                  <p className="text-sm font-semibold">
                    {t('stocktakes.detail.cancelConfirmTitle')}
                  </p>
                  <p className="text-xs">
                    {t('stocktakes.detail.cancelConfirmDesc', { code: detail.session_no })}
                  </p>
                </div>
              ) : (
                <>
                  {/* Progress Bar & Summary */}
                  <div className="space-y-2 rounded-lg border border-border bg-muted/30 p-4">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="text-xs font-semibold text-foreground">
                        {t('stocktakes.detail.progressSummary', {
                          counted: detail.registered_count,
                          expected: detail.expected_count,
                        })}
                      </span>
                      <div className="flex items-center gap-2">
                        <span className="font-mono text-xs font-semibold text-foreground tabular-nums">
                          {progressPercent(detail.registered_count, detail.expected_count)}%
                        </span>
                        {detail.unregistered_count > 0 && (
                          <Badge variant="warning">
                            {t('stocktakes.col.unregisteredBadge', {
                              count: detail.unregistered_count,
                            })}
                          </Badge>
                        )}
                      </div>
                    </div>
                    <div className="h-2 w-full overflow-hidden rounded-full bg-muted">
                      <div
                        className="h-full rounded-full bg-primary transition-all"
                        style={{
                          width: `${progressPercent(detail.registered_count, detail.expected_count)}%`,
                        }}
                      />
                    </div>
                  </div>

                  {/* Scope & Period */}
                  <dl className="grid gap-3 rounded-lg border border-border bg-card p-4 sm:grid-cols-2">
                    <div className="space-y-0.5">
                      <dt className="text-xs text-muted-foreground">
                        {t('stocktakes.detail.site')}
                      </dt>
                      <dd className="text-sm font-medium text-foreground">
                        {detail.site_code ? `${detail.site_code} · ` : ''}
                        {detail.site_name}
                      </dd>
                    </div>
                    <div className="space-y-0.5">
                      <dt className="text-xs text-muted-foreground">
                        {t('stocktakes.detail.location')}
                      </dt>
                      <dd className="text-sm font-medium text-foreground">
                        {detail.location_name || t('stocktakes.col.allLocations')}
                      </dd>
                    </div>
                    <div className="space-y-0.5">
                      <dt className="text-xs text-muted-foreground">
                        {t('stocktakes.detail.category')}
                      </dt>
                      <dd className="text-sm font-medium text-foreground">
                        {detail.category_name || t('stocktakes.col.allCategories')}
                      </dd>
                    </div>
                    <div className="space-y-0.5">
                      <dt className="text-xs text-muted-foreground">
                        {t('stocktakes.detail.period')}
                      </dt>
                      <dd className="font-mono text-sm font-medium text-foreground tabular-nums">
                        {formatDate(detail.period_start)} – {formatDate(detail.period_end)}
                      </dd>
                    </div>
                    <div className="space-y-0.5">
                      <dt className="text-xs text-muted-foreground">
                        {t('stocktakes.detail.createdBy')}
                      </dt>
                      <dd className="text-sm font-medium text-foreground">
                        {detail.created_by_name || '—'}
                      </dd>
                    </div>
                    {detail.started_at && (
                      <div className="space-y-0.5">
                        <dt className="text-xs text-muted-foreground">
                          {t('stocktakes.detail.startedAt')}
                        </dt>
                        <dd className="text-xs text-foreground tabular-nums">
                          {formatDate(detail.started_at)}
                        </dd>
                      </div>
                    )}
                    {detail.notes && (
                      <div className="space-y-0.5 sm:col-span-2">
                        <dt className="text-xs text-muted-foreground">
                          {t('stocktakes.detail.notes')}
                        </dt>
                        <dd className="text-sm text-foreground">{detail.notes}</dd>
                      </div>
                    )}
                  </dl>

                  {/* Assignees */}
                  <div className="space-y-2 rounded-lg border border-border bg-card p-4">
                    <div className="flex items-center gap-2 text-xs font-semibold text-foreground">
                      <Users className="size-3.5 text-muted-foreground" aria-hidden="true" />
                      <span>
                        {t('stocktakes.detail.assigneesTitle', {
                          count: detail.assignees.length,
                        })}
                      </span>
                    </div>
                    {detail.assignees.length === 0 ? (
                      <p className="text-xs text-muted-foreground">
                        {t('stocktakes.detail.assigneesEmpty')}
                      </p>
                    ) : (
                      <div className="flex flex-wrap gap-1.5">
                        {detail.assignees.map((a) => (
                          <Badge key={a.id} variant="secondary">
                            {a.display_name}
                          </Badge>
                        ))}
                      </div>
                    )}
                  </div>

                  {/* Detail Section Tabs: Scanned Counts & Reconciliation */}
                  {showReconciliationTab && (
                    <div
                      role="tablist"
                      aria-label={t('stocktakes.detail.tabsAria')}
                      data-testid="detail-section-tabs"
                      className="inline-flex w-full rounded-md border border-border bg-muted/40 p-1 sm:w-auto"
                    >
                      <button
                        type="button"
                        role="tab"
                        aria-selected={activeSectionTab === 'reconciliation'}
                        data-testid="tab-reconciliation"
                        onClick={() => {
                          setSectionTab('reconciliation')
                          sectionTabManualRef.current = true
                        }}
                        className={cn(
                          'min-h-11 flex-1 rounded-sm px-3.5 text-xs font-semibold transition-colors sm:min-h-9 sm:flex-initial',
                          activeSectionTab === 'reconciliation'
                            ? 'bg-card text-foreground shadow-xs'
                            : 'text-muted-foreground hover:text-foreground',
                        )}
                      >
                        {t('stocktakes.detail.tabReconciliation')}
                      </button>
                      <button
                        type="button"
                        role="tab"
                        aria-selected={activeSectionTab === 'counts'}
                        data-testid="tab-counts"
                        onClick={() => {
                          setSectionTab('counts')
                          sectionTabManualRef.current = true
                        }}
                        className={cn(
                          'min-h-11 flex-1 rounded-sm px-3.5 text-xs font-semibold transition-colors sm:min-h-9 sm:flex-initial',
                          activeSectionTab === 'counts'
                            ? 'bg-card text-foreground shadow-xs'
                            : 'text-muted-foreground hover:text-foreground',
                        )}
                      >
                        {t('stocktakes.detail.tabCounts')}
                      </button>
                    </div>
                  )}

                  {activeSectionTab === 'reconciliation' && showReconciliationTab ? (
                    <ReconciliationPanel
                      detail={detail}
                      token={token}
                      canManage={canManage}
                      reloadSeq={reloadSeq}
                      onNavigateAway={onClose}
                      onItemUpdated={() => setActionError('')}
                    />
                  ) : (
                    /* Scanned Counts Tabs */
                    <div className="space-y-3 rounded-lg border border-border bg-card p-4">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <h3 className="text-sm font-semibold text-foreground">
                        {t('stocktakes.counts.title')}
                      </h3>
                      <div
                        role="tablist"
                        aria-label={t('stocktakes.counts.title')}
                        className="inline-flex rounded-md border border-border bg-muted/40 p-0.5"
                      >
                        {(
                          [
                            ['all', 'stocktakes.counts.tabAll'],
                            ['registered', 'stocktakes.counts.tabRegistered'],
                            ['unregistered', 'stocktakes.counts.tabUnregistered'],
                          ] as const
                        ).map(([tabKey, labelKey]) => (
                          <button
                            key={tabKey}
                            type="button"
                            role="tab"
                            aria-selected={countsTab === tabKey}
                            onClick={() => {
                              setCountsState((prev) => ({ ...prev, loaded: false }))
                              setCountsTab(tabKey)
                            }}
                            className={cn(
                              'min-h-8 rounded-sm px-2.5 text-xs font-medium transition-colors',
                              countsTab === tabKey
                                ? 'bg-card text-foreground shadow-xs'
                                : 'text-muted-foreground hover:text-foreground',
                            )}
                          >
                            {t(labelKey)}
                          </button>
                        ))}
                      </div>
                    </div>

                    {!countsState.loaded ? (
                      <div className="space-y-2" role="status" aria-label={t('stocktakes.counts.loading')}>
                        <Skeleton className="h-12 w-full" />
                        <Skeleton className="h-12 w-full" />
                      </div>
                    ) : countsState.items.length === 0 ? (
                      <p className="py-4 text-center text-xs text-muted-foreground">
                        {t('stocktakes.counts.empty')}
                      </p>
                    ) : (
                      <ul className="divide-y divide-[var(--border-subtle)]" data-testid="detail-counts-list">
                        {countsState.items.map((c) => {
                          const isRegistered = Boolean(c.asset_id)
                          return (
                            <li
                              key={c.id}
                              className="flex flex-col gap-1.5 py-2.5 first:pt-0 last:pb-0 sm:flex-row sm:items-center sm:justify-between"
                            >
                              <div className="min-w-0 space-y-0.5">
                                <div className="flex flex-wrap items-center gap-1.5">
                                  <span className="font-mono text-xs font-semibold text-foreground tabular-nums">
                                    {c.asset_code || c.scanned_code}
                                  </span>
                                  {isRegistered ? (
                                    <span className="truncate text-xs font-medium text-foreground">
                                      · {c.asset_name}
                                    </span>
                                  ) : (
                                    <Badge variant="warning">
                                      {t('stocktakes.counts.unregisteredLabel')}
                                    </Badge>
                                  )}
                                  <Badge variant="neutral">{formatScanMethod(c.scan_method, locale)}</Badge>
                                </div>
                                <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[11px] text-muted-foreground">
                                  {c.observed_location_name && (
                                    <span>
                                      {t('stocktakes.counts.observedLocation')}:{' '}
                                      {c.observed_location_name}
                                    </span>
                                  )}
                                  {c.observed_condition_name && (
                                    <span>
                                      {t('stocktakes.counts.observedCondition')}:{' '}
                                      {c.observed_condition_name}
                                    </span>
                                  )}
                                  {c.counted_by_name && (
                                    <span>
                                      {t('stocktakes.counts.countedBy')}: {c.counted_by_name}
                                    </span>
                                  )}
                                </div>
                                {c.notes && (
                                  <p className="text-[11px] text-muted-foreground">{c.notes}</p>
                                )}
                              </div>
                              <span className="shrink-0 font-mono text-[11px] text-muted-foreground tabular-nums">
                                {formatDate(c.scanned_at)}
                              </span>
                            </li>
                          )
                        })}
                      </ul>
                    )}
                    </div>
                  )}
                </>
              )}
            </>
          ) : null}
        </div>

        <DialogFooter className="flex-wrap gap-2 border-t border-border pt-3">
          {confirmCancel ? (
            <>
              <Button
                type="button"
                variant="outline"
                disabled={busy}
                onClick={() => {
                  setConfirmCancel(false)
                  setActionError('')
                }}
                className="min-h-11 sm:min-h-9"
              >
                {t('stocktakes.action.back')}
              </Button>
              <Button
                type="button"
                variant="destructive"
                disabled={busy}
                onClick={() => void handleCancelConfirm()}
                className="min-h-11 sm:min-h-9"
              >
                <XCircle className="size-4" aria-hidden="true" />
                {t('stocktakes.action.confirmCancel')}
              </Button>
            </>
          ) : (
            <>
              {canCancel && (
                <Button
                  type="button"
                  variant="outline"
                  disabled={busy}
                  onClick={() => {
                    setActionError('')
                    setConfirmCancel(true)
                  }}
                  className="min-h-11 text-destructive hover:text-destructive sm:min-h-9"
                >
                  <XCircle className="size-4" aria-hidden="true" />
                  {t('stocktakes.action.cancel')}
                </Button>
              )}
              {canStart && (
                <Button
                  type="button"
                  disabled={busy}
                  onClick={() => void handleStart()}
                  className="min-h-11 sm:min-h-9"
                >
                  <Play className="size-4" aria-hidden="true" />
                  {t('stocktakes.action.start')}
                </Button>
              )}
              {canScan && detail && (
                <Button asChild variant="outline" className="min-h-11 sm:min-h-9">
                  <Link
                    to={`/scan?session=${encodeURIComponent(detail.id)}`}
                    onNavigate={onClose}
                    className="no-underline"
                  >
                    <ScanLine className="size-4" aria-hidden="true" />
                    {t('stocktakes.action.openScanner')}
                  </Link>
                </Button>
              )}
              {canReconcile && (
                <Button
                  type="button"
                  disabled={busy}
                  onClick={() => void handleReconcile()}
                  className="min-h-11 sm:min-h-9"
                >
                  <Scale className="size-4" aria-hidden="true" />
                  {busy ? t('stocktakes.action.reconciling') : t('stocktakes.action.startReconcile')}
                </Button>
              )}
              {canSubmitApproval && (
                <Button
                  type="button"
                  disabled={busy}
                  onClick={() => void handleSubmitApproval()}
                  className="min-h-11 sm:min-h-9"
                >
                  <Send className="size-4" aria-hidden="true" />
                  {busy
                    ? t('stocktakes.action.submittingApproval')
                    : t('stocktakes.action.submitApproval')}
                </Button>
              )}
              <Button
                type="button"
                variant="outline"
                disabled={busy}
                onClick={onClose}
                className="min-h-11 sm:min-h-9"
              >
                {t('stocktakes.action.close')}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function StocktakesPage({ token }: { token: string }) {
  const { locale, t, formatDate } = useT()
  const isMobile = useIsMobile()
  const perms = usePermissions()

  const canManage = perms.status === 'ready' && perms.held.has('stocktake.manage')

  const [sites, setSites] = useState<Site[]>([])
  const [searchInput, setSearchInput] = useState('')
  const [debouncedQuery, setDebouncedQuery] = useState('')
  const [statusFilter, setStatusFilter] = useState<StocktakeStatus | ''>('')
  const [siteFilter, setSiteFilter] = useState('')
  const [offset, setOffset] = useState(0)

  const [createOpen, setCreateOpen] = useState(false)
  const [detailTarget, setDetailTarget] = useState<{
    id: string
    initial?: Stocktake | null
  } | null>(null)

  // Load accessible sites for site filter
  useEffect(() => {
    const ctrl = new AbortController()
    orgApi
      .listCompanies(token, ctrl.signal)
      .then(async (companies) => {
        const active = companies.filter((c) => c.is_active)
        const lists = await Promise.all(
          active.map((c) => orgApi.listSites(token, c.id, ctrl.signal).catch(() => [])),
        )
        const allSites = lists
          .flat()
          .filter((s) => s.is_active)
          .sort((a, b) => a.name.localeCompare(b.name))
        if (!ctrl.signal.aborted) setSites(allSites)
      })
      .catch(() => {
        // Optional filter data; ignore if caller lacks org.read.
      })
    return () => ctrl.abort()
  }, [token])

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

  const loadList = useCallback(
    (signal: AbortSignal) =>
      stocktakeApi.list(
        token,
        {
          q: debouncedQuery || undefined,
          status: statusFilter || undefined,
          site_id: siteFilter || undefined,
          limit: PAGE_SIZE,
          offset,
        },
        signal,
      ),
    [token, debouncedQuery, statusFilter, siteFilter, offset],
  )

  const [state, reload] = useLoad(loadList)

  const summary: StocktakeSummary =
    state.kind === 'ok'
      ? state.data.summary
      : {
          total_draft: 0,
          total_running: 0,
          total_reconciling: 0,
          total_completed: 0,
        }

  const items = state.kind === 'ok' ? state.data.items : []
  const total = state.kind === 'ok' ? state.data.total : 0
  const hasFilters = Boolean(searchInput.trim() || statusFilter || siteFilter)

  const resetFilters = () => {
    setSearchInput('')
    setDebouncedQuery('')
    setStatusFilter('')
    setSiteFilter('')
    setOffset(0)
  }

  const columns: Column<Stocktake>[] = useMemo(
    () => [
      {
        id: 'sessionNo',
        header: t('stocktakes.col.sessionNo'),
        cell: (row) => (
          <span className="inline-flex rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold text-foreground tabular-nums">
            {row.session_no}
          </span>
        ),
      },
      {
        id: 'title',
        header: t('stocktakes.col.title'),
        cell: (row) => (
          <div className="min-w-0 space-y-0.5">
            <p className="truncate text-sm font-medium text-foreground">{row.title}</p>
            <p className="truncate text-xs text-muted-foreground">
              {row.site_name}
              {row.location_name ? ` › ${row.location_name}` : ''}
              {row.category_name ? ` · ${row.category_name}` : ''}
            </p>
          </div>
        ),
      },
      {
        id: 'period',
        header: t('stocktakes.col.period'),
        cell: (row) => (
          <span className="font-mono text-xs text-foreground tabular-nums">
            {formatDate(row.period_start)} – {formatDate(row.period_end)}
          </span>
        ),
      },
      {
        id: 'progress',
        header: t('stocktakes.col.progress'),
        cell: (row) => {
          const pct = progressPercent(row.registered_count, row.expected_count)
          return (
            <div className="min-w-[140px] space-y-1">
              <div className="flex items-center justify-between gap-2 text-xs">
                <span className="font-mono font-semibold text-foreground tabular-nums">
                  {row.registered_count}/{row.expected_count}
                </span>
                <span className="font-mono text-[11px] text-muted-foreground tabular-nums">
                  {pct}%
                </span>
              </div>
              <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
                <div className="h-full rounded-full bg-primary" style={{ width: `${pct}%` }} />
              </div>
              {row.unregistered_count > 0 && (
                <Badge variant="warning" className="px-1.5 py-0 text-[11px]">
                  {t('stocktakes.col.unregisteredBadge', { count: row.unregistered_count })}
                </Badge>
              )}
            </div>
          )
        },
      },
      {
        id: 'status',
        header: t('stocktakes.col.status'),
        cell: (row) => (
          <Badge variant={stocktakeStatusBadgeVariant(row.status)} dot>
            {formatStocktakeStatus(row.status, locale)}
          </Badge>
        ),
      },
      {
        id: 'action',
        header: t('stocktakes.col.action'),
        align: 'right',
        cell: (row) => (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => setDetailTarget({ id: row.id, initial: row })}
            aria-label={`${t('stocktakes.action.detail')} ${row.session_no}`}
          >
            <Eye className="size-3.5" aria-hidden="true" />
            {t('stocktakes.action.detail')}
          </Button>
        ),
      },
    ],
    [t, locale, formatDate],
  )

  const draftTinted = summary.total_draft > 0
  const runningTinted = summary.total_running > 0
  const reconcilingTinted = summary.total_reconciling > 0
  const completedTinted = summary.total_completed > 0

  return (
    <div className="space-y-5">
      {/* Page Header */}
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-1">
          <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">
            {t('stocktakes.page.title')}
          </h1>
          <p className="text-sm text-muted-foreground">{t('stocktakes.page.subtitle')}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={reload}
            className="min-h-11 sm:min-h-9"
          >
            <RefreshCw className="size-4" aria-hidden="true" />
            {t('stocktakes.page.refresh')}
          </Button>
          <Button asChild variant="outline" size="sm" className="min-h-11 sm:min-h-9">
            <Link to="/scan" className="no-underline">
              <QrCode className="size-4" aria-hidden="true" />
              {t('stocktakes.page.openScanner')}
            </Link>
          </Button>
          {canManage && (
            <Button
              type="button"
              size="sm"
              onClick={() => setCreateOpen(true)}
              className="min-h-11 sm:min-h-9"
            >
              <Plus className="size-4" aria-hidden="true" />
              {t('stocktakes.page.createCta')}
            </Button>
          )}
        </div>
      </div>

      {/* 4 KPI Summary Cards */}
      <section
        aria-label={t('stocktakes.kpi.groupAria')}
        className="grid grid-cols-2 gap-3 lg:grid-cols-4"
      >
        <div
          className={cn(
            'rounded-lg border p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]',
            draftTinted
              ? 'border-[var(--accent-border)] bg-[var(--accent)] text-[var(--primary)]'
              : 'border-border bg-card text-foreground',
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className={cn(
                'text-xs font-medium',
                draftTinted ? 'text-[var(--primary)]' : 'text-muted-foreground',
              )}
            >
              {t('stocktakes.kpi.draft')}
            </span>
            <FileText
              className={cn(
                'size-4',
                draftTinted ? 'text-[var(--primary)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p className="mt-2 font-mono text-2xl font-bold tabular-nums" data-testid="kpi-draft">
            {summary.total_draft}
          </p>
        </div>

        <div
          className={cn(
            'rounded-lg border p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]',
            runningTinted
              ? 'border-[var(--status-info-border)] bg-[var(--status-info-bg)] text-[var(--status-info-fg)]'
              : 'border-border bg-card text-foreground',
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className={cn(
                'text-xs font-medium',
                runningTinted ? 'text-[var(--status-info-fg)]' : 'text-muted-foreground',
              )}
            >
              {t('stocktakes.kpi.running')}
            </span>
            <ClipboardCheck
              className={cn(
                'size-4',
                runningTinted ? 'text-[var(--status-info-fg)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p className="mt-2 font-mono text-2xl font-bold tabular-nums" data-testid="kpi-running">
            {summary.total_running}
          </p>
        </div>

        <div
          className={cn(
            'rounded-lg border p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]',
            reconcilingTinted
              ? 'border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] text-[var(--status-warning-fg)]'
              : 'border-border bg-card text-foreground',
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className={cn(
                'text-xs font-medium',
                reconcilingTinted ? 'text-[var(--status-warning-fg)]' : 'text-muted-foreground',
              )}
            >
              {t('stocktakes.kpi.reconciling')}
            </span>
            <Scale
              className={cn(
                'size-4',
                reconcilingTinted ? 'text-[var(--status-warning-fg)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p
            className="mt-2 font-mono text-2xl font-bold tabular-nums"
            data-testid="kpi-reconciling"
          >
            {summary.total_reconciling}
          </p>
        </div>

        <div
          className={cn(
            'rounded-lg border p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]',
            completedTinted
              ? 'border-[var(--status-success-border)] bg-[var(--status-success-bg)] text-[var(--status-success-fg)]'
              : 'border-border bg-card text-foreground',
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className={cn(
                'text-xs font-medium',
                completedTinted ? 'text-[var(--status-success-fg)]' : 'text-muted-foreground',
              )}
            >
              {t('stocktakes.kpi.completed')}
            </span>
            <CheckCircle2
              className={cn(
                'size-4',
                completedTinted ? 'text-[var(--status-success-fg)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p className="mt-2 font-mono text-2xl font-bold tabular-nums" data-testid="kpi-completed">
            {summary.total_completed}
          </p>
        </div>
      </section>

      {/* Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-1 flex-wrap items-center gap-2">
          <div className="relative min-w-[200px] flex-1 sm:max-w-xs">
            <Search
              className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              type="search"
              value={searchInput}
              onChange={(e) => setSearchInput(e.target.value)}
              placeholder={t('stocktakes.filter.searchPlaceholder')}
              aria-label={t('stocktakes.filter.searchAria')}
              className="min-h-11 pl-9 text-base sm:min-h-9 sm:text-sm"
            />
          </div>

          <Select
            value={statusFilter || ALL_VALUE}
            onValueChange={(v) => {
              setStatusFilter(v === ALL_VALUE ? '' : (v as StocktakeStatus))
              setOffset(0)
            }}
          >
            <SelectTrigger
              aria-label={t('stocktakes.filter.statusLabel')}
              className="min-h-11 w-[170px] sm:min-h-9"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL_VALUE}>{t('stocktakes.filter.statusAll')}</SelectItem>
              {STOCKTAKE_STATUSES.map((st) => (
                <SelectItem key={st} value={st}>
                  {formatStocktakeStatus(st, locale)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          {sites.length > 0 && (
            <Select
              value={siteFilter || ALL_VALUE}
              onValueChange={(v) => {
                setSiteFilter(v === ALL_VALUE ? '' : v)
                setOffset(0)
              }}
            >
              <SelectTrigger
                aria-label={t('stocktakes.filter.siteLabel')}
                className="min-h-11 w-[170px] sm:min-h-9"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL_VALUE}>{t('stocktakes.filter.siteAll')}</SelectItem>
                {sites.map((site) => (
                  <SelectItem key={site.id} value={site.id}>
                    {site.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}

          {hasFilters && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={resetFilters}
              className="min-h-11 sm:min-h-9"
            >
              <X className="size-4" aria-hidden="true" />
              {t('stocktakes.filter.reset')}
            </Button>
          )}
        </div>

        <span className="text-xs text-muted-foreground">
          {t('stocktakes.page.count', { count: total })}
        </span>
      </div>

      {/* Content */}
      {state.kind === 'loading' ? (
        <div className="space-y-2" role="status" aria-label={t('stocktakes.page.loading')}>
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-16 w-full" />
          <Skeleton className="h-16 w-full" />
        </div>
      ) : state.kind === 'error' ? (
        <LoadStatus state={state} onRetry={reload} />
      ) : isMobile ? (
        items.length === 0 ? (
          <div className="rounded-lg border border-border bg-card px-4 py-10 text-center text-sm text-muted-foreground">
            {hasFilters ? t('stocktakes.page.emptyFiltered') : t('stocktakes.page.empty')}
          </div>
        ) : (
          <div className="space-y-3" data-testid="stocktakes-mobile-list">
            {items.map((row) => {
              const pct = progressPercent(row.registered_count, row.expected_count)
              return (
                <article
                  key={row.id}
                  className="space-y-3 rounded-lg border border-border bg-card p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold text-foreground tabular-nums">
                      {row.session_no}
                    </span>
                    <Badge variant={stocktakeStatusBadgeVariant(row.status)} dot>
                      {formatStocktakeStatus(row.status, locale)}
                    </Badge>
                  </div>

                  <div className="space-y-1">
                    <p className="text-sm font-semibold text-foreground">{row.title}</p>
                    <p className="text-xs text-muted-foreground">
                      {row.site_name}
                      {row.location_name ? ` › ${row.location_name}` : ''}
                    </p>
                    <p className="font-mono text-xs text-muted-foreground tabular-nums">
                      {formatDate(row.period_start)} – {formatDate(row.period_end)}
                    </p>
                  </div>

                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between text-xs">
                      <span className="font-mono font-semibold text-foreground tabular-nums">
                        {row.counted_count}/{row.expected_count} ({pct}%)
                      </span>
                      {row.unregistered_count > 0 && (
                        <Badge variant="warning" className="px-1.5 py-0 text-[11px]">
                          {t('stocktakes.col.unregisteredBadge', { count: row.unregistered_count })}
                        </Badge>
                      )}
                    </div>
                    <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
                      <div className="h-full rounded-full bg-primary" style={{ width: `${pct}%` }} />
                    </div>
                  </div>

                  <div className="flex flex-wrap gap-2">
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      className="min-h-11 flex-1"
                      onClick={() => setDetailTarget({ id: row.id, initial: row })}
                      aria-label={`${t('stocktakes.action.detail')} ${row.session_no}`}
                    >
                      <Eye className="size-4" aria-hidden="true" />
                      {t('stocktakes.action.detail')}
                    </Button>
                    {row.status === 'BERJALAN' && (
                      <Button asChild size="sm" className="min-h-11 flex-1">
                        <Link
                          to={`/scan?session=${encodeURIComponent(row.id)}`}
                          className="no-underline"
                        >
                          <ScanLine className="size-4" aria-hidden="true" />
                          {t('stocktakes.action.openScanner')}
                        </Link>
                      </Button>
                    )}
                  </div>
                </article>
              )
            })}
          </div>
        )
      ) : items.length === 0 ? (
        <div className="rounded-lg border border-border bg-card px-4 py-10 text-center text-sm text-muted-foreground">
          {hasFilters ? t('stocktakes.page.emptyFiltered') : t('stocktakes.page.empty')}
        </div>
      ) : (
        <DataTable
          caption={t('stocktakes.page.tableCaption')}
          rows={items}
          rowKey={(r) => r.id}
          columns={columns}
        />
      )}

      {total > PAGE_SIZE && (
        <Pager offset={offset} pageSize={PAGE_SIZE} total={total} onChange={setOffset} />
      )}

      {/* Create Modal */}
      <StocktakeFormModal
        open={createOpen}
        onOpenChange={setCreateOpen}
        token={token}
        onCreated={(created) => {
          reload()
          setDetailTarget({ id: created.id, initial: created })
        }}
      />

      {/* Detail Modal */}
      <StocktakeDetailModal
        stocktakeId={detailTarget?.id ?? null}
        initialStocktake={detailTarget?.initial}
        token={token}
        canManage={canManage}
        onClose={() => setDetailTarget(null)}
        onChanged={reload}
      />
    </div>
  )
}
