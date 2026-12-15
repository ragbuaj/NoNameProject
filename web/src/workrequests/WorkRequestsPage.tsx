import { useCallback, useContext, useEffect, useId, useMemo, useRef, useState } from 'react'
import {
  AlertTriangle,
  Camera,
  Check,
  ExternalLink,
  RefreshCw,
  Search,
  Wrench,
  X,
} from 'lucide-react'

import { DataTable, type Column } from '@/components/DataTable'
import { LoadStatus } from '@/components/load'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge, type BadgeProps } from '@/components/ui/badge'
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
import { Separator } from '@/components/ui/separator'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { useToast } from '@/components/ui/toast'
import { useLoad } from '@/components/useLoad'
import { useT, type Locale } from '@/i18n'
import { ApiError } from '@/org/api'
import { BottomSheet } from '@/shell/BottomSheet'
import { useIsMobile } from '@/shell/hooks'
import { usePermissions } from '@/shell/permState'
import { RouterContext } from '@/shell/routerContext'

import {
  formatUrgency,
  formatWorkRequestStatus,
  WORK_REQUEST_STATUSES,
  WORK_REQUEST_URGENCIES,
  workRequestApi,
  workRequestErrorMessage,
  workRequestFieldMessage,
  type WorkRequest,
  type WorkRequestPhoto,
  type WorkRequestStatus,
  type WorkRequestUrgency,
} from './api'
import { ReportDamageModal } from './ReportDamageModal'

