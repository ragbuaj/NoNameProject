import { useCallback, useEffect, useId, useRef, useState, type FormEvent } from 'react'

import {
  formatMeterValue,
  meterApi,
  meterValuePattern,
  type Asset,
  type AssetPage,
  type Meter,
} from '@/assets/api'
import { categoryApi, type Category } from '@/categories/api'
import { Alert, AlertDescription } from '@/components/ui/alert'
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
import { employeeApi, type Employee } from '@/employees/api'
import { useT } from '@/i18n'
import { jobTemplateApi, type JobTemplateSummary } from '@/jobtemplates/api'
import { ApiError, call } from '@/org/api'
import { vendorApi, type Vendor } from '@/vendors/api'

import {
  formatIntervalUnit,
  formatPMPriority,
  formatTargetType,
  formatTriggerType,
  PM_INTERVAL_UNITS,
  PM_PRIORITIES,
  PM_TARGET_TYPES,
  PM_TRIGGER_TYPES,
  pmApi,
  pmErrorMessage,
  pmFieldMessage,
  type MaintenanceSchedule,
  type MaintenanceScheduleInput,
  type PMIntervalUnit,
  type PMPriority,
  type PMTargetType,
  type PMTriggerType,
} from './api'

const NONE_VALUE = '__none__'
const INTEGER_RE = /^\d+$/

function toDateOnly(iso: string | null | undefined): string {
  if (!iso) return ''
  const match = /^(\d{4}-\d{2}-\d{2})/.exec(iso.trim())
  return match ? match[1] : ''
}

function todayIsoDate(): string {
  const now = new Date()
  const y = String(now.getFullYear()).padStart(4, '0')
  const m = String(now.getMonth() + 1).padStart(2, '0')
  const d = String(now.getDate()).padStart(2, '0')
  return `${y}-${m}-${d}`
}

export interface MaintenanceScheduleFormModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  token: string
  editing?: MaintenanceSchedule | null
  onSaved: (schedule: MaintenanceSchedule) => void
  onConflictReloaded?: (fresh: MaintenanceSchedule) => void
}

export function MaintenanceScheduleFormModal(props: MaintenanceScheduleFormModalProps) {
  if (!props.open) return null
  const modalKey = props.editing?.id ?? 'create'
  return <MaintenanceScheduleFormModalContent key={modalKey} {...props} />
}

