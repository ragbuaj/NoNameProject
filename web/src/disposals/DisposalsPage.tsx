import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  AlertCircle,
  Ban,
  Check,
  Clock,
  Eye,
  FileText,
  Info,
  Layers,
  Plus,
  RefreshCw,
  Search,
  Send,
  Trash2,
  TriangleAlert,
  X,
  XCircle,
} from 'lucide-react'

import { formatCost } from '@/assets/api'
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
import { ApiError } from '@/org/api'
import { useIsMobile } from '@/shell/hooks'
import { usePermissions } from '@/shell/permState'

import {
  DISPOSAL_METHODS,
  DISPOSAL_STATUSES,
  disposalApi,
  disposalErrorMessage,
  disposalStatusBadgeVariant,
  formatComponentAction,
  formatDisposalMethod,
  formatDisposalStatus,
  type Disposal,
  type DisposalMethod,
  type DisposalStatus,
  type DisposalSummary,
} from './api'
import { DisposalFormModal } from './DisposalFormModal'

const PAGE_SIZE = 25
const ALL_VALUE = '__all__'

interface StepperStage {
  key: 'DRAFT' | 'DIAJUKAN' | 'DISETUJUI'
  labelKey: string
  descKey: string
}

const STEPPER_STAGES: readonly StepperStage[] = [
  { key: 'DRAFT', labelKey: 'disposals.stepper.draft', descKey: 'disposals.stepper.draftDesc' },
  {
    key: 'DIAJUKAN',
    labelKey: 'disposals.stepper.pending',
    descKey: 'disposals.stepper.pendingDesc',
  },
  {
    key: 'DISETUJUI',
    labelKey: 'disposals.stepper.approved',
    descKey: 'disposals.stepper.approvedDesc',
  },
]

function stageIndexForStatus(status: DisposalStatus): number {
  switch (status) {
    case 'DRAFT':
      return 0
    case 'DIAJUKAN':
      return 1
    case 'DISETUJUI':
      return 2
    case 'DITOLAK':
      return 1
    case 'DIBATALKAN':
      return -1
  }
}

function DisposalStepper({ status }: { status: DisposalStatus }) {
  const { locale, t } = useT()
  const activeIdx = stageIndexForStatus(status)
  const isRejected = status === 'DITOLAK'
  const isCancelled = status === 'DIBATALKAN'

  return (
    <div className="space-y-2">
      <ol
        aria-label={t('disposals.stepper.aria')}
        data-testid="disposal-stepper"
        className="grid grid-cols-1 gap-2 sm:grid-cols-3"
      >
        {STEPPER_STAGES.map((stage, idx) => {
          const isDone = !isCancelled && (status === 'DISETUJUI' ? true : idx < activeIdx)
          const isCurrent =
            !isCancelled && !isRejected && status !== 'DISETUJUI' && idx === activeIdx
          const isRejectedStep = isRejected && idx === activeIdx

          return (
            <li
              key={stage.key}
              aria-current={isCurrent || isRejectedStep ? 'step' : undefined}
              className={cn(
                'flex items-center gap-2.5 rounded-md border px-3 py-2.5 transition-colors sm:flex-col sm:items-start sm:gap-1.5',
                isDone &&
                  'border-[var(--status-success-border)] bg-[var(--status-success-bg)] text-[var(--status-success-fg)]',
                isCurrent && 'border-primary bg-[var(--accent)] text-primary',
                isRejectedStep &&
                  'border-[var(--status-danger-border)] bg-[var(--status-danger-bg)] text-[var(--status-danger-fg)]',
                !isDone &&
                  !isCurrent &&
                  !isRejectedStep &&
                  'border-border bg-muted/30 text-muted-foreground',
              )}
            >
              <span
                className={cn(
                  'inline-flex size-6 shrink-0 items-center justify-center rounded-full font-mono text-xs font-semibold tabular-nums',
                  isDone && 'bg-[var(--status-success-fg)] text-white',
                  isCurrent && 'bg-primary text-primary-foreground',
                  isRejectedStep && 'bg-[var(--status-danger-fg)] text-white',
                  !isDone &&
                    !isCurrent &&
                    !isRejectedStep &&
                    'border border-border bg-card text-muted-foreground',
                )}
              >
                {isDone ? (
                  <Check className="size-3.5" aria-hidden="true" />
                ) : isRejectedStep ? (
                  <X className="size-3.5" aria-hidden="true" />
                ) : (
                  idx + 1
                )}
              </span>
              <div className="min-w-0 flex-1">
                <p className="text-xs leading-snug font-semibold break-words">{t(stage.labelKey)}</p>
                <p className="text-[11px] leading-snug break-words opacity-80">{t(stage.descKey)}</p>
              </div>
            </li>
          )
        })}
      </ol>

      {!isCancelled && (
        <p className="font-mono text-xs text-muted-foreground tabular-nums">
          {t('disposals.stepper.progress', {
            current: activeIdx + 1,
            status: formatDisposalStatus(status, locale),
          })}
        </p>
      )}
    </div>
  )
}