function urgencyBadgeVariant(urgency: WorkRequestUrgency): BadgeProps['variant'] {
  switch (urgency) {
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

function wrStatusBadgeVariant(status: WorkRequestStatus): BadgeProps['variant'] {
  switch (status) {
    case 'VERIFIED':
      return 'success'
    case 'OPEN':
      return 'warning'
    case 'REJECTED':
      return 'danger'
  }
}

function formatDateTime(iso: string | null | undefined, locale: Locale): string {
  if (!iso) return '—'
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  return date.toLocaleString(locale === 'en' ? 'en-US' : 'id-ID', {
    dateStyle: 'medium',
    timeStyle: 'short',
  })
}

function formatPhotoSize(bytes: number): string {
  return bytes >= 1 << 20
    ? `${(bytes / (1 << 20)).toFixed(1)} MB`
    : `${Math.max(1, Math.round(bytes / 1024))} KB`
}

interface DetailModalProps {
  initial: WorkRequest
  token: string
  canVerify: boolean
  canAccessWo: boolean
  onClose: () => void
  onUpdated: (wr: WorkRequest) => void
}

function WorkRequestDetailModal({
  initial,
  token,
  canVerify,
  canAccessWo,
  onClose,
  onUpdated,
}: DetailModalProps) {
  const { locale, t } = useT()
  const { toast } = useToast()
  const isMobile = useIsMobile()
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

  const formRef = useRef<HTMLFormElement>(null)
  const conflictAbortRef = useRef<AbortController | null>(null)
  const photoAbortRef = useRef<AbortController | null>(null)

  const verifyFormId = useId()
  const noteId = useId()
  const noteErrId = useId()
  const reasonId = useId()
  const reasonErrId = useId()

  const [detail, setDetail] = useState<WorkRequest>(initial)
  const [loadingDetail, setLoadingDetail] = useState(true)
  const [note, setNote] = useState('')
  const [reason, setReason] = useState('')
  const [noteError, setNoteError] = useState<string | null>(null)
  const [reasonError, setReasonError] = useState<string | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)
  const [conflictNotice, setConflictNotice] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState<'verify' | 'reject' | null>(null)
  const [openingPhotoId, setOpeningPhotoId] = useState<string | null>(null)
  const [validationTick, setValidationTick] = useState(0)

  const targetId = initial.id

  useEffect(() => {
    return () => {
      conflictAbortRef.current?.abort()
      photoAbortRef.current?.abort()
    }
  }, [])

  useEffect(() => {
    const ctrl = new AbortController()
    workRequestApi
      .get(getToken(), targetId, ctrl.signal)
      .then((fresh) => {
        if (ctrl.signal.aborted) return
        setDetail(fresh)
      })
      .catch((err: unknown) => {
        if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
        setActionError(workRequestErrorMessage(err, localeRef.current))
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoadingDetail(false)
      })

    return () => ctrl.abort()
  }, [targetId, getToken])

  useEffect(() => {
    if (validationTick === 0) return
    const firstInvalid = formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')
    firstInvalid?.focus()
  }, [validationTick])

  const handleClose = useCallback(() => {
    if (submitting) return
    conflictAbortRef.current?.abort()
    photoAbortRef.current?.abort()
    onClose()
  }, [submitting, onClose])

  const reloadFreshOnConflict = async (id: string) => {
    conflictAbortRef.current?.abort()
    const ctrl = new AbortController()
    conflictAbortRef.current = ctrl
    try {
      const fresh = await workRequestApi.get(getToken(), id, ctrl.signal)
      if (ctrl.signal.aborted) return
      setDetail(fresh)
      onUpdated(fresh)
      const msg = t('wr.detail.conflictNotice')
      setConflictNotice(msg)
      toast({
        title: t('wr.detail.conflictTitle'),
        description: msg,
        variant: 'warning',
      })
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      const msg = t('wr.detail.conflictReloadFailed')
      setConflictNotice(msg)
      toast({
        title: t('wr.detail.conflictTitle'),
        description: msg,
        variant: 'warning',
      })
    }
  }

  const handleOpenPhoto = async (wr: WorkRequest, photo: WorkRequestPhoto) => {
    photoAbortRef.current?.abort()
    const ctrl = new AbortController()
    photoAbortRef.current = ctrl
    setOpeningPhotoId(photo.id)
    try {
      const info = await workRequestApi.downloadPhoto(getToken(), wr.id, photo.id, ctrl.signal)
      if (ctrl.signal.aborted) return
      window.open(info.url, '_blank', 'noopener')
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      toast({
        title: t('wr.detail.openPhotoFail'),
        description: workRequestErrorMessage(err, localeRef.current),
        variant: 'danger',
      })
    } finally {
      if (!ctrl.signal.aborted) setOpeningPhotoId(null)
    }
  }

  const mapServerFieldErrors = (err: unknown, fallback: string) => {
    if (!(err instanceof ApiError) || err.status !== 422 || err.code !== 'validation_failed') {
      return
    }
    let mappedAny = false
    const noteCode = err.fields.note ?? err.fields.verification_note
    if (noteCode) {
      setNoteError(workRequestFieldMessage('note', noteCode, locale) ?? fallback)
      mappedAny = true
    }
    const reasonCode = err.fields.reason ?? err.fields.rejection_reason
    if (reasonCode) {
      setReasonError(workRequestFieldMessage('reason', reasonCode, locale) ?? fallback)
      mappedAny = true
    }
    if (mappedAny) {
      setValidationTick((n) => n + 1)
    }
  }

  const handleVerify = async () => {
    if (!detail || submitting) return
    setNoteError(null)
    setReasonError(null)
    setActionError(null)
    setConflictNotice(null)
    setSubmitting('verify')
    try {
      const updated = await workRequestApi.verify(getToken(), detail.id, detail.version, note)
      setDetail(updated)
      onUpdated(updated)
      toast({
        title: t('wr.verify.successTitle'),
        description: t('wr.verify.successDescription', { requestNo: updated.request_no }),
        variant: 'success',
      })
      onClose()
    } catch (err) {
      if (err instanceof ApiError && err.status === 409 && (err.code === 'version_conflict' || err.code === 'already_decided')) {
        await reloadFreshOnConflict(detail.id)
      } else {
        const msg = workRequestErrorMessage(err, locale)
        mapServerFieldErrors(err, msg)
        setActionError(msg)
        toast({
          title: t('wr.verify.failTitle'),
          description: msg,
          variant: 'danger',
        })
      }
    } finally {
      setSubmitting(null)
    }
  }

  const handleReject = async () => {
    if (!detail || submitting) return
    const trimmed = reason.trim()
    setNoteError(null)
    setActionError(null)
    setConflictNotice(null)

    if (!trimmed) {
      setReasonError(t('wr.verify.reasonRequired'))
      setValidationTick((n) => n + 1)
      return
    }

    setReasonError(null)
    setSubmitting('reject')
    try {
      const updated = await workRequestApi.reject(getToken(), detail.id, detail.version, trimmed)
      setDetail(updated)
      onUpdated(updated)
      toast({
        title: t('wr.reject.successTitle'),
        description: t('wr.reject.successDescription', { requestNo: updated.request_no }),
        variant: 'success',
      })
      onClose()
    } catch (err) {
      if (err instanceof ApiError && err.status === 409 && (err.code === 'version_conflict' || err.code === 'already_decided')) {
        await reloadFreshOnConflict(detail.id)
      } else {
        const msg = workRequestErrorMessage(err, locale)
        mapServerFieldErrors(err, msg)
        setActionError(msg)
        toast({
          title: t('wr.reject.failTitle'),
          description: msg,
          variant: 'danger',
        })
      }
    } finally {
      setSubmitting(null)
    }
  }

  const wr = detail
  const showSupervisorActions = Boolean(wr && wr.status === 'OPEN' && canVerify)
  const readyPhotos = (wr?.photos ?? []).filter((p) => p.status === 'READY' || !p.status)
  const sheetTitle = wr ? `${wr.request_no} · ${t('wr.detail.title')}` : t('wr.detail.title')

  const body = !wr ? (
    <div className="space-y-3" role="status" aria-label={t('wr.detail.loading')}>
      <Skeleton className="h-6 w-40" />
      <Skeleton className="h-20 w-full" />
    </div>
  ) : (
    <div className="space-y-4">
      {conflictNotice && (
        <Alert>
          <AlertDescription>{conflictNotice}</AlertDescription>
        </Alert>
      )}
      {actionError && (
        <Alert variant="destructive">
          <AlertDescription>{actionError}</AlertDescription>
        </Alert>
      )}

      {/* Header metadata */}
      <div className="space-y-2">
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-mono text-xs font-semibold text-muted-foreground tabular-nums">
            {wr.request_no}
          </span>
          <Badge variant={wrStatusBadgeVariant(wr.status)} dot>
            {formatWorkRequestStatus(wr.status, locale)}
          </Badge>
          <Badge variant={urgencyBadgeVariant(wr.urgency)}>
            {formatUrgency(wr.urgency, locale)}
          </Badge>
        </div>
        <h3 className="text-base font-semibold text-foreground">{wr.title}</h3>
      </div>

      {/* Key details */}
      <dl className="divide-y divide-border rounded-lg border border-border bg-muted/20 px-3.5">
        <div className="grid gap-0.5 py-2.5 sm:grid-cols-[8rem_1fr] sm:gap-3">
          <dt className="text-xs font-medium text-muted-foreground">{t('wr.detail.asset')}</dt>
          <dd className="text-sm text-foreground">
            <span className="font-mono text-xs text-muted-foreground tabular-nums">{wr.asset_code}</span>
            {' — '}
            <span className="font-medium">{wr.asset_name}</span>
          </dd>
        </div>
        <div className="grid gap-0.5 py-2.5 sm:grid-cols-[8rem_1fr] sm:gap-3">
          <dt className="text-xs font-medium text-muted-foreground">{t('wr.detail.site')}</dt>
          <dd className="text-sm text-foreground">{wr.site_name || '—'}</dd>
        </div>
        <div className="grid gap-0.5 py-2.5 sm:grid-cols-[8rem_1fr] sm:gap-3">
          <dt className="text-xs font-medium text-muted-foreground">{t('wr.detail.reporter')}</dt>
          <dd className="text-sm text-foreground">{wr.reporter_name || wr.reported_by}</dd>
        </div>
        <div className="grid gap-0.5 py-2.5 sm:grid-cols-[8rem_1fr] sm:gap-3">
          <dt className="text-xs font-medium text-muted-foreground">{t('wr.detail.reportedAt')}</dt>
          <dd className="font-mono text-xs text-foreground tabular-nums">
            {formatDateTime(wr.reported_at, locale)}
          </dd>
        </div>
      </dl>

      {/* Description */}
      <div className="space-y-1">
        <p className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
          {t('wr.detail.description')}
        </p>
        <p className="text-sm whitespace-pre-wrap text-foreground">
          {wr.description?.trim() ? wr.description : t('wr.detail.noDescription')}
        </p>
      </div>

      {/* Photos */}
      <div className="space-y-2">
        <p className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
          {t('wr.detail.photos', { count: readyPhotos.length })}
        </p>
        {loadingDetail && readyPhotos.length === 0 ? (
          <Skeleton className="h-12 w-full" />
        ) : readyPhotos.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('wr.detail.noPhotos')}</p>
        ) : (
          <ul className="divide-y divide-border rounded-lg border border-border bg-card">
            {readyPhotos.map((photo) => (
              <li key={photo.id} className="flex items-center justify-between gap-2 px-3 py-2 text-sm">
                <div className="min-w-0">
                  <p className="truncate font-medium text-foreground">{photo.file_name}</p>
                  <p className="font-mono text-xs text-muted-foreground tabular-nums">
                    {formatPhotoSize(photo.size)}
                  </p>
                </div>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="min-h-11 shrink-0 sm:min-h-8"
                  disabled={openingPhotoId === photo.id}
                  aria-label={t('wr.detail.openPhotoAria', { name: photo.file_name })}
                  onClick={() => void handleOpenPhoto(wr, photo)}
                >
                  <ExternalLink className="size-3.5" aria-hidden="true" />
                  {t('wr.detail.openPhoto')}
                </Button>
              </li>
            ))}
          </ul>
        )}
      </div>

      {/* Decision details when already decided */}
      {wr.status !== 'OPEN' && (
        <>
          <Separator />
          <div className="space-y-2">
            <p className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">
              {t('wr.detail.decisionSection')}
            </p>
            <dl className="divide-y divide-border rounded-lg border border-border bg-muted/20 px-3.5">
              <div className="grid gap-0.5 py-2.5 sm:grid-cols-[8rem_1fr] sm:gap-3">
                <dt className="text-xs font-medium text-muted-foreground">
                  {wr.status === 'VERIFIED' ? t('wr.detail.verifiedBy') : t('wr.detail.rejectedBy')}
                </dt>
                <dd className="text-sm text-foreground">{wr.verifier_name || wr.verified_by || '—'}</dd>
              </div>
              <div className="grid gap-0.5 py-2.5 sm:grid-cols-[8rem_1fr] sm:gap-3">
                <dt className="text-xs font-medium text-muted-foreground">{t('wr.detail.decidedAt')}</dt>
                <dd className="font-mono text-xs text-foreground tabular-nums">
                  {formatDateTime(wr.verified_at, locale)}
                </dd>
              </div>
              {wr.status === 'VERIFIED' && wr.verification_note && (
                <div className="grid gap-0.5 py-2.5 sm:grid-cols-[8rem_1fr] sm:gap-3">
                  <dt className="text-xs font-medium text-muted-foreground">{t('wr.detail.verificationNote')}</dt>
                  <dd className="text-sm whitespace-pre-wrap text-foreground">{wr.verification_note}</dd>
                </div>
              )}
              {wr.status === 'REJECTED' && wr.rejection_reason && (
                <div className="grid gap-0.5 py-2.5 sm:grid-cols-[8rem_1fr] sm:gap-3">
                  <dt className="text-xs font-medium text-muted-foreground">{t('wr.detail.rejectionReason')}</dt>
                  <dd className="text-sm whitespace-pre-wrap text-destructive">{wr.rejection_reason}</dd>
                </div>
              )}
            </dl>
            {wr.status === 'VERIFIED' && ((wr.work_order_id && canAccessWo) || (!wr.work_order_id && canVerify)) && (
              <div className="pt-1">
                {wr.work_order_id ? (
                  <Button
                    asChild
                    variant="outline"
                    size="sm"
                    className="min-h-11 sm:min-h-9"
                  >
                    <a
                      href={`/wo?id=${encodeURIComponent(wr.work_order_id)}`}
                      onClick={(e) => {
                        if (!router || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) {
                          return
                        }
                        e.preventDefault()
                        onClose()
                        router.go(`/wo?id=${encodeURIComponent(wr.work_order_id!)}`)
                      }}
                    >
                      <ExternalLink className="size-4" aria-hidden="true" />
                      {t('wr.wo.openCta')}
                    </a>
                  </Button>
                ) : (
                  <Button asChild size="sm" className="min-h-11 sm:min-h-9">
                    <a
                      href={`/wo?createFromRequest=${encodeURIComponent(wr.id)}`}
                      onClick={(e) => {
                        if (!router || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) {
                          return
                        }
                        e.preventDefault()
                        onClose()
                        router.go(`/wo?createFromRequest=${encodeURIComponent(wr.id)}`)
                      }}
                    >
                      <Wrench className="size-4" aria-hidden="true" />
                      {t('wr.wo.createCta')}
                    </a>
                  </Button>
                )}
              </div>
            )}
          </div>
        </>
      )}

      {/* Supervisor verification form */}
      {showSupervisorActions && (
        <>
          <Separator />
          <form
            id={verifyFormId}
            ref={formRef}
            noValidate
            onSubmit={(e) => {
              e.preventDefault()
              void handleVerify()
            }}
            className="space-y-4"
          >
            <div className="space-y-0.5">
              <h4 className="text-sm font-semibold text-foreground">{t('wr.verify.sectionTitle')}</h4>
              <p className="text-xs text-muted-foreground">{t('wr.verify.sectionHint')}</p>
            </div>

            <div className="space-y-1.5">
              <Label htmlFor={noteId}>
                {t('wr.verify.noteLabel')}
                <FieldRequirement />
              </Label>
              <Textarea
                id={noteId}
                rows={2}
                maxLength={1000}
                className="text-base sm:text-sm"
                placeholder={t('wr.verify.notePlaceholder')}
                value={note}
                disabled={submitting !== null}
                aria-invalid={noteError ? 'true' : undefined}
                aria-describedby={noteError ? noteErrId : undefined}
                onChange={(e) => {
                  setNote(e.target.value)
                  if (noteError) setNoteError(null)
                }}
              />
              {noteError && (
                <p id={noteErrId} role="alert" className="text-sm text-destructive">
                  {noteError}
                </p>
              )}
            </div>

            <div className="space-y-1.5">
              <Label htmlFor={reasonId}>
                {t('wr.verify.reasonLabel')}
                <FieldRequirement required />
              </Label>
              <Textarea
                id={reasonId}
                rows={2}
                maxLength={1000}
                className="text-base sm:text-sm"
                placeholder={t('wr.verify.reasonPlaceholder')}
                value={reason}
                disabled={submitting !== null}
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

            {!isMobile && (
              <DialogFooter className="pt-2">
                <Button
                  type="button"
                  variant="outline"
                  disabled={submitting !== null}
                  onClick={handleClose}
                >
                  {t('common.close')}
                </Button>
                <Button
                  type="button"
                  variant="destructive"
                  disabled={submitting !== null}
                  onClick={() => void handleReject()}
                >
                  <X className="size-4" aria-hidden="true" />
                  {submitting === 'reject' ? t('wr.verify.rejecting') : t('wr.verify.rejectCta')}
                </Button>
                <Button type="submit" disabled={submitting !== null}>
                  <Check className="size-4" aria-hidden="true" />
                  {submitting === 'verify' ? t('wr.verify.approving') : t('wr.verify.approveCta')}
                </Button>
              </DialogFooter>
            )}
          </form>
        </>
      )}

      {showSupervisorActions && isMobile && (
        <div className="sticky -bottom-3 z-10 -mx-3 -mb-3 flex gap-2 border-t border-border bg-card px-3 py-3">
          <Button
            type="button"
            variant="destructive"
            className="min-h-11 flex-1"
            disabled={submitting !== null}
            onClick={() => void handleReject()}
          >
            <X className="size-4" aria-hidden="true" />
            {submitting === 'reject' ? t('wr.verify.rejecting') : t('wr.verify.rejectCta')}
          </Button>
          <Button
            type="submit"
            form={verifyFormId}
            className="min-h-11 flex-1"
            disabled={submitting !== null}
          >
            <Check className="size-4" aria-hidden="true" />
            {submitting === 'verify' ? t('wr.verify.approving') : t('wr.verify.approveCta')}
          </Button>
        </div>
      )}

      {!showSupervisorActions && !isMobile && (
        <DialogFooter className="pt-2">
          <Button type="button" variant="outline" onClick={handleClose}>
            {t('common.close')}
          </Button>
        </DialogFooter>
      )}
    </div>
  )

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
      <DialogContent
        className="max-h-[90dvh] overflow-y-auto sm:max-w-3xl"
        onInteractOutside={(e) => {
          if (submitting) e.preventDefault()
        }}
        onEscapeKeyDown={(e) => {
          if (submitting) e.preventDefault()
        }}
      >
        <DialogHeader>
          <DialogTitle>{t('wr.detail.title')}</DialogTitle>
          <DialogDescription>
            {wr ? `${wr.request_no} · ${wr.asset_code} — ${wr.asset_name}` : ''}
          </DialogDescription>
        </DialogHeader>
        {body}
      </DialogContent>
    </Dialog>
  )
}

