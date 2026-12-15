import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  AlertCircle,
  ArrowRight,
  Check,
  CheckCircle2,
  Clock,
  Eye,
  Info,
  Layers,
  PackageCheck,
  Plus,
  RefreshCw,
  Search,
  Send,
  Truck,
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
import { FieldRequirement, Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { useToast } from '@/components/ui/toast'
import { useLoad } from '@/components/useLoad'
import { useT } from '@/i18n'
import { cn } from '@/lib/utils'
import { ApiError } from '@/org/api'
import { useIsMobile } from '@/shell/hooks'
import { usePermissions } from '@/shell/permState'
import { configApi, type Condition } from '@/tenantconfig/api'

import {
  formatTransferStatus,
  TRANSFER_STATUSES,
  transferApi,
  transferErrorMessage,
  transferStatusBadgeVariant,
  type ReceiveLineConditionInput,
  type ShipLineConditionInput,
  type Transfer,
  type TransferDetail,
  type TransferStatus,
  type TransferSummary,
} from './api'
import { TransferFormModal } from './TransferFormModal'

const PAGE_SIZE = 25
const ALL_STATUS = '__all__'
const NO_CONDITION = '__none__'

interface StepperStage {
  key: TransferStatus
  labelKey: string
  descKey: string
}

const STEPPER_STAGES: readonly StepperStage[] = [
  { key: 'DRAFT', labelKey: 'transfers.stepper.draft', descKey: 'transfers.stepper.draftDesc' },
  {
    key: 'DIAJUKAN',
    labelKey: 'transfers.stepper.submitted',
    descKey: 'transfers.stepper.submittedDesc',
  },
  {
    key: 'DISETUJUI',
    labelKey: 'transfers.stepper.approved',
    descKey: 'transfers.stepper.approvedDesc',
  },
  {
    key: 'DALAM_PERJALANAN',
    labelKey: 'transfers.stepper.inTransit',
    descKey: 'transfers.stepper.inTransitDesc',
  },
  {
    key: 'DITERIMA',
    labelKey: 'transfers.stepper.received',
    descKey: 'transfers.stepper.receivedDesc',
  },
]

function stageIndexForStatus(status: TransferStatus): number {
  switch (status) {
    case 'DRAFT':
      return 0
    case 'DIAJUKAN':
      return 1
    case 'DISETUJUI':
      return 2
    case 'DALAM_PERJALANAN':
      return 3
    case 'DITERIMA':
      return 4
    case 'DITOLAK':
      return 1
    case 'DIBATALKAN':
      return -1
  }
}

function TransferStepper({ status }: { status: TransferStatus }) {
  const { locale, t } = useT()
  const activeIdx = stageIndexForStatus(status)
  const isRejected = status === 'DITOLAK'
  const isCancelled = status === 'DIBATALKAN'

  return (
    <div className="space-y-2">
      <ol
        aria-label={t('transfers.stepper.aria')}
        data-testid="transfer-stepper"
        className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-5"
      >
        {STEPPER_STAGES.map((stage, idx) => {
          const isDone =
            !isCancelled &&
            (status === 'DITERIMA' ? true : idx < activeIdx)
          const isCurrent = !isCancelled && !isRejected && status !== 'DITERIMA' && idx === activeIdx
          const isRejectedStep = isRejected && idx === activeIdx

          return (
            <li
              key={stage.key}
              aria-current={isCurrent || isRejectedStep ? 'step' : undefined}
              className={cn(
                'flex items-start gap-2.5 rounded-md border px-2.5 py-2 transition-colors lg:flex-col lg:gap-1.5',
                isDone &&
                  'border-[var(--status-success-border)] bg-[var(--status-success-bg)] text-[var(--status-success-fg)]',
                isCurrent &&
                  'border-primary bg-[var(--accent)] text-primary',
                isRejectedStep &&
                  'border-[var(--status-danger-border)] bg-[var(--status-danger-bg)] text-[var(--status-danger-fg)]',
                !isDone && !isCurrent && !isRejectedStep && 'border-border bg-muted/30 text-muted-foreground',
              )}
            >
              <span
                className={cn(
                  'inline-flex size-6 shrink-0 items-center justify-center rounded-full font-mono text-xs font-semibold tabular-nums',
                  isDone && 'bg-[var(--status-success-fg)] text-white',
                  isCurrent && 'bg-primary text-primary-foreground',
                  isRejectedStep && 'bg-[var(--status-danger-fg)] text-white',
                  !isDone && !isCurrent && !isRejectedStep && 'border border-border bg-card text-muted-foreground',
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
          {t('transfers.stepper.progress', {
            current: activeIdx + 1,
            status: formatTransferStatus(status, locale),
          })}
        </p>
      )}
    </div>
  )
}

type DetailPanelMode = 'view' | 'ship' | 'receive' | 'cancel'

interface TransferDetailModalProps {
  transferId: string | null
  initialTransfer?: Transfer | null
  token: string
  canMutate: boolean
  onClose: () => void
  onChanged: () => void
}

function TransferDetailModal({
  transferId,
  initialTransfer,
  token,
  canMutate,
  onClose,
  onChanged,
}: TransferDetailModalProps) {
  if (!transferId) return null
  return (
    <TransferDetailModalInner
      key={transferId}
      transferId={transferId}
      initialTransfer={initialTransfer}
      token={token}
      canMutate={canMutate}
      onClose={onClose}
      onChanged={onChanged}
    />
  )
}

function TransferDetailModalInner({
  transferId,
  initialTransfer,
  token,
  canMutate,
  onClose,
  onChanged,
}: Omit<TransferDetailModalProps, 'transferId'> & { transferId: string }) {
  const { locale, t, formatDate } = useT()
  const { toast } = useToast()

  const [detailState, setDetailState] = useState<{
    seq: number
    detail: TransferDetail | null
    error: unknown
  }>({ seq: -1, detail: null, error: null })
  const [reloadSeq, setReloadSeq] = useState(0)

  const [mode, setMode] = useState<DetailPanelMode>('view')
  const [busy, setBusy] = useState(false)
  const [actionError, setActionError] = useState('')

  const [conditions, setConditions] = useState<Condition[]>([])

  // Ship form state
  const [shippingRef, setShippingRef] = useState('')
  const [shipConditions, setShipConditions] = useState<Record<string, string>>({})

  // Receive form state
  const [handoverNotes, setHandoverNotes] = useState('')
  const [receiveConditions, setReceiveConditions] = useState<Record<string, string>>({})
  const [receiveLineNotes, setReceiveLineNotes] = useState<Record<string, string>>({})

  const detail = detailState.detail
  const loadError = detailState.error
  const loading = detailState.seq !== reloadSeq

  const setDetail = useCallback((next: TransferDetail) => {
    setDetailState((prev) => ({ ...prev, detail: next, error: null }))
  }, [])

  useEffect(() => {
    const ctrl = new AbortController()
    const currentSeq = reloadSeq

    transferApi
      .get(token, transferId, ctrl.signal)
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
  }, [transferId, token, reloadSeq])

  // Load conditions when opening ship or receive sub-panel
  useEffect(() => {
    if (mode !== 'ship' && mode !== 'receive') return
    if (conditions.length > 0) return
    const ctrl = new AbortController()
    configApi
      .listConditions(token, ctrl.signal)
      .then((list) => {
        if (!ctrl.signal.aborted) setConditions(list.filter((c) => c.is_active))
      })
      .catch(() => {
        // Optional reference data; ignore errors if caller lacks config access.
      })
    return () => ctrl.abort()
  }, [mode, token, conditions.length])

  const openShipForm = () => {
    if (!detail) return
    setShippingRef(detail.shipping_ref || '')
    const condMap: Record<string, string> = {}
    for (const ln of detail.lines) {
      condMap[ln.asset_id] = ln.shipped_condition_id ?? ''
    }
    setShipConditions(condMap)
    setActionError('')
    setMode('ship')
  }

  const openReceiveForm = () => {
    if (!detail) return
    setHandoverNotes(detail.handover_notes || '')
    const condMap: Record<string, string> = {}
    const notesMap: Record<string, string> = {}
    for (const ln of detail.lines) {
      condMap[ln.asset_id] = ln.received_condition_id ?? ln.shipped_condition_id ?? ''
      notesMap[ln.asset_id] = ln.notes || ''
    }
    setReceiveConditions(condMap)
    setReceiveLineNotes(notesMap)
    setActionError('')
    setMode('receive')
  }

  const handleActionError = (err: unknown, failTitleKey: string) => {
    const msg = transferErrorMessage(err, locale)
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
      const updated = await transferApi.submit(token, detail.id, detail.version)
      setDetail(updated)
      toast({
        title: t('transfers.toast.submittedTitle'),
        description: t('transfers.toast.submittedDesc', { code: updated.transfer_no }),
        variant: 'success',
      })
      onChanged()
    } catch (err) {
      handleActionError(err, 'transfers.toast.submitFailTitle')
    } finally {
      setBusy(false)
    }
  }

  const handleShipConfirm = async (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (!detail || busy) return
    setBusy(true)
    setActionError('')
    try {
      const line_conditions: ShipLineConditionInput[] = detail.lines
        .filter((ln) => Boolean(shipConditions[ln.asset_id]))
        .map((ln) => ({
          asset_id: ln.asset_id,
          shipped_condition_id: shipConditions[ln.asset_id] || null,
        }))

      const updated = await transferApi.ship(token, detail.id, {
        version: detail.version,
        shipping_ref: shippingRef.trim() || undefined,
        line_conditions: line_conditions.length > 0 ? line_conditions : undefined,
      })
      setDetail(updated)
      setMode('view')
      toast({
        title: t('transfers.toast.shippedTitle'),
        description: t('transfers.toast.shippedDesc', { code: updated.transfer_no }),
        variant: 'success',
      })
      onChanged()
    } catch (err) {
      handleActionError(err, 'transfers.toast.shipFailTitle')
    } finally {
      setBusy(false)
    }
  }

  const handleReceiveConfirm = async (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (!detail || busy) return
    setBusy(true)
    setActionError('')
    try {
      const line_conditions: ReceiveLineConditionInput[] = detail.lines
        .filter((ln) => Boolean(receiveConditions[ln.asset_id] || receiveLineNotes[ln.asset_id]?.trim()))
        .map((ln) => ({
          asset_id: ln.asset_id,
          received_condition_id: receiveConditions[ln.asset_id] || null,
          notes: receiveLineNotes[ln.asset_id]?.trim() || undefined,
        }))

      const updated = await transferApi.receive(token, detail.id, {
        version: detail.version,
        handover_notes: handoverNotes.trim() || undefined,
        line_conditions: line_conditions.length > 0 ? line_conditions : undefined,
      })
      setDetail(updated)
      setMode('view')
      toast({
        title: t('transfers.toast.receivedTitle'),
        description: t('transfers.toast.receivedDesc', { code: updated.transfer_no }),
        variant: 'success',
      })
      onChanged()
    } catch (err) {
      handleActionError(err, 'transfers.toast.receiveFailTitle')
    } finally {
      setBusy(false)
    }
  }

  const handleCancelConfirm = async () => {
    if (!detail || busy) return
    setBusy(true)
    setActionError('')
    try {
      const updated = await transferApi.cancel(token, detail.id, detail.version)
      setDetail(updated)
      setMode('view')
      toast({
        title: t('transfers.toast.cancelledTitle'),
        description: t('transfers.toast.cancelledDesc', { code: updated.transfer_no }),
        variant: 'success',
      })
      onChanged()
    } catch (err) {
      handleActionError(err, 'transfers.toast.cancelFailTitle')
    } finally {
      setBusy(false)
    }
  }

  const headerData = detail ?? initialTransfer
  const canSubmit = canMutate && detail && (detail.status === 'DRAFT' || detail.status === 'DITOLAK')
  const canShip = canMutate && detail && detail.status === 'DISETUJUI'
  const canReceive = canMutate && detail && detail.status === 'DALAM_PERJALANAN'
  const canCancel =
    canMutate &&
    detail &&
    (detail.status === 'DRAFT' || detail.status === 'DITOLAK' || detail.status === 'DISETUJUI')

  return (
    <Dialog open onOpenChange={(open) => (!open && !busy ? onClose() : undefined)}>
      <DialogContent className="flex max-h-[90vh] flex-col overflow-hidden sm:max-w-4xl">
        <DialogHeader>
          <div className="flex flex-wrap items-center gap-2 pr-6">
            {headerData && (
              <span className="rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold text-foreground tabular-nums">
                {headerData.transfer_no}
              </span>
            )}
            <DialogTitle className="text-base">{t('transfers.detail.title')}</DialogTitle>
            {headerData && (
              <Badge variant={transferStatusBadgeVariant(headerData.status)} dot>
                {formatTransferStatus(headerData.status, locale)}
              </Badge>
            )}
          </div>
          <DialogDescription>
            {headerData
              ? `${headerData.from_site_name} → ${headerData.to_site_name} · ${headerData.to_location_name}`
              : t('transfers.detail.loading')}
          </DialogDescription>
        </DialogHeader>

        <div className="flex-1 space-y-5 overflow-y-auto pr-1">
          {loading && !detail ? (
            <div className="space-y-3" role="status" aria-label={t('transfers.detail.loading')}>
              <Skeleton className="h-16 w-full" />
              <Skeleton className="h-24 w-full" />
              <Skeleton className="h-32 w-full" />
            </div>
          ) : loadError ? (
            <Alert variant="destructive">
              <AlertCircle className="size-4" aria-hidden="true" />
              <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
                <span>{transferErrorMessage(loadError, locale)}</span>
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
              {/* 5-Stage Visual Stepper */}
              <TransferStepper status={detail.status} />

              {detail.status === 'DITOLAK' && (
                <Alert variant="destructive">
                  <AlertCircle className="size-4" aria-hidden="true" />
                  <AlertDescription>{t('transfers.detail.rejectedNotice')}</AlertDescription>
                </Alert>
              )}

              {detail.status === 'DIBATALKAN' && (
                <Alert>
                  <Info className="size-4" aria-hidden="true" />
                  <AlertDescription>{t('transfers.detail.cancelledNotice')}</AlertDescription>
                </Alert>
              )}

              {actionError && (
                <Alert variant="destructive">
                  <AlertCircle className="size-4" aria-hidden="true" />
                  <AlertDescription>{actionError}</AlertDescription>
                </Alert>
              )}

              {mode === 'ship' ? (
                <form
                  id="transfer-ship-form"
                  onSubmit={handleShipConfirm}
                  className="space-y-4 rounded-lg border border-border bg-muted/20 p-4"
                >
                  <div>
                    <h3 className="text-sm font-semibold text-foreground">
                      {t('transfers.ship.title')}
                    </h3>
                    <p className="text-xs text-muted-foreground">{t('transfers.ship.desc')}</p>
                  </div>

                  <div className="space-y-1.5">
                    <Label htmlFor="ship-ref">
                      {t('transfers.ship.shippingRef')}
                      <FieldRequirement />
                    </Label>
                    <Input
                      id="ship-ref"
                      value={shippingRef}
                      onChange={(e) => setShippingRef(e.target.value)}
                      placeholder={t('transfers.ship.shippingRefPlaceholder')}
                      className="min-h-11 sm:min-h-9"
                    />
                  </div>

                  {conditions.length > 0 && (
                    <div className="space-y-2">
                      <p className="text-xs font-semibold text-foreground">
                        {t('transfers.ship.conditionsTitle')}
                      </p>
                      <div className="space-y-2">
                        {detail.lines.map((ln) => (
                          <div
                            key={ln.id}
                            className="flex flex-col gap-2 rounded-md border border-border bg-card p-3 sm:flex-row sm:items-center sm:justify-between"
                          >
                            <div className="min-w-0">
                              <p className="truncate text-xs font-semibold text-foreground">
                                <span className="font-mono tabular-nums">{ln.asset_code}</span> ·{' '}
                                {ln.asset_name}
                              </p>
                              <p className="truncate text-[11px] text-muted-foreground">
                                {ln.from_location_name}
                              </p>
                            </div>
                            <Select
                              value={shipConditions[ln.asset_id] || NO_CONDITION}
                              onValueChange={(v) =>
                                setShipConditions((prev) => ({
                                  ...prev,
                                  [ln.asset_id]: v === NO_CONDITION ? '' : v,
                                }))
                              }
                            >
                              <SelectTrigger
                                aria-label={`${t('transfers.detail.shippedCondition')} ${ln.asset_code}`}
                                className="min-h-11 w-full sm:min-h-9 sm:w-52"
                              >
                                <SelectValue placeholder={t('transfers.ship.conditionPlaceholder')} />
                              </SelectTrigger>
                              <SelectContent>
                                <SelectItem value={NO_CONDITION}>
                                  {t('transfers.ship.noChange')}
                                </SelectItem>
                                {conditions.map((c) => (
                                  <SelectItem key={c.id} value={c.id}>
                                    {c.name}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                          </div>
                        ))}
                      </div>
                    </div>
                  )}
                </form>
              ) : mode === 'receive' ? (
                <form
                  id="transfer-receive-form"
                  onSubmit={handleReceiveConfirm}
                  className="space-y-4 rounded-lg border border-border bg-muted/20 p-4"
                >
                  <div>
                    <h3 className="text-sm font-semibold text-foreground">
                      {t('transfers.receive.title')}
                    </h3>
                    <p className="text-xs text-muted-foreground">{t('transfers.receive.desc')}</p>
                  </div>

                  <Alert>
                    <Info className="size-4" aria-hidden="true" />
                    <AlertDescription>{t('transfers.detail.receiveNotice')}</AlertDescription>
                  </Alert>

                  <div className="space-y-1.5">
                    <Label htmlFor="receive-handover-notes">
                      {t('transfers.receive.handoverNotes')}
                      <FieldRequirement />
                    </Label>
                    <Textarea
                      id="receive-handover-notes"
                      rows={3}
                      value={handoverNotes}
                      onChange={(e) => setHandoverNotes(e.target.value)}
                      placeholder={t('transfers.receive.handoverNotesPlaceholder')}
                    />
                  </div>

                  <div className="space-y-2">
                    <p className="text-xs font-semibold text-foreground">
                      {t('transfers.receive.conditionsTitle')}
                    </p>
                    <div className="space-y-2">
                      {detail.lines.map((ln) => (
                        <div
                          key={ln.id}
                          className="space-y-2 rounded-md border border-border bg-card p-3"
                        >
                          <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                            <div className="min-w-0">
                              <p className="truncate text-xs font-semibold text-foreground">
                                <span className="font-mono tabular-nums">{ln.asset_code}</span> ·{' '}
                                {ln.asset_name}
                              </p>
                              {ln.shipped_condition_name && (
                                <p className="text-[11px] text-muted-foreground">
                                  {t('transfers.detail.shippedCondition')}: {ln.shipped_condition_name}
                                </p>
                              )}
                            </div>
                            {conditions.length > 0 && (
                              <Select
                                value={receiveConditions[ln.asset_id] || NO_CONDITION}
                                onValueChange={(v) =>
                                  setReceiveConditions((prev) => ({
                                    ...prev,
                                    [ln.asset_id]: v === NO_CONDITION ? '' : v,
                                  }))
                                }
                              >
                                <SelectTrigger
                                  aria-label={`${t('transfers.detail.receivedCondition')} ${ln.asset_code}`}
                                  className="min-h-11 w-full sm:min-h-9 sm:w-52"
                                >
                                  <SelectValue
                                    placeholder={t('transfers.ship.conditionPlaceholder')}
                                  />
                                </SelectTrigger>
                                <SelectContent>
                                  <SelectItem value={NO_CONDITION}>
                                    {t('transfers.ship.noChange')}
                                  </SelectItem>
                                  {conditions.map((c) => (
                                    <SelectItem key={c.id} value={c.id}>
                                      {c.name}
                                    </SelectItem>
                                  ))}
                                </SelectContent>
                              </Select>
                            )}
                          </div>
                          <Input
                            value={receiveLineNotes[ln.asset_id] ?? ''}
                            onChange={(e) =>
                              setReceiveLineNotes((prev) => ({
                                ...prev,
                                [ln.asset_id]: e.target.value,
                              }))
                            }
                            aria-label={`${t('transfers.receive.lineNotePlaceholder')} ${ln.asset_code}`}
                            placeholder={t('transfers.receive.lineNotePlaceholder')}
                            className="min-h-11 text-base sm:min-h-9 sm:text-sm"
                          />
                        </div>
                      ))}
                    </div>
                  </div>
                </form>
              ) : mode === 'cancel' ? (
                <div className="space-y-3 rounded-lg border border-[var(--status-danger-border)] bg-[var(--status-danger-bg)] p-4 text-[var(--status-danger-fg)]">
                  <p className="text-sm font-semibold">
                    {t('transfers.detail.cancelConfirmTitle')}
                  </p>
                  <p className="text-xs">
                    {t('transfers.detail.cancelConfirmDesc', { code: detail.transfer_no })}
                  </p>
                </div>
              ) : (
                <>
                  {/* Origin -> Destination Route Card */}
                  <div
                    data-testid="transfer-route-card"
                    className="grid items-center gap-3 rounded-lg border border-border bg-muted/30 p-4 sm:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)]"
                  >
                    <div className="min-w-0 space-y-1">
                      <span className="text-[11px] font-semibold tracking-wide text-muted-foreground uppercase">
                        {t('transfers.detail.originTitle')}
                      </span>
                      <p className="text-sm font-semibold text-foreground">
                        {detail.from_site_code ? `${detail.from_site_code} · ` : ''}
                        {detail.from_site_name}
                      </p>
                      {detail.department_name && (
                        <p className="text-xs text-muted-foreground">{detail.department_name}</p>
                      )}
                    </div>

                    <div
                      className="flex size-8 items-center justify-center rounded-full border border-border bg-card text-primary"
                      aria-hidden="true"
                    >
                      <ArrowRight className="size-4" />
                    </div>

                    <div className="min-w-0 space-y-1">
                      <span className="text-[11px] font-semibold tracking-wide text-muted-foreground uppercase">
                        {t('transfers.detail.destTitle')}
                      </span>
                      <p className="text-sm font-semibold text-foreground">
                        {detail.to_site_code ? `${detail.to_site_code} · ` : ''}
                        {detail.to_site_name} › {detail.to_location_name}
                      </p>
                      <div className="space-y-0.5 text-xs text-muted-foreground">
                        {detail.to_department_name && (
                          <p>
                            {t('transfers.detail.destDept')}: {detail.to_department_name}
                          </p>
                        )}
                        {detail.to_custodian_name && (
                          <p>
                            {t('transfers.detail.destCustodian')}: {detail.to_custodian_name}
                          </p>
                        )}
                      </div>
                    </div>
                  </div>

                  {/* Metadata Grid */}
                  <dl className="grid gap-3 rounded-lg border border-border bg-card p-4 sm:grid-cols-2">
                    <div className="space-y-0.5">
                      <dt className="text-xs text-muted-foreground">
                        {t('transfers.detail.requester')}
                      </dt>
                      <dd className="text-sm font-medium text-foreground">
                        {detail.requested_by_name || '—'}
                      </dd>
                    </div>

                    <div className="space-y-0.5">
                      <dt className="text-xs text-muted-foreground">
                        {t('transfers.detail.shippingRef')}
                      </dt>
                      <dd className="font-mono text-sm font-medium text-foreground tabular-nums">
                        {detail.shipping_ref || '—'}
                      </dd>
                    </div>

                    <div className="space-y-0.5 sm:col-span-2">
                      <dt className="text-xs text-muted-foreground">
                        {t('transfers.detail.reason')}
                      </dt>
                      <dd className="text-sm text-foreground">{detail.reason}</dd>
                    </div>

                    {detail.handover_notes && (
                      <div className="space-y-0.5 sm:col-span-2">
                        <dt className="text-xs text-muted-foreground">
                          {t('transfers.detail.handoverNotes')}
                        </dt>
                        <dd className="text-sm text-foreground">{detail.handover_notes}</dd>
                      </div>
                    )}

                    {detail.shipped_at && (
                      <div className="space-y-0.5">
                        <dt className="text-xs text-muted-foreground">
                          {t('transfers.stepper.inTransit')}
                        </dt>
                        <dd className="text-xs text-foreground">
                          {t('transfers.detail.shippedInfo', {
                            by: detail.shipped_by_name || '—',
                            at: formatDate(detail.shipped_at),
                          })}
                        </dd>
                      </div>
                    )}

                    {detail.received_at && (
                      <div className="space-y-0.5">
                        <dt className="text-xs text-muted-foreground">
                          {t('transfers.stepper.received')}
                        </dt>
                        <dd className="text-xs text-foreground">
                          {t('transfers.detail.receivedInfo', {
                            by: detail.received_by_name || '—',
                            at: formatDate(detail.received_at),
                          })}
                        </dd>
                      </div>
                    )}
                  </dl>

                  {/* Asset Lines */}
                  <div className="space-y-2">
                    <h3 className="text-sm font-semibold text-foreground">
                      {t('transfers.detail.linesTitle', { count: detail.lines.length })}
                    </h3>
                    <ul className="divide-y divide-[var(--border-subtle)] rounded-lg border border-border bg-card">
                      {detail.lines.map((ln) => (
                        <li key={ln.id} className="space-y-1.5 p-3">
                          <div className="flex flex-wrap items-center justify-between gap-2">
                            <div className="flex flex-wrap items-center gap-2">
                              <span className="rounded-sm border border-border bg-muted/60 px-1.5 py-0.5 font-mono text-xs font-semibold text-foreground tabular-nums">
                                {ln.asset_code}
                              </span>
                              <span className="text-sm font-medium text-foreground">
                                {ln.asset_name}
                              </span>
                            </div>
                            {ln.component_count > 0 && (
                              <Badge variant="info">
                                <Layers className="size-3" aria-hidden="true" />
                                {t('transfers.detail.componentsBadge', {
                                  count: ln.component_count,
                                })}
                              </Badge>
                            )}
                          </div>

                          <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
                            <span>
                              {t('transfers.detail.originLocation')}: {ln.from_location_name}
                            </span>
                            {ln.from_department_name && (
                              <span>
                                {t('transfers.detail.originDept')}: {ln.from_department_name}
                              </span>
                            )}
                            {ln.from_custodian_name && (
                              <span>
                                {t('transfers.detail.originCustodian')}: {ln.from_custodian_name}
                              </span>
                            )}
                          </div>

                          {(ln.shipped_condition_name || ln.received_condition_name || ln.notes) && (
                            <div className="flex flex-wrap items-center gap-2 pt-0.5">
                              {ln.shipped_condition_name && (
                                <Badge variant="neutral">
                                  {t('transfers.detail.shippedCondition')}:{' '}
                                  {ln.shipped_condition_name}
                                </Badge>
                              )}
                              {ln.received_condition_name && (
                                <Badge variant="success">
                                  {t('transfers.detail.receivedCondition')}:{' '}
                                  {ln.received_condition_name}
                                </Badge>
                              )}
                              {ln.notes && (
                                <span className="text-xs text-muted-foreground">{ln.notes}</span>
                              )}
                            </div>
                          )}
                        </li>
                      ))}
                    </ul>
                  </div>
                </>
              )}
            </>
          ) : null}
        </div>

        <DialogFooter className="flex-wrap gap-2 border-t border-border pt-3">
          {mode === 'ship' ? (
            <>
              <Button
                type="button"
                variant="outline"
                disabled={busy}
                onClick={() => {
                  setMode('view')
                  setActionError('')
                }}
                className="min-h-11 sm:min-h-9"
              >
                {t('transfers.action.back')}
              </Button>
              <Button
                type="submit"
                form="transfer-ship-form"
                disabled={busy}
                className="min-h-11 sm:min-h-9"
              >
                <Truck className="size-4" aria-hidden="true" />
                {t('transfers.action.confirmShip')}
              </Button>
            </>
          ) : mode === 'receive' ? (
            <>
              <Button
                type="button"
                variant="outline"
                disabled={busy}
                onClick={() => {
                  setMode('view')
                  setActionError('')
                }}
                className="min-h-11 sm:min-h-9"
              >
                {t('transfers.action.back')}
              </Button>
              <Button
                type="submit"
                form="transfer-receive-form"
                disabled={busy}
                className="min-h-11 sm:min-h-9"
              >
                <PackageCheck className="size-4" aria-hidden="true" />
                {t('transfers.action.confirmReceive')}
              </Button>
            </>
          ) : mode === 'cancel' ? (
            <>
              <Button
                type="button"
                variant="outline"
                disabled={busy}
                onClick={() => {
                  setMode('view')
                  setActionError('')
                }}
                className="min-h-11 sm:min-h-9"
              >
                {t('transfers.action.back')}
              </Button>
              <Button
                type="button"
                variant="destructive"
                disabled={busy}
                onClick={() => void handleCancelConfirm()}
                className="min-h-11 sm:min-h-9"
              >
                <XCircle className="size-4" aria-hidden="true" />
                {t('transfers.action.confirmCancel')}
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
                    setMode('cancel')
                  }}
                  className="min-h-11 text-destructive hover:text-destructive sm:min-h-9"
                >
                  <XCircle className="size-4" aria-hidden="true" />
                  {t('transfers.action.cancel')}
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
                  {t('transfers.action.submit')}
                </Button>
              )}
              {canShip && (
                <Button
                  type="button"
                  disabled={busy}
                  onClick={openShipForm}
                  className="min-h-11 sm:min-h-9"
                >
                  <Truck className="size-4" aria-hidden="true" />
                  {t('transfers.action.ship')}
                </Button>
              )}
              {canReceive && (
                <Button
                  type="button"
                  disabled={busy}
                  onClick={openReceiveForm}
                  className="min-h-11 sm:min-h-9"
                >
                  <PackageCheck className="size-4" aria-hidden="true" />
                  {t('transfers.action.receive')}
                </Button>
              )}
              <Button
                type="button"
                variant="outline"
                disabled={busy}
                onClick={onClose}
                className="min-h-11 sm:min-h-9"
              >
                {t('transfers.action.close')}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function TransfersPage({ token }: { token: string }) {
  const { locale, t, formatDate } = useT()
  const isMobile = useIsMobile()
  const perms = usePermissions()
  const canMutate =
    perms.status === 'ready' &&
    (perms.held.has('asset.transfer.request') || perms.held.has('asset.manage'))

  const [searchInput, setSearchInput] = useState('')
  const [debouncedQuery, setDebouncedQuery] = useState('')
  const [statusFilter, setStatusFilter] = useState<TransferStatus | ''>('')
  const [offset, setOffset] = useState(0)

  const [createOpen, setCreateOpen] = useState(false)
  const [detailTarget, setDetailTarget] = useState<{
    id: string
    initial?: Transfer | null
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
      transferApi.list(
        token,
        {
          q: debouncedQuery || undefined,
          status: statusFilter || undefined,
          limit: PAGE_SIZE,
          offset,
        },
        signal,
      ),
    [token, debouncedQuery, statusFilter, offset],
  )

  const [state, reload] = useLoad(loadList)

  const summary: TransferSummary =
    state.kind === 'ok'
      ? state.data.summary
      : {
          total_draft: 0,
          total_pending: 0,
          total_approved: 0,
          total_in_transit: 0,
          total_received: 0,
        }

  const items = state.kind === 'ok' ? state.data.items : []
  const total = state.kind === 'ok' ? state.data.total : 0
  const hasFilters = Boolean(searchInput.trim() || statusFilter)

  const resetFilters = () => {
    setSearchInput('')
    setDebouncedQuery('')
    setStatusFilter('')
    setOffset(0)
  }

  const columns: Column<Transfer>[] = useMemo(
    () => [
      {
        id: 'code',
        header: t('transfers.col.code'),
        cell: (row) => (
          <span className="inline-flex rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold text-foreground tabular-nums">
            {row.transfer_no}
          </span>
        ),
      },
      {
        id: 'route',
        header: t('transfers.col.route'),
        cell: (row) => (
          <div className="min-w-0 space-y-0.5">
            <p className="flex items-center gap-1.5 text-sm font-medium text-foreground">
              <span className="truncate">{row.from_site_name}</span>
              <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
              <span className="truncate">{row.to_site_name}</span>
            </p>
            <p className="truncate text-xs text-muted-foreground">
              {row.to_location_name}
              {row.to_custodian_name ? ` · ${row.to_custodian_name}` : ''}
            </p>
          </div>
        ),
      },
      {
        id: 'assets',
        header: t('transfers.col.assets'),
        cell: (row) => (
          <span className="font-mono text-xs font-medium text-foreground tabular-nums">
            {t('transfers.col.assetCount', { count: row.line_count })}
          </span>
        ),
      },
      {
        id: 'status',
        header: t('transfers.col.status'),
        cell: (row) => (
          <Badge variant={transferStatusBadgeVariant(row.status)} dot>
            {formatTransferStatus(row.status, locale)}
          </Badge>
        ),
      },
      {
        id: 'requestedAt',
        header: t('transfers.col.requestedAt'),
        cell: (row) => (
          <span className="text-xs text-muted-foreground tabular-nums">
            {formatDate(row.submitted_at ?? row.created_at)}
          </span>
        ),
      },
      {
        id: 'action',
        header: t('transfers.col.action'),
        align: 'right',
        cell: (row) => (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => setDetailTarget({ id: row.id, initial: row })}
            aria-label={`${t('transfers.action.detail')} ${row.transfer_no}`}
          >
            <Eye className="size-3.5" aria-hidden="true" />
            {t('transfers.action.detail')}
          </Button>
        ),
      },
    ],
    [t, locale, formatDate],
  )

  const pendingTinted = summary.total_pending > 0
  const approvedTinted = summary.total_approved > 0
  const transitTinted = summary.total_in_transit > 0
  const receivedTinted = summary.total_received > 0

  return (
    <div className="space-y-5">
      {/* Page Header */}
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-1">
          <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">
            {t('transfers.page.title')}
          </h1>
          <p className="text-sm text-muted-foreground">{t('transfers.page.subtitle')}</p>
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
            {t('transfers.page.refresh')}
          </Button>
          {canMutate && (
            <Button
              type="button"
              size="sm"
              onClick={() => setCreateOpen(true)}
              className="min-h-11 sm:min-h-9"
            >
              <Plus className="size-4" aria-hidden="true" />
              {t('transfers.page.createCta')}
            </Button>
          )}
        </div>
      </div>

      {/* 4 KPI Summary Cards */}
      <section
        aria-label={t('transfers.kpi.groupAria')}
        className="grid grid-cols-2 gap-3 lg:grid-cols-4"
      >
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
              {t('transfers.kpi.pending')}
            </span>
            <Clock
              className={cn(
                'size-4',
                pendingTinted ? 'text-[var(--status-warning-fg)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p
            className="mt-2 font-mono text-2xl font-bold tabular-nums"
            data-testid="kpi-pending"
          >
            {summary.total_pending}
          </p>
        </div>

        <div
          className={cn(
            'rounded-lg border p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]',
            approvedTinted
              ? 'border-[var(--accent-border)] bg-[var(--accent)] text-[var(--primary)]'
              : 'border-border bg-card text-foreground',
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className={cn(
                'text-xs font-medium',
                approvedTinted ? 'text-[var(--primary)]' : 'text-muted-foreground',
              )}
            >
              {t('transfers.kpi.approved')}
            </span>
            <CheckCircle2
              className={cn(
                'size-4',
                approvedTinted ? 'text-[var(--primary)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p
            className="mt-2 font-mono text-2xl font-bold tabular-nums"
            data-testid="kpi-approved"
          >
            {summary.total_approved}
          </p>
        </div>

        <div
          className={cn(
            'rounded-lg border p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]',
            transitTinted
              ? 'border-[var(--status-info-border)] bg-[var(--status-info-bg)] text-[var(--status-info-fg)]'
              : 'border-border bg-card text-foreground',
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className={cn(
                'text-xs font-medium',
                transitTinted ? 'text-[var(--status-info-fg)]' : 'text-muted-foreground',
              )}
            >
              {t('transfers.kpi.inTransit')}
            </span>
            <Truck
              className={cn(
                'size-4',
                transitTinted ? 'text-[var(--status-info-fg)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p
            className="mt-2 font-mono text-2xl font-bold tabular-nums"
            data-testid="kpi-in-transit"
          >
            {summary.total_in_transit}
          </p>
        </div>

        <div
          className={cn(
            'rounded-lg border p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]',
            receivedTinted
              ? 'border-[var(--status-success-border)] bg-[var(--status-success-bg)] text-[var(--status-success-fg)]'
              : 'border-border bg-card text-foreground',
          )}
        >
          <div className="flex items-center justify-between gap-2">
            <span
              className={cn(
                'text-xs font-medium',
                receivedTinted ? 'text-[var(--status-success-fg)]' : 'text-muted-foreground',
              )}
            >
              {t('transfers.kpi.received')}
            </span>
            <PackageCheck
              className={cn(
                'size-4',
                receivedTinted ? 'text-[var(--status-success-fg)]' : 'text-muted-foreground',
              )}
              aria-hidden="true"
            />
          </div>
          <p
            className="mt-2 font-mono text-2xl font-bold tabular-nums"
            data-testid="kpi-received"
          >
            {summary.total_received}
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
              placeholder={t('transfers.filter.searchPlaceholder')}
              aria-label={t('transfers.filter.searchAria')}
              className="min-h-11 pl-9 text-base sm:min-h-9 sm:text-sm"
            />
          </div>

          <Select
            value={statusFilter || ALL_STATUS}
            onValueChange={(v) => {
              setStatusFilter(v === ALL_STATUS ? '' : (v as TransferStatus))
              setOffset(0)
            }}
          >
            <SelectTrigger
              aria-label={t('transfers.filter.statusLabel')}
              className="min-h-11 w-[180px] sm:min-h-9"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL_STATUS}>{t('transfers.filter.statusAll')}</SelectItem>
              {TRANSFER_STATUSES.map((st) => (
                <SelectItem key={st} value={st}>
                  {formatTransferStatus(st, locale)}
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
              {t('transfers.filter.reset')}
            </Button>
          )}
        </div>

        <span className="text-xs text-muted-foreground">
          {t('transfers.page.count', { count: total })}
        </span>
      </div>

      {/* Content */}
      {state.kind === 'loading' ? (
        <div className="space-y-2" role="status" aria-label={t('transfers.page.loading')}>
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-16 w-full" />
          <Skeleton className="h-16 w-full" />
        </div>
      ) : state.kind === 'error' ? (
        <LoadStatus state={state} onRetry={reload} />
      ) : isMobile ? (
        items.length === 0 ? (
          <div className="rounded-lg border border-border bg-card px-4 py-10 text-center text-sm text-muted-foreground">
            {hasFilters ? t('transfers.page.emptyFiltered') : t('transfers.page.empty')}
          </div>
        ) : (
          <div className="space-y-3" data-testid="transfers-mobile-list">
            {items.map((row) => (
              <article
                key={row.id}
                className="space-y-3 rounded-lg border border-border bg-card p-4 shadow-[0_1px_2px_rgba(17,24,39,0.04)]"
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="rounded-sm border border-border bg-muted/60 px-2 py-0.5 font-mono text-xs font-semibold text-foreground tabular-nums">
                    {row.transfer_no}
                  </span>
                  <Badge variant={transferStatusBadgeVariant(row.status)} dot>
                    {formatTransferStatus(row.status, locale)}
                  </Badge>
                </div>

                <div className="space-y-1">
                  <p className="flex flex-wrap items-center gap-1.5 text-sm font-semibold text-foreground">
                    <span>{row.from_site_name}</span>
                    <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
                    <span>{row.to_site_name}</span>
                  </p>
                  <p className="text-xs text-muted-foreground">{row.to_location_name}</p>
                </div>

                <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
                  <span className="font-mono font-medium text-foreground tabular-nums">
                    {t('transfers.col.assetCount', { count: row.line_count })}
                  </span>
                  <span className="tabular-nums">
                    {formatDate(row.submitted_at ?? row.created_at)}
                  </span>
                </div>

                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="min-h-11 w-full"
                  onClick={() => setDetailTarget({ id: row.id, initial: row })}
                  aria-label={`${t('transfers.action.detail')} ${row.transfer_no}`}
                >
                  <Eye className="size-4" aria-hidden="true" />
                  {t('transfers.action.detail')}
                </Button>
              </article>
            ))}
          </div>
        )
      ) : items.length === 0 ? (
        <div className="rounded-lg border border-border bg-card px-4 py-10 text-center text-sm text-muted-foreground">
          {hasFilters ? t('transfers.page.emptyFiltered') : t('transfers.page.empty')}
        </div>
      ) : (
        <DataTable
          caption={t('transfers.page.tableCaption')}
          rows={items}
          rowKey={(r) => r.id}
          columns={columns}
        />
      )}

      {total > PAGE_SIZE && (
        <Pager offset={offset} pageSize={PAGE_SIZE} total={total} onChange={setOffset} />
      )}

      {/* Create Modal */}
      <TransferFormModal
        open={createOpen}
        onOpenChange={setCreateOpen}
        token={token}
        onCreated={(created) => {
          reload()
          setDetailTarget({ id: created.id, initial: created })
        }}
      />

      {/* Detail Modal */}
      <TransferDetailModal
        transferId={detailTarget?.id ?? null}
        initialTransfer={detailTarget?.initial}
        token={token}
        canMutate={canMutate}
        onClose={() => setDetailTarget(null)}
        onChanged={reload}
      />
    </div>
  )
}
