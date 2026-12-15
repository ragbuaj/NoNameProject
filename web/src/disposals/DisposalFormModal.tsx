import { useEffect, useMemo, useRef, useState } from 'react'
import { AlertCircle, Layers, TriangleAlert } from 'lucide-react'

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
import { Input } from '@/components/ui/input'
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
import { useT } from '@/i18n'
import { ApiError, call } from '@/org/api'

import {
  DISPOSAL_COMPONENT_ACTIONS,
  DISPOSAL_METHODS,
  disposalApi,
  disposalErrorMessage,
  formatComponentAction,
  formatDisposalMethod,
  type CreateDisposalInput,
  type Disposal,
  type DisposalComponentAction,
  type DisposalMethod,
} from './api'

const INELIGIBLE_ASSET_STATUSES = new Set(['DIHAPUSKAN', 'DIPINJAM'])
const MONEY_RE = /^[0-9]{1,16}(\.[0-9]{1,2})?$/

interface DisposalFormModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  token: string
  onCreated: (created: Disposal) => void
}

export function DisposalFormModal({
  open,
  onOpenChange,
  token,
  onCreated,
}: DisposalFormModalProps) {
  if (!open) return null
  return (
    <DisposalFormModalInner
      onOpenChange={onOpenChange}
      token={token}
      onCreated={onCreated}
    />
  )
}