export function WorkRequestsPage({ token }: { token: string }) {
  const { locale, t } = useT()
  const isMobile = useIsMobile()
  const perms = usePermissions()

  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const canCreate = perms.status === 'ready' && perms.held.has('damage_report.create')
  const canVerify = perms.status === 'ready' && perms.held.has('wo.create')
  const canAccessWo =
    perms.status === 'ready' &&
    (perms.held.has('wo.read') || perms.held.has('wo.create') || perms.held.has('wo.execute'))

  const [statusFilter, setStatusFilter] = useState<WorkRequestStatus | 'ALL'>('ALL')
  const [urgencyFilter, setUrgencyFilter] = useState<WorkRequestUrgency | 'ALL'>('ALL')
  const [searchInput, setSearchInput] = useState('')
  const [debouncedQ, setDebouncedQ] = useState('')

  const [reportOpen, setReportOpen] = useState(false)
  const [selected, setSelected] = useState<WorkRequest | null>(null)

  useEffect(() => {
    const timer = setTimeout(() => setDebouncedQ(searchInput.trim()), 250)
    return () => clearTimeout(timer)
  }, [searchInput])

  const fetcher = useCallback(
    (signal: AbortSignal) =>
      workRequestApi.list(
        getToken(),
        {
          status: statusFilter === 'ALL' ? '' : statusFilter,
          urgency: urgencyFilter === 'ALL' ? '' : urgencyFilter,
          q: debouncedQ,
        },
        signal,
      ),
    [getToken, statusFilter, urgencyFilter, debouncedQ],
  )

  const [state, reload] = useLoad(fetcher)

  const rows = state.kind === 'ok' ? state.data : undefined
  const hasFilters = statusFilter !== 'ALL' || urgencyFilter !== 'ALL' || searchInput.trim() !== ''

  const resetFilters = () => {
    setStatusFilter('ALL')
    setUrgencyFilter('ALL')
    setSearchInput('')
    setDebouncedQ('')
  }

  const columns: Column<WorkRequest>[] = useMemo(
    () => [
      {
        id: 'requestNo',
        header: t('wr.col.requestNo'),
        cell: (row) => (
          <button
            type="button"
            className="cursor-pointer font-mono text-xs font-semibold text-primary tabular-nums underline-offset-2 hover:underline"
            onClick={() => setSelected(row)}
          >
            {row.request_no}
          </button>
        ),
      },
      {
        id: 'title',
        header: t('wr.col.title'),
        cell: (row) => (
          <button
            type="button"
            className="max-w-xs cursor-pointer truncate text-left font-medium text-foreground underline-offset-2 hover:text-primary hover:underline"
            onClick={() => setSelected(row)}
          >
            {row.title}
          </button>
        ),
      },
      {
        id: 'asset',
        header: t('wr.col.asset'),
        cell: (row) => (
          <div className="min-w-0">
            <p className="font-mono text-xs text-muted-foreground tabular-nums">{row.asset_code}</p>
            <p className="max-w-[14rem] truncate text-sm text-foreground">{row.asset_name}</p>
          </div>
        ),
      },
      {
        id: 'site',
        header: t('wr.col.site'),
        cell: (row) => <span className="text-sm text-muted-foreground">{row.site_name || '—'}</span>,
      },
      {
        id: 'urgency',
        header: t('wr.col.urgency'),
        cell: (row) => (
          <Badge variant={urgencyBadgeVariant(row.urgency)}>
            {formatUrgency(row.urgency, locale)}
          </Badge>
        ),
      },
      {
        id: 'status',
        header: t('wr.col.status'),
        cell: (row) => (
          <Badge variant={wrStatusBadgeVariant(row.status)} dot>
            {formatWorkRequestStatus(row.status, locale)}
          </Badge>
        ),
      },
      {
        id: 'photos',
        header: t('wr.col.photos'),
        align: 'right',
        cell: (row) => {
          const count = row.photos?.length ?? 0
          return (
            <span className="inline-flex items-center gap-1 font-mono text-xs text-muted-foreground tabular-nums">
              <Camera className="size-3.5" aria-hidden="true" />
              {count}
            </span>
          )
        },
      },
      {
        id: 'reporter',
        header: t('wr.col.reporter'),
        cell: (row) => (
          <div className="min-w-0">
            <p className="truncate text-sm text-foreground">{row.reporter_name || row.reported_by}</p>
            <p className="font-mono text-xs text-muted-foreground tabular-nums">
              {formatDateTime(row.reported_at, locale)}
            </p>
          </div>
        ),
      },
      {
        id: 'action',
        header: t('wr.col.action'),
        align: 'right',
        cell: (row) => (
          <Button type="button" variant="outline" size="sm" onClick={() => setSelected(row)}>
            {t('wr.col.viewDetail')}
          </Button>
        ),
      },
    ],
    [locale, t],
  )

  const renderCard = (row: WorkRequest) => {
    const photoCount = row.photos?.length ?? 0
    return (
      <button
        type="button"
        onClick={() => setSelected(row)}
        className="w-full rounded-lg border border-border bg-card p-3.5 text-left shadow-[0_1px_2px_rgba(17,24,39,0.04)] transition-colors hover:bg-muted/40 focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none"
      >
        <div className="flex items-start justify-between gap-2">
          <span className="font-mono text-xs font-semibold text-primary tabular-nums">{row.request_no}</span>
          <Badge variant={urgencyBadgeVariant(row.urgency)}>
            {formatUrgency(row.urgency, locale)}
          </Badge>
        </div>
        <span className="mt-1.5 block line-clamp-2 text-sm font-semibold text-foreground">{row.title}</span>
        <span className="mt-1 block truncate text-xs text-muted-foreground">
          <span className="font-mono tabular-nums">{row.asset_code}</span> · {row.asset_name}
        </span>
        <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2">
          <Badge variant={wrStatusBadgeVariant(row.status)} dot>
            {formatWorkRequestStatus(row.status, locale)}
          </Badge>
          <div className="flex min-w-0 items-center gap-2.5 text-xs text-muted-foreground">
            {photoCount > 0 && (
              <span className="inline-flex shrink-0 items-center gap-1 font-mono tabular-nums">
                <Camera className="size-3.5" aria-hidden="true" />
                {photoCount}
              </span>
            )}
            <span className="truncate">{row.reporter_name || row.reported_by}</span>
          </div>
        </div>
      </button>
    )
  }

  const toolbar = (
    <div className="flex flex-col gap-2.5 sm:flex-row sm:flex-wrap sm:items-center">
      <div className="relative min-w-0 flex-1 sm:max-w-xs">
        <Search
          className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
          aria-hidden="true"
        />
        <Input
          type="search"
          aria-label={t('wr.filter.searchAria')}
          placeholder={t('wr.filter.searchPlaceholder')}
          value={searchInput}
          className="min-h-11 pl-9 text-base sm:min-h-9 sm:text-sm"
          onChange={(e) => setSearchInput(e.target.value)}
        />
      </div>

      <div className="grid grid-cols-2 gap-2 sm:flex sm:items-center">
        <Select
          value={statusFilter}
          onValueChange={(v) => setStatusFilter(v as WorkRequestStatus | 'ALL')}
        >
          <SelectTrigger
            aria-label={t('wr.filter.status')}
            className="min-h-11 w-full text-base sm:min-h-9 sm:w-[190px] sm:text-sm"
          >
            <SelectValue placeholder={t('wr.filter.status')} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="ALL">{t('wr.filter.statusAll')}</SelectItem>
            {WORK_REQUEST_STATUSES.map((st) => (
              <SelectItem key={st} value={st}>
                {formatWorkRequestStatus(st, locale)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>

        <Select
          value={urgencyFilter}
          onValueChange={(v) => setUrgencyFilter(v as WorkRequestUrgency | 'ALL')}
        >
          <SelectTrigger
            aria-label={t('wr.filter.urgency')}
            className="min-h-11 w-full text-base sm:min-h-9 sm:w-[160px] sm:text-sm"
          >
            <SelectValue placeholder={t('wr.filter.urgency')} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="ALL">{t('wr.filter.urgencyAll')}</SelectItem>
            {WORK_REQUEST_URGENCIES.map((u) => (
              <SelectItem key={u} value={u}>
                {formatUrgency(u, locale)}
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
          {t('wr.filter.reset')}
        </Button>
      )}
    </div>
  )

  return (
    <div className="space-y-5">
      {isMobile ? (
        <div className="flex items-center justify-between gap-2">
          <h1 className="sr-only">{t('wr.page.title')}</h1>
          <p className="text-xs font-medium text-muted-foreground tabular-nums">
            {rows ? t('wr.page.count', { count: rows.length }) : ''}
          </p>
          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="icon"
              className="min-h-11 min-w-11"
              aria-label={t('wr.page.refresh')}
              onClick={reload}
            >
              <RefreshCw className="size-4" aria-hidden="true" />
            </Button>
            {canCreate && (
              <Button type="button" className="min-h-11" onClick={() => setReportOpen(true)}>
                <AlertTriangle className="size-4" aria-hidden="true" />
                {t('wr.page.reportCta')}
              </Button>
            )}
          </div>
        </div>
      ) : (
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-1">
            <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">
              {t('wr.page.title')}
            </h1>
            <p className="text-sm text-muted-foreground">{t('wr.page.subtitle')}</p>
          </div>
          <div className="flex items-center gap-2">
            <Button type="button" variant="outline" size="sm" onClick={reload}>
              <RefreshCw className="size-4" aria-hidden="true" />
              {t('wr.page.refresh')}
            </Button>
            {canCreate && (
              <Button type="button" size="sm" onClick={() => setReportOpen(true)}>
                <AlertTriangle className="size-4" aria-hidden="true" />
                {t('wr.page.reportCta')}
              </Button>
            )}
          </div>
        </div>
      )}

      {state.kind === 'error' ? (
        <LoadStatus state={state} onRetry={reload} />
      ) : (
        <DataTable
          caption={t('wr.page.tableCaption')}
          columns={columns}
          rows={rows}
          rowKey={(row) => row.id}
          loading={state.kind === 'loading'}
          loadingText={t('wr.page.loading')}
          emptyText={hasFilters ? t('wr.page.emptyFiltered') : t('wr.page.empty')}
          toolbar={toolbar}
          renderCard={renderCard}
        />
      )}

      {canCreate && (
        <ReportDamageModal
          open={reportOpen}
          onOpenChange={setReportOpen}
          token={token}
          onCreated={() => reload()}
        />
      )}

      {selected !== null && (
        <WorkRequestDetailModal
          key={selected.id}
          initial={selected}
          token={token}
          canVerify={canVerify}
          canAccessWo={canAccessWo}
          onClose={() => setSelected(null)}
          onUpdated={() => reload()}
        />
      )}
    </div>
  )
}