function MaintenanceScheduleFormModalContent({
  open,
  onOpenChange,
  token,
  editing,
  onSaved,
  onConflictReloaded,
}: MaintenanceScheduleFormModalProps) {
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

  const submitAbortRef = useRef<AbortController | null>(null)
  useEffect(() => {
    return () => {
      submitAbortRef.current?.abort()
    }
  }, [])

  const formId = useId()
  const codeId = useId()
  const codeErrId = useId()
  const nameId = useId()
  const nameErrId = useId()
  const descId = useId()
  const descErrId = useId()
  const targetTypeId = useId()
  const assetId = useId()
  const assetErrId = useId()
  const categoryId = useId()
  const categoryErrId = useId()
  const templateId = useId()
  const templateErrId = useId()
  const triggerTypeId = useId()
  const intervalValId = useId()
  const intervalValErrId = useId()
  const intervalUnitId = useId()
  const anchorDateId = useId()
  const anchorDateErrId = useId()
  const leadDaysId = useId()
  const leadDaysErrId = useId()
  const meterId = useId()
  const meterErrId = useId()
  const meterNameId = useId()
  const meterNameErrId = useId()
  const meterUnitId = useId()
  const meterUnitErrId = useId()
  const meterIntervalId = useId()
  const meterIntervalErrId = useId()
  const meterLeadId = useId()
  const meterLeadErrId = useId()
  const lastMeterId = useId()
  const lastMeterErrId = useId()
  const priorityId = useId()
  const employeeId = useId()
  const vendorId = useId()

  const [currentEditing, setCurrentEditing] = useState<MaintenanceSchedule | null>(
    () => editing ?? null,
  )
  const isEdit = Boolean(currentEditing)

  // Reference options
  const [assets, setAssets] = useState<Asset[]>([])
  const [categories, setCategories] = useState<Category[]>([])
  const [templates, setTemplates] = useState<JobTemplateSummary[]>([])
  const [employees, setEmployees] = useState<Employee[]>([])
  const [vendors, setVendors] = useState<Vendor[]>([])
  const [meterFetch, setMeterFetch] = useState<{ assetId: string; items: Meter[] } | null>(null)

  // Form fields
  const [code, setCode] = useState(() => editing?.code ?? '')
  const [name, setName] = useState(() => editing?.name ?? '')
  const [description, setDescription] = useState(() => editing?.description ?? '')
  const [targetType, setTargetType] = useState<PMTargetType>(() => editing?.target_type ?? 'ASSET')
  const [selectedAssetId, setSelectedAssetId] = useState<string>(() => editing?.asset_id ?? '')
  const [selectedCategoryId, setSelectedCategoryId] = useState<string>(
    () => editing?.category_id ?? '',
  )
  const [selectedTemplateId, setSelectedTemplateId] = useState<string>(
    () => editing?.job_template_id ?? '',
  )
  const [triggerType, setTriggerType] = useState<PMTriggerType>(
    () => editing?.trigger_type ?? 'TIME_FIXED',
  )
  const [intervalValue, setIntervalValue] = useState<string>(() =>
    editing?.interval_value != null ? String(editing.interval_value) : '30',
  )
  const [intervalUnit, setIntervalUnit] = useState<PMIntervalUnit>(
    () => editing?.interval_unit ?? 'DAY',
  )
  const [anchorDate, setAnchorDate] = useState<string>(
    () => toDateOnly(editing?.anchor_date) || todayIsoDate(),
  )
  const [leadDays, setLeadDays] = useState<string>(() =>
    editing?.lead_days != null ? String(editing.lead_days) : '7',
  )
  const [selectedMeterId, setSelectedMeterId] = useState<string>(() => editing?.meter_id ?? '')
  const [meterName, setMeterName] = useState<string>(() => editing?.meter_name ?? '')
  const [meterUnit, setMeterUnit] = useState<string>(() => editing?.meter_unit ?? '')
  const [meterInterval, setMeterInterval] = useState<string>(() => editing?.meter_interval ?? '')
  const [meterLead, setMeterLead] = useState<string>(() => editing?.meter_lead ?? '0')
  const [lastMeterValue, setLastMeterValue] = useState<string>(
    () => editing?.last_meter_value ?? '',
  )
  const [priority, setPriority] = useState<PMPriority>(() => editing?.priority ?? 'MEDIUM')
  const [selectedEmployeeId, setSelectedEmployeeId] = useState<string>(
    () => editing?.assigned_employee_id ?? '',
  )
  const [selectedVendorId, setSelectedVendorId] = useState<string>(() => editing?.vendor_id ?? '')

  // Errors & submission state
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})
  const [formAlert, setFormAlert] = useState<{
    variant: 'destructive' | 'default'
    tone?: 'warning'
    message: string
  } | null>(null)
  const [submitting, setSubmitting] = useState(false)

  const clearFieldError = (field: string) => {
    setFieldErrors((prev) => {
      if (!prev[field]) return prev
      const next = { ...prev }
      delete next[field]
      return next
    })
  }

  // Load reference lists in parallel (fail-open for optional selectors)
  useEffect(() => {
    const ctrl = new AbortController()
    const tok = getToken()

    call<AssetPage>(tok, 'GET', '/api/v1/assets?sort=name&limit=100', undefined, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) setAssets(res.items ?? [])
      })
      .catch(() => undefined)

    categoryApi
      .list(tok, ctrl.signal)
      .then((items) => {
        if (!ctrl.signal.aborted) setCategories(items.filter((c) => c.is_active))
      })
      .catch(() => undefined)

    jobTemplateApi
      .list(tok, { active_only: true, limit: 100 }, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) setTemplates(res.items ?? [])
      })
      .catch(() => undefined)

    employeeApi
      .list(tok, { companyId: '', active: 'true', query: '' }, null, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) setEmployees(res.items ?? [])
      })
      .catch(() => undefined)

    vendorApi
      .list(tok, { role: '', active: 'true', query: '' }, null, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) setVendors(res.items ?? [])
      })
      .catch(() => undefined)

    return () => ctrl.abort()
  }, [getToken])

  const needsAssetMeters = targetType === 'ASSET' && triggerType === 'METER' && Boolean(selectedAssetId)
  const assetMeters =
    needsAssetMeters && meterFetch?.assetId === selectedAssetId ? meterFetch.items : []
  const loadingMeters = needsAssetMeters && meterFetch?.assetId !== selectedAssetId

  // Load meters when target is ASSET + trigger is METER + asset is selected
  useEffect(() => {
    if (!needsAssetMeters) return
    const ctrl = new AbortController()
    const targetAssetId = selectedAssetId
    meterApi
      .list(getToken(), targetAssetId, ctrl.signal)
      .then((items) => {
        if (ctrl.signal.aborted) return
        setMeterFetch({ assetId: targetAssetId, items })
        setSelectedMeterId((prev) =>
          prev && items.some((m) => m.id === prev) ? prev : items.length === 1 ? items[0].id : '',
        )
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setMeterFetch({ assetId: targetAssetId, items: [] })
      })
    return () => ctrl.abort()
  }, [getToken, needsAssetMeters, selectedAssetId])

  const applyScheduleToForm = useCallback((s: MaintenanceSchedule) => {
    setCurrentEditing(s)
    setCode(s.code)
    setName(s.name)
    setDescription(s.description ?? '')
    setTargetType(s.target_type)
    setSelectedAssetId(s.asset_id ?? '')
    setSelectedCategoryId(s.category_id ?? '')
    setSelectedTemplateId(s.job_template_id)
    setTriggerType(s.trigger_type)
    setIntervalValue(s.interval_value != null ? String(s.interval_value) : '30')
    setIntervalUnit(s.interval_unit ?? 'DAY')
    setAnchorDate(toDateOnly(s.anchor_date) || todayIsoDate())
    setLeadDays(String(s.lead_days ?? 7))
    setSelectedMeterId(s.meter_id ?? '')
    setMeterName(s.meter_name ?? '')
    setMeterUnit(s.meter_unit ?? '')
    setMeterInterval(s.meter_interval ?? '')
    setMeterLead(s.meter_lead ?? '0')
    setLastMeterValue(s.last_meter_value ?? '')
    setPriority(s.priority)
    setSelectedEmployeeId(s.assigned_employee_id ?? '')
    setSelectedVendorId(s.vendor_id ?? '')
  }, [])

  const validateClient = (): Record<string, string> => {
    const errs: Record<string, string> = {}
    const trimmedCode = code.trim()
    const trimmedName = name.trim()

    if (!trimmedCode) {
      errs.code = pmFieldMessage('code', 'required', locale) ?? 'Required'
    } else if (trimmedCode.length > 64) {
      errs.code = pmFieldMessage('code', 'too_long', locale) ?? 'Too long'
    }

    if (!trimmedName) {
      errs.name = pmFieldMessage('name', 'required', locale) ?? 'Required'
    } else if (trimmedName.length > 200) {
      errs.name = pmFieldMessage('name', 'too_long', locale) ?? 'Too long'
    }

    if (targetType === 'ASSET' && !selectedAssetId) {
      errs.asset_id = pmFieldMessage('asset_id', 'required', locale) ?? 'Required'
    }
    if (targetType === 'CATEGORY' && !selectedCategoryId) {
      errs.category_id = pmFieldMessage('category_id', 'required', locale) ?? 'Required'
    }

    if (!selectedTemplateId) {
      errs.job_template_id = pmFieldMessage('job_template_id', 'required', locale) ?? 'Required'
    }

    if (triggerType === 'TIME_FIXED' || triggerType === 'TIME_FLOATING') {
      const iv = intervalValue.trim()
      if (!iv) {
        errs.interval_value = pmFieldMessage('interval_value', 'required', locale) ?? 'Required'
      } else if (!INTEGER_RE.test(iv) || Number(iv) < 1 || Number(iv) > 3650) {
        errs.interval_value = pmFieldMessage('interval_value', 'out_of_range', locale) ?? 'Invalid'
      }

      if (!anchorDate.trim()) {
        errs.anchor_date = pmFieldMessage('anchor_date', 'required', locale) ?? 'Required'
      }

      const ld = leadDays.trim()
      if (ld !== '' && (!INTEGER_RE.test(ld) || Number(ld) < 0 || Number(ld) > 365)) {
        errs.lead_days = pmFieldMessage('lead_days', 'out_of_range', locale) ?? 'Invalid'
      }
    } else {
      if (targetType === 'ASSET' && !selectedMeterId) {
        errs.meter_id = pmFieldMessage('meter_id', 'required', locale) ?? 'Required'
      }
      if (targetType === 'CATEGORY') {
        if (!meterName.trim()) {
          errs.meter_name = pmFieldMessage('meter_name', 'required', locale) ?? 'Required'
        } else if (meterName.trim().length > 60) {
          errs.meter_name = pmFieldMessage('meter_name', 'too_long', locale) ?? 'Too long'
        }
        if (!meterUnit.trim()) {
          errs.meter_unit = pmFieldMessage('meter_unit', 'required', locale) ?? 'Required'
        } else if (meterUnit.trim().length > 12) {
          errs.meter_unit = pmFieldMessage('meter_unit', 'too_long', locale) ?? 'Too long'
        }
      }

      const mi = meterInterval.trim()
      if (!mi) {
        errs.meter_interval = pmFieldMessage('meter_interval', 'required', locale) ?? 'Required'
      } else if (!meterValuePattern.test(mi) || Number(mi) <= 0) {
        errs.meter_interval = pmFieldMessage('meter_interval', 'invalid', locale) ?? 'Invalid'
      }

      const ml = meterLead.trim()
      if (ml !== '' && !meterValuePattern.test(ml)) {
        errs.meter_lead = pmFieldMessage('meter_lead', 'invalid', locale) ?? 'Invalid'
      }

      const lm = lastMeterValue.trim()
      if (lm !== '' && !meterValuePattern.test(lm)) {
        errs.last_meter_value = pmFieldMessage('last_meter_value', 'invalid', locale) ?? 'Invalid'
      }
    }

    return errs
  }

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (submitting) return

    const errs = validateClient()
    if (Object.keys(errs).length > 0) {
      setFieldErrors(errs)
      setFormAlert(null)
      return
    }

    setFieldErrors({})
    setFormAlert(null)

    const payload: MaintenanceScheduleInput = {
      code: code.trim(),
      name: name.trim(),
      description: description.trim(),
      target_type: targetType,
      asset_id: targetType === 'ASSET' ? selectedAssetId : null,
      category_id: targetType === 'CATEGORY' ? selectedCategoryId : null,
      job_template_id: selectedTemplateId,
      trigger_type: triggerType,
      priority,
      assigned_employee_id: selectedEmployeeId || null,
      vendor_id: selectedVendorId || null,
    }

    if (triggerType === 'TIME_FIXED' || triggerType === 'TIME_FLOATING') {
      payload.interval_value = Number(intervalValue.trim())
      payload.interval_unit = intervalUnit
      payload.anchor_date = anchorDate.trim()
      payload.lead_days = leadDays.trim() === '' ? 7 : Number(leadDays.trim())
    } else {
      payload.meter_interval = meterInterval.trim()
      payload.meter_lead = meterLead.trim() === '' ? '0' : meterLead.trim()
      if (lastMeterValue.trim() !== '') {
        payload.last_meter_value = lastMeterValue.trim()
      }
      if (targetType === 'ASSET') {
        payload.meter_id = selectedMeterId
      } else {
        payload.meter_name = meterName.trim()
        payload.meter_unit = meterUnit.trim()
      }
    }

    submitAbortRef.current?.abort()
    const ctrl = new AbortController()
    submitAbortRef.current = ctrl
    setSubmitting(true)

    try {
      const saved = currentEditing
        ? await pmApi.update(
            getToken(),
            currentEditing.id,
            { ...payload, version: currentEditing.version },
            ctrl.signal,
          )
        : await pmApi.create(getToken(), payload, ctrl.signal)

      if (ctrl.signal.aborted) return
      toast({
        title: isEdit ? t('pm.toast.updateSuccessTitle') : t('pm.toast.createSuccessTitle'),
        description: isEdit
          ? t('pm.toast.updateSuccessDesc', { code: saved.code })
          : t('pm.toast.createSuccessDesc', { code: saved.code }),
        variant: 'success',
      })
      onSaved(saved)
      onOpenChange(false)
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return

      if (err instanceof ApiError && err.status === 409 && err.code === 'version_conflict' && currentEditing) {
        try {
          const fresh = await pmApi.get(getToken(), currentEditing.id, ctrl.signal)
          if (ctrl.signal.aborted) return
          applyScheduleToForm(fresh)
          onConflictReloaded?.(fresh)
          setFormAlert({ variant: 'default', tone: 'warning', message: t('pm.form.conflictReloaded') })
          toast({
            title: t('pm.form.conflictTitle'),
            description: pmErrorMessage(err, localeRef.current),
            variant: 'warning',
          })
        } catch {
          if (ctrl.signal.aborted) return
          setFormAlert({ variant: 'destructive', message: t('pm.form.conflictReloadFailed') })
        }
        return
      }

      if (err instanceof ApiError && err.status === 409 && (err.code === 'code_taken' || err.code === 'duplicate_code')) {
        const msg = pmFieldMessage('code', 'code_taken', localeRef.current) ?? pmErrorMessage(err, localeRef.current)
        setFieldErrors({ code: msg })
        setFormAlert({ variant: 'destructive', message: msg })
        toast({
          title: isEdit ? t('pm.toast.updateFailTitle') : t('pm.toast.createFailTitle'),
          description: msg,
          variant: 'danger',
        })
        return
      }

      if (err instanceof ApiError && err.status === 422 && err.fields) {
        const mapped: Record<string, string> = {}
        for (const [f, fCode] of Object.entries(err.fields)) {
          const msg = pmFieldMessage(f, fCode, localeRef.current)
          if (msg) mapped[f] = msg
        }
        if (Object.keys(mapped).length > 0) {
          setFieldErrors(mapped)
        }
      }

      const msg = pmErrorMessage(err, localeRef.current)
      setFormAlert({ variant: 'destructive', message: msg })
      toast({
        title: isEdit ? t('pm.toast.updateFailTitle') : t('pm.toast.createFailTitle'),
        description: msg,
        variant: 'danger',
      })
    } finally {
      if (!ctrl.signal.aborted) setSubmitting(false)
    }
  }

  const isTimeTrigger = triggerType === 'TIME_FIXED' || triggerType === 'TIME_FLOATING'

  return (
    <Dialog open={open} onOpenChange={(next) => !submitting && onOpenChange(next)}>
      <DialogContent className="flex max-h-[90dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-3xl">
        <DialogHeader className="border-b border-border px-6 py-4">
          <DialogTitle>{isEdit ? t('pm.form.editTitle') : t('pm.form.createTitle')}</DialogTitle>
          <DialogDescription>
            {isEdit ? t('pm.form.editDesc') : t('pm.form.createDesc')}
          </DialogDescription>
        </DialogHeader>

        <form
          id={formId}
          noValidate
          onSubmit={(e) => void handleSubmit(e)}
          className="flex-1 space-y-5 overflow-y-auto px-6 py-5"
        >
          {formAlert && (
            <Alert
              variant={formAlert.variant}
              className={
                formAlert.tone === 'warning'
                  ? 'border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] text-[var(--status-warning-fg)]'
                  : undefined
              }
            >
              <AlertDescription>{formAlert.message}</AlertDescription>
            </Alert>
          )}

          {/* Code & Name */}
          <div className="grid gap-4 sm:grid-cols-[12rem_1fr]">
            <div className="space-y-1.5">
              <Label htmlFor={codeId}>
                {t('pm.form.codeLabel')}
                <FieldRequirement required />
              </Label>
              <Input
                id={codeId}
                value={code}
                onChange={(e) => {
                  setCode(e.target.value)
                  clearFieldError('code')
                }}
                placeholder={t('pm.form.codePlaceholder')}
                maxLength={64}
                aria-required="true"
                aria-invalid={Boolean(fieldErrors.code)}
                aria-describedby={fieldErrors.code ? codeErrId : undefined}
                className="font-mono"
              />
              {fieldErrors.code && (
                <p id={codeErrId} className="text-xs text-destructive" role="alert">
                  {fieldErrors.code}
                </p>
              )}
            </div>

            <div className="space-y-1.5">
              <Label htmlFor={nameId}>
                {t('pm.form.nameLabel')}
                <FieldRequirement required />
              </Label>
              <Input
                id={nameId}
                value={name}
                onChange={(e) => {
                  setName(e.target.value)
                  clearFieldError('name')
                }}
                placeholder={t('pm.form.namePlaceholder')}
                maxLength={200}
                aria-required="true"
                aria-invalid={Boolean(fieldErrors.name)}
                aria-describedby={fieldErrors.name ? nameErrId : undefined}
              />
              {fieldErrors.name && (
                <p id={nameErrId} className="text-xs text-destructive" role="alert">
                  {fieldErrors.name}
                </p>
              )}
            </div>
          </div>

          {/* Description */}
          <div className="space-y-1.5">
            <Label htmlFor={descId}>
              {t('pm.form.descriptionLabel')}
              <FieldRequirement />
            </Label>
            <Textarea
              id={descId}
              rows={2}
              value={description}
              onChange={(e) => {
                setDescription(e.target.value)
                clearFieldError('description')
              }}
              placeholder={t('pm.form.descriptionPlaceholder')}
              maxLength={4000}
              aria-invalid={Boolean(fieldErrors.description)}
              aria-describedby={fieldErrors.description ? descErrId : undefined}
            />
            {fieldErrors.description && (
              <p id={descErrId} className="text-xs text-destructive" role="alert">
                {fieldErrors.description}
              </p>
            )}
          </div>

          {/* Target Type + Asset / Category */}
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor={targetTypeId}>
                {t('pm.form.targetTypeLabel')}
                <FieldRequirement required />
              </Label>
              <Select
                value={targetType}
                onValueChange={(v) => {
                  const next = v as PMTargetType
                  setTargetType(next)
                  clearFieldError('target_type')
                  clearFieldError('asset_id')
                  clearFieldError('category_id')
                  clearFieldError('meter_id')
                }}
              >
                <SelectTrigger id={targetTypeId} aria-required="true">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {PM_TARGET_TYPES.map((tt) => (
                    <SelectItem key={tt} value={tt}>
                      {formatTargetType(tt, locale)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            {targetType === 'ASSET' ? (
              <div className="space-y-1.5">
                <Label htmlFor={assetId}>
                  {t('pm.form.assetLabel')}
                  <FieldRequirement required />
                </Label>
                <Select
                  value={selectedAssetId}
                  onValueChange={(v) => {
                    setSelectedAssetId(v)
                    setSelectedMeterId('')
                    clearFieldError('asset_id')
                    clearFieldError('meter_id')
                  }}
                >
                  <SelectTrigger
                    id={assetId}
                    aria-required="true"
                    aria-invalid={Boolean(fieldErrors.asset_id)}
                    aria-describedby={fieldErrors.asset_id ? assetErrId : undefined}
                  >
                    <SelectValue placeholder={t('pm.form.assetPlaceholder')} />
                  </SelectTrigger>
                  <SelectContent>
                    {currentEditing?.asset_id &&
                      !assets.some((a) => a.id === currentEditing.asset_id) && (
                        <SelectItem value={currentEditing.asset_id}>
                          {currentEditing.asset_code
                            ? `${currentEditing.asset_code} · ${currentEditing.asset_name ?? ''}`
                            : currentEditing.asset_name || currentEditing.asset_id}
                        </SelectItem>
                      )}
                    {assets.map((a) => (
                      <SelectItem key={a.id} value={a.id}>
                        {a.asset_code} · {a.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {fieldErrors.asset_id && (
                  <p id={assetErrId} className="text-xs text-destructive" role="alert">
                    {fieldErrors.asset_id}
                  </p>
                )}
              </div>
            ) : (
              <div className="space-y-1.5">
                <Label htmlFor={categoryId}>
                  {t('pm.form.categoryLabel')}
                  <FieldRequirement required />
                </Label>
                <Select
                  value={selectedCategoryId}
                  onValueChange={(v) => {
                    setSelectedCategoryId(v)
                    clearFieldError('category_id')
                  }}
                >
                  <SelectTrigger
                    id={categoryId}
                    aria-required="true"
                    aria-invalid={Boolean(fieldErrors.category_id)}
                    aria-describedby={fieldErrors.category_id ? categoryErrId : undefined}
                  >
                    <SelectValue placeholder={t('pm.form.categoryPlaceholder')} />
                  </SelectTrigger>
                  <SelectContent>
                    {currentEditing?.category_id &&
                      !categories.some((c) => c.id === currentEditing.category_id) && (
                        <SelectItem value={currentEditing.category_id}>
                          {currentEditing.category_name || currentEditing.category_id}
                        </SelectItem>
                      )}
                    {categories.map((c) => (
                      <SelectItem key={c.id} value={c.id}>
                        {c.code ? `${c.code} · ${c.name}` : c.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {fieldErrors.category_id && (
                  <p id={categoryErrId} className="text-xs text-destructive" role="alert">
                    {fieldErrors.category_id}
                  </p>
                )}
              </div>
            )}
          </div>

          {/* Job Template + Trigger Type */}
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor={templateId}>
                {t('pm.form.templateLabel')}
                <FieldRequirement required />
              </Label>
              <Select
                value={selectedTemplateId}
                onValueChange={(v) => {
                  setSelectedTemplateId(v)
                  clearFieldError('job_template_id')
                }}
              >
                <SelectTrigger
                  id={templateId}
                  aria-required="true"
                  aria-invalid={Boolean(fieldErrors.job_template_id)}
                  aria-describedby={fieldErrors.job_template_id ? templateErrId : undefined}
                >
                  <SelectValue placeholder={t('pm.form.templatePlaceholder')} />
                </SelectTrigger>
                <SelectContent>
                  {currentEditing?.job_template_id &&
                    !templates.some((tpl) => tpl.id === currentEditing.job_template_id) && (
                      <SelectItem value={currentEditing.job_template_id}>
                        {currentEditing.job_template_code
                          ? `${currentEditing.job_template_code} · ${currentEditing.job_template_name ?? ''}`
                          : currentEditing.job_template_name || currentEditing.job_template_id}
                      </SelectItem>
                    )}
                  {templates.map((tpl) => (
                    <SelectItem key={tpl.id} value={tpl.id}>
                      {tpl.code} · {tpl.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {fieldErrors.job_template_id && (
                <p id={templateErrId} className="text-xs text-destructive" role="alert">
                  {fieldErrors.job_template_id}
                </p>
              )}
            </div>

            <div className="space-y-1.5">
              <Label htmlFor={triggerTypeId}>
                {t('pm.form.triggerTypeLabel')}
                <FieldRequirement required />
              </Label>
              <Select
                value={triggerType}
                onValueChange={(v) => {
                  setTriggerType(v as PMTriggerType)
                  clearFieldError('trigger_type')
                  clearFieldError('interval_value')
                  clearFieldError('anchor_date')
                  clearFieldError('meter_id')
                  clearFieldError('meter_interval')
                }}
              >
                <SelectTrigger id={triggerTypeId} aria-required="true">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {PM_TRIGGER_TYPES.map((tr) => (
                    <SelectItem key={tr} value={tr}>
                      {formatTriggerType(tr, locale)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          {/* Conditional Trigger Configuration */}
          <div className="space-y-4 rounded-lg border border-border bg-muted/25 p-4">
            {isTimeTrigger ? (
              <div className="grid gap-4 sm:grid-cols-2">
                <div className="grid grid-cols-[1fr_7.5rem] gap-2">
                  <div className="space-y-1.5">
                    <Label htmlFor={intervalValId}>
                      {t('pm.form.intervalValueLabel')}
                      <FieldRequirement required />
                    </Label>
                    <Input
                      id={intervalValId}
                      type="number"
                      min={1}
                      max={3650}
                      step={1}
                      value={intervalValue}
                      onChange={(e) => {
                        setIntervalValue(e.target.value)
                        clearFieldError('interval_value')
                      }}
                      placeholder={t('pm.form.intervalValuePlaceholder')}
                      aria-required="true"
                      aria-invalid={Boolean(fieldErrors.interval_value)}
                      aria-describedby={fieldErrors.interval_value ? intervalValErrId : undefined}
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor={intervalUnitId}>
                      {t('pm.form.intervalUnitLabel')}
                      <FieldRequirement required />
                    </Label>
                    <Select
                      value={intervalUnit}
                      onValueChange={(v) => setIntervalUnit(v as PMIntervalUnit)}
                    >
                      <SelectTrigger id={intervalUnitId} aria-required="true">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {PM_INTERVAL_UNITS.map((u) => (
                          <SelectItem key={u} value={u}>
                            {formatIntervalUnit(u, 2, locale)}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                  {fieldErrors.interval_value && (
                    <p
                      id={intervalValErrId}
                      className="col-span-2 text-xs text-destructive"
                      role="alert"
                    >
                      {fieldErrors.interval_value}
                    </p>
                  )}
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor={anchorDateId}>
                    {t('pm.form.anchorDateLabel')}
                    <FieldRequirement required />
                  </Label>
                  <DatePicker
                    id={anchorDateId}
                    value={anchorDate}
                    onChange={(next) => {
                      setAnchorDate(next)
                      clearFieldError('anchor_date')
                    }}
                    placeholder={t('pm.form.anchorDatePlaceholder')}
                    ariaLabel={t('pm.form.anchorDateLabel')}
                    aria-required={true}
                    aria-invalid={Boolean(fieldErrors.anchor_date)}
                    aria-describedby={fieldErrors.anchor_date ? anchorDateErrId : undefined}
                  />
                  {fieldErrors.anchor_date && (
                    <p id={anchorDateErrId} className="text-xs text-destructive" role="alert">
                      {fieldErrors.anchor_date}
                    </p>
                  )}
                </div>

                <div className="space-y-1.5 sm:col-span-2 sm:max-w-xs">
                  <Label htmlFor={leadDaysId}>
                    {t('pm.form.leadDaysLabel')}
                    <FieldRequirement />
                  </Label>
                  <Input
                    id={leadDaysId}
                    type="number"
                    min={0}
                    max={365}
                    step={1}
                    value={leadDays}
                    onChange={(e) => {
                      setLeadDays(e.target.value)
                      clearFieldError('lead_days')
                    }}
                    placeholder={t('pm.form.leadDaysPlaceholder')}
                    aria-invalid={Boolean(fieldErrors.lead_days)}
                    aria-describedby={fieldErrors.lead_days ? leadDaysErrId : undefined}
                  />
                  {fieldErrors.lead_days && (
                    <p id={leadDaysErrId} className="text-xs text-destructive" role="alert">
                      {fieldErrors.lead_days}
                    </p>
                  )}
                </div>
              </div>
            ) : (
              <div className="space-y-4">
                {targetType === 'ASSET' ? (
                  <div className="space-y-1.5">
                    <Label htmlFor={meterId}>
                      {t('pm.form.meterLabel')}
                      <FieldRequirement required />
                    </Label>
                    {loadingMeters ? (
                      <p className="text-xs text-muted-foreground">{t('pm.form.meterLoading')}</p>
                    ) : selectedAssetId && assetMeters.length === 0 ? (
                      <Alert className="border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] text-[var(--status-warning-fg)]">
                        <AlertDescription>{t('pm.form.meterEmptyHint')}</AlertDescription>
                      </Alert>
                    ) : (
                      <Select
                        value={selectedMeterId}
                        onValueChange={(v) => {
                          setSelectedMeterId(v)
                          clearFieldError('meter_id')
                        }}
                        disabled={!selectedAssetId}
                      >
                        <SelectTrigger
                          id={meterId}
                          aria-required="true"
                          aria-invalid={Boolean(fieldErrors.meter_id)}
                          aria-describedby={fieldErrors.meter_id ? meterErrId : undefined}
                        >
                          <SelectValue placeholder={t('pm.form.meterPlaceholder')} />
                        </SelectTrigger>
                        <SelectContent>
                          {assetMeters.map((m) => {
                            const latestText = m.latest
                              ? `${formatMeterValue(m.latest.value, locale)} ${m.unit}`
                              : `0 ${m.unit}`
                            return (
                              <SelectItem key={m.id} value={m.id}>
                                {m.name} ({latestText})
                              </SelectItem>
                            )
                          })}
                        </SelectContent>
                      </Select>
                    )}
                    {fieldErrors.meter_id && (
                      <p id={meterErrId} className="text-xs text-destructive" role="alert">
                        {fieldErrors.meter_id}
                      </p>
                    )}
                  </div>
                ) : (
                  <div className="grid gap-4 sm:grid-cols-2">
                    <div className="space-y-1.5">
                      <Label htmlFor={meterNameId}>
                        {t('pm.form.meterNameLabel')}
                        <FieldRequirement required />
                      </Label>
                      <Input
                        id={meterNameId}
                        value={meterName}
                        onChange={(e) => {
                          setMeterName(e.target.value)
                          clearFieldError('meter_name')
                        }}
                        placeholder={t('pm.form.meterNamePlaceholder')}
                        maxLength={60}
                        aria-required="true"
                        aria-invalid={Boolean(fieldErrors.meter_name)}
                        aria-describedby={fieldErrors.meter_name ? meterNameErrId : undefined}
                      />
                      {fieldErrors.meter_name && (
                        <p id={meterNameErrId} className="text-xs text-destructive" role="alert">
                          {fieldErrors.meter_name}
                        </p>
                      )}
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor={meterUnitId}>
                        {t('pm.form.meterUnitLabel')}
                        <FieldRequirement required />
                      </Label>
                      <Input
                        id={meterUnitId}
                        value={meterUnit}
                        onChange={(e) => {
                          setMeterUnit(e.target.value)
                          clearFieldError('meter_unit')
                        }}
                        placeholder={t('pm.form.meterUnitPlaceholder')}
                        maxLength={12}
                        aria-required="true"
                        aria-invalid={Boolean(fieldErrors.meter_unit)}
                        aria-describedby={fieldErrors.meter_unit ? meterUnitErrId : undefined}
                      />
                      {fieldErrors.meter_unit && (
                        <p id={meterUnitErrId} className="text-xs text-destructive" role="alert">
                          {fieldErrors.meter_unit}
                        </p>
                      )}
                    </div>
                  </div>
                )}

                <div className="grid gap-4 sm:grid-cols-3">
                  <div className="space-y-1.5">
                    <Label htmlFor={meterIntervalId}>
                      {t('pm.form.meterIntervalLabel')}
                      <FieldRequirement required />
                    </Label>
                    <Input
                      id={meterIntervalId}
                      inputMode="decimal"
                      value={meterInterval}
                      onChange={(e) => {
                        setMeterInterval(e.target.value)
                        clearFieldError('meter_interval')
                      }}
                      placeholder={t('pm.form.meterIntervalPlaceholder')}
                      aria-required="true"
                      aria-invalid={Boolean(fieldErrors.meter_interval)}
                      aria-describedby={fieldErrors.meter_interval ? meterIntervalErrId : undefined}
                    />
                    {fieldErrors.meter_interval && (
                      <p id={meterIntervalErrId} className="text-xs text-destructive" role="alert">
                        {fieldErrors.meter_interval}
                      </p>
                    )}
                  </div>

                  <div className="space-y-1.5">
                    <Label htmlFor={meterLeadId}>
                      {t('pm.form.meterLeadLabel')}
                      <FieldRequirement />
                    </Label>
                    <Input
                      id={meterLeadId}
                      inputMode="decimal"
                      value={meterLead}
                      onChange={(e) => {
                        setMeterLead(e.target.value)
                        clearFieldError('meter_lead')
                      }}
                      placeholder={t('pm.form.meterLeadPlaceholder')}
                      aria-invalid={Boolean(fieldErrors.meter_lead)}
                      aria-describedby={fieldErrors.meter_lead ? meterLeadErrId : undefined}
                    />
                    {fieldErrors.meter_lead && (
                      <p id={meterLeadErrId} className="text-xs text-destructive" role="alert">
                        {fieldErrors.meter_lead}
                      </p>
                    )}
                  </div>

                  <div className="space-y-1.5">
                    <Label htmlFor={lastMeterId}>
                      {t('pm.form.lastMeterLabel')}
                      <FieldRequirement />
                    </Label>
                    <Input
                      id={lastMeterId}
                      inputMode="decimal"
                      value={lastMeterValue}
                      onChange={(e) => {
                        setLastMeterValue(e.target.value)
                        clearFieldError('last_meter_value')
                      }}
                      placeholder={t('pm.form.lastMeterPlaceholder')}
                      aria-invalid={Boolean(fieldErrors.last_meter_value)}
                      aria-describedby={fieldErrors.last_meter_value ? lastMeterErrId : undefined}
                    />
                    {fieldErrors.last_meter_value && (
                      <p id={lastMeterErrId} className="text-xs text-destructive" role="alert">
                        {fieldErrors.last_meter_value}
                      </p>
                    )}
                  </div>
                </div>
              </div>
            )}
          </div>

          {/* Priority, Employee, Vendor */}
          <div className="grid gap-4 sm:grid-cols-3">
            <div className="space-y-1.5">
              <Label htmlFor={priorityId}>
                {t('pm.form.priorityLabel')}
                <FieldRequirement />
              </Label>
              <Select value={priority} onValueChange={(v) => setPriority(v as PMPriority)}>
                <SelectTrigger id={priorityId}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {PM_PRIORITIES.map((p) => (
                    <SelectItem key={p} value={p}>
                      {formatPMPriority(p, locale)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1.5">
              <Label htmlFor={employeeId}>
                {t('pm.form.employeeLabel')}
                <FieldRequirement />
              </Label>
              <Select
                value={selectedEmployeeId || NONE_VALUE}
                onValueChange={(v) => setSelectedEmployeeId(v === NONE_VALUE ? '' : v)}
              >
                <SelectTrigger id={employeeId}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE_VALUE}>{t('pm.form.employeeNone')}</SelectItem>
                  {employees.map((emp) => (
                    <SelectItem key={emp.id} value={emp.id}>
                      {emp.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1.5">
              <Label htmlFor={vendorId}>
                {t('pm.form.vendorLabel')}
                <FieldRequirement />
              </Label>
              <Select
                value={selectedVendorId || NONE_VALUE}
                onValueChange={(v) => setSelectedVendorId(v === NONE_VALUE ? '' : v)}
              >
                <SelectTrigger id={vendorId}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE_VALUE}>{t('pm.form.vendorNone')}</SelectItem>
                  {vendors.map((v) => (
                    <SelectItem key={v.id} value={v.id}>
                      {v.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>
        </form>

        <DialogFooter className="border-t border-border px-6 py-4">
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
            form={formId}
            disabled={submitting}
            className="min-h-11 sm:min-h-9"
          >
            {submitting
              ? t('pm.form.saving')
              : isEdit
                ? t('pm.form.saveEdit')
                : t('pm.form.saveCreate')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
