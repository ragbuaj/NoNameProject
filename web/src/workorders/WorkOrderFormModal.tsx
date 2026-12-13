import { useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react'
import { AlertTriangle, Calculator, Plus, Search, Trash2, X } from 'lucide-react'

import { assetApi, emptyFilter, type Asset } from '@/assets/api'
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
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { useToast } from '@/components/ui/toast'
import { employeeApi, type Employee } from '@/employees/api'
import { useT } from '@/i18n'
import {
  jobTemplateApi,
  jobTemplateErrorMessage,
  type JobTemplateDetail,
  type JobTemplateSummary,
} from '@/jobtemplates/api'
import { cn } from '@/lib/utils'
import { ApiError } from '@/org/api'
import { BottomSheet } from '@/shell/BottomSheet'
import { useIsMobile } from '@/shell/hooks'
import { vendorApi, type Vendor } from '@/vendors/api'
import type { WorkRequest } from '@/workrequests/api'

import {
  EXECUTOR_TYPES,
  formatExecutorType,
  formatWOPriority,
  formatWOType,
  WORK_ORDER_PRIORITIES,
  WORK_ORDER_TYPES,
  workOrderApi,
  workOrderErrorMessage,
  workOrderFieldMessage,
  type ExecutorType,
  type WorkOrderDetail,
  type WorkOrderPriority,
  type WorkOrderType,
} from './api'

interface PickedAsset {
  id: string
  asset_code: string
  name: string
}

interface TaskDraft {
  key: string
  title: string
  description: string
}

interface PartDraft {
  key: string
  part_name: string
  part_code: string
  planned_qty: string
  unit: string
  unit_cost: string
  notes: string
}

interface ToolDraft {
  key: string
  tool_name: string
  planned_qty: string
  notes: string
}

interface LaborDraft {
  key: string
  employee_id: string
  employee_name: string
  role_label: string
  planned_minutes: string
  hourly_rate: string
  notes: string
}

export interface WorkOrderFormModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  token: string
  /** Existing WO when editing; omit when creating. */
  editing?: WorkOrderDetail | null
  /** Optional verified work request to prefill when creating. */
  fromWorkRequest?: WorkRequest | null
  /** Optional job template ID to prefill when creating (e.g. from /wo?templateId=<id>). */
  initialTemplateId?: string | null
  onSaved: (wo: WorkOrderDetail, meta: { reapprovalTriggered: boolean }) => void
  onConflictReloaded?: (fresh: WorkOrderDetail) => void
  onTemplateLoadError?: () => void
}

function isoDateOnly(iso: string | null | undefined): string {
  if (!iso) return ''
  const match = /^(\d{4}-\d{2}-\d{2})/.exec(iso.trim())
  return match ? match[1] : ''
}

function toStartRfc3339(dateStr: string): string | null {
  const trimmed = dateStr.trim()
  if (!trimmed) return null
  return `${trimmed}T00:00:00Z`
}

function toEndRfc3339(dateStr: string): string | null {
  const trimmed = dateStr.trim()
  if (!trimmed) return null
  return `${trimmed}T23:59:59Z`
}

const UNASSIGNED = '__none__'

export function WorkOrderFormModal(props: WorkOrderFormModalProps) {
  if (!props.open) return null
  const modalKey =
    props.editing?.id ?? props.fromWorkRequest?.id ?? props.initialTemplateId ?? 'create'
  return <WorkOrderFormModalContent key={modalKey} {...props} />
}