interface DisposalDetailModalProps {
  disposalId: string | null
  initialDisposal?: Disposal | null
  token: string
  canMutate: boolean
  canReadCost: boolean
  onClose: () => void
  onChanged: () => void
}

function DisposalDetailModal({
  disposalId,
  initialDisposal,
  token,
  canMutate,
  canReadCost,
  onClose,
  onChanged,
}: DisposalDetailModalProps) {
  if (!disposalId) return null
  return (
    <DisposalDetailModalInner
      key={disposalId}
      disposalId={disposalId}
      initialDisposal={initialDisposal}
      token={token}
      canMutate={canMutate}
      canReadCost={canReadCost}
      onClose={onClose}
      onChanged={onChanged}
    />
  )
}

function DisposalDetailModalInner({
  disposalId,
  initialDisposal,
  token,
  canMutate,
  canReadCost,
  onClose,
  onChanged,
}: Omit<DisposalDetailModalProps, 'disposalId'> & { disposalId: string }) {
  const { locale, t, formatDate } = useT()
  const { toast } = useToast()

  const [detailState, setDetailState] = useState<{
    seq: number
    detail: Disposal | null
    error: unknown
  }>({ seq: -1, detail: null, error: null })
  const [reloadSeq, setReloadSeq] = useState(0)

  const [confirmCancel, setConfirmCancel] = useState(false)
  const [busy, setBusy] = useState(false)
  const [actionError, setActionError] = useState('')

  const detail = detailState.detail
  const loadError = detailState.error
  const loading = detailState.seq !== reloadSeq

  const setDetail = useCallback((next: Disposal) => {
    setDetailState((prev) => ({ ...prev, detail: next, error: null }))
  }, [])

  useEffect(() => {
    const ctrl = new AbortController()
    const currentSeq = reloadSeq

    disposalApi
      .get(token, disposalId, ctrl.signal)
      .then((d) => {
        if (!ctrl.signal.aborted) {
          setDetailState({ seq: currentSeq, detail: d, error: null })
        }
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        if (!ctrl.signal.aborted) {
          setDetailState((prev) => ({ seq: currentSeq, detail: prev.detail, error: err }))
        }
      })

    return () => ctrl.abort()
  }, [disposalId, token, reloadSeq])

  const handleActionError = (err: unknown, failTitleKey: string) => {
    const msg = disposalErrorMessage(err, locale)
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

  const handleSubmitForApproval = async () => {
    if (!detail || busy) return
    setBusy(true)
    setActionError('')
    try {
      const updated = await disposalApi.submit(token, detail.id, detail.version)
      setDetail(updated)
      toast({
        title: t('disposals.toast.submittedTitle'),
        description: t('disposals.toast.submittedDesc', { code: updated.disposal_no }),
        variant: 'success',
      })
      onChanged()
    } catch (err) {
      handleActionError(err, 'disposals.toast.submitFailTitle')
    } finally {
      setBusy(false)
    }
  }

  const handleCancelConfirm = async () => {
    if (!detail || busy) return
    setBusy(true)
    setActionError('')
    try {
      const updated = await disposalApi.cancel(token, detail.id, detail.version)
      setDetail(updated)
      setConfirmCancel(false)
      toast({
        title: t('disposals.toast.cancelledTitle'),
        description: t('disposals.toast.cancelledDesc', { code: updated.disposal_no }),
        variant: 'success',
      })
      onChanged()
    } catch (err) {
      handleActionError(err, 'disposals.toast.cancelFailTitle')
    } finally {
      setBusy(false)
    }
  }

  const headerData = detail ?? initialDisposal
  const canSubmit = canMutate && detail && (detail.status === 'DRAFT' || detail.status === 'DITOLAK')
  const canCancel = canMutate && detail && (detail.status === 'DRAFT' || detail.status === 'DITOLAK')

  return (
    <Dialog open onOpenChange={(open) => (!open && !busy ? onClose() : undefined)}>
      <DialogContent className="flex max-h-[90vh] flex-col overflow-hidden sm:max-w-4xl">
        <DialogHeader>
          <div className="flex flex-wrap items-center gap-2 pr-6">
            {headerData && (
              <span className="rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold text-foreground tabular-nums">
                {headerData.disposal_no}
              </span>
            )}
            <DialogTitle className="text-base">{t('disposals.detail.title')}</DialogTitle>
            {headerData && (
              <Badge variant={disposalStatusBadgeVariant(headerData.status)} dot>
                {formatDisposalStatus(headerData.status, locale)}
              </Badge>
            )}
          </div>
          <DialogDescription>
            {headerData
              ? `${headerData.asset_code} · ${headerData.asset_name} (${headerData.site_name})`
              : t('disposals.detail.loading')}
          </DialogDescription>
        </DialogHeader>

        <div className="flex-1 space-y-5 overflow-y-auto pr-1">
          {loading && !detail ? (
            <div className="space-y-3" role="status" aria-label={t('disposals.detail.loading')}>
              <Skeleton className="h-16 w-full" />
              <Skeleton className="h-24 w-full" />
              <Skeleton className="h-32 w-full" />
            </div>
          ) : loadError ? (
            <Alert variant="destructive">
              <AlertCircle className="size-4" aria-hidden="true" />
              <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
                <span>{disposalErrorMessage(loadError, locale)}</span>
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
              {/* 3-Stage Visual Stepper */}
              <DisposalStepper status={detail.status} />

              {detail.status === 'DISETUJUI' && (
                <Alert variant="destructive">
                  <TriangleAlert className="size-4" aria-hidden="true" />
                  <AlertDescription>{t('disposals.detail.approvedNotice')}</AlertDescription>
                </Alert>
              )}

              {detail.status === 'DITOLAK' && (
                <Alert variant="destructive">
                  <AlertCircle className="size-4" aria-hidden="true" />
                  <AlertDescription>{t('disposals.detail.rejectedNotice')}</AlertDescription>
                </Alert>
              )}

              {detail.status === 'DIBATALKAN' && (
                <Alert>
                  <Info className="size-4" aria-hidden="true" />
                  <AlertDescription>{t('disposals.detail.cancelledNotice')}</AlertDescription>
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
                    {t('disposals.detail.cancelConfirmTitle')}
                  </p>
                  <p className="text-xs">
                    {t('disposals.detail.cancelConfirmDesc', { code: detail.disposal_no })}
                  </p>
                </div>
              ) : (
                <>
                  {/* Asset & Component Handling Summary */}
                  <div className="space-y-3 rounded-lg border border-border bg-muted/30 p-4">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="text-[11px] font-semibold tracking-wide text-muted-foreground uppercase">
                        {t('disposals.detail.assetSection')}
                      </span>
                      {detail.component_count > 0 && (
                        <Badge variant="warning" className="gap-1">
                          <Layers className="size-3" aria-hidden="true" />
                          {t('disposals.detail.componentsWarning', {
                            count: detail.component_count,
                          })}
                        </Badge>
                      )}
                    </div>

                    <div className="space-y-1">
                      <p className="text-sm font-semibold text-foreground">
                        <span className="font-mono tabular-nums">{detail.asset_code}</span> ·{' '}
                        {detail.asset_name}
                      </p>
                      <p className="text-xs text-muted-foreground">
                        {detail.site_code ? `${detail.site_code} · ` : ''}
                        {detail.site_name}
                        {detail.location_name ? ` › ${detail.location_name}` : ''}
                      </p>
                    </div>

                    <div className="grid gap-2 border-t border-[var(--border-subtle)] pt-3 text-xs sm:grid-cols-2">
                      <div>
                        <span className="text-muted-foreground">
                          {t('disposals.detail.category')}:{' '}
                        </span>
                        <span className="font-medium text-foreground">
                          {detail.category_name || '—'}
                        </span>
                      </div>
                      <div>
                        <span className="text-muted-foreground">
                          {t('disposals.detail.department')}:{' '}
                        </span>
                        <span className="font-medium text-foreground">
                          {detail.department_name || '—'}
                        </span>
                      </div>
                      {detail.component_count > 0 && (
                        <div className="sm:col-span-2">
                          <span className="text-muted-foreground">
                            {t('disposals.detail.componentHandling')}:{' '}
                          </span>
                          <span className="font-medium text-foreground">
                            {formatComponentAction(detail.component_action, locale)}
                          </span>
                        </div>
                      )}
                    </div>
                  </div>

                  {/* Metadata & Cost Grid */}
                  <dl className="grid gap-3 rounded-lg border border-border bg-card p-4 sm:grid-cols-2">
                    <div className="space-y-0.5">
                      <dt className="text-xs text-muted-foreground">
                        {t('disposals.detail.method')}
                      </dt>
                      <dd className="text-sm font-medium text-foreground">
                        {formatDisposalMethod(detail.method, locale)}
                      </dd>
                    </div>

                    <div className="space-y-0.5">
                      <dt className="text-xs text-muted-foreground">
                        {t('disposals.detail.requester')}
                      </dt>
                      <dd className="text-sm font-medium text-foreground">
                        {detail.requested_by_name || '—'}
                      </dd>
                    </div>

                    {detail.disposal_date && (
                      <div className="space-y-0.5">
                        <dt className="text-xs text-muted-foreground">
                          {t('disposals.detail.disposalDate')}
                        </dt>
                        <dd className="font-mono text-sm font-medium text-foreground tabular-nums">
                          {formatDate(detail.disposal_date)}
                        </dd>
                      </div>
                    )}

                    {detail.recipient_name && (
                      <div className="space-y-0.5">
                        <dt className="text-xs text-muted-foreground">
                          {detail.method === 'SOLD'
                            ? t('disposals.detail.recipientSold')
                            : detail.method === 'DONATED'
                              ? t('disposals.detail.recipientDonated')
                              : t('disposals.detail.recipient')}
                        </dt>
                        <dd className="text-sm font-medium text-foreground">
                          {detail.recipient_name}
                        </dd>
                      </div>
                    )}

                    {canReadCost && (
                      <>
                        <div className="space-y-0.5">
                          <dt className="text-xs text-muted-foreground">
                            {t('disposals.detail.acquisitionCost')}
                          </dt>
                          <dd
                            data-testid="detail-acquisition-cost"
                            className="font-mono text-sm font-semibold text-foreground tabular-nums"
                          >
                            {detail.acquisition_cost ? formatCost(detail.acquisition_cost) : '—'}
                          </dd>
                        </div>

                        {detail.method === 'SOLD' && (
                          <div className="space-y-0.5">
                            <dt className="text-xs text-muted-foreground">
                              {t('disposals.detail.proceedsAmount')}
                            </dt>
                            <dd
                              data-testid="detail-proceeds-amount"
                              className="font-mono text-sm font-semibold text-foreground tabular-nums"
                            >
                              {detail.proceeds_amount ? formatCost(detail.proceeds_amount) : '—'}
                            </dd>
                          </div>
                        )}
                      </>
                    )}

                    <div className="space-y-0.5 sm:col-span-2">
                      <dt className="text-xs text-muted-foreground">
                        {t('disposals.detail.reason')}
                      </dt>
                      <dd className="text-sm text-foreground">{detail.reason}</dd>
                    </div>

                    {detail.submitted_at && (
                      <div className="space-y-0.5">
                        <dt className="text-xs text-muted-foreground">
                          {t('disposals.detail.submittedAt')}
                        </dt>
                        <dd className="text-xs text-foreground tabular-nums">
                          {formatDate(detail.submitted_at)}
                        </dd>
                      </div>
                    )}

                    {detail.approved_at && (
                      <div className="space-y-0.5">
                        <dt className="text-xs text-muted-foreground">
                          {t('disposals.detail.approvedAt')}
                        </dt>
                        <dd className="text-xs text-foreground tabular-nums">
                          {formatDate(detail.approved_at)}
                        </dd>
                      </div>
                    )}
                  </dl>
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
                {t('disposals.action.back')}
              </Button>
              <Button
                type="button"
                variant="destructive"
                disabled={busy}
                onClick={() => void handleCancelConfirm()}
                className="min-h-11 sm:min-h-9"
              >
                <XCircle className="size-4" aria-hidden="true" />
                {t('disposals.action.confirmCancel')}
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
                  {t('disposals.action.cancel')}
                </Button>
              )}
              {canSubmit && (
                <Button
                  type="button"
                  disabled={busy}
                  onClick={() => void handleSubmitForApproval()}
                  className="min-h-11 sm:min-h-9"
                >
                  <Send className="size-4" aria-hidden="true" />
                  {t('disposals.action.submit')}
                </Button>
              )}
              <Button
                type="button"
                variant="outline"
                disabled={busy}
                onClick={onClose}
                className="min-h-11 sm:min-h-9"
              >
                {t('disposals.action.close')}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function DisposalsPage({ token }: { token: string }) {
  const { locale, t } = useT()
  const isMobile = useIsMobile()
  const perms = usePermissions()

  const canMutate =
    perms.status === 'ready' &&
    (perms.held.has('asset.disposal.request') || perms.held.has('asset.manage'))
  const canReadCost = perms.status === 'ready' && perms.held.has('asset.cost.read')

  const [searchInput, setSearchInput] = useState('')
  const [debouncedQuery, setDebouncedQuery] = useState('')
  const [statusFilter, setStatusFilter] = useState<DisposalStatus | ''>('')
  const [methodFilter, setMethodFilter] = useState<DisposalMethod | ''>('')
  const [offset, setOffset] = useState(0)

  const [createOpen, setCreateOpen] = useState(false)
  const [detailTarget, setDetailTarget] = useState<{
    id: string
    initial?: Disposal | null
  } | null>(null)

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
      disposalApi.list(
        token,
        {
          q: debouncedQuery || undefined,
          status: statusFilter || undefined,
          method: methodFilter || undefined,
          limit: PAGE_SIZE,
          offset,
        },
        signal,
      ),
    [token, debouncedQuery, statusFilter, methodFilter, offset],
  )

  const [state, reload] = useLoad(loadList)

  const summary: DisposalSummary =
    state.kind === 'ok'
      ? state.data.summary
      : {
          total_draft: 0,
          total_pending: 0,
          total_approved: 0,
          total_rejected: 0,
        }

  const items = state.kind === 'ok' ? state.data.items : []
  const total = state.kind === 'ok' ? state.data.total : 0
  const hasFilters = Boolean(searchInput.trim() || statusFilter || methodFilter)

  const resetFilters = () => {
    setSearchInput('')
    setDebouncedQuery('')
    setStatusFilter('')
    setMethodFilter('')
    setOffset(0)
  }

  const columns: Column<Disposal>[] = useMemo(() => {
    const cols: Column<Disposal>[] = [
      {
        id: 'code',
        header: t('disposals.col.code'),
        cell: (row) => (
          <span className="inline-flex rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold text-foreground tabular-nums">
            {row.disposal_no}
          </span>
        ),
      },
      {
        id: 'asset',
        header: t('disposals.col.asset'),
        cell: (row) => (
          <div className="min-w-0 space-y-0.5">
            <p className="truncate text-sm font-medium text-foreground">
              <span className="font-mono text-xs font-semibold tabular-nums">
                {row.asset_code}
              </span>{' '}
              · {row.asset_name}
            </p>
            <p className="truncate text-xs text-muted-foreground">
              {row.site_name}
              {row.location_name ? ` › ${row.location_name}` : ''}
            </p>
          </div>
        ),
      },
      {
        id: 'method',
        header: t('disposals.col.method'),
        cell: (row) => (
          <span className="text-sm text-foreground">{formatDisposalMethod(row.method, locale)}</span>
        ),
      },
      {
        id: 'components',
        header: t('disposals.col.components'),
        cell: (row) =>
          row.component_count > 0 ? (
            <Badge variant="warning" className="gap-1">
              <Layers className="size-3" aria-hidden="true" />
              {t('disposals.col.componentCount', { count: row.component_count })}
            </Badge>
          ) : (
            <span className="text-xs text-muted-foreground">{t('disposals.col.noComponents')}</span>
          ),
      },
    ]

    if (canReadCost) {
      cols.push({
        id: 'cost',
        header: t('disposals.col.cost'),
        align: 'right',
        cell: (row) => (
          <div className="space-y-0.5 text-right font-mono tabular-nums">
            <p className="text-xs font-medium text-foreground">
              {row.acquisition_cost ? formatCost(row.acquisition_cost) : '—'}
            </p>
            {row.method === 'SOLD' && row.proceeds_amount && (
              <p className="text-[11px] text-muted-foreground">
                {t('disposals.col.proceedsLabel', { amount: formatCost(row.proceeds_amount) })}
              </p>
            )}
          </div>
        ),
      })
    }

    cols.push(
      {
        id: 'status',
        header: t('disposals.col.status'),
        cell: (row) => (
          <Badge variant={disposalStatusBadgeVariant(row.status)} dot>
            {formatDisposalStatus(row.status, locale)}
          </Badge>
        ),
      },
      {
        id: 'action',
        header: t('disposals.col.action'),
        align: 'right',
        cell: (row) => (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => setDetailTarget({ id: row.id, initial: row })}
            aria-label={`${t('disposals.action.detail')} ${row.disposal_no}`}
          >
            <Eye className="size-3.5" aria-hidden="true" />
            {t('disposals.action.detail')}
          </Button>
        ),
      },
    )

    return cols
  }, [t, locale, canReadCost])

  const draftTinted = summary.total_draft > 0
  const pendingTinted = summary.total_pending > 0
  const approvedTinted = summary.total_approved > 0
  const rejectedTinted = summary.total_rejected > 0

  return (
    <div className="space-y-5">
      {/* Page Header */}
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-1">
          <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">
            {t('disposals.page.title')}
          </h1>
          <p className="text-sm text-muted-foreground">{t('disposals.page.subtitle')}</p>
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
            {t('disposals.page.refresh')}
          </Button>
          {canMutate && (
            <Button
              type="button"
              variant="destructive"
              size="sm"
              onClick={() => setCreateOpen(true)}
              className="min-h-11 sm:min-h-9"
            >
              <Plus className="size-4" aria-hidden="true" />
              {t('disposals.page.createCta')}
            </Button>
          )}
        </div>
      </div>

      {/* Permanent Irreversible Danger Banner */}
      <Alert variant="destructive" data-testid="disposal-danger-banner">
        <TriangleAlert className="size-4" aria-hidden="true" />
        <AlertDescription>
          <strong className="font-semibold">{t('disposals.banner.title')}</strong>{' '}
          {t('disposals.banner.body')}
        </AlertDescription>
      </Alert>

      {/* 4 KPI Summary Cards */}
      <section
        aria-label={t('disposals.kpi.groupAria')}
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
              {t('disposals.kpi.draft')}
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
            pendingTinted
              ? 'border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] text-[var(--status-warning-fg)]'
              : 'border-border bg-card text-foreground',
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className={cn(
                'text-xs font-medium',
                pendingTinted ? 'text-[var(--status-warning-fg)]' : 'text-muted-foreground',
              )}
            >
              {t('disposals.kpi.pending')}
            </span>
            <Clock
              className={cn(
                'size-4',
                pendingTinted ? 'text-[var(--status-warning-fg)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p className="mt-2 font-mono text-2xl font-bold tabular-nums" data-testid="kpi-pending">
            {summary.total_pending}
          </p>
        </div>

        <div
          className={cn(
            'rounded-lg border p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]',
            approvedTinted
              ? 'border-[var(--status-danger-border)] bg-[var(--status-danger-bg)] text-[var(--status-danger-fg)]'
              : 'border-border bg-card text-foreground',
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className={cn(
                'text-xs font-medium',
                approvedTinted ? 'text-[var(--status-danger-fg)]' : 'text-muted-foreground',
              )}
            >
              {t('disposals.kpi.approved')}
            </span>
            <Trash2
              className={cn(
                'size-4',
                approvedTinted ? 'text-[var(--status-danger-fg)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p className="mt-2 font-mono text-2xl font-bold tabular-nums" data-testid="kpi-approved">
            {summary.total_approved}
          </p>
        </div>

        <div
          className={cn(
            'rounded-lg border p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]',
            rejectedTinted
              ? 'border-[var(--status-info-border)] bg-[var(--status-info-bg)] text-[var(--status-info-fg)]'
              : 'border-border bg-card text-foreground',
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className={cn(
                'text-xs font-medium',
                rejectedTinted ? 'text-[var(--status-info-fg)]' : 'text-muted-foreground',
              )}
            >
              {t('disposals.kpi.rejected')}
            </span>
            <Ban
              className={cn(
                'size-4',
                rejectedTinted ? 'text-[var(--status-info-fg)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p className="mt-2 font-mono text-2xl font-bold tabular-nums" data-testid="kpi-rejected">
            {summary.total_rejected}
          </p>
        </div>
      </section>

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
              placeholder={t('disposals.filter.searchPlaceholder')}
              aria-label={t('disposals.filter.searchAria')}
              className="min-h-11 pl-9 text-base sm:min-h-9 sm:text-sm"
            />
          </div>

          <Select
            value={statusFilter || ALL_VALUE}
            onValueChange={(v) => {
              setStatusFilter(v === ALL_VALUE ? '' : (v as DisposalStatus))
              setOffset(0)
            }}
          >
            <SelectTrigger
              aria-label={t('disposals.filter.statusLabel')}
              className="min-h-11 w-[180px] sm:min-h-9"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL_VALUE}>{t('disposals.filter.statusAll')}</SelectItem>
              {DISPOSAL_STATUSES.map((st) => (
                <SelectItem key={st} value={st}>
                  {formatDisposalStatus(st, locale)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <Select
            value={methodFilter || ALL_VALUE}
            onValueChange={(v) => {
              setMethodFilter(v === ALL_VALUE ? '' : (v as DisposalMethod))
              setOffset(0)
            }}
          >
            <SelectTrigger
              aria-label={t('disposals.filter.methodLabel')}
              className="min-h-11 w-[160px] sm:min-h-9"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL_VALUE}>{t('disposals.filter.methodAll')}</SelectItem>
              {DISPOSAL_METHODS.map((m) => (
                <SelectItem key={m} value={m}>
                  {formatDisposalMethod(m, locale)}
                </SelectItem>
              ))}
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
              {t('disposals.filter.reset')}
            </Button>
          )}
        </div>

        <span className="text-xs text-muted-foreground">
          {t('disposals.page.count', { count: total })}
        </span>
      </div>

      {/* Content */}
      {state.kind === 'loading' ? (
        <div className="space-y-2" role="status" aria-label={t('disposals.page.loading')}>
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-16 w-full" />
          <Skeleton className="h-16 w-full" />
        </div>
      ) : state.kind === 'error' ? (
        <LoadStatus state={state} onRetry={reload} />
      ) : isMobile ? (
        items.length === 0 ? (
          <div className="rounded-lg border border-border bg-card px-4 py-10 text-center text-sm text-muted-foreground">
            {hasFilters ? t('disposals.page.emptyFiltered') : t('disposals.page.empty')}
          </div>
        ) : (
          <div className="space-y-3" data-testid="disposals-mobile-list">
            {items.map((row) => (
              <article
                key={row.id}
                className="space-y-3 rounded-lg border border-border bg-card p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]"
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold text-foreground tabular-nums">
                    {row.disposal_no}
                  </span>
                  <Badge variant={disposalStatusBadgeVariant(row.status)} dot>
                    {formatDisposalStatus(row.status, locale)}
                  </Badge>
                </div>

                <div className="space-y-1">
                  <p className="text-sm font-semibold text-foreground">
                    <span className="font-mono text-xs tabular-nums">{row.asset_code}</span> ·{' '}
                    {row.asset_name}
                  </p>
                  <p className="text-xs text-muted-foreground">
                    {row.site_name}
                    {row.location_name ? ` › ${row.location_name}` : ''}
                  </p>
                </div>

                <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-medium text-foreground">
                      {formatDisposalMethod(row.method, locale)}
                    </span>
                    {row.component_count > 0 && (
                      <Badge variant="warning" className="gap-1 px-1.5 py-0 text-[11px]">
                        <Layers className="size-3" aria-hidden="true" />
                        {t('disposals.col.componentCount', { count: row.component_count })}
                      </Badge>
                    )}
                  </div>
                  {canReadCost && (
                    <span className="font-mono font-semibold text-foreground tabular-nums">
                      {row.acquisition_cost ? formatCost(row.acquisition_cost) : '—'}
                    </span>
                  )}
                </div>

                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="min-h-11 w-full"
                  onClick={() => setDetailTarget({ id: row.id, initial: row })}
                  aria-label={`${t('disposals.action.detail')} ${row.disposal_no}`}
                >
                  <Eye className="size-4" aria-hidden="true" />
                  {t('disposals.action.detail')}
                </Button>
              </article>
            ))}
          </div>
        )
      ) : items.length === 0 ? (
        <div className="rounded-lg border border-border bg-card px-4 py-10 text-center text-sm text-muted-foreground">
          {hasFilters ? t('disposals.page.emptyFiltered') : t('disposals.page.empty')}
        </div>
      ) : (
        <DataTable
          caption={t('disposals.page.tableCaption')}
          rows={items}
          rowKey={(r) => r.id}
          columns={columns}
        />
      )}

      {total > PAGE_SIZE && (
        <Pager offset={offset} pageSize={PAGE_SIZE} total={total} onChange={setOffset} />
      )}

      {/* Create Modal */}
      <DisposalFormModal
        open={createOpen}
        onOpenChange={setCreateOpen}
        token={token}
        onCreated={(created) => {
          reload()
          setDetailTarget({ id: created.id, initial: created })
        }}
      />

      {/* Detail Modal */}
      <DisposalDetailModal
        disposalId={detailTarget?.id ?? null}
        initialDisposal={detailTarget?.initial}
        token={token}
        canMutate={canMutate}
        canReadCost={canReadCost}
        onClose={() => setDetailTarget(null)}
        onChanged={reload}
      />
    </div>
  )
}