function DisposalFormModalInner({
  onOpenChange,
  token,
  onCreated,
}: Omit<DisposalFormModalProps, 'open'>) {
  const { locale, t } = useT()
  const { toast } = useToast()

  const [assetsState, setAssetsState] = useState<{ loaded: boolean; items: Asset[] }>({
    loaded: false,
    items: [],
  })
  const [assetId, setAssetId] = useState('')
  const [componentAction, setComponentAction] =
    useState<DisposalComponentAction>('DISPOSE_WITH_PARENT')
  const [method, setMethod] = useState<DisposalMethod | ''>('')
  const [proceedsAmount, setProceedsAmount] = useState('')
  const [recipientName, setRecipientName] = useState('')
  const [disposalDate, setDisposalDate] = useState('')
  const [reason, setReason] = useState('')

  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})
  const [formError, setFormError] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const formRef = useRef<HTMLFormElement>(null)

  useEffect(() => {
    const ctrl = new AbortController()
    call<AssetPage>(token, 'GET', '/api/v1/assets?sort=name&limit=100', undefined, ctrl.signal)
      .then((page) => {
        if (ctrl.signal.aborted) return
        const eligible = page.items.filter((a) => !INELIGIBLE_ASSET_STATUSES.has(a.status))
        setAssetsState({ loaded: true, items: eligible })
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        if (!ctrl.signal.aborted) setAssetsState({ loaded: true, items: [] })
      })
    return () => ctrl.abort()
  }, [token])

  const assets = assetsState.items
  const assetsLoading = !assetsState.loaded

  const selectedAsset = useMemo(
    () => assets.find((a) => a.id === assetId) ?? null,
    [assets, assetId],
  )
  const hasComponents = Boolean(selectedAsset && selectedAsset.component_count > 0)

  const clearError = (...keys: string[]) => {
    setFormError('')
    setFieldErrors((prev) => {
      let changed = false
      const next = { ...prev }
      for (const k of keys) {
        if (k in next) {
          delete next[k]
          changed = true
        }
      }
      return changed ? next : prev
    })
  }

  const handleAssetChange = (nextId: string) => {
    setAssetId(nextId)
    setComponentAction('DISPOSE_WITH_PARENT')
    clearError('asset_id', 'component_action')
  }

  const handleMethodChange = (nextMethod: string) => {
    const typed = nextMethod as DisposalMethod
    setMethod(typed)
    if (typed !== 'SOLD') {
      setProceedsAmount('')
    }
    if (typed === 'SCRAPPED') {
      setRecipientName('')
    }
    clearError('method', 'proceeds_amount', 'recipient_name')
  }

  const validate = (): Record<string, string> => {
    const errs: Record<string, string> = {}
    if (!assetId) {
      errs.asset_id = t('disposals.form.errAssetRequired')
    }
    if (!method) {
      errs.method = t('disposals.form.errMethodRequired')
    }
    if (method === 'SOLD' && proceedsAmount.trim() && !MONEY_RE.test(proceedsAmount.trim())) {
      errs.proceeds_amount = t('disposals.form.errProceedsInvalid')
    }
    if (!reason.trim()) {
      errs.reason = t('disposals.form.errReasonRequired')
    }
    return errs
  }

  const handleSubmit = async (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const errs = validate()
    setFieldErrors(errs)
    if (Object.keys(errs).length > 0) {
      setFormError(t('disposals.form.validationSummary'))
      const firstInvalid = formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')
      firstInvalid?.focus()
      return
    }

    const payload: CreateDisposalInput = {
      asset_id: assetId,
      method: method as DisposalMethod,
      component_action: hasComponents ? componentAction : 'DISPOSE_WITH_PARENT',
      reason: reason.trim(),
      proceeds_amount: method === 'SOLD' && proceedsAmount.trim() ? proceedsAmount.trim() : null,
      recipient_name: method !== 'SCRAPPED' ? recipientName.trim() : '',
      disposal_date: disposalDate.trim() || null,
    }

    setSubmitting(true)
    setFormError('')
    try {
      const created = await disposalApi.create(token, payload)
      toast({
        title: t('disposals.toast.createdTitle'),
        description: t('disposals.toast.createdDesc', { code: created.disposal_no }),
        variant: 'success',
      })
      onCreated(created)
      onOpenChange(false)
    } catch (err) {
      if (err instanceof ApiError && err.status === 422 && Object.keys(err.fields).length > 0) {
        const mapped: Record<string, string> = {}
        for (const [k, code] of Object.entries(err.fields)) {
          if (!code) continue
          if (k === 'proceeds_amount' && code === 'invalid_format') {
            mapped.proceeds_amount = t('disposals.form.errProceedsInvalid')
          } else if (k === 'asset_id' && code === 'required') {
            mapped.asset_id = t('disposals.form.errAssetRequired')
          } else if (k === 'method' && code === 'required') {
            mapped.method = t('disposals.form.errMethodRequired')
          } else if (k === 'reason' && code === 'required') {
            mapped.reason = t('disposals.form.errReasonRequired')
          } else {
            mapped[k] = code.replaceAll('_', ' ')
          }
        }
        setFieldErrors(mapped)
        setFormError(t('disposals.form.validationSummary'))
      } else {
        const msg = disposalErrorMessage(err, locale)
        setFormError(msg)
        toast({
          title: t('disposals.toast.createFailTitle'),
          description: msg,
          variant: 'danger',
        })
      }
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open onOpenChange={(next) => (!submitting ? onOpenChange(next) : undefined)}>
      <DialogContent className="flex max-h-[90vh] flex-col overflow-hidden sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('disposals.form.title')}</DialogTitle>
          <DialogDescription>{t('disposals.form.subtitle')}</DialogDescription>
        </DialogHeader>

        <form
          ref={formRef}
          noValidate
          onSubmit={handleSubmit}
          aria-label={t('disposals.form.title')}
          className="flex min-h-0 flex-1 flex-col gap-4 overflow-hidden"
        >
          <div className="flex-1 space-y-4 overflow-y-auto pr-1">
            {formError && (
              <Alert variant="destructive">
                <AlertCircle className="size-4" aria-hidden="true" />
                <AlertDescription>{formError}</AlertDescription>
              </Alert>
            )}

            {/* Target Asset */}
            <div className="space-y-1.5">
              <Label htmlFor="disposal-asset">
                {t('disposals.form.asset')}
                <FieldRequirement required />
              </Label>
              <Select
                value={assetId}
                onValueChange={handleAssetChange}
                disabled={assetsLoading}
              >
                <SelectTrigger
                  id="disposal-asset"
                  className="min-h-11 w-full sm:min-h-9"
                  aria-invalid={Boolean(fieldErrors.asset_id)}
                  aria-describedby={fieldErrors.asset_id ? 'disposal-asset-err' : undefined}
                >
                  <SelectValue
                    placeholder={
                      assetsLoading
                        ? t('disposals.form.assetLoading')
                        : assets.length === 0
                          ? t('disposals.form.assetEmpty')
                          : t('disposals.form.assetPlaceholder')
                    }
                  />
                </SelectTrigger>
                <SelectContent>
                  {assets.map((asset) => (
                    <SelectItem key={asset.id} value={asset.id}>
                      {asset.asset_code} · {asset.name} ({asset.site.name})
                      {asset.component_count > 0
                        ? ` — ${t('disposals.col.componentCount', { count: asset.component_count })}`
                        : ''}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {fieldErrors.asset_id && (
                <p id="disposal-asset-err" role="alert" className="text-xs text-destructive">
                  {fieldErrors.asset_id}
                </p>
              )}

              {selectedAsset && (
                <div className="flex flex-wrap items-center gap-2 pt-1 text-xs text-muted-foreground">
                  <span>
                    {selectedAsset.site.name} › {selectedAsset.location.name}
                  </span>
                  {selectedAsset.component_count > 0 && (
                    <Badge variant="warning" className="gap-1">
                      <Layers className="size-3" aria-hidden="true" />
                      {t('disposals.col.componentCount', {
                        count: selectedAsset.component_count,
                      })}
                    </Badge>
                  )}
                </div>
              )}
            </div>

            {/* Component Handling (only when selected asset has installed components) */}
            {hasComponents && selectedAsset && (
              <div className="space-y-3 rounded-lg border border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] p-3.5 text-[var(--status-warning-fg)]">
                <div className="flex items-start gap-2 text-xs">
                  <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
                  <p>
                    {t('disposals.form.assetComponentsNotice', {
                      count: selectedAsset.component_count,
                    })}
                  </p>
                </div>

                <div className="space-y-1.5">
                  <Label
                    htmlFor="disposal-component-action"
                    className="text-[var(--status-warning-fg)]"
                  >
                    {t('disposals.form.componentAction')}
                    <FieldRequirement required />
                  </Label>
                  <Select
                    value={componentAction}
                    onValueChange={(v) => {
                      setComponentAction(v as DisposalComponentAction)
                      clearError('component_action')
                    }}
                  >
                    <SelectTrigger
                      id="disposal-component-action"
                      className="min-h-11 w-full bg-card text-foreground sm:min-h-9"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {DISPOSAL_COMPONENT_ACTIONS.map((act) => (
                        <SelectItem key={act} value={act}>
                          {formatComponentAction(act, locale)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              </div>
            )}

            {/* Disposal Method & Date */}
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="disposal-method">
                  {t('disposals.form.method')}
                  <FieldRequirement required />
                </Label>
                <Select value={method} onValueChange={handleMethodChange}>
                  <SelectTrigger
                    id="disposal-method"
                    className="min-h-11 w-full sm:min-h-9"
                    aria-invalid={Boolean(fieldErrors.method)}
                    aria-describedby={fieldErrors.method ? 'disposal-method-err' : undefined}
                  >
                    <SelectValue placeholder={t('disposals.form.methodPlaceholder')} />
                  </SelectTrigger>
                  <SelectContent>
                    {DISPOSAL_METHODS.map((m) => (
                      <SelectItem key={m} value={m}>
                        {formatDisposalMethod(m, locale)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {fieldErrors.method && (
                  <p id="disposal-method-err" role="alert" className="text-xs text-destructive">
                    {fieldErrors.method}
                  </p>
                )}
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="disposal-date">
                  {t('disposals.form.disposalDate')}
                  <FieldRequirement />
                </Label>
                <DatePicker
                  id="disposal-date"
                  value={disposalDate}
                  onChange={(v) => {
                    setDisposalDate(v)
                    clearError('disposal_date')
                  }}
                  placeholder={t('disposals.form.disposalDatePlaceholder')}
                  ariaLabel={t('disposals.form.disposalDate')}
                  clearable
                  className="min-h-11 sm:min-h-9"
                />
              </div>
            </div>

            {/* Conditional fields for SOLD / DONATED */}
            {method === 'SOLD' && (
              <div className="grid gap-4 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor="disposal-proceeds">
                    {t('disposals.form.proceedsAmount')}
                    <FieldRequirement />
                  </Label>
                  <Input
                    id="disposal-proceeds"
                    inputMode="decimal"
                    value={proceedsAmount}
                    onChange={(e) => {
                      setProceedsAmount(e.target.value)
                      clearError('proceeds_amount')
                    }}
                    placeholder={t('disposals.form.proceedsPlaceholder')}
                    aria-invalid={Boolean(fieldErrors.proceeds_amount)}
                    aria-describedby={
                      fieldErrors.proceeds_amount ? 'disposal-proceeds-err' : 'disposal-proceeds-hint'
                    }
                    className="min-h-11 font-mono text-base tabular-nums sm:min-h-9 sm:text-sm"
                  />
                  {fieldErrors.proceeds_amount ? (
                    <p
                      id="disposal-proceeds-err"
                      role="alert"
                      className="text-xs text-destructive"
                    >
                      {fieldErrors.proceeds_amount}
                    </p>
                  ) : (
                    <p id="disposal-proceeds-hint" className="text-[11px] text-muted-foreground">
                      {t('disposals.form.proceedsHint')}
                    </p>
                  )}
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor="disposal-recipient">
                    {t('disposals.form.buyerName')}
                    <FieldRequirement />
                  </Label>
                  <Input
                    id="disposal-recipient"
                    value={recipientName}
                    onChange={(e) => {
                      setRecipientName(e.target.value)
                      clearError('recipient_name')
                    }}
                    placeholder={t('disposals.form.buyerPlaceholder')}
                    className="min-h-11 text-base sm:min-h-9 sm:text-sm"
                  />
                </div>
              </div>
            )}

            {method === 'DONATED' && (
              <div className="space-y-1.5">
                <Label htmlFor="disposal-recipient">
                  {t('disposals.form.recipientName')}
                  <FieldRequirement />
                </Label>
                <Input
                  id="disposal-recipient"
                  value={recipientName}
                  onChange={(e) => {
                    setRecipientName(e.target.value)
                    clearError('recipient_name')
                  }}
                  placeholder={t('disposals.form.recipientPlaceholder')}
                  className="min-h-11 text-base sm:min-h-9 sm:text-sm"
                />
              </div>
            )}

            {/* Reason */}
            <div className="space-y-1.5">
              <Label htmlFor="disposal-reason">
                {t('disposals.form.reason')}
                <FieldRequirement required />
              </Label>
              <Textarea
                id="disposal-reason"
                rows={3}
                value={reason}
                onChange={(e) => {
                  setReason(e.target.value)
                  clearError('reason')
                }}
                placeholder={t('disposals.form.reasonPlaceholder')}
                aria-invalid={Boolean(fieldErrors.reason)}
                aria-describedby={fieldErrors.reason ? 'disposal-reason-err' : undefined}
              />
              {fieldErrors.reason && (
                <p id="disposal-reason-err" role="alert" className="text-xs text-destructive">
                  {fieldErrors.reason}
                </p>
              )}
            </div>
          </div>

          <DialogFooter className="gap-2 border-t border-border pt-3">
            <Button
              type="button"
              variant="outline"
              disabled={submitting}
              onClick={() => onOpenChange(false)}
              className="min-h-11 sm:min-h-9"
            >
              {t('common.cancel')}
            </Button>
            <Button
              type="submit"
              variant="destructive"
              disabled={submitting}
              className="min-h-11 sm:min-h-9"
            >
              {submitting ? t('disposals.form.submitting') : t('disposals.form.submit')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