function WorkOrderFormModalContent({
  open,
  onOpenChange,
  token,
  editing,
  fromWorkRequest,
  initialTemplateId,
  onSaved,
  onConflictReloaded,
  onTemplateLoadError,
}: WorkOrderFormModalProps) {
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

  const onTemplateLoadErrorRef = useRef(onTemplateLoadError)
  useEffect(() => {
    onTemplateLoadErrorRef.current = onTemplateLoadError
  }, [onTemplateLoadError])

  const toastRef = useRef(toast)
  useEffect(() => {
    toastRef.current = toast
  }, [toast])

  const tRef = useRef(t)
  useEffect(() => {
    tRef.current = t
  }, [t])

  const submitAbortRef = useRef<AbortController | null>(null)
  useEffect(() => {
    return () => {
      submitAbortRef.current?.abort()
    }
  }, [])

  const rowSeqRef = useRef(1)
  const nextKey = useCallback((prefix: string) => `${prefix}-${rowSeqRef.current++}`, [])

  const formRef = useRef<HTMLFormElement>(null)
  const formId = useId()
  const templateSelectId = useId()
  const assetInputId = useId()
  const assetErrId = useId()
  const titleId = useId()
  const titleErrId = useId()
  const woTypeId = useId()
  const priorityId = useId()
  const employeeId = useId()
  const vendorSelectId = useId()
  const scheduledStartId = useId()
  const scheduledEndId = useId()
  const descId = useId()
  const descErrId = useId()
  const emergencySwitchId = useId()
  const emergencyHintId = useId()
  const emergencyReasonId = useId()
  const emergencyReasonErrId = useId()
  const vendorErrId = useId()
  const endDateErrId = useId()
  const durationId = useId()
  const durationErrId = useId()
  const costId = useId()
  const costErrId = useId()

  const [currentEditing, setCurrentEditing] = useState<WorkOrderDetail | null>(() => editing ?? null)
  const isEdit = Boolean(currentEditing)
  const showReapprovalWarning = Boolean(
    currentEditing &&
      (currentEditing.status === 'DISETUJUI' || currentEditing.status === 'DIJADWALKAN'),
  )

  const [step, setStep] = useState<1 | 2>(1)

  const [pickedAsset, setPickedAsset] = useState<PickedAsset | null>(() => {
    if (editing) {
      return { id: editing.asset_id, asset_code: editing.asset_code, name: editing.asset_name }
    }
    if (fromWorkRequest) {
      return {
        id: fromWorkRequest.asset_id,
        asset_code: fromWorkRequest.asset_code,
        name: fromWorkRequest.asset_name,
      }
    }
    return null
  })
  const [assetQuery, setAssetQuery] = useState('')
  const [assetOptions, setAssetOptions] = useState<Asset[]>([])
  const [assetSearching, setAssetSearching] = useState(false)

  const [employees, setEmployees] = useState<Employee[]>([])
  const [vendors, setVendors] = useState<Vendor[]>([])
  const [templates, setTemplates] = useState<JobTemplateSummary[]>([])
  const [selectedTemplateId, setSelectedTemplateId] = useState<string>(
    () => (!editing && initialTemplateId ? initialTemplateId : ''),
  )
  const [appliedTemplateCode, setAppliedTemplateCode] = useState<string>('')
  const [templateLoading, setTemplateLoading] = useState<boolean>(
    () => Boolean(!editing && initialTemplateId),
  )
  const templateAbortRef = useRef<AbortController | null>(null)
  const appliedInitialIdRef = useRef<string | null>(null)
  useEffect(() => {
    return () => {
      templateAbortRef.current?.abort()
    }
  }, [])

  const [title, setTitle] = useState(() => editing?.title ?? fromWorkRequest?.title ?? '')
  const [description, setDescription] = useState(
    () => editing?.description ?? fromWorkRequest?.description ?? '',
  )
  const [woType, setWoType] = useState<WorkOrderType>(() => editing?.wo_type ?? 'REPAIR')
  const [priority, setPriority] = useState<WorkOrderPriority>(
    () => editing?.priority ?? fromWorkRequest?.urgency ?? 'MEDIUM',
  )
  const [isEmergency, setIsEmergency] = useState<boolean>(() => editing?.is_emergency ?? false)
  const [emergencyReason, setEmergencyReason] = useState<string>(
    () => editing?.emergency_reason ?? '',
  )
  const [executorType, setExecutorType] = useState<ExecutorType>(
    () => editing?.executor_type ?? 'INTERNAL',
  )
  const [assignedEmployeeId, setAssignedEmployeeId] = useState<string>(
    () => editing?.assigned_employee_id ?? '',
  )
  const [vendorId, setVendorId] = useState<string>(() => editing?.vendor_id ?? '')
  const [scheduledStart, setScheduledStart] = useState<string>(() =>
    isoDateOnly(editing?.scheduled_start),
  )
  const [scheduledEnd, setScheduledEnd] = useState<string>(() =>
    isoDateOnly(editing?.scheduled_end),
  )
  const [durationMinutes, setDurationMinutes] = useState<string>(() =>
    editing?.estimated_duration_minutes != null && editing.estimated_duration_minutes > 0
      ? String(editing.estimated_duration_minutes)
      : '',
  )
  const [estimatedCost, setEstimatedCost] = useState<string>(() => editing?.estimated_cost ?? '0')
  const [costTouched, setCostTouched] = useState<boolean>(() => Boolean(editing))

  const [tasks, setTasks] = useState<TaskDraft[]>(() =>
    (editing?.tasks ?? []).map((item, idx) => ({
      key: `init-task-${item.id || idx}`,
      title: item.title,
      description: item.description ?? '',
    })),
  )
  const [parts, setParts] = useState<PartDraft[]>(() =>
    (editing?.parts ?? []).map((item, idx) => ({
      key: `init-part-${item.id || idx}`,
      part_name: item.part_name,
      part_code: item.part_code ?? '',
      planned_qty: item.planned_qty ?? '1',
      unit: item.unit ?? 'pcs',
      unit_cost: item.unit_cost ?? '0',
      notes: item.notes ?? '',
    })),
  )
  const [tools, setTools] = useState<ToolDraft[]>(() =>
    (editing?.tools ?? []).map((item, idx) => ({
      key: `init-tool-${item.id || idx}`,
      tool_name: item.tool_name,
      planned_qty: String(item.planned_qty ?? 1),
      notes: item.notes ?? '',
    })),
  )
  const [labor, setLabor] = useState<LaborDraft[]>(() =>
    (editing?.labor ?? []).map((item, idx) => ({
      key: `init-labor-${item.id || idx}`,
      employee_id: item.employee_id ?? '',
      employee_name: item.employee_name ?? '',
      role_label: item.role_label ?? '',
      planned_minutes: String(item.planned_minutes ?? 60),
      hourly_rate: item.hourly_rate ?? '0',
      notes: item.notes ?? '',
    })),
  )

  const [assetError, setAssetError] = useState<string | null>(null)
  const [titleError, setTitleError] = useState<string | null>(null)
  const [emergencyReasonError, setEmergencyReasonError] = useState<string | null>(null)
  const [vendorError, setVendorError] = useState<string | null>(null)
  const [endDateError, setEndDateError] = useState<string | null>(null)
  const [durationError, setDurationError] = useState<string | null>(null)
  const [descriptionError, setDescriptionError] = useState<string | null>(null)
  const [costError, setCostError] = useState<string | null>(null)
  const [tasksError, setTasksError] = useState<string | null>(null)
  const [partsError, setPartsError] = useState<string | null>(null)
  const [toolsError, setToolsError] = useState<string | null>(null)
  const [laborError, setLaborError] = useState<string | null>(null)
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const [validationTick, setValidationTick] = useState(0)

  // Focus first invalid field when validation fails
  useEffect(() => {
    if (validationTick === 0) return
    const firstInvalid = formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')
    firstInvalid?.focus()
  }, [validationTick])

  // Load assets when picking an asset (create mode without prefilled work request)
  useEffect(() => {
    if (!open || isEdit || fromWorkRequest || pickedAsset) return
    const ctrl = new AbortController()
    const delay = assetQuery.trim() ? 200 : 0
    const timer = setTimeout(() => {
      setAssetSearching(true)
      assetApi
        .list(getToken(), { ...emptyFilter, q: assetQuery, sort: 'name' }, 0, ctrl.signal)
        .then((page) => {
          if (ctrl.signal.aborted) return
          setAssetOptions(page.items.filter((item) => item.status !== 'DIHAPUSKAN').slice(0, 8))
        })
        .catch(() => {
          if (!ctrl.signal.aborted) setAssetOptions([])
        })
        .finally(() => {
          if (!ctrl.signal.aborted) setAssetSearching(false)
        })
    }, delay)
    return () => {
      clearTimeout(timer)
      ctrl.abort()
    }
  }, [open, isEdit, fromWorkRequest, pickedAsset, assetQuery, getToken])

  // Load active employees and service vendors for executor & labor pickers
  useEffect(() => {
    if (!open) return
    const ctrl = new AbortController()
    employeeApi
      .list(getToken(), { companyId: '', active: 'true', query: '' }, null, ctrl.signal)
      .then((page) => {
        if (!ctrl.signal.aborted) setEmployees(page.items)
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setEmployees([])
      })

    vendorApi
      .list(getToken(), { role: 'SERVICE', active: 'true', query: '' }, null, ctrl.signal)
      .then((page) => {
        if (!ctrl.signal.aborted) setVendors(page.items)
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setVendors([])
      })

    return () => ctrl.abort()
  }, [open, getToken])

  const applyTemplateDetail = useCallback(
    (tpl: JobTemplateDetail) => {
      setWoType(tpl.wo_type)
      setPriority(tpl.default_priority)
      if (tpl.estimated_duration_minutes != null && tpl.estimated_duration_minutes > 0) {
        setDurationMinutes(String(tpl.estimated_duration_minutes))
      }
      if (tpl.description) {
        setDescription(tpl.description)
      }
      setTasks(
        (tpl.tasks ?? []).map((item) => ({
          key: nextKey('tpl-task'),
          title: item.title,
          description: item.description ?? '',
        })),
      )
      setParts(
        (tpl.parts ?? []).map((item) => ({
          key: nextKey('tpl-part'),
          part_name: item.part_name,
          part_code: item.part_code ?? '',
          planned_qty: item.planned_qty ?? '1',
          unit: item.unit ?? 'pcs',
          unit_cost: item.unit_cost ?? '0',
          notes: item.notes ?? '',
        })),
      )
      setTools(
        (tpl.tools ?? []).map((item) => ({
          key: nextKey('tpl-tool'),
          tool_name: item.tool_name,
          planned_qty: String(item.planned_qty ?? 1),
          notes: item.notes ?? '',
        })),
      )
      setCostTouched(false)
      setAppliedTemplateCode(tpl.code)
    },
    [nextKey],
  )

  const handleSelectTemplate = useCallback(
    async (value: string) => {
      templateAbortRef.current?.abort()
      templateAbortRef.current = null
      if (value === UNASSIGNED) {
        setSelectedTemplateId('')
        setAppliedTemplateCode('')
        setTemplateLoading(false)
        return
      }
      setSelectedTemplateId(value)
      const ctrl = new AbortController()
      templateAbortRef.current = ctrl
      setTemplateLoading(true)
      try {
        const tpl = await jobTemplateApi.get(getToken(), value, ctrl.signal)
        if (ctrl.signal.aborted) return
        applyTemplateDetail(tpl)
      } catch (err) {
        if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
        setSelectedTemplateId('')
        setAppliedTemplateCode('')
        toastRef.current({
          title: tRef.current('wo.form.templateLoadFailed'),
          description: jobTemplateErrorMessage(err, localeRef.current),
          variant: 'danger',
        })
      } finally {
        if (templateAbortRef.current === ctrl) {
          templateAbortRef.current = null
          setTemplateLoading(false)
        }
      }
    },
    [getToken, applyTemplateDetail],
  )

  // Load active job templates when creating a WO
  useEffect(() => {
    if (!open || isEdit) return
    const ctrl = new AbortController()
    jobTemplateApi
      .list(getToken(), { active_only: true, limit: 100 }, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) setTemplates(res.items)
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setTemplates([])
      })
    return () => ctrl.abort()
  }, [open, isEdit, getToken])

  // Auto-apply initialTemplateId if opened via /wo?templateId=<id>
  useEffect(() => {
    if (!open || isEdit || !initialTemplateId) return
    if (appliedInitialIdRef.current === initialTemplateId) return
    appliedInitialIdRef.current = initialTemplateId

    templateAbortRef.current?.abort()
    const ctrl = new AbortController()
    templateAbortRef.current = ctrl
    setTemplateLoading(true)
    let completed = false

    jobTemplateApi
      .get(getToken(), initialTemplateId, ctrl.signal)
      .then((tpl) => {
        if (ctrl.signal.aborted) return
        completed = true
        setSelectedTemplateId(tpl.id)
        applyTemplateDetail(tpl)
      })
      .catch((err: unknown) => {
        if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
        completed = true
        setSelectedTemplateId('')
        setAppliedTemplateCode('')
        toastRef.current({
          title: tRef.current('wo.form.templateLoadFailed'),
          description: jobTemplateErrorMessage(err, localeRef.current),
          variant: 'danger',
        })
        onTemplateLoadErrorRef.current?.()
      })
      .finally(() => {
        if (templateAbortRef.current === ctrl) {
          templateAbortRef.current = null
          setTemplateLoading(false)
        }
      })

    return () => {
      if (templateAbortRef.current === ctrl) {
        ctrl.abort()
        templateAbortRef.current = null
        if (!completed && appliedInitialIdRef.current === initialTemplateId) {
          appliedInitialIdRef.current = null
        }
      }
    }
  }, [open, isEdit, initialTemplateId, getToken, applyTemplateDetail])

  // Compute total estimated cost from parts + labor
  const computedCost = useMemo(() => {
    let total = 0
    for (const p of parts) {
      const qty = Number(p.planned_qty)
      const unit = Number(p.unit_cost)
      if (Number.isFinite(qty) && Number.isFinite(unit) && qty > 0 && unit > 0) {
        total += qty * unit
      }
    }
    for (const l of labor) {
      const mins = Number(l.planned_minutes)
      const rate = Number(l.hourly_rate)
      if (Number.isFinite(mins) && Number.isFinite(rate) && mins > 0 && rate > 0) {
        total += (mins / 60) * rate
      }
    }
    return Math.round(total)
  }, [parts, labor])

  const effectiveCostDisplay = costTouched ? estimatedCost : String(computedCost)

  const handleClose = useCallback(() => {
    if (submitting) return
    onOpenChange(false)
  }, [submitting, onOpenChange])

  const validateStep1 = (): boolean => {
    let valid = true
    if (!pickedAsset) {
      setAssetError(t('wo.form.assetRequired'))
      valid = false
    } else {
      setAssetError(null)
    }

    const trimmedTitle = title.trim()
    if (!trimmedTitle) {
      setTitleError(t('wo.form.titleRequired'))
      valid = false
    } else if (trimmedTitle.length > 200) {
      setTitleError(t('wo.form.titleTooLong'))
      valid = false
    } else {
      setTitleError(null)
    }

    if (executorType === 'VENDOR' && !vendorId) {
      setVendorError(t('wo.form.vendorRequired'))
      valid = false
    } else {
      setVendorError(null)
    }

    if (!isEdit && isEmergency) {
      const trimmedReason = emergencyReason.trim()
      if (!trimmedReason) {
        setEmergencyReasonError(t('wo.form.emergencyReasonRequired'))
        valid = false
      } else if (trimmedReason.length > 1000) {
        setEmergencyReasonError(t('wo.form.emergencyReasonTooLong'))
        valid = false
      } else {
        setEmergencyReasonError(null)
      }
    } else {
      setEmergencyReasonError(null)
    }

    if (scheduledStart && scheduledEnd && scheduledEnd < scheduledStart) {
      setEndDateError(t('wo.schedule.endBeforeStart'))
      valid = false
    } else {
      setEndDateError(null)
    }

    if (!valid) {
      setValidationTick((n) => n + 1)
    }
    return valid
  }

  const handleNextStep = () => {
    if (validateStep1()) {
      setStep(2)
    }
  }

  const hydrateFromDetail = useCallback((fresh: WorkOrderDetail) => {
    setCurrentEditing(fresh)
    setPickedAsset({ id: fresh.asset_id, asset_code: fresh.asset_code, name: fresh.asset_name })
    setTitle(fresh.title)
    setDescription(fresh.description ?? '')
    setWoType(fresh.wo_type)
    setPriority(fresh.priority)
    setIsEmergency(fresh.is_emergency)
    setEmergencyReason(fresh.emergency_reason ?? '')
    setExecutorType(fresh.executor_type)
    setAssignedEmployeeId(fresh.assigned_employee_id ?? '')
    setVendorId(fresh.vendor_id ?? '')
    setScheduledStart(isoDateOnly(fresh.scheduled_start))
    setScheduledEnd(isoDateOnly(fresh.scheduled_end))
    setDurationMinutes(
      fresh.estimated_duration_minutes != null && fresh.estimated_duration_minutes > 0
        ? String(fresh.estimated_duration_minutes)
        : '',
    )
    setEstimatedCost(fresh.estimated_cost ?? '0')
    setCostTouched(true)
    setTasks(
      (fresh.tasks ?? []).map((item, idx) => ({
        key: `reload-task-${fresh.version}-${item.id || idx}`,
        title: item.title,
        description: item.description ?? '',
      })),
    )
    setParts(
      (fresh.parts ?? []).map((item, idx) => ({
        key: `reload-part-${fresh.version}-${item.id || idx}`,
        part_name: item.part_name,
        part_code: item.part_code ?? '',
        planned_qty: item.planned_qty ?? '1',
        unit: item.unit ?? 'pcs',
        unit_cost: item.unit_cost ?? '0',
        notes: item.notes ?? '',
      })),
    )
    setTools(
      (fresh.tools ?? []).map((item, idx) => ({
        key: `reload-tool-${fresh.version}-${item.id || idx}`,
        tool_name: item.tool_name,
        planned_qty: String(item.planned_qty ?? 1),
        notes: item.notes ?? '',
      })),
    )
    setLabor(
      (fresh.labor ?? []).map((item, idx) => ({
        key: `reload-labor-${fresh.version}-${item.id || idx}`,
        employee_id: item.employee_id ?? '',
        employee_name: item.employee_name ?? '',
        role_label: item.role_label ?? '',
        planned_minutes: String(item.planned_minutes ?? 60),
        hourly_rate: item.hourly_rate ?? '0',
        notes: item.notes ?? '',
      })),
    )
    setAssetError(null)
    setTitleError(null)
    setEmergencyReasonError(null)
    setVendorError(null)
    setEndDateError(null)
    setDurationError(null)
    setDescriptionError(null)
    setCostError(null)
    setTasksError(null)
    setPartsError(null)
    setToolsError(null)
    setLaborError(null)
  }, [])

  const handleSubmit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (submitting) return

    if (step === 1) {
      if (validateStep1()) {
        setStep(2)
      }
      return
    }

    if (!validateStep1()) {
      setStep(1)
      return
    }

    const rawCost = effectiveCostDisplay.trim() || '0'
    const numericCost = Number(rawCost)
    if (!Number.isFinite(numericCost) || numericCost < 0) {
      setCostError(t('wo.form.costInvalid'))
      setStep(2)
      setValidationTick((n) => n + 1)
      return
    }
    setCostError(null)
    setDurationError(null)
    setDescriptionError(null)
    setTasksError(null)
    setPartsError(null)
    setToolsError(null)
    setLaborError(null)
    setSubmitError(null)

    const parsedDuration = durationMinutes.trim() ? Number(durationMinutes.trim()) : null
    const cleanTasks = tasks
      .filter((item) => item.title.trim() !== '')
      .map((item, idx) => ({
        seq: idx + 1,
        title: item.title.trim(),
        description: item.description.trim(),
      }))
    const cleanParts = parts
      .filter((item) => item.part_name.trim() !== '')
      .map((item) => ({
        part_name: item.part_name.trim(),
        part_code: item.part_code.trim(),
        planned_qty: item.planned_qty.trim() || '1',
        unit: item.unit.trim() || 'pcs',
        unit_cost: item.unit_cost.trim() || '0',
        notes: item.notes.trim(),
      }))
    const cleanTools = tools
      .filter((item) => item.tool_name.trim() !== '')
      .map((item) => ({
        tool_name: item.tool_name.trim(),
        planned_qty: Math.max(1, Math.round(Number(item.planned_qty) || 1)),
        notes: item.notes.trim(),
      }))
    const cleanLabor = labor
      .filter((item) => item.role_label.trim() !== '' || item.employee_id !== '')
      .map((item) => ({
        employee_id: item.employee_id || null,
        role_label: item.role_label.trim(),
        planned_minutes: Math.max(1, Math.round(Number(item.planned_minutes) || 60)),
        hourly_rate: item.hourly_rate.trim() || '0',
        notes: item.notes.trim(),
      }))

    const planFields = {
      title: title.trim(),
      description: description.trim(),
      wo_type: woType,
      priority,
      is_emergency: isEmergency,
      executor_type: executorType,
      assigned_employee_id: executorType === 'INTERNAL' ? assignedEmployeeId || null : null,
      vendor_id: executorType === 'VENDOR' ? vendorId || null : null,
      scheduled_start: toStartRfc3339(scheduledStart),
      scheduled_end: toEndRfc3339(scheduledEnd),
      estimated_duration_minutes:
        parsedDuration !== null && Number.isFinite(parsedDuration) && parsedDuration > 0
          ? Math.round(parsedDuration)
          : null,
      estimated_cost: String(numericCost),
      tasks: cleanTasks,
      parts: cleanParts,
      tools: cleanTools,
      labor: cleanLabor,
    }

    submitAbortRef.current?.abort()
    const ctrl = new AbortController()
    submitAbortRef.current = ctrl

    setSubmitting(true)
    try {
      if (currentEditing) {
        const res = await workOrderApi.update(
          getToken(),
          currentEditing.id,
          {
            version: currentEditing.version,
            ...planFields,
          },
          ctrl.signal,
        )
        if (ctrl.signal.aborted) return
        if (res.reapproval_triggered) {
          toast({
            title: t('wo.toast.reapprovalTitle'),
            description: t('wo.toast.reapprovalDesc', { woNo: res.work_order.wo_no }),
            variant: 'warning',
          })
        } else {
          toast({
            title: t('wo.toast.updateSuccessTitle'),
            description: t('wo.toast.updateSuccessDesc', { woNo: res.work_order.wo_no }),
            variant: 'success',
          })
        }
        onSaved(res.work_order, { reapprovalTriggered: res.reapproval_triggered })
        onOpenChange(false)
      } else {
        const created = await workOrderApi.create(
          getToken(),
          {
            asset_id: pickedAsset!.id,
            work_request_id: fromWorkRequest?.id ?? null,
            job_template_id: selectedTemplateId || null,
            ...planFields,
            emergency_reason: isEmergency ? emergencyReason.trim() : undefined,
          },
          ctrl.signal,
        )
        if (ctrl.signal.aborted) return
        toast({
          title: t('wo.toast.createSuccessTitle'),
          description: created.is_emergency
            ? t('wo.toast.createEmergencyDesc', { woNo: created.wo_no })
            : t('wo.toast.createSuccessDesc', { woNo: created.wo_no }),
          variant: 'success',
        })
        onSaved(created, { reapprovalTriggered: false })
        onOpenChange(false)
      }
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return

      if (
        currentEditing &&
        err instanceof ApiError &&
        err.status === 409 &&
        err.code === 'version_conflict'
      ) {
        try {
          const fresh = await workOrderApi.get(getToken(), currentEditing.id, ctrl.signal)
          if (ctrl.signal.aborted) return
          hydrateFromDetail(fresh)
          onConflictReloaded?.(fresh)
          const reloadMsg = t('wo.form.conflictReloaded')
          setSubmitError(reloadMsg)
          toast({
            title: t('wo.detail.conflictTitle'),
            description: reloadMsg,
            variant: 'warning',
          })
        } catch (reloadErr) {
          if (
            ctrl.signal.aborted ||
            (reloadErr instanceof DOMException && reloadErr.name === 'AbortError')
          ) {
            return
          }
          const failMsg = t('wo.form.conflictReloadFailed')
          setSubmitError(failMsg)
          toast({
            title: t('wo.detail.conflictTitle'),
            description: failMsg,
            variant: 'danger',
          })
        }
        return
      }

      const activeLocale = localeRef.current
      const msg = workOrderErrorMessage(err, activeLocale)
      if (
        err instanceof ApiError &&
        (err.status === 422 || err.status === 400) &&
        err.code === 'validation_failed'
      ) {
        let hasStep1Error = false
        let hasStep2Error = false

        if (err.fields.asset_id) {
          setAssetError(workOrderFieldMessage('asset_id', err.fields.asset_id, activeLocale) ?? msg)
          hasStep1Error = true
        }
        if (err.fields.title) {
          setTitleError(workOrderFieldMessage('title', err.fields.title, activeLocale) ?? msg)
          hasStep1Error = true
        }
        if (err.fields.emergency_reason) {
          setEmergencyReasonError(
            workOrderFieldMessage('emergency_reason', err.fields.emergency_reason, activeLocale) ??
              msg,
          )
          hasStep1Error = true
        }
        if (err.fields.vendor_id) {
          setVendorError(
            workOrderFieldMessage('vendor_id', err.fields.vendor_id, activeLocale) ?? msg,
          )
          hasStep1Error = true
        }
        if (err.fields.scheduled_end) {
          setEndDateError(
            workOrderFieldMessage('scheduled_end', err.fields.scheduled_end, activeLocale) ?? msg,
          )
          hasStep1Error = true
        }
        if (err.fields.estimated_duration_minutes) {
          setDurationError(
            workOrderFieldMessage(
              'estimated_duration_minutes',
              err.fields.estimated_duration_minutes,
              activeLocale,
            ) ?? msg,
          )
          hasStep1Error = true
        }
        if (err.fields.description) {
          setDescriptionError(
            workOrderFieldMessage('description', err.fields.description, activeLocale) ?? msg,
          )
          hasStep1Error = true
        }
        if (err.fields.estimated_cost) {
          setCostError(
            workOrderFieldMessage('estimated_cost', err.fields.estimated_cost, activeLocale) ?? msg,
          )
          hasStep2Error = true
        }

        for (const [field, code] of Object.entries(err.fields)) {
          if (field === 'tasks' || field.startsWith('tasks.')) {
            setTasksError(workOrderFieldMessage(field, code, activeLocale) ?? msg)
            hasStep2Error = true
          } else if (field === 'parts' || field.startsWith('parts.')) {
            setPartsError(workOrderFieldMessage(field, code, activeLocale) ?? msg)
            hasStep2Error = true
          } else if (field === 'tools' || field.startsWith('tools.')) {
            setToolsError(workOrderFieldMessage(field, code, activeLocale) ?? msg)
            hasStep2Error = true
          } else if (field === 'labor' || field.startsWith('labor.')) {
            setLaborError(workOrderFieldMessage(field, code, activeLocale) ?? msg)
            hasStep2Error = true
          }
        }

        if (hasStep1Error) setStep(1)
        else if (hasStep2Error) setStep(2)
        setValidationTick((n) => n + 1)
      }
      setSubmitError(msg)
      toast({
        title: currentEditing ? t('wo.toast.updateFailTitle') : t('wo.toast.createFailTitle'),
        description: msg,
        variant: 'danger',
      })
    } finally {
      if (!ctrl.signal.aborted) setSubmitting(false)
    }
  }

  const formBody = (
    <form id={formId} ref={formRef} noValidate onSubmit={handleSubmit} className="space-y-4">
      {showReapprovalWarning && (
        <Alert className="border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] text-[var(--status-warning-fg)]">
          <AlertTriangle className="size-4" aria-hidden="true" />
          <AlertDescription>{t('wo.form.reapprovalWarning')}</AlertDescription>
        </Alert>
      )}

      {fromWorkRequest && !isEdit && (
        <Alert>
          <AlertDescription>
            {t('wo.form.prefillBanner', { requestNo: fromWorkRequest.request_no })}
          </AlertDescription>
        </Alert>
      )}

      {submitError && (
        <Alert variant="destructive">
          <AlertDescription>{submitError}</AlertDescription>
        </Alert>
      )}

      {/* Step indicator */}
      <div className="grid grid-cols-2 gap-2 rounded-lg border border-border bg-muted/40 p-1">
        <button
          type="button"
          onClick={() => setStep(1)}
          aria-current={step === 1 ? 'step' : undefined}
          className={cn(
            'min-h-11 rounded-md px-3 py-1.5 text-left text-xs font-semibold transition-colors sm:min-h-9 sm:text-sm',
            step === 1
              ? 'bg-card text-foreground shadow-xs'
              : 'text-muted-foreground hover:text-foreground',
          )}
        >
          {t('wo.form.step1')}
        </button>
        <button
          type="button"
          onClick={handleNextStep}
          aria-current={step === 2 ? 'step' : undefined}
          className={cn(
            'min-h-11 rounded-md px-3 py-1.5 text-left text-xs font-semibold transition-colors sm:min-h-9 sm:text-sm',
            step === 2
              ? 'bg-card text-foreground shadow-xs'
              : 'text-muted-foreground hover:text-foreground',
          )}
        >
          {t('wo.form.step2')}
        </button>
      </div>

      {step === 1 && (
        <div className="space-y-4">
          {/* Optional Job Template selector (create mode only) */}
          {!isEdit && (
            <div className="space-y-1.5 rounded-lg border border-border bg-muted/20 p-3">
              <Label htmlFor={templateSelectId}>
                {t('wo.form.templateLabel')}
                <FieldRequirement />
              </Label>
              <Select
                value={selectedTemplateId || UNASSIGNED}
                onValueChange={(v) => {
                  void handleSelectTemplate(v)
                }}
                disabled={submitting || templateLoading}
              >
                <SelectTrigger
                  id={templateSelectId}
                  className="min-h-11 w-full bg-card text-base sm:min-h-9 sm:text-sm"
                >
                  <SelectValue placeholder={t('wo.form.templatePlaceholder')} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={UNASSIGNED}>{t('wo.form.templateNone')}</SelectItem>
                  {selectedTemplateId &&
                    !templates.some((tpl) => tpl.id === selectedTemplateId) && (
                      <SelectItem value={selectedTemplateId}>
                        {appliedTemplateCode || selectedTemplateId}
                      </SelectItem>
                    )}
                  {templates.map((tpl) => (
                    <SelectItem key={tpl.id} value={tpl.id}>
                      {tpl.code} — {tpl.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {templateLoading && (
                <p role="status" className="text-xs text-muted-foreground">
                  {t('wo.form.templateLoading')}
                </p>
              )}
              {!templateLoading && appliedTemplateCode && (
                <p role="status" className="text-xs text-muted-foreground">
                  {t('wo.form.templateApplied', { code: appliedTemplateCode })}
                </p>
              )}
            </div>
          )}

          {/* Asset selector */}
          <div className="space-y-1.5">
            {pickedAsset ? (
              <>
                <span className="flex items-center gap-1 text-sm leading-none font-medium">
                  {t('wo.form.assetLabel')}
                  <FieldRequirement required />
                </span>
                <div
                  role="group"
                  aria-label={t('wo.form.assetLabel')}
                  className="flex items-center justify-between gap-2 rounded-md border border-border bg-muted/30 px-3 py-2"
                >
                  <div className="min-w-0">
                    <p className="font-mono text-xs text-muted-foreground tabular-nums">
                      {pickedAsset.asset_code}
                    </p>
                    <p className="truncate text-sm font-medium text-foreground">{pickedAsset.name}</p>
                  </div>
                  {!isEdit && !fromWorkRequest && (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      className="min-h-11 sm:min-h-8"
                      disabled={submitting}
                      onClick={() => {
                        setPickedAsset(null)
                        setAssetQuery('')
                      }}
                    >
                      {t('wo.form.assetChange')}
                    </Button>
                  )}
                </div>
              </>
            ) : (
              <>
                <Label htmlFor={assetInputId}>
                  {t('wo.form.assetLabel')}
                  <FieldRequirement required />
                </Label>
                <div className="space-y-2">
                  <div className="relative">
                    <Search
                      className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
                      aria-hidden="true"
                    />
                    <Input
                      id={assetInputId}
                      type="search"
                      className="min-h-11 pl-9 text-base sm:min-h-9 sm:text-sm"
                      placeholder={t('wo.form.assetPlaceholder')}
                      value={assetQuery}
                      disabled={submitting}
                      aria-invalid={assetError ? 'true' : undefined}
                      aria-describedby={assetError ? assetErrId : undefined}
                      onChange={(e) => {
                        setAssetQuery(e.target.value)
                        if (assetError) setAssetError(null)
                      }}
                    />
                  </div>
                  <div className="max-h-44 overflow-y-auto rounded-md border border-border bg-card">
                    {assetSearching ? (
                      <p className="px-3 py-2 text-xs text-muted-foreground">
                        {t('wo.form.assetSearching')}
                      </p>
                    ) : assetOptions.length === 0 ? (
                      <p className="px-3 py-2 text-xs text-muted-foreground">
                        {t('wo.form.assetEmpty')}
                      </p>
                    ) : (
                      <ul className="divide-y divide-border">
                        {assetOptions.map((item) => (
                          <li key={item.id}>
                            <button
                              type="button"
                              className="flex min-h-11 w-full items-center justify-between gap-2 px-3 py-2 text-left text-sm hover:bg-muted/50 sm:min-h-9"
                              onClick={() => {
                                setPickedAsset({
                                  id: item.id,
                                  asset_code: item.asset_code,
                                  name: item.name,
                                })
                                setAssetError(null)
                              }}
                            >
                              <span className="truncate font-medium text-foreground">{item.name}</span>
                              <span className="shrink-0 font-mono text-xs text-muted-foreground tabular-nums">
                                {item.asset_code}
                              </span>
                            </button>
                          </li>
                        ))}
                      </ul>
                    )}
                  </div>
                </div>
              </>
            )}
            {assetError && (
              <p id={assetErrId} role="alert" className="text-sm text-destructive">
                {assetError}
              </p>
            )}
          </div>

          {/* Title */}
          <div className="space-y-1.5">
            <Label htmlFor={titleId}>
              {t('wo.form.titleLabel')}
              <FieldRequirement required />
            </Label>
            <Input
              id={titleId}
              maxLength={200}
              className="min-h-11 text-base sm:min-h-9 sm:text-sm"
              placeholder={t('wo.form.titlePlaceholder')}
              value={title}
              disabled={submitting}
              aria-invalid={titleError ? 'true' : undefined}
              aria-describedby={titleError ? titleErrId : undefined}
              onChange={(e) => {
                setTitle(e.target.value)
                if (titleError) setTitleError(null)
              }}
            />
            {titleError && (
              <p id={titleErrId} role="alert" className="text-sm text-destructive">
                {titleError}
              </p>
            )}
          </div>

          {/* Type & Priority */}
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor={woTypeId}>
                {t('wo.form.typeLabel')}
                <FieldRequirement required />
              </Label>
              <Select
                value={woType}
                onValueChange={(v) => setWoType(v as WorkOrderType)}
                disabled={submitting}
              >
                <SelectTrigger id={woTypeId} className="min-h-11 w-full text-base sm:min-h-9 sm:text-sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {WORK_ORDER_TYPES.map((typeOption) => (
                    <SelectItem key={typeOption} value={typeOption}>
                      {formatWOType(typeOption, locale)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1.5">
              <Label htmlFor={priorityId}>
                {t('wo.form.priorityLabel')}
                <FieldRequirement required />
              </Label>
              <Select
                value={priority}
                onValueChange={(v) => setPriority(v as WorkOrderPriority)}
                disabled={submitting}
              >
                <SelectTrigger id={priorityId} className="min-h-11 w-full text-base sm:min-h-9 sm:text-sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {WORK_ORDER_PRIORITIES.map((prioOption) => (
                    <SelectItem key={prioOption} value={prioOption}>
                      {formatWOPriority(prioOption, locale)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          {/* Emergency WO toggle (create) or read-only banner (edit) */}
          {!isEdit ? (
            <div className="space-y-3">
              <label
                htmlFor={emergencySwitchId}
                className={cn(
                  'flex min-h-11 cursor-pointer items-center justify-between gap-3 rounded-lg border px-3 py-2.5 transition-colors sm:min-h-9',
                  isEmergency
                    ? 'border-[var(--status-danger-border)] bg-[var(--status-danger-bg)]/60'
                    : 'border-border bg-muted/20',
                )}
              >
                <div className="space-y-0.5">
                  <span className="text-sm font-medium text-foreground">
                    {t('wo.form.emergencyLabel')}
                  </span>
                  <p id={emergencyHintId} className="text-xs text-muted-foreground">
                    {t('wo.form.emergencyHint')}
                  </p>
                </div>
                <Switch
                  id={emergencySwitchId}
                  checked={isEmergency}
                  disabled={submitting}
                  aria-describedby={emergencyHintId}
                  onCheckedChange={(checked) => {
                    setIsEmergency(checked)
                    if (!checked) setEmergencyReasonError(null)
                  }}
                />
              </label>

              {isEmergency && (
                <div className="space-y-3">
                  <Alert className="border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] text-[var(--status-warning-fg)]">
                    <AlertTriangle className="size-4" aria-hidden="true" />
                    <AlertDescription className="space-y-1">
                      <p className="font-semibold">{t('wo.form.emergencyCalloutTitle')}</p>
                      <p>{t('wo.form.emergencyCalloutDesc')}</p>
                    </AlertDescription>
                  </Alert>

                  <div className="space-y-1.5">
                    <Label htmlFor={emergencyReasonId}>
                      {t('wo.form.emergencyReasonLabel')}
                      <FieldRequirement required />
                    </Label>
                    <Textarea
                      id={emergencyReasonId}
                      rows={3}
                      maxLength={1000}
                      className="text-base sm:text-sm"
                      placeholder={t('wo.form.emergencyReasonPlaceholder')}
                      value={emergencyReason}
                      disabled={submitting}
                      aria-required="true"
                      aria-invalid={emergencyReasonError ? 'true' : undefined}
                      aria-describedby={emergencyReasonError ? emergencyReasonErrId : undefined}
                      onChange={(e) => {
                        setEmergencyReason(e.target.value)
                        if (emergencyReasonError) setEmergencyReasonError(null)
                      }}
                    />
                    {emergencyReasonError && (
                      <p id={emergencyReasonErrId} role="alert" className="text-sm text-destructive">
                        {emergencyReasonError}
                      </p>
                    )}
                  </div>
                </div>
              )}
            </div>
          ) : currentEditing?.is_emergency ? (
            <Alert className="border-[var(--status-danger-border)] bg-[var(--status-danger-bg)] text-[var(--status-danger-fg)]">
              <AlertTriangle className="size-4" aria-hidden="true" />
              <AlertDescription className="space-y-1.5">
                <div className="flex flex-wrap items-center gap-2">
                  <Badge variant="danger">{t('wo.badge.emergency')}</Badge>
                  <span className="font-semibold">{t('wo.emergency.bannerTitle')}</span>
                </div>
                {currentEditing.emergency_reason && (
                  <p>
                    <span className="font-medium">{t('wo.emergency.reasonLabel')}:</span>{' '}
                    {currentEditing.emergency_reason}
                  </p>
                )}
                <p className="text-xs opacity-90">{t('wo.form.emergencyEditBanner')}</p>
              </AlertDescription>
            </Alert>
          ) : null}

          {/* Executor toggle + assignee */}
          <div className="space-y-3 rounded-lg border border-border p-3">
            <div className="space-y-1.5">
              <span className="flex items-center gap-1 text-sm leading-none font-medium">
                {t('wo.form.executorTypeLabel')}
                <FieldRequirement required />
              </span>
              <div
                role="group"
                aria-label={t('wo.form.executorTypeLabel')}
                className="grid grid-cols-2 gap-2"
              >
                {EXECUTOR_TYPES.map((ex) => (
                  <button
                    key={ex}
                    type="button"
                    disabled={submitting}
                    aria-pressed={executorType === ex}
                    onClick={() => {
                      setExecutorType(ex)
                      setVendorError(null)
                    }}
                    className={cn(
                      'min-h-11 rounded-md border px-3 py-2 text-sm font-medium transition-colors sm:min-h-9',
                      executorType === ex
                        ? 'border-primary bg-accent text-primary'
                        : 'border-border bg-card text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {formatExecutorType(ex, locale)}
                  </button>
                ))}
              </div>
            </div>

            {executorType === 'INTERNAL' ? (
              <div className="space-y-1.5">
                <Label htmlFor={employeeId}>
                  {t('wo.form.employeeLabel')}
                  <FieldRequirement />
                </Label>
                <Select
                  value={assignedEmployeeId || UNASSIGNED}
                  onValueChange={(v) => setAssignedEmployeeId(v === UNASSIGNED ? '' : v)}
                  disabled={submitting}
                >
                  <SelectTrigger id={employeeId} className="min-h-11 w-full text-base sm:min-h-9 sm:text-sm">
                    <SelectValue placeholder={t('wo.form.employeePlaceholder')} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={UNASSIGNED}>{t('wo.form.employeeNone')}</SelectItem>
                    {assignedEmployeeId && !employees.some((emp) => emp.id === assignedEmployeeId) && (
                      <SelectItem value={assignedEmployeeId}>
                        {t('wo.form.inactiveFallback', {
                          name: currentEditing?.assigned_employee_name || assignedEmployeeId,
                        })}
                      </SelectItem>
                    )}
                    {employees.map((emp) => (
                      <SelectItem key={emp.id} value={emp.id}>
                        {emp.name} ({emp.employee_no})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            ) : (
              <div className="space-y-1.5">
                <Label htmlFor={vendorSelectId}>
                  {t('wo.form.vendorLabel')}
                  <FieldRequirement required />
                </Label>
                <Select
                  value={vendorId || UNASSIGNED}
                  onValueChange={(v) => {
                    setVendorId(v === UNASSIGNED ? '' : v)
                    if (vendorError) setVendorError(null)
                  }}
                  disabled={submitting}
                >
                  <SelectTrigger
                    id={vendorSelectId}
                    aria-invalid={vendorError ? 'true' : undefined}
                    aria-describedby={vendorError ? vendorErrId : undefined}
                    className="min-h-11 w-full text-base sm:min-h-9 sm:text-sm"
                  >
                    <SelectValue placeholder={t('wo.form.vendorPlaceholder')} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={UNASSIGNED}>{t('wo.form.vendorPlaceholder')}</SelectItem>
                    {vendorId && !vendors.some((v) => v.id === vendorId) && (
                      <SelectItem value={vendorId}>
                        {t('wo.form.inactiveFallback', {
                          name: currentEditing?.vendor_name || vendorId,
                        })}
                      </SelectItem>
                    )}
                    {vendors.map((v) => (
                      <SelectItem key={v.id} value={v.id}>
                        {v.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {vendorError && (
                  <p id={vendorErrId} role="alert" className="text-sm text-destructive">
                    {vendorError}
                  </p>
                )}
              </div>
            )}
          </div>

          {/* Schedule dates using shadcn DatePicker */}
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor={scheduledStartId}>
                {t('wo.form.scheduledStartLabel')}
                <FieldRequirement />
              </Label>
              <DatePicker
                id={scheduledStartId}
                className="min-h-11 sm:min-h-9"
                value={scheduledStart}
                onChange={(v) => {
                  setScheduledStart(v)
                  if (endDateError) setEndDateError(null)
                }}
                clearable
                disabled={submitting}
                ariaLabel={t('wo.form.scheduledStartLabel')}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor={scheduledEndId}>
                {t('wo.form.scheduledEndLabel')}
                <FieldRequirement />
              </Label>
              <DatePicker
                id={scheduledEndId}
                className="min-h-11 sm:min-h-9"
                value={scheduledEnd}
                onChange={(v) => {
                  setScheduledEnd(v)
                  if (endDateError) setEndDateError(null)
                }}
                minDate={scheduledStart || undefined}
                clearable
                disabled={submitting}
                ariaLabel={t('wo.form.scheduledEndLabel')}
                aria-invalid={Boolean(endDateError)}
                aria-describedby={endDateError ? endDateErrId : undefined}
              />
              {endDateError && (
                <p id={endDateErrId} role="alert" className="text-sm text-destructive">
                  {endDateError}
                </p>
              )}
            </div>
          </div>

          {/* Duration & Description */}
          <div className="space-y-1.5">
            <Label htmlFor={durationId}>
              {t('wo.form.durationLabel')}
              <FieldRequirement />
            </Label>
            <Input
              id={durationId}
              type="number"
              min={1}
              inputMode="numeric"
              className="min-h-11 text-base sm:min-h-9 sm:text-sm"
              placeholder={t('wo.form.durationPlaceholder')}
              value={durationMinutes}
              disabled={submitting}
              aria-invalid={durationError ? 'true' : undefined}
              aria-describedby={durationError ? durationErrId : undefined}
              onChange={(e) => {
                setDurationMinutes(e.target.value)
                if (durationError) setDurationError(null)
              }}
            />
            {durationError && (
              <p id={durationErrId} role="alert" className="text-sm text-destructive">
                {durationError}
              </p>
            )}
          </div>

          <div className="space-y-1.5">
            <Label htmlFor={descId}>
              {t('wo.form.descriptionLabel')}
              <FieldRequirement />
            </Label>
            <Textarea
              id={descId}
              rows={3}
              className="text-base sm:text-sm"
              placeholder={t('wo.form.descriptionPlaceholder')}
              value={description}
              disabled={submitting}
              aria-invalid={descriptionError ? 'true' : undefined}
              aria-describedby={descriptionError ? descErrId : undefined}
              onChange={(e) => {
                setDescription(e.target.value)
                if (descriptionError) setDescriptionError(null)
              }}
            />
            {descriptionError && (
              <p id={descErrId} role="alert" className="text-sm text-destructive">
                {descriptionError}
              </p>
            )}
          </div>
        </div>
      )}

      {step === 2 && (
        <div className="space-y-5">
          {/* Tasks */}
          <div className="space-y-2">
            <div className="flex items-center justify-between gap-2">
              <h4 className="text-sm font-semibold text-foreground">{t('wo.form.tasksTitle')}</h4>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="min-h-11 sm:min-h-8"
                disabled={submitting}
                onClick={() => {
                  setTasks((prev) => [
                    ...prev,
                    { key: nextKey('task'), title: '', description: '' },
                  ])
                  if (tasksError) setTasksError(null)
                }}
              >
                <Plus className="size-3.5" aria-hidden="true" />
                {t('wo.form.addTask')}
              </Button>
            </div>
            {tasksError && (
              <p role="alert" className="text-sm text-destructive">
                {tasksError}
              </p>
            )}
            {tasks.length > 0 && (
              <div className="space-y-2">
                {tasks.map((task, idx) => (
                  <div
                    key={task.key}
                    className="flex items-start gap-2 rounded-md border border-border p-2.5"
                  >
                    <span className="mt-2 font-mono text-xs text-muted-foreground tabular-nums">
                      {idx + 1}.
                    </span>
                    <div className="grid flex-1 gap-2">
                      <Input
                        aria-label={`${t('wo.form.taskTitlePlaceholder')} ${idx + 1}`}
                        placeholder={t('wo.form.taskTitlePlaceholder')}
                        value={task.title}
                        disabled={submitting}
                        className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                        onChange={(e) => {
                          setTasks((prev) =>
                            prev.map((row) =>
                              row.key === task.key ? { ...row, title: e.target.value } : row,
                            ),
                          )
                          if (tasksError) setTasksError(null)
                        }}
                      />
                      <Input
                        aria-label={`${t('wo.form.taskDescPlaceholder')} ${idx + 1}`}
                        placeholder={t('wo.form.taskDescPlaceholder')}
                        value={task.description}
                        disabled={submitting}
                        className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                        onChange={(e) => {
                          setTasks((prev) =>
                            prev.map((row) =>
                              row.key === task.key ? { ...row, description: e.target.value } : row,
                            ),
                          )
                          if (tasksError) setTasksError(null)
                        }}
                      />
                    </div>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      className="min-h-11 min-w-11 sm:min-h-8 sm:min-w-8"
                      aria-label={t('wo.form.removeRow')}
                      disabled={submitting}
                      onClick={() => {
                        setTasks((prev) => prev.filter((row) => row.key !== task.key))
                        if (tasksError) setTasksError(null)
                      }}
                    >
                      <Trash2 className="size-4 text-muted-foreground" aria-hidden="true" />
                    </Button>
                  </div>
                ))}
              </div>
            )}
          </div>

          {/* Parts */}
          <div className="space-y-2">
            <div className="flex items-center justify-between gap-2">
              <h4 className="text-sm font-semibold text-foreground">{t('wo.form.partsTitle')}</h4>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="min-h-11 sm:min-h-8"
                disabled={submitting}
                onClick={() => {
                  setParts((prev) => [
                    ...prev,
                    {
                      key: nextKey('part'),
                      part_name: '',
                      part_code: '',
                      planned_qty: '1',
                      unit: 'pcs',
                      unit_cost: '0',
                      notes: '',
                    },
                  ])
                  if (partsError) setPartsError(null)
                }}
              >
                <Plus className="size-3.5" aria-hidden="true" />
                {t('wo.form.addPart')}
              </Button>
            </div>
            {partsError && (
              <p role="alert" className="text-sm text-destructive">
                {partsError}
              </p>
            )}
            {parts.length > 0 && (
              <div className="space-y-2">
                {parts.map((part, idx) => (
                  <div
                    key={part.key}
                    className="space-y-2 rounded-md border border-border p-2.5"
                  >
                    <div className="flex items-center gap-2">
                      <Input
                        aria-label={`${t('wo.form.partNamePlaceholder')} ${idx + 1}`}
                        placeholder={t('wo.form.partNamePlaceholder')}
                        value={part.part_name}
                        disabled={submitting}
                        className="min-h-11 flex-1 text-base sm:min-h-8 sm:text-sm"
                        onChange={(e) => {
                          setParts((prev) =>
                            prev.map((row) =>
                              row.key === part.key ? { ...row, part_name: e.target.value } : row,
                            ),
                          )
                          if (partsError) setPartsError(null)
                        }}
                      />
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="min-h-11 min-w-11 sm:min-h-8 sm:min-w-8"
                        aria-label={t('wo.form.removeRow')}
                        disabled={submitting}
                        onClick={() => {
                          setParts((prev) => prev.filter((row) => row.key !== part.key))
                          if (partsError) setPartsError(null)
                        }}
                      >
                        <X className="size-4 text-muted-foreground" aria-hidden="true" />
                      </Button>
                    </div>
                    <div className="grid grid-cols-3 gap-2">
                      <Input
                        type="number"
                        min={0}
                        step="any"
                        aria-label={`${t('wo.form.partQtyPlaceholder')} ${idx + 1}`}
                        placeholder={t('wo.form.partQtyPlaceholder')}
                        value={part.planned_qty}
                        disabled={submitting}
                        className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                        onChange={(e) => {
                          setParts((prev) =>
                            prev.map((row) =>
                              row.key === part.key ? { ...row, planned_qty: e.target.value } : row,
                            ),
                          )
                          if (partsError) setPartsError(null)
                        }}
                      />
                      <Input
                        aria-label={`${t('wo.form.partUnitPlaceholder')} ${idx + 1}`}
                        placeholder={t('wo.form.partUnitPlaceholder')}
                        value={part.unit}
                        disabled={submitting}
                        className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                        onChange={(e) => {
                          setParts((prev) =>
                            prev.map((row) =>
                              row.key === part.key ? { ...row, unit: e.target.value } : row,
                            ),
                          )
                          if (partsError) setPartsError(null)
                        }}
                      />
                      <Input
                        type="number"
                        min={0}
                        step="any"
                        aria-label={`${t('wo.form.partCostPlaceholder')} ${idx + 1}`}
                        placeholder={t('wo.form.partCostPlaceholder')}
                        value={part.unit_cost}
                        disabled={submitting}
                        className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                        onChange={(e) => {
                          setParts((prev) =>
                            prev.map((row) =>
                              row.key === part.key ? { ...row, unit_cost: e.target.value } : row,
                            ),
                          )
                          if (partsError) setPartsError(null)
                        }}
                      />
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>

          {/* Tools */}
          <div className="space-y-2">
            <div className="flex items-center justify-between gap-2">
              <h4 className="text-sm font-semibold text-foreground">{t('wo.form.toolsTitle')}</h4>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="min-h-11 sm:min-h-8"
                disabled={submitting}
                onClick={() => {
                  setTools((prev) => [
                    ...prev,
                    { key: nextKey('tool'), tool_name: '', planned_qty: '1', notes: '' },
                  ])
                  if (toolsError) setToolsError(null)
                }}
              >
                <Plus className="size-3.5" aria-hidden="true" />
                {t('wo.form.addTool')}
              </Button>
            </div>
            {toolsError && (
              <p role="alert" className="text-sm text-destructive">
                {toolsError}
              </p>
            )}
            {tools.length > 0 && (
              <div className="space-y-2">
                {tools.map((tool, idx) => (
                  <div
                    key={tool.key}
                    className="flex items-center gap-2 rounded-md border border-border p-2.5"
                  >
                    <Input
                      aria-label={`${t('wo.form.toolNamePlaceholder')} ${idx + 1}`}
                      placeholder={t('wo.form.toolNamePlaceholder')}
                      value={tool.tool_name}
                      disabled={submitting}
                      className="min-h-11 flex-1 text-base sm:min-h-8 sm:text-sm"
                      onChange={(e) => {
                        setTools((prev) =>
                          prev.map((row) =>
                            row.key === tool.key ? { ...row, tool_name: e.target.value } : row,
                          ),
                        )
                        if (toolsError) setToolsError(null)
                      }}
                    />
                    <Input
                      type="number"
                      min={1}
                      aria-label={`${t('wo.form.toolQtyPlaceholder')} ${idx + 1}`}
                      placeholder={t('wo.form.toolQtyPlaceholder')}
                      value={tool.planned_qty}
                      disabled={submitting}
                      className="min-h-11 w-20 text-base sm:min-h-8 sm:text-sm"
                      onChange={(e) => {
                        setTools((prev) =>
                          prev.map((row) =>
                            row.key === tool.key ? { ...row, planned_qty: e.target.value } : row,
                          ),
                        )
                        if (toolsError) setToolsError(null)
                      }}
                    />
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      className="min-h-11 min-w-11 sm:min-h-8 sm:min-w-8"
                      aria-label={t('wo.form.removeRow')}
                      disabled={submitting}
                      onClick={() => {
                        setTools((prev) => prev.filter((row) => row.key !== tool.key))
                        if (toolsError) setToolsError(null)
                      }}
                    >
                      <X className="size-4 text-muted-foreground" aria-hidden="true" />
                    </Button>
                  </div>
                ))}
              </div>
            )}
          </div>

          {/* Labor */}
          <div className="space-y-2">
            <div className="flex items-center justify-between gap-2">
              <h4 className="text-sm font-semibold text-foreground">{t('wo.form.laborTitle')}</h4>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="min-h-11 sm:min-h-8"
                disabled={submitting}
                onClick={() => {
                  setLabor((prev) => [
                    ...prev,
                    {
                      key: nextKey('labor'),
                      employee_id: '',
                      employee_name: '',
                      role_label: '',
                      planned_minutes: '60',
                      hourly_rate: '0',
                      notes: '',
                    },
                  ])
                  if (laborError) setLaborError(null)
                }}
              >
                <Plus className="size-3.5" aria-hidden="true" />
                {t('wo.form.addLabor')}
              </Button>
            </div>
            {laborError && (
              <p role="alert" className="text-sm text-destructive">
                {laborError}
              </p>
            )}
            {labor.length > 0 && (
              <div className="space-y-2">
                {labor.map((item, idx) => (
                  <div
                    key={item.key}
                    className="space-y-2 rounded-md border border-border p-2.5"
                  >
                    <div className="flex items-center gap-2">
                      <Select
                        value={item.employee_id || UNASSIGNED}
                        onValueChange={(v) => {
                          const nextId = v === UNASSIGNED ? '' : v
                          const matched = employees.find((emp) => emp.id === nextId)
                          setLabor((prev) =>
                            prev.map((row) =>
                              row.key === item.key
                                ? {
                                    ...row,
                                    employee_id: nextId,
                                    employee_name: matched?.name ?? row.employee_name,
                                  }
                                : row,
                            ),
                          )
                          if (laborError) setLaborError(null)
                        }}
                        disabled={submitting}
                      >
                        <SelectTrigger
                          aria-label={`${t('wo.form.laborEmployeeLabel')} ${idx + 1}`}
                          className="min-h-11 flex-1 text-base sm:min-h-8 sm:text-sm"
                        >
                          <SelectValue placeholder={t('wo.form.employeePlaceholder')} />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value={UNASSIGNED}>{t('wo.form.employeeNone')}</SelectItem>
                          {item.employee_id &&
                            !employees.some((emp) => emp.id === item.employee_id) && (
                              <SelectItem value={item.employee_id}>
                                {t('wo.form.inactiveFallback', {
                                  name: item.employee_name || item.employee_id,
                                })}
                              </SelectItem>
                            )}
                          {employees.map((emp) => (
                            <SelectItem key={emp.id} value={emp.id}>
                              {emp.name} ({emp.employee_no})
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="min-h-11 min-w-11 sm:min-h-8 sm:min-w-8"
                        aria-label={t('wo.form.removeRow')}
                        disabled={submitting}
                        onClick={() => {
                          setLabor((prev) => prev.filter((row) => row.key !== item.key))
                          if (laborError) setLaborError(null)
                        }}
                      >
                        <X className="size-4 text-muted-foreground" aria-hidden="true" />
                      </Button>
                    </div>
                    <Input
                      aria-label={`${t('wo.form.laborRolePlaceholder')} ${idx + 1}`}
                      placeholder={t('wo.form.laborRolePlaceholder')}
                      value={item.role_label}
                      disabled={submitting}
                      className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                      onChange={(e) => {
                        setLabor((prev) =>
                          prev.map((row) =>
                            row.key === item.key ? { ...row, role_label: e.target.value } : row,
                          ),
                        )
                        if (laborError) setLaborError(null)
                      }}
                    />
                    <div className="grid grid-cols-2 gap-2">
                      <Input
                        type="number"
                        min={1}
                        aria-label={`${t('wo.form.laborMinutesPlaceholder')} ${idx + 1}`}
                        placeholder={t('wo.form.laborMinutesPlaceholder')}
                        value={item.planned_minutes}
                        disabled={submitting}
                        className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                        onChange={(e) => {
                          setLabor((prev) =>
                            prev.map((row) =>
                              row.key === item.key
                                ? { ...row, planned_minutes: e.target.value }
                                : row,
                            ),
                          )
                          if (laborError) setLaborError(null)
                        }}
                      />
                      <Input
                        type="number"
                        min={0}
                        step="any"
                        aria-label={`${t('wo.form.laborRatePlaceholder')} ${idx + 1}`}
                        placeholder={t('wo.form.laborRatePlaceholder')}
                        value={item.hourly_rate}
                        disabled={submitting}
                        className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                        onChange={(e) => {
                          setLabor((prev) =>
                            prev.map((row) =>
                              row.key === item.key ? { ...row, hourly_rate: e.target.value } : row,
                            ),
                          )
                          if (laborError) setLaborError(null)
                        }}
                      />
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>

          {/* Estimated cost */}
          <div className="space-y-1.5 rounded-lg border border-border bg-muted/20 p-3">
            <Label htmlFor={costId}>
              {t('wo.form.estimatedCostLabel')}
              <FieldRequirement />
            </Label>
            <Input
              id={costId}
              type="number"
              min={0}
              step="any"
              inputMode="decimal"
              className="min-h-11 font-mono text-base tabular-nums sm:min-h-9 sm:text-sm"
              value={effectiveCostDisplay}
              disabled={submitting}
              aria-invalid={costError ? 'true' : undefined}
              aria-describedby={costError ? costErrId : undefined}
              onChange={(e) => {
                setCostTouched(true)
                setEstimatedCost(e.target.value)
                if (costError) setCostError(null)
              }}
            />
            {computedCost > 0 && (
              <div className="flex flex-wrap items-center justify-between gap-2 pt-1 text-xs text-muted-foreground">
                <span className="inline-flex items-center gap-1">
                  <Calculator className="size-3.5" aria-hidden="true" />
                  {t('wo.form.estimatedCostAuto', {
                    amount: `Rp ${formatNumber(computedCost, { maximumFractionDigits: 0 })}`,
                  })}
                </span>
                {costTouched && (
                  <Button
                    type="button"
                    variant="link"
                    size="sm"
                    className="h-auto p-0 text-xs"
                    onClick={() => {
                      setEstimatedCost(String(computedCost))
                      setCostTouched(false)
                    }}
                  >
                    {t('wo.form.applyComputedCost')}
                  </Button>
                )}
              </div>
            )}
            {costError && (
              <p id={costErrId} role="alert" className="text-sm text-destructive">
                {costError}
              </p>
            )}
          </div>
        </div>
      )}

      {/* Desktop footer */}
      {!isMobile && (
        <DialogFooter className="pt-2">
          {step === 1 ? (
            <>
              <Button type="button" variant="outline" disabled={submitting} onClick={handleClose}>
                {t('common.cancel')}
              </Button>
              <Button type="button" disabled={submitting} onClick={handleNextStep}>
                {t('wo.form.nextStep')}
              </Button>
            </>
          ) : (
            <>
              <Button
                type="button"
                variant="outline"
                disabled={submitting}
                onClick={() => setStep(1)}
              >
                {t('wo.form.prevStep')}
              </Button>
              <Button type="submit" disabled={submitting}>
                {submitting
                  ? t('wo.form.saving')
                  : isEdit
                    ? t('wo.form.saveEdit')
                    : t('wo.form.saveCreate')}
              </Button>
            </>
          )}
        </DialogFooter>
      )}

      {/* Mobile sticky bottom CTA */}
      {isMobile && (
        <div className="sticky -bottom-3 z-10 -mx-3 -mb-3 flex gap-2 border-t border-border bg-card px-3 py-3">
          {step === 1 ? (
            <>
              <Button
                type="button"
                variant="outline"
                className="min-h-11 flex-1"
                disabled={submitting}
                onClick={handleClose}
              >
                {t('common.cancel')}
              </Button>
              <Button
                type="button"
                className="min-h-11 flex-1"
                disabled={submitting}
                onClick={handleNextStep}
              >
                {t('wo.form.nextStep')}
              </Button>
            </>
          ) : (
            <>
              <Button
                type="button"
                variant="outline"
                className="min-h-11 flex-1"
                disabled={submitting}
                onClick={() => setStep(1)}
              >
                {t('wo.form.prevStep')}
              </Button>
              <Button
                type="submit"
                form={formId}
                className="min-h-11 flex-1"
                disabled={submitting}
              >
                {submitting
                  ? t('wo.form.saving')
                  : isEdit
                    ? t('wo.form.saveEdit')
                    : t('wo.form.saveCreate')}
              </Button>
            </>
          )}
        </div>
      )}
    </form>
  )

  const modalTitle = isEdit ? t('wo.form.editTitle') : t('wo.form.createTitle')

  if (isMobile) {
    return (
      <BottomSheet open title={modalTitle} onClose={handleClose}>
        {formBody}
      </BottomSheet>
    )
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) handleClose()
      }}
    >
      <DialogContent
        className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl"
        onInteractOutside={(e) => {
          if (submitting) e.preventDefault()
        }}
        onEscapeKeyDown={(e) => {
          if (submitting) e.preventDefault()
        }}
      >
        <DialogHeader>
          <DialogTitle>{modalTitle}</DialogTitle>
          <DialogDescription>
            {isEdit ? t('wo.form.editDesc') : t('wo.form.createDesc')}
          </DialogDescription>
        </DialogHeader>
        {formBody}
      </DialogContent>
    </Dialog>
  )
}
