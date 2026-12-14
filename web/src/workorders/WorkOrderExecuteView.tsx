import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type ChangeEvent,
  type FormEvent,
} from 'react'
import {
  ArrowLeft,
  Camera,
  Check,
  CheckCircle2,
  Clock,
  ExternalLink,
  PackageCheck,
  Pause,
  Play,
  Plus,
  RotateCcw,
  Save,
  Search,
  Wrench,
  X,
} from 'lucide-react'

import { assetApi, emptyFilter, type Asset } from '@/assets/api'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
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
import { TabButton, TabList, TabPanel, Tabs } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { useToast } from '@/components/ui/toast'
import { useT } from '@/i18n'
import { cn } from '@/lib/utils'
import { ApiError } from '@/org/api'
import { configApi, type Condition, type FailureCode } from '@/tenantconfig/api'

import {
  ALLOWED_WO_PHOTO_TYPES,
  formatToolStatus,
  formatWOPriority,
  formatWOStatus,
  MAX_WO_PHOTO_BYTES,
  resolveWoPhotoContentType,
  toolStatusBadgeVariant,
  woPriorityBadgeVariant,
  workOrderApi,
  workOrderErrorMessage,
  woStatusBadgeVariant,
  type ComponentAction,
  type WorkOrderDetail,
  type WorkOrderLabor,
  type WorkOrderPart,
  type WorkOrderPhoto,
  type WorkOrderPhotoPhase,
  type WorkOrderTask,
  type WorkOrderTool,
  type WorkOrderToolResult,
} from './api'
import { ReturnToolDialog } from './ToolLoanDialogs'

export interface WorkOrderExecuteViewProps {
  woId: string
  token: string
  initialDetail?: WorkOrderDetail | null
  onBack: () => void
  onUpdated?: (detail: WorkOrderDetail) => void
  onCompleted?: (detail: WorkOrderDetail) => void
}

type ExecTab = 'checklist' | 'parts' | 'labor' | 'photos' | 'outcome'

const NONE_VALUE = '__none__'
const ACTUAL_QTY_PATTERN = /^\d{1,11}(\.\d{1,3})?$/

function isValidActualQty(raw: string): boolean {
  if (!ACTUAL_QTY_PATTERN.test(raw)) return false
  const num = Number(raw)
  return Number.isFinite(num) && num > 0
}

function formatTimerClock(totalSeconds: number): string {
  const safe = Math.max(0, Math.floor(totalSeconds))
  const hours = Math.floor(safe / 3600)
  const minutes = Math.floor((safe % 3600) / 60)
  const seconds = safe % 60
  const mm = String(minutes).padStart(2, '0')
  const ss = String(seconds).padStart(2, '0')
  if (hours > 0) {
    return `${String(hours).padStart(2, '0')}:${mm}:${ss}`
  }
  return `${mm}:${ss}`
}

function formatFileSize(bytes: number): string {
  return bytes >= 1 << 20
    ? `${(bytes / (1 << 20)).toFixed(1)} MB`
    : `${Math.max(1, Math.round(bytes / 1024))} KB`
}

function elapsedSecondsSince(iso: string, nowMs: number): number {
  const startedMs = Date.parse(iso)
  if (!Number.isFinite(startedMs)) return 0
  return Math.max(0, Math.floor((nowMs - startedMs) / 1000))
}

function upsertPart(parts: WorkOrderPart[], incoming: WorkOrderPart): WorkOrderPart[] {
  const idx = parts.findIndex((p) => p.id === incoming.id)
  if (idx === -1) return [...parts, incoming]
  return parts.map((p) => (p.id === incoming.id ? incoming : p))
}

function upsertLabor(labor: WorkOrderLabor[], incoming: WorkOrderLabor): WorkOrderLabor[] {
  const idx = labor.findIndex((l) => l.id === incoming.id)
  if (idx === -1) return [...labor, incoming]
  return labor.map((l) => (l.id === incoming.id ? incoming : l))
}

export function WorkOrderExecuteView({
  woId,
  token,
  initialDetail = null,
  onBack,
  onUpdated,
  onCompleted,
}: WorkOrderExecuteViewProps) {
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

  const activeControllersRef = useRef<Set<AbortController>>(new Set())
  useEffect(() => {
    const controllers = activeControllersRef.current
    return () => {
      for (const ctrl of controllers) {
        ctrl.abort()
      }
      controllers.clear()
    }
  }, [])

  const startController = useCallback(() => {
    const ctrl = new AbortController()
    activeControllersRef.current.add(ctrl)
    return ctrl
  }, [])

  const finishController = useCallback((ctrl: AbortController) => {
    activeControllersRef.current.delete(ctrl)
  }, [])

  const hasInitialDetailRef = useRef(Boolean(initialDetail))
  const outcomeDirtyRef = useRef(false)
  const togglingTaskSetRef = useRef<Set<string>>(new Set())

  const onUpdatedRef = useRef(onUpdated)
  useEffect(() => {
    onUpdatedRef.current = onUpdated
  }, [onUpdated])

  const [detail, setDetail] = useState<WorkOrderDetail | null>(initialDetail)
  const [notifyTick, setNotifyTick] = useState(0)
  useEffect(() => {
    if (notifyTick > 0 && detail) {
      onUpdatedRef.current?.(detail)
    }
  }, [notifyTick, detail])

  const [loading, setLoading] = useState(!initialDetail)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [activeTab, setActiveTab] = useState<ExecTab>('checklist')

  // Tenant config for Outcome tab (failure codes & asset conditions)
  const [failureCodes, setFailureCodes] = useState<FailureCode[]>([])
  const [conditions, setConditions] = useState<Condition[]>([])
  const [configError, setConfigError] = useState<string | null>(null)

  // Outcome form state (synced from detail on initial load / conflict reload)
  const [symptomId, setSymptomId] = useState<string>(initialDetail?.failure_symptom_id ?? '')
  const [causeId, setCauseId] = useState<string>(initialDetail?.failure_cause_id ?? '')
  const [actionId, setActionId] = useState<string>(initialDetail?.failure_action_id ?? '')
  const [conditionId, setConditionId] = useState<string>(
    initialDetail?.post_work_condition_id ?? '',
  )
  const [completionNotes, setCompletionNotes] = useState<string>(
    initialDetail?.completion_notes ?? '',
  )
  const [savingOutcome, setSavingOutcome] = useState(false)

  // Checklist optimistic state
  const [togglingTaskIds, setTogglingTaskIds] = useState<Record<string, boolean>>({})

  // Parts tab state
  const [partQtyDrafts, setPartQtyDrafts] = useState<Record<string, string>>({})
  const [partQtyErrors, setPartQtyErrors] = useState<Record<string, string>>({})
  const [savingPartId, setSavingPartId] = useState<string | null>(null)
  const [partFormName, setPartFormName] = useState('')
  const [partFormCode, setPartFormCode] = useState('')
  const [partFormQty, setPartFormQty] = useState('1')
  const [partFormUnit, setPartFormUnit] = useState('pcs')
  const [partFormAction, setPartFormAction] = useState<ComponentAction | ''>('')
  const [partFormNotes, setPartFormNotes] = useState('')
  const [partFormError, setPartFormError] = useState<string | null>(null)
  const [partFormErrorField, setPartFormErrorField] = useState<'name' | 'qty' | 'form' | null>(null)
  const [addingPart, setAddingPart] = useState(false)

  // Component search state
  const [compQuery, setCompQuery] = useState('')
  const [compOptions, setCompOptions] = useState<Asset[]>([])
  const [compSearching, setCompSearching] = useState(false)
  const [pickedComp, setPickedComp] = useState<{
    id: string
    asset_code: string
    name: string
  } | null>(null)

  // Labor tab state
  const [timerBusy, setTimerBusy] = useState(false)
  const [nowMs, setNowMs] = useState(() => Date.now())
  const [manualRole, setManualRole] = useState('')
  const [manualMinutes, setManualMinutes] = useState('')
  const [manualNotes, setManualNotes] = useState('')
  const [manualError, setManualError] = useState<string | null>(null)
  const [savingManualLabor, setSavingManualLabor] = useState(false)

  // Photos tab state
  const beforeInputRef = useRef<HTMLInputElement>(null)
  const afterInputRef = useRef<HTMLInputElement>(null)
  const [uploadingPhase, setUploadingPhase] = useState<WorkOrderPhotoPhase | null>(null)
  const [photoError, setPhotoError] = useState<string | null>(null)
  const [downloadingPhotoId, setDownloadingPhotoId] = useState<string | null>(null)

  // Completion bar state
  const [completing, setCompleting] = useState(false)

  // Tool loan actions state
  const [toolBusyId, setToolBusyId] = useState<string | null>(null)
  const [returningTool, setReturningTool] = useState<WorkOrderTool | null>(null)

  // Accessible IDs
  const unmetSummaryId = useId()
  const compSearchId = useId()
  const compActionLabelId = useId()
  const partFormErrorId = useId()
  const partNameId = useId()
  const partCodeId = useId()
  const partQtyId = useId()
  const partUnitId = useId()
  const partNotesId = useId()
  const manualErrorId = useId()
  const manualRoleId = useId()
  const manualMinutesId = useId()
  const manualNotesId = useId()
  const symptomSelectId = useId()
  const causeSelectId = useId()
  const actionSelectId = useId()
  const conditionSelectId = useId()
  const outcomeNotesId = useId()

  const syncOutcomeFromDetail = useCallback((d: WorkOrderDetail) => {
    setSymptomId(d.failure_symptom_id ?? '')
    setCauseId(d.failure_cause_id ?? '')
    setActionId(d.failure_action_id ?? '')
    setConditionId(d.post_work_condition_id ?? '')
    setCompletionNotes(d.completion_notes ?? '')
  }, [setSymptomId, setCauseId, setActionId, setConditionId, setCompletionNotes])

  // Fetch full WO detail if not passed or to ensure fresh data
  useEffect(() => {
    const ctrl = new AbortController()
    workOrderApi
      .get(getToken(), woId, ctrl.signal)
      .then((fresh) => {
        if (ctrl.signal.aborted) return
        setDetail(fresh)
        if (!outcomeDirtyRef.current) {
          syncOutcomeFromDetail(fresh)
        }
        setLoadError(null)
      })
      .catch((err: unknown) => {
        if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
        if (!hasInitialDetailRef.current) {
          setLoadError(workOrderErrorMessage(err, localeRef.current))
        }
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false)
      })
    return () => ctrl.abort()
  }, [getToken, syncOutcomeFromDetail, woId])

  // Load failure codes & asset conditions
  useEffect(() => {
    const ctrl = new AbortController()
    Promise.all([
      configApi.listFailureCodes(getToken(), ctrl.signal),
      configApi.listConditions(getToken(), ctrl.signal),
    ])
      .then(([codes, conds]) => {
        if (ctrl.signal.aborted) return
        setFailureCodes(codes)
        setConditions(conds)
        setConfigError(null)
      })
      .catch((err: unknown) => {
        if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
        setConfigError(workOrderErrorMessage(err, localeRef.current))
      })
    return () => ctrl.abort()
  }, [getToken])

  // Component asset search (debounced)
  useEffect(() => {
    if (activeTab !== 'parts' || pickedComp || !compQuery.trim()) {
      return
    }
    const ctrl = new AbortController()
    const timer = setTimeout(() => {
      setCompSearching(true)
      assetApi
        .list(getToken(), { ...emptyFilter, q: compQuery.trim(), sort: 'name' }, 0, ctrl.signal)
        .then((page) => {
          if (ctrl.signal.aborted) return
          setCompOptions(page.items.filter((a) => a.status !== 'DIHAPUSKAN').slice(0, 6))
        })
        .catch(() => {
          if (!ctrl.signal.aborted) setCompOptions([])
        })
        .finally(() => {
          if (!ctrl.signal.aborted) setCompSearching(false)
        })
    }, 200)
    return () => {
      clearTimeout(timer)
      ctrl.abort()
    }
  }, [activeTab, compQuery, getToken, pickedComp])

  // Running labor timer detection & live 1-second tick
  const runningLabor = useMemo(
    () => detail?.labor.find((l) => l.timer_started_at != null) ?? null,
    [detail],
  )

  useEffect(() => {
    if (!runningLabor?.timer_started_at) return
    const id = setInterval(() => {
      setNowMs(Date.now())
    }, 1000)
    return () => clearInterval(id)
  }, [runningLabor?.timer_started_at])

  const reloadFreshOnConflict = useCallback(async () => {
    const ctrl = startController()
    try {
      const fresh = await workOrderApi.get(getToken(), woId, ctrl.signal)
      if (ctrl.signal.aborted) return
      setDetail(fresh)
      outcomeDirtyRef.current = false
      syncOutcomeFromDetail(fresh)
      onUpdatedRef.current?.(fresh)
      toast({
        title: t('wo.detail.conflictTitle'),
        description: t('wo.detail.conflictNotice'),
        variant: 'warning',
      })
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      toast({
        title: t('wo.detail.conflictTitle'),
        description: t('wo.detail.conflictReloadFailed'),
        variant: 'danger',
      })
    } finally {
      finishController(ctrl)
    }
  }, [finishController, getToken, startController, syncOutcomeFromDetail, t, toast, woId])

  const handleToolMutationResult = useCallback((res: WorkOrderToolResult) => {
    setDetail((cur) => {
      if (!cur) return cur
      const exists = cur.tools.some((item) => item.id === res.tool.id)
      const nextTools = exists
        ? cur.tools.map((item) => (item.id === res.tool.id ? res.tool : item))
        : [...cur.tools, res.tool]
      return {
        ...cur,
        version: Math.max(cur.version, res.version),
        tools: nextTools,
      }
    })
    setNotifyTick((n) => n + 1)
  }, [])

  const handleCheckoutTool = async (tool: WorkOrderTool) => {
    if (!detail || toolBusyId) return
    setToolBusyId(tool.id)
    const ctrl = startController()
    try {
      const res = await workOrderApi.checkoutTool(getToken(), detail.id, tool.id, {}, ctrl.signal)
      if (ctrl.signal.aborted) return
      handleToolMutationResult(res)
      toast({
        title: t('wo.tools.toast.checkoutSuccessTitle'),
        description: t('wo.tools.toast.checkoutSuccessDesc', {
          name: res.tool.tool_asset_name || res.tool.tool_name,
        }),
        variant: 'success',
      })
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      toast({
        title: t('wo.tools.toast.checkoutFailTitle'),
        description: workOrderErrorMessage(err, localeRef.current),
        variant: 'danger',
      })
    } finally {
      finishController(ctrl)
      if (!ctrl.signal.aborted) setToolBusyId(null)
    }
  }

  // --- Tab 1: Checklist optimistic toggle ---
  const handleToggleTask = async (task: WorkOrderTask) => {
    if (!detail || togglingTaskSetRef.current.has(task.id)) return
    togglingTaskSetRef.current.add(task.id)
    const prevCompleted = task.is_completed
    const nextCompleted = !prevCompleted

    // Optimistic update
    setTogglingTaskIds((cur) => ({ ...cur, [task.id]: true }))
    setDetail((cur) =>
      cur
        ? {
            ...cur,
            tasks: cur.tasks.map((item) =>
              item.id === task.id ? { ...item, is_completed: nextCompleted } : item,
            ),
          }
        : cur,
    )

    const ctrl = startController()
    try {
      const res = await workOrderApi.toggleTask(
        getToken(),
        detail.id,
        task.id,
        nextCompleted,
        ctrl.signal,
      )
      if (ctrl.signal.aborted) return
      setDetail((cur) => {
        if (!cur) return cur
        return {
          ...cur,
          version: Math.max(cur.version, res.version),
          tasks: cur.tasks.map((item) => (item.id === task.id ? res.task : item)),
        }
      })
      setNotifyTick((n) => n + 1)
      toast({
        title: t('wo.exec.checklist.toggleSuccessTitle'),
        description: nextCompleted
          ? t('wo.exec.checklist.toggleDoneDesc', { title: task.title })
          : t('wo.exec.checklist.toggleUndoneDesc', { title: task.title }),
        variant: 'success',
      })
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      // Revert optimistic toggle
      setDetail((cur) =>
        cur
          ? {
              ...cur,
              tasks: cur.tasks.map((item) =>
                item.id === task.id ? { ...item, is_completed: prevCompleted } : item,
              ),
            }
          : cur,
      )
      toast({
        title: t('wo.exec.checklist.toggleFailTitle'),
        description: workOrderErrorMessage(err, localeRef.current),
        variant: 'danger',
      })
    } finally {
      togglingTaskSetRef.current.delete(task.id)
      finishController(ctrl)
      if (!ctrl.signal.aborted) {
        setTogglingTaskIds((cur) => {
          const next = { ...cur }
          delete next[task.id]
          return next
        })
      }
    }
  }

  // --- Tab 2: Record actual qty for existing planned part ---
  const handleSaveExistingPartQty = async (part: WorkOrderPart) => {
    if (!detail || savingPartId) return
    const raw = (partQtyDrafts[part.id] ?? part.actual_qty ?? part.planned_qty ?? '0').trim()
    if (!isValidActualQty(raw)) {
      const errMsg = t('wo.exec.parts.qtyInvalid')
      setPartQtyErrors((cur) => ({ ...cur, [part.id]: errMsg }))
      toast({
        title: t('wo.exec.parts.saveFailTitle'),
        description: errMsg,
        variant: 'danger',
      })
      return
    }
    setPartQtyErrors((cur) => {
      if (!cur[part.id]) return cur
      const next = { ...cur }
      delete next[part.id]
      return next
    })
    setSavingPartId(part.id)
    const ctrl = startController()
    try {
      const res = await workOrderApi.recordActualPart(
        getToken(),
        detail.id,
        {
          part_id: part.id,
          actual_qty: raw,
          ...(part.component_action ? { component_action: part.component_action } : {}),
        },
        ctrl.signal,
      )
      if (ctrl.signal.aborted) return
      setDetail((cur) => {
        if (!cur) return cur
        return {
          ...cur,
          version: Math.max(cur.version, res.version),
          parts: upsertPart(cur.parts, res.part),
        }
      })
      setNotifyTick((n) => n + 1)
      toast({
        title: t('wo.exec.parts.saveSuccessTitle'),
        description: t('wo.exec.parts.saveSuccessDesc', { name: res.part.part_name }),
        variant: 'success',
      })
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      const msg = workOrderErrorMessage(err, localeRef.current)
      setPartQtyErrors((cur) => ({ ...cur, [part.id]: msg }))
      toast({
        title: t('wo.exec.parts.saveFailTitle'),
        description: msg,
        variant: 'danger',
      })
    } finally {
      finishController(ctrl)
      if (!ctrl.signal.aborted) setSavingPartId(null)
    }
  }

  // --- Tab 2: Add ad-hoc part or component install/remove ---
  const handleAddActualPart = async (e: FormEvent) => {
    e.preventDefault()
    if (!detail || addingPart) return
    const effectiveName = (partFormName.trim() || pickedComp?.name || '').trim()
    const effectiveCode = (partFormCode.trim() || pickedComp?.asset_code || '').trim()
    const qtyStr = partFormQty.trim()

    if (!effectiveName) {
      setPartFormError(t('wo.exec.parts.partNameRequired'))
      setPartFormErrorField('name')
      return
    }
    if (!isValidActualQty(qtyStr)) {
      setPartFormError(t('wo.exec.parts.qtyInvalid'))
      setPartFormErrorField('qty')
      return
    }
    setPartFormError(null)
    setPartFormErrorField(null)
    setAddingPart(true)
    const ctrl = startController()
    try {
      const res = await workOrderApi.recordActualPart(
        getToken(),
        detail.id,
        {
          part_name: effectiveName,
          ...(effectiveCode ? { part_code: effectiveCode } : {}),
          ...(pickedComp ? { asset_component_id: pickedComp.id } : {}),
          actual_qty: qtyStr,
          unit: partFormUnit.trim() || 'pcs',
          ...(partFormAction ? { component_action: partFormAction } : {}),
          ...(partFormNotes.trim() ? { notes: partFormNotes.trim() } : {}),
        },
        ctrl.signal,
      )
      if (ctrl.signal.aborted) return
      setDetail((cur) => {
        if (!cur) return cur
        return {
          ...cur,
          version: Math.max(cur.version, res.version),
          parts: upsertPart(cur.parts, res.part),
        }
      })
      setNotifyTick((n) => n + 1)
      setPartFormName('')
      setPartFormCode('')
      setPartFormQty('1')
      setPartFormUnit('pcs')
      setPartFormAction('')
      setPartFormNotes('')
      setPickedComp(null)
      setCompQuery('')
      setCompOptions([])
      setCompSearching(false)
      toast({
        title: t('wo.exec.parts.saveSuccessTitle'),
        description: t('wo.exec.parts.saveSuccessDesc', { name: res.part.part_name }),
        variant: 'success',
      })
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      const msg = workOrderErrorMessage(err, localeRef.current)
      setPartFormError(msg)
      setPartFormErrorField('form')
      toast({
        title: t('wo.exec.parts.saveFailTitle'),
        description: msg,
        variant: 'danger',
      })
    } finally {
      finishController(ctrl)
      if (!ctrl.signal.aborted) setAddingPart(false)
    }
  }

  // --- Tab 3: Timer start/pause ---
  const handleTimerAction = async (action: 'START' | 'PAUSE') => {
    if (!detail || timerBusy) return
    setTimerBusy(true)
    const ctrl = startController()
    const targetLabor =
      action === 'PAUSE'
        ? runningLabor
        : detail.assigned_employee_id
          ? (detail.labor.find((l) => l.employee_id === detail.assigned_employee_id) ?? null)
          : null
    try {
      const res = await workOrderApi.controlLaborTimer(
        getToken(),
        detail.id,
        {
          action,
          ...(targetLabor ? { labor_id: targetLabor.id } : {}),
          ...(targetLabor?.employee_id
            ? { employee_id: targetLabor.employee_id }
            : detail.assigned_employee_id
              ? { employee_id: detail.assigned_employee_id }
              : {}),
        },
        ctrl.signal,
      )
      if (ctrl.signal.aborted) return
      if (action === 'START') setNowMs(Date.now())
      setDetail((cur) => {
        if (!cur) return cur
        return {
          ...cur,
          version: Math.max(cur.version, res.version),
          labor: upsertLabor(cur.labor, res.labor),
        }
      })
      setNotifyTick((n) => n + 1)
      toast({
        title:
          action === 'START'
            ? t('wo.exec.labor.timerStartedTitle')
            : t('wo.exec.labor.timerPausedTitle'),
        description:
          action === 'START'
            ? t('wo.exec.labor.timerStartedDesc')
            : t('wo.exec.labor.timerPausedDesc'),
        variant: 'success',
      })
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      toast({
        title: t('wo.exec.labor.timerFailTitle'),
        description: workOrderErrorMessage(err, localeRef.current),
        variant: 'danger',
      })
    } finally {
      finishController(ctrl)
      if (!ctrl.signal.aborted) setTimerBusy(false)
    }
  }

  // --- Tab 3: Manual labor entry ---
  const handleRecordManualLabor = async (e: FormEvent) => {
    e.preventDefault()
    if (!detail || savingManualLabor) return
    const mins = Number(manualMinutes.trim())
    if (!manualMinutes.trim() || !Number.isFinite(mins) || mins <= 0) {
      setManualError(t('wo.exec.labor.minutesInvalid'))
      return
    }
    setManualError(null)
    setSavingManualLabor(true)
    const ctrl = startController()
    const rounded = Math.round(mins)
    try {
      const res = await workOrderApi.recordActualLabor(
        getToken(),
        detail.id,
        {
          ...(detail.assigned_employee_id ? { employee_id: detail.assigned_employee_id } : {}),
          ...(manualRole.trim() ? { role_label: manualRole.trim() } : {}),
          actual_minutes: rounded,
          ...(manualNotes.trim() ? { notes: manualNotes.trim() } : {}),
        },
        ctrl.signal,
      )
      if (ctrl.signal.aborted) return
      setDetail((cur) => {
        if (!cur) return cur
        return {
          ...cur,
          version: Math.max(cur.version, res.version),
          labor: upsertLabor(cur.labor, res.labor),
        }
      })
      setNotifyTick((n) => n + 1)
      setManualRole('')
      setManualMinutes('')
      setManualNotes('')
      toast({
        title: t('wo.exec.labor.manualSuccessTitle'),
        description: t('wo.exec.labor.manualSuccessDesc', { minutes: rounded }),
        variant: 'success',
      })
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      const msg = workOrderErrorMessage(err, localeRef.current)
      setManualError(msg)
      toast({
        title: t('wo.exec.labor.manualFailTitle'),
        description: msg,
        variant: 'danger',
      })
    } finally {
      finishController(ctrl)
      if (!ctrl.signal.aborted) setSavingManualLabor(false)
    }
  }

  // --- Tab 4: Photo upload & view ---
  const handlePhotoFileChange = async (
    phase: WorkOrderPhotoPhase,
    e: ChangeEvent<HTMLInputElement>,
  ) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file || !detail || uploadingPhase) return

    const mime = resolveWoPhotoContentType(file)
    if (!ALLOWED_WO_PHOTO_TYPES.includes(mime as (typeof ALLOWED_WO_PHOTO_TYPES)[number])) {
      setPhotoError(t('wo.exec.photos.typeError'))
      return
    }
    if (file.size <= 0 || file.size > MAX_WO_PHOTO_BYTES) {
      setPhotoError(t('wo.exec.photos.sizeError'))
      return
    }

    setPhotoError(null)
    setUploadingPhase(phase)
    const ctrl = startController()
    try {
      const res = await workOrderApi.uploadPhoto(
        getToken(),
        detail.id,
        phase,
        file,
        ctrl.signal,
      )
      if (ctrl.signal.aborted) return
      setDetail((cur) => {
        if (!cur) return cur
        return {
          ...cur,
          version: Math.max(cur.version, res.version),
          photos: [...(cur.photos ?? []), res.photo],
        }
      })
      setNotifyTick((n) => n + 1)
      toast({
        title: t('wo.exec.photos.uploadSuccessTitle'),
        description: t('wo.exec.photos.uploadSuccessDesc', { name: res.photo.file_name }),
        variant: 'success',
      })
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      const msg = workOrderErrorMessage(err, localeRef.current)
      setPhotoError(msg)
      toast({
        title: t('wo.exec.photos.uploadFailTitle'),
        description: msg,
        variant: 'danger',
      })
    } finally {
      finishController(ctrl)
      if (!ctrl.signal.aborted) setUploadingPhase(null)
    }
  }

  const handleOpenPhoto = async (photo: WorkOrderPhoto) => {
    if (!detail || downloadingPhotoId) return
    setDownloadingPhotoId(photo.id)
    const ctrl = startController()
    try {
      const res = await workOrderApi.getPhotoDownloadUrl(
        getToken(),
        detail.id,
        photo.id,
        ctrl.signal,
      )
      if (ctrl.signal.aborted) return
      window.open(res.url, '_blank', 'noopener,noreferrer')
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      toast({
        title: t('wo.exec.photos.downloadFailTitle'),
        description: workOrderErrorMessage(err, localeRef.current),
        variant: 'danger',
      })
    } finally {
      finishController(ctrl)
      if (!ctrl.signal.aborted) setDownloadingPhotoId(null)
    }
  }

  // --- Tab 5: Cascading failure codes & save execution outcome ---
  const symptomOptions = useMemo(
    () =>
      failureCodes.filter((f) => f.kind === 'SYMPTOM' && (f.is_active || f.id === symptomId)),
    [failureCodes, symptomId],
  )
  const causeOptions = useMemo(
    () =>
      symptomId
        ? failureCodes.filter(
            (f) =>
              f.kind === 'CAUSE' &&
              f.parent_id === symptomId &&
              (f.is_active || f.id === causeId),
          )
        : [],
    [causeId, failureCodes, symptomId],
  )
  const actionOptions = useMemo(
    () =>
      causeId
        ? failureCodes.filter(
            (f) =>
              f.kind === 'ACTION' &&
              f.parent_id === causeId &&
              (f.is_active || f.id === actionId),
          )
        : [],
    [actionId, causeId, failureCodes],
  )
  const conditionOptions = useMemo(
    () => conditions.filter((c) => c.is_active || c.id === conditionId),
    [conditionId, conditions],
  )

  const handleSaveOutcome = async (e: FormEvent) => {
    e.preventDefault()
    if (!detail || savingOutcome) return
    setSavingOutcome(true)
    const ctrl = startController()
    try {
      const updated = await workOrderApi.updateExecution(
        getToken(),
        detail.id,
        {
          version: detail.version,
          failure_symptom_id: symptomId || null,
          failure_cause_id: causeId || null,
          failure_action_id: actionId || null,
          post_work_condition_id: conditionId || null,
          completion_notes: completionNotes.trim(),
        },
        ctrl.signal,
      )
      if (ctrl.signal.aborted) return
      setDetail((cur) =>
        cur ? { ...updated, version: Math.max(cur.version, updated.version) } : updated,
      )
      outcomeDirtyRef.current = false
      syncOutcomeFromDetail(updated)
      setNotifyTick((n) => n + 1)
      toast({
        title: t('wo.exec.outcome.saveSuccessTitle'),
        description: t('wo.exec.outcome.saveSuccessDesc'),
        variant: 'success',
      })
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      if (err instanceof ApiError && err.status === 409 && err.code === 'version_conflict') {
        await reloadFreshOnConflict()
      } else {
        toast({
          title: t('wo.exec.outcome.saveFailTitle'),
          description: workOrderErrorMessage(err, localeRef.current),
          variant: 'danger',
        })
      }
    } finally {
      finishController(ctrl)
      if (!ctrl.signal.aborted) setSavingOutcome(false)
    }
  }

  // --- Sticky Bottom Completion Bar ---
  const completedTaskCount = useMemo(
    () => (detail ? detail.tasks.filter((item) => item.is_completed).length : 0),
    [detail],
  )
  const incompleteTaskCount = useMemo(
    () => (detail ? detail.tasks.filter((item) => !item.is_completed).length : 0),
    [detail],
  )
  const tasksIncomplete = incompleteTaskCount > 0
  const timerRunning = Boolean(runningLabor)
  const conditionMissing = !detail?.post_work_condition_id
  const canCompleteNow =
    Boolean(detail) &&
    detail!.status === 'DIKERJAKAN' &&
    !tasksIncomplete &&
    !timerRunning &&
    !conditionMissing

  const handleCompleteWorkOrder = async () => {
    if (!detail || !canCompleteNow || completing) return
    setCompleting(true)
    const ctrl = startController()
    try {
      const updated = await workOrderApi.transition(
        getToken(),
        detail.id,
        {
          target_status: 'SELESAI',
          version: detail.version,
        },
        ctrl.signal,
      )
      if (ctrl.signal.aborted) return
      setDetail((cur) =>
        cur ? { ...updated, version: Math.max(cur.version, updated.version) } : updated,
      )
      onUpdatedRef.current?.(updated)
      toast({
        title: t('wo.exec.complete.successTitle'),
        description: t('wo.exec.complete.successDesc', { woNo: updated.wo_no }),
        variant: 'success',
      })
      onCompleted?.(updated)
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      if (err instanceof ApiError && err.status === 409 && err.code === 'version_conflict') {
        await reloadFreshOnConflict()
      } else {
        toast({
          title: t('wo.exec.complete.failTitle'),
          description: workOrderErrorMessage(err, localeRef.current),
          variant: 'danger',
        })
      }
    } finally {
      finishController(ctrl)
      if (!ctrl.signal.aborted) setCompleting(false)
    }
  }

  const totalActualMinutes = useMemo(
    () => (detail ? detail.labor.reduce((sum, l) => sum + (l.actual_minutes ?? 0), 0) : 0),
    [detail],
  )

  const photos = useMemo(() => detail?.photos ?? [], [detail])
  const beforePhotos = useMemo(() => photos.filter((p) => p.phase === 'BEFORE'), [photos])
  const afterPhotos = useMemo(() => photos.filter((p) => p.phase === 'AFTER'), [photos])

  const timerElapsedSec = runningLabor?.timer_started_at
    ? elapsedSecondsSince(runningLabor.timer_started_at, nowMs)
    : 0

  if (loading && !detail) {
    return (
      <div className="flex min-h-[calc(100dvh-7rem)] flex-col gap-4" role="status" aria-label={t('wo.detail.loading')}>
        <Skeleton className="h-11 w-32" />
        <Skeleton className="h-16 w-full" />
        <Skeleton className="h-11 w-full" />
        <Skeleton className="h-40 w-full" />
      </div>
    )
  }

  if (loadError && !detail) {
    return (
      <div className="space-y-4">
        <Button type="button" variant="outline" className="min-h-11 sm:min-h-9" onClick={onBack}>
          <ArrowLeft className="size-4" aria-hidden="true" />
          {t('wo.exec.back')}
        </Button>
        <Alert variant="destructive">
          <AlertDescription>{loadError}</AlertDescription>
        </Alert>
      </div>
    )
  }

  if (!detail) return null

  const isReadOnly = detail.status !== 'DIKERJAKAN'

  return (
    <div className="flex min-h-[calc(100dvh-7rem)] w-full max-w-full flex-col gap-4 overflow-x-clip">
      {/* Top execution header */}
      <div className="space-y-2 rounded-lg border border-border bg-card p-3.5 shadow-xs">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="min-h-11 -ml-2 px-2.5 sm:min-h-9"
            onClick={onBack}
          >
            <ArrowLeft className="size-4" aria-hidden="true" />
            {t('wo.exec.back')}
          </Button>
          <div className="flex flex-wrap items-center gap-1.5">
            {timerRunning && (
              <Badge variant="warning" dot className="font-mono tabular-nums">
                {formatTimerClock(timerElapsedSec)}
              </Badge>
            )}
            <Badge variant={woStatusBadgeVariant(detail.status)} dot>
              {formatWOStatus(detail.status, locale)}
            </Badge>
            <Badge variant={woPriorityBadgeVariant(detail.priority)}>
              {formatWOPriority(detail.priority, locale)}
            </Badge>
          </div>
        </div>
        <div className="min-w-0 space-y-0.5">
          <p className="font-mono text-xs font-semibold text-muted-foreground tabular-nums">
            {detail.wo_no} · {detail.asset_code}
          </p>
          <h1 className="text-base leading-snug font-semibold text-foreground">{detail.title}</h1>
          <p className="truncate text-xs text-muted-foreground">
            {detail.asset_name}
            {detail.site_name ? ` · ${detail.site_name}` : ''}
          </p>
        </div>
      </div>

      {/* Mobile-friendly Tools & Loans card */}
      {detail.tools.length > 0 && (
        <section
          aria-label={t('wo.exec.tools.title')}
          className="space-y-2.5 rounded-lg border border-border bg-card p-3.5 shadow-xs"
        >
          <div className="flex items-center justify-between gap-2">
            <h2 className="inline-flex items-center gap-1.5 text-sm font-semibold text-foreground">
              <Wrench className="size-4 text-primary" aria-hidden="true" />
              {t('wo.exec.tools.title')}
            </h2>
            <Badge variant="neutral" className="font-mono tabular-nums">
              {detail.tools.length}
            </Badge>
          </div>
          <ul className="divide-y divide-border rounded-md border border-border">
            {detail.tools.map((tool) => {
              const toolStatus = tool.status ?? 'RENCANA'
              const busy = toolBusyId === tool.id
              return (
                <li
                  key={tool.id}
                  className="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5 text-sm"
                >
                  <div className="min-w-0 flex-1 space-y-0.5">
                    <div className="flex flex-wrap items-center gap-1.5">
                      {tool.tool_asset_code && (
                        <span className="font-mono text-xs font-semibold text-primary tabular-nums">
                          {tool.tool_asset_code}
                        </span>
                      )}
                      <span className="truncate font-medium text-foreground">
                        {tool.tool_asset_name || tool.tool_name}
                      </span>
                      <Badge variant={toolStatusBadgeVariant(toolStatus)} dot>
                        {formatToolStatus(toolStatus, locale)}
                      </Badge>
                    </div>
                    {tool.borrower_name && (
                      <p className="text-xs text-muted-foreground">
                        {t('wo.tools.borrowerPrefix', { name: tool.borrower_name })}
                      </p>
                    )}
                  </div>
                  {!isReadOnly && toolStatus === 'DIPESAN' && (
                    <Button
                      type="button"
                      size="sm"
                      className="min-h-11 shrink-0 px-3.5 sm:min-h-9"
                      disabled={busy}
                      onClick={() => void handleCheckoutTool(tool)}
                    >
                      <PackageCheck className="size-4" aria-hidden="true" />
                      {t('wo.tools.checkoutAction')}
                    </Button>
                  )}
                  {toolStatus === 'DIPINJAM' && (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="min-h-11 shrink-0 px-3.5 sm:min-h-9"
                      disabled={busy}
                      onClick={() => setReturningTool(tool)}
                    >
                      <RotateCcw className="size-4" aria-hidden="true" />
                      {t('wo.tools.returnAction')}
                    </Button>
                  )}
                </li>
              )
            })}
          </ul>
        </section>
      )}

      {/* 5 Horizontal-Only Tabs */}
      <Tabs
        value={activeTab}
        onValueChange={(v) => {
          const nextTab = v as ExecTab
          if (activeTab === 'parts' && nextTab !== 'parts') {
            setCompSearching(false)
          }
          setActiveTab(nextTab)
        }}
        className="flex min-w-0 flex-1 flex-col"
      >
        <TabList aria-label={t('wo.exec.tabsAria')} className="min-h-11 md:min-h-10">
          <TabButton
            value="checklist"
            badge={`${completedTaskCount}/${detail.tasks.length}`}
            className="min-h-11 self-stretch md:min-h-10"
          >
            {t('wo.exec.tab.checklist')}
          </TabButton>
          <TabButton
            value="parts"
            badge={detail.parts.length}
            className="min-h-11 self-stretch md:min-h-10"
          >
            {t('wo.exec.tab.parts')}
          </TabButton>
          <TabButton
            value="labor"
            badge={t('wo.exec.labor.minutesShort', { minutes: totalActualMinutes })}
            className="min-h-11 self-stretch md:min-h-10"
          >
            {t('wo.exec.tab.labor')}
          </TabButton>
          <TabButton
            value="photos"
            badge={photos.length}
            className="min-h-11 self-stretch md:min-h-10"
          >
            {t('wo.exec.tab.photos')}
          </TabButton>
          <TabButton value="outcome" className="min-h-11 self-stretch md:min-h-10">
            {t('wo.exec.tab.outcome')}
          </TabButton>
        </TabList>

        {/* TAB 1: CHECKLIST */}
        <TabPanel value="checklist" className="flex-1 space-y-3 pb-4">
          {detail.tasks.length > 0 && (
            <div className="flex items-center justify-between gap-2 text-xs font-medium text-muted-foreground">
              <span>
                {t('wo.exec.checklist.progress', {
                  done: completedTaskCount,
                  total: detail.tasks.length,
                })}
              </span>
              <span className="font-mono tabular-nums">
                {Math.round((completedTaskCount / detail.tasks.length) * 100)}%
              </span>
            </div>
          )}
          {detail.tasks.length === 0 ? (
            <div className="rounded-lg border border-dashed border-border bg-card p-6 text-center text-sm text-muted-foreground">
              {t('wo.exec.checklist.empty')}
            </div>
          ) : (
            <div className="space-y-2">
              {detail.tasks.map((task) => {
                const busy = Boolean(togglingTaskIds[task.id])
                return (
                  <button
                    key={task.id}
                    type="button"
                    role="checkbox"
                    aria-checked={task.is_completed}
                    disabled={isReadOnly || busy}
                    onClick={() => void handleToggleTask(task)}
                    className={cn(
                      'flex min-h-14 w-full items-start gap-3 rounded-lg border p-3.5 text-left transition-colors outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:opacity-60',
                      task.is_completed
                        ? 'border-[var(--status-success-border)] bg-[var(--status-success-bg)]/50'
                        : 'border-border bg-card hover:bg-muted/40',
                    )}
                  >
                    <span
                      aria-hidden="true"
                      className={cn(
                        'mt-0.5 flex size-6 shrink-0 items-center justify-center rounded-md border transition-colors',
                        task.is_completed
                          ? 'border-[var(--status-success-fg)] bg-[var(--status-success-fg)] text-white'
                          : 'border-muted-foreground/50 bg-background',
                      )}
                    >
                      {task.is_completed && <Check className="size-4" />}
                    </span>
                    <span className="min-w-0 flex-1">
                      <span
                        className={cn(
                          'block text-sm font-medium',
                          task.is_completed
                            ? 'text-muted-foreground line-through'
                            : 'text-foreground',
                        )}
                      >
                        <span className="mr-1.5 font-mono text-xs text-muted-foreground tabular-nums">
                          {task.seq}.
                        </span>
                        {task.title}
                      </span>
                      {task.description && (
                        <span className="mt-0.5 block text-xs text-muted-foreground">
                          {task.description}
                        </span>
                      )}
                    </span>
                  </button>
                )
              })}
            </div>
          )}
        </TabPanel>

        {/* TAB 2: PARTS */}
        <TabPanel value="parts" className="flex-1 space-y-4 pb-4">
          {detail.parts.length === 0 ? (
            <div className="rounded-lg border border-dashed border-border bg-card p-5 text-center text-sm text-muted-foreground">
              {t('wo.exec.parts.empty')}
            </div>
          ) : (
            <ul className="space-y-2.5">
              {detail.parts.map((part) => {
                const draftVal =
                  partQtyDrafts[part.id] ?? part.actual_qty ?? part.planned_qty ?? '0'
                const partErr = partQtyErrors[part.id]
                const partErrId = `part-qty-err-${part.id}`
                const saving = savingPartId === part.id
                return (
                  <li
                    key={part.id}
                    className="space-y-2.5 rounded-lg border border-border bg-card p-3.5"
                  >
                    <div className="flex flex-wrap items-start justify-between gap-2">
                      <div className="min-w-0 flex-1">
                        <p className="text-sm font-semibold text-foreground">{part.part_name}</p>
                        <p className="font-mono text-xs text-muted-foreground tabular-nums">
                          {part.part_code ? `${part.part_code} · ` : ''}
                          {t('wo.exec.parts.plannedQty', {
                            qty: part.planned_qty,
                            unit: part.unit || 'pcs',
                          })}
                        </p>
                      </div>
                      <div className="flex flex-wrap gap-1">
                        {part.component_action && (
                          <Badge
                            variant={part.component_action === 'INSTALL' ? 'info' : 'warning'}
                          >
                            {part.component_action === 'INSTALL'
                              ? t('wo.exec.parts.actionInstall')
                              : t('wo.exec.parts.actionRemove')}
                          </Badge>
                        )}
                        {part.component_event_recorded && (
                          <Badge variant="success">{t('wo.exec.parts.componentRecorded')}</Badge>
                        )}
                      </div>
                    </div>
                    <div className="space-y-1.5">
                      <div className="flex items-center gap-2">
                        <div className="flex-1">
                          <label
                            htmlFor={`part-qty-${part.id}`}
                            className="sr-only"
                          >
                            {t('wo.exec.parts.actualQty')} ({part.part_name})
                          </label>
                          <Input
                            id={`part-qty-${part.id}`}
                            type="number"
                            min="0.001"
                            step="any"
                            inputMode="decimal"
                            disabled={isReadOnly || saving}
                            value={draftVal}
                            aria-invalid={partErr ? 'true' : undefined}
                            aria-describedby={partErr ? partErrId : undefined}
                            onChange={(e) => {
                              setPartQtyDrafts((cur) => ({ ...cur, [part.id]: e.target.value }))
                              if (partErr) {
                                setPartQtyErrors((cur) => {
                                  const next = { ...cur }
                                  delete next[part.id]
                                  return next
                                })
                              }
                            }}
                            className="min-h-11 text-base sm:min-h-9 sm:text-sm"
                          />
                        </div>
                        <span className="shrink-0 text-xs text-muted-foreground">
                          {part.unit || 'pcs'}
                        </span>
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          className="min-h-11 shrink-0 px-3.5 sm:min-h-9"
                          disabled={isReadOnly || saving}
                          onClick={() => void handleSaveExistingPartQty(part)}
                        >
                          <Save className="size-4" aria-hidden="true" />
                          {saving ? t('wo.exec.parts.savingQty') : t('wo.exec.parts.saveQty')}
                        </Button>
                      </div>
                      {partErr && (
                        <p id={partErrId} role="alert" className="text-xs text-destructive">
                          {partErr}
                        </p>
                      )}
                    </div>
                  </li>
                )
              })}
            </ul>
          )}

          {/* Add Part / Scan Component form */}
          {!isReadOnly && (
            <form
              noValidate
              onSubmit={(e) => void handleAddActualPart(e)}
              className="space-y-3 rounded-lg border border-border bg-card p-3.5"
            >
              <div>
                <h2 className="text-sm font-semibold text-foreground">
                  {t('wo.exec.parts.addTitle')}
                </h2>
                <p className="text-xs text-muted-foreground">{t('wo.exec.parts.addSubtitle')}</p>
              </div>

              {partFormError && (
                <Alert variant="destructive">
                  <AlertDescription id={partFormErrorId}>{partFormError}</AlertDescription>
                </Alert>
              )}

              {/* Component asset search / scan */}
              <div className="space-y-1.5">
                <Label htmlFor={compSearchId}>
                  {t('wo.exec.parts.componentSearchLabel')}
                  <FieldRequirement />
                </Label>
                {pickedComp ? (
                  <div className="flex items-center justify-between gap-2 rounded-md border border-border bg-muted/40 px-3 py-2">
                    <div className="min-w-0">
                      <p className="font-mono text-xs text-muted-foreground tabular-nums">
                        {pickedComp.asset_code}
                      </p>
                      <p className="truncate text-sm font-medium text-foreground">
                        {pickedComp.name}
                      </p>
                    </div>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-sm"
                      className="min-h-11 min-w-11 shrink-0 sm:min-h-8 sm:min-w-8"
                      aria-label={t('wo.exec.parts.componentClear')}
                      onClick={() => {
                        setPickedComp(null)
                        setPartFormAction('')
                        setCompOptions([])
                        setCompSearching(false)
                      }}
                    >
                      <X className="size-4" aria-hidden="true" />
                    </Button>
                  </div>
                ) : (
                  <div className="space-y-1.5">
                    <div className="relative">
                      <Search
                        className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
                        aria-hidden="true"
                      />
                      <Input
                        id={compSearchId}
                        type="search"
                        value={compQuery}
                        disabled={addingPart}
                        placeholder={t('wo.exec.parts.componentSearchPlaceholder')}
                        onChange={(e) => {
                          const next = e.target.value
                          setCompQuery(next)
                          if (!next.trim()) {
                            setCompOptions([])
                            setCompSearching(false)
                          }
                        }}
                        className="min-h-11 pl-9 text-base sm:min-h-9 sm:text-sm"
                      />
                    </div>
                    {compQuery.trim().length > 0 && (
                      <div
                        aria-live="polite"
                        className="max-h-40 overflow-y-auto rounded-md border border-border bg-card"
                      >
                        {compSearching ? (
                          <p className="px-3 py-2 text-xs text-muted-foreground">
                            {t('wo.exec.parts.componentSearching')}
                          </p>
                        ) : compOptions.length === 0 ? (
                          <p className="px-3 py-2 text-xs text-muted-foreground">
                            {t('wo.exec.parts.componentEmpty')}
                          </p>
                        ) : (
                          <ul className="divide-y divide-border">
                            {compOptions.map((item) => (
                              <li key={item.id}>
                                <button
                                  type="button"
                                  className="flex min-h-11 w-full items-center justify-between gap-2 px-3 py-2 text-left text-sm hover:bg-muted"
                                  onClick={() => {
                                    setPickedComp({
                                      id: item.id,
                                      asset_code: item.asset_code,
                                      name: item.name,
                                    })
                                    if (!partFormName.trim()) setPartFormName(item.name)
                                    if (!partFormCode.trim()) setPartFormCode(item.asset_code)
                                    setCompQuery('')
                                    setCompOptions([])
                                    setCompSearching(false)
                                  }}
                                >
                                  <span className="min-w-0 truncate">
                                    <span className="font-mono text-xs text-muted-foreground">
                                      {item.asset_code}
                                    </span>{' '}
                                    · {item.name}
                                  </span>
                                </button>
                              </li>
                            ))}
                          </ul>
                        )}
                      </div>
                    )}
                  </div>
                )}
              </div>

              {/* Component action INSTALL / REMOVE */}
              <div className="space-y-1.5">
                <span id={compActionLabelId} className="block text-sm font-medium text-foreground">
                  {t('wo.exec.parts.componentActionLabel')}
                </span>
                <div role="group" aria-labelledby={compActionLabelId} className="grid grid-cols-3 gap-2">
                  {(
                    [
                      { value: '', label: t('wo.exec.parts.componentActionNone') },
                      { value: 'INSTALL', label: t('wo.exec.parts.actionInstall') },
                      { value: 'REMOVE', label: t('wo.exec.parts.actionRemove') },
                    ] as const
                  ).map((opt) => (
                    <button
                      key={opt.value || 'none'}
                      type="button"
                      aria-pressed={partFormAction === opt.value}
                      disabled={addingPart}
                      onClick={() => setPartFormAction(opt.value)}
                      className={cn(
                        'flex min-h-11 items-center justify-center rounded-md border px-2 py-1.5 text-center text-xs font-medium transition-colors',
                        partFormAction === opt.value
                          ? 'border-primary bg-accent font-semibold text-primary'
                          : 'border-border bg-card text-muted-foreground hover:bg-muted',
                      )}
                    >
                      {opt.label}
                    </button>
                  ))}
                </div>
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor={partNameId}>
                    {t('wo.exec.parts.partNameLabel')}
                    <FieldRequirement required />
                  </Label>
                  <Input
                    id={partNameId}
                    type="text"
                    value={partFormName}
                    disabled={addingPart}
                    placeholder={t('wo.exec.parts.partNamePlaceholder')}
                    aria-invalid={
                      partFormError && (partFormErrorField === 'name' || partFormErrorField === 'form')
                        ? 'true'
                        : undefined
                    }
                    aria-describedby={partFormError ? partFormErrorId : undefined}
                    onChange={(e) => {
                      setPartFormName(e.target.value)
                      if (partFormError) {
                        setPartFormError(null)
                        setPartFormErrorField(null)
                      }
                    }}
                    className="min-h-11 text-base sm:min-h-9 sm:text-sm"
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor={partCodeId}>
                    {t('wo.exec.parts.partCodeLabel')}
                    <FieldRequirement />
                  </Label>
                  <Input
                    id={partCodeId}
                    type="text"
                    value={partFormCode}
                    disabled={addingPart}
                    placeholder={t('wo.exec.parts.partCodePlaceholder')}
                    onChange={(e) => setPartFormCode(e.target.value)}
                    className="min-h-11 text-base sm:min-h-9 sm:text-sm"
                  />
                </div>
              </div>

              <div className="grid grid-cols-2 gap-3">
                <div className="space-y-1.5">
                  <Label htmlFor={partQtyId}>
                    {t('wo.exec.parts.actualQtyLabel')}
                    <FieldRequirement required />
                  </Label>
                  <Input
                    id={partQtyId}
                    type="number"
                    min="0.001"
                    step="any"
                    inputMode="decimal"
                    value={partFormQty}
                    disabled={addingPart}
                    aria-invalid={
                      partFormError && (partFormErrorField === 'qty' || partFormErrorField === 'form')
                        ? 'true'
                        : undefined
                    }
                    aria-describedby={partFormError ? partFormErrorId : undefined}
                    onChange={(e) => {
                      setPartFormQty(e.target.value)
                      if (partFormError) {
                        setPartFormError(null)
                        setPartFormErrorField(null)
                      }
                    }}
                    className="min-h-11 text-base sm:min-h-9 sm:text-sm"
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor={partUnitId}>
                    {t('wo.exec.parts.unitLabel')}
                    <FieldRequirement />
                  </Label>
                  <Input
                    id={partUnitId}
                    type="text"
                    value={partFormUnit}
                    disabled={addingPart}
                    placeholder={t('wo.exec.parts.unitPlaceholder')}
                    onChange={(e) => setPartFormUnit(e.target.value)}
                    className="min-h-11 text-base sm:min-h-9 sm:text-sm"
                  />
                </div>
              </div>

              <div className="space-y-1.5">
                <Label htmlFor={partNotesId}>
                  {t('wo.exec.parts.notesLabel')}
                  <FieldRequirement />
                </Label>
                <Input
                  id={partNotesId}
                  type="text"
                  value={partFormNotes}
                  disabled={addingPart}
                  placeholder={t('wo.exec.parts.notesPlaceholder')}
                  onChange={(e) => setPartFormNotes(e.target.value)}
                  className="min-h-11 text-base sm:min-h-9 sm:text-sm"
                />
              </div>

              <Button type="submit" className="min-h-11 w-full" disabled={addingPart}>
                <Plus className="size-4" aria-hidden="true" />
                {addingPart ? t('wo.exec.parts.savingQty') : t('wo.exec.parts.addSubmit')}
              </Button>
            </form>
          )}
        </TabPanel>

        {/* TAB 3: LABOR (JAM KERJA) */}
        <TabPanel value="labor" className="flex-1 space-y-4 pb-4">
          {/* Live timer banner */}
          <div
            className={cn(
              'space-y-3 rounded-lg border p-4',
              timerRunning
                ? 'border-[var(--status-warning-border)] bg-[var(--status-warning-bg)]/50'
                : 'border-border bg-card',
            )}
          >
            <div className="flex items-center justify-between gap-2">
              <div aria-live="polite" className="flex items-center gap-2">
                <Clock className="size-4 text-primary" aria-hidden="true" />
                <span className="text-sm font-semibold text-foreground">
                  {timerRunning
                    ? t('wo.exec.labor.timerBannerRunning')
                    : t('wo.exec.labor.timerBannerIdle')}
                </span>
              </div>
              <span className="font-mono text-xs text-muted-foreground tabular-nums">
                {t('wo.exec.labor.totalActual', { minutes: totalActualMinutes })}
              </span>
            </div>

            <div
              role="timer"
              aria-live="off"
              className="text-center font-mono text-3xl font-bold tracking-tight text-foreground tabular-nums"
            >
              {formatTimerClock(timerElapsedSec)}
            </div>

            {!isReadOnly && (
              <div className="flex gap-2">
                {timerRunning ? (
                  <Button
                    type="button"
                    variant="destructive"
                    className="min-h-12 w-full text-base font-semibold"
                    disabled={timerBusy}
                    onClick={() => void handleTimerAction('PAUSE')}
                  >
                    <Pause className="size-5" aria-hidden="true" />
                    {t('wo.exec.labor.pauseTimer')}
                  </Button>
                ) : (
                  <Button
                    type="button"
                    className="min-h-12 w-full text-base font-semibold"
                    disabled={timerBusy}
                    onClick={() => void handleTimerAction('START')}
                  >
                    <Play className="size-5" aria-hidden="true" />
                    {t('wo.exec.labor.startTimer')}
                  </Button>
                )}
              </div>
            )}
          </div>

          {/* Recorded labor list */}
          {detail.labor.length === 0 ? (
            <p className="rounded-lg border border-dashed border-border bg-card p-4 text-center text-sm text-muted-foreground">
              {t('wo.exec.labor.listEmpty')}
            </p>
          ) : (
            <ul className="divide-y divide-border rounded-lg border border-border bg-card">
              {detail.labor.map((entry) => (
                <li
                  key={entry.id}
                  className="flex items-center justify-between gap-2 px-3.5 py-3 text-sm"
                >
                  <div className="min-w-0">
                    <p className="truncate font-medium text-foreground">
                      {entry.employee_name || entry.role_label || t('wo.unassigned')}
                    </p>
                    <p className="text-xs text-muted-foreground">
                      {t('wo.exec.labor.planned', { minutes: entry.planned_minutes })}
                      {entry.notes ? ` · ${entry.notes}` : ''}
                    </p>
                  </div>
                  <div className="flex shrink-0 items-center gap-1.5">
                    {entry.timer_started_at && (
                      <Badge variant="warning" dot>
                        {formatTimerClock(timerElapsedSec)}
                      </Badge>
                    )}
                    <Badge variant="neutral" className="font-mono tabular-nums">
                      {t('wo.exec.labor.minutesShort', { minutes: entry.actual_minutes ?? 0 })}
                    </Badge>
                  </div>
                </li>
              ))}
            </ul>
          )}

          {/* Manual labor entry */}
          {!isReadOnly && (
            <form
              noValidate
              onSubmit={(e) => void handleRecordManualLabor(e)}
              className="space-y-3 rounded-lg border border-border bg-card p-3.5"
            >
              <h2 className="text-sm font-semibold text-foreground">
                {t('wo.exec.labor.manualTitle')}
              </h2>
              {manualError && (
                <Alert variant="destructive">
                  <AlertDescription id={manualErrorId}>{manualError}</AlertDescription>
                </Alert>
              )}
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor={manualRoleId}>
                    {t('wo.exec.labor.roleLabel')}
                    <FieldRequirement />
                  </Label>
                  <Input
                    id={manualRoleId}
                    type="text"
                    value={manualRole}
                    disabled={savingManualLabor}
                    placeholder={t('wo.exec.labor.rolePlaceholder')}
                    onChange={(e) => setManualRole(e.target.value)}
                    className="min-h-11 text-base sm:min-h-9 sm:text-sm"
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor={manualMinutesId}>
                    {t('wo.exec.labor.minutesLabel')}
                    <FieldRequirement required />
                  </Label>
                  <Input
                    id={manualMinutesId}
                    type="number"
                    min="1"
                    inputMode="numeric"
                    value={manualMinutes}
                    disabled={savingManualLabor}
                    placeholder={t('wo.exec.labor.minutesPlaceholder')}
                    aria-invalid={manualError ? 'true' : undefined}
                    aria-describedby={manualError ? manualErrorId : undefined}
                    onChange={(e) => {
                      setManualMinutes(e.target.value)
                      if (manualError) setManualError(null)
                    }}
                    className="min-h-11 text-base sm:min-h-9 sm:text-sm"
                  />
                </div>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor={manualNotesId}>
                  {t('wo.exec.labor.notesLabel')}
                  <FieldRequirement />
                </Label>
                <Input
                  id={manualNotesId}
                  type="text"
                  value={manualNotes}
                  disabled={savingManualLabor}
                  placeholder={t('wo.exec.labor.notesPlaceholder')}
                  onChange={(e) => setManualNotes(e.target.value)}
                  className="min-h-11 text-base sm:min-h-9 sm:text-sm"
                />
              </div>
              <Button type="submit" variant="outline" className="min-h-11 w-full" disabled={savingManualLabor}>
                <Plus className="size-4" aria-hidden="true" />
                {savingManualLabor ? t('wo.action.processing') : t('wo.exec.labor.manualSubmit')}
              </Button>
            </form>
          )}
        </TabPanel>

        {/* TAB 4: PHOTOS (FOTO) */}
        <TabPanel value="photos" className="flex-1 space-y-4 pb-4">
          {photoError && (
            <Alert variant="destructive">
              <AlertDescription>{photoError}</AlertDescription>
            </Alert>
          )}

          {(
            [
              {
                phase: 'BEFORE' as const,
                title: t('wo.exec.photos.beforeTitle'),
                pickLabel: t('wo.exec.photos.pickBefore'),
                emptyLabel: t('wo.exec.photos.emptyBefore'),
                list: beforePhotos,
                inputRef: beforeInputRef,
              },
              {
                phase: 'AFTER' as const,
                title: t('wo.exec.photos.afterTitle'),
                pickLabel: t('wo.exec.photos.pickAfter'),
                emptyLabel: t('wo.exec.photos.emptyAfter'),
                list: afterPhotos,
                inputRef: afterInputRef,
              },
            ] as const
          ).map((section) => (
            <section
              key={section.phase}
              className="space-y-3 rounded-lg border border-border bg-card p-3.5"
            >
              <div className="flex items-center justify-between gap-2">
                <h2 className="text-sm font-semibold text-foreground">{section.title}</h2>
                <Badge variant="neutral" className="font-mono tabular-nums">
                  {section.list.length}
                </Badge>
              </div>

              {!isReadOnly && (
                <>
                  <input
                    ref={section.inputRef}
                    type="file"
                    accept="image/jpeg,image/png,image/webp"
                    capture="environment"
                    tabIndex={-1}
                    aria-hidden="true"
                    disabled={uploadingPhase !== null}
                    className="sr-only"
                    onChange={(e) => void handlePhotoFileChange(section.phase, e)}
                  />
                  <Button
                    type="button"
                    variant="outline"
                    className="min-h-11 w-full"
                    disabled={uploadingPhase !== null}
                    onClick={() => section.inputRef.current?.click()}
                  >
                    <Camera className="size-4" aria-hidden="true" />
                    {uploadingPhase === section.phase
                      ? t('wo.exec.photos.uploading')
                      : section.pickLabel}
                  </Button>
                </>
              )}

              {section.list.length === 0 ? (
                <p className="text-xs text-muted-foreground">{section.emptyLabel}</p>
              ) : (
                <ul className="divide-y divide-border rounded-md border border-border">
                  {section.list.map((photo) => (
                    <li
                      key={photo.id}
                      className="flex items-center justify-between gap-2 px-3 py-2 text-sm"
                    >
                      <div className="min-w-0">
                        <p className="truncate font-medium text-foreground">{photo.file_name}</p>
                        <p className="font-mono text-xs text-muted-foreground tabular-nums">
                          {formatFileSize(photo.size_bytes)}
                        </p>
                      </div>
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className="min-h-11 shrink-0 sm:min-h-8"
                        disabled={downloadingPhotoId === photo.id}
                        onClick={() => void handleOpenPhoto(photo)}
                      >
                        <ExternalLink className="size-3.5" aria-hidden="true" />
                        {t('wo.exec.photos.view')}
                      </Button>
                    </li>
                  ))}
                </ul>
              )}
            </section>
          ))}
        </TabPanel>

        {/* TAB 5: OUTCOME (HASIL KERJA) */}
        <TabPanel value="outcome" className="flex-1 space-y-4 pb-4">
          {configError && (
            <Alert variant="destructive">
              <AlertDescription>{t('wo.exec.outcome.configLoadFail')}</AlertDescription>
            </Alert>
          )}

          <form
            noValidate
            onSubmit={(e) => void handleSaveOutcome(e)}
            className="space-y-4 rounded-lg border border-border bg-card p-3.5"
          >
            <div className="space-y-3">
              <h2 className="text-sm font-semibold text-foreground">
                {t('wo.exec.outcome.failureCodesTitle')}
              </h2>

              {/* Symptom */}
              <div className="space-y-1.5">
                <Label htmlFor={symptomSelectId}>{t('wo.exec.outcome.symptomLabel')}</Label>
                <Select
                  value={symptomId || NONE_VALUE}
                  disabled={isReadOnly || savingOutcome}
                  onValueChange={(val) => {
                    outcomeDirtyRef.current = true
                    const next = val === NONE_VALUE ? '' : val
                    setSymptomId(next)
                    setCauseId('')
                    setActionId('')
                  }}
                >
                  <SelectTrigger
                    id={symptomSelectId}
                    className="min-h-11 w-full text-base sm:min-h-9 sm:text-sm"
                  >
                    <SelectValue placeholder={t('wo.exec.outcome.symptomPlaceholder')} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE_VALUE}>{t('wo.exec.outcome.noneOption')}</SelectItem>
                    {symptomOptions.map((item) => (
                      <SelectItem key={item.id} value={item.id}>
                        {item.code} — {item.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              {/* Cause */}
              <div className="space-y-1.5">
                <Label htmlFor={causeSelectId}>{t('wo.exec.outcome.causeLabel')}</Label>
                <Select
                  value={causeId || NONE_VALUE}
                  disabled={isReadOnly || savingOutcome || !symptomId}
                  onValueChange={(val) => {
                    outcomeDirtyRef.current = true
                    const next = val === NONE_VALUE ? '' : val
                    setCauseId(next)
                    setActionId('')
                  }}
                >
                  <SelectTrigger
                    id={causeSelectId}
                    className="min-h-11 w-full text-base sm:min-h-9 sm:text-sm"
                  >
                    <SelectValue placeholder={t('wo.exec.outcome.causePlaceholder')} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE_VALUE}>{t('wo.exec.outcome.noneOption')}</SelectItem>
                    {causeOptions.map((item) => (
                      <SelectItem key={item.id} value={item.id}>
                        {item.code} — {item.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              {/* Action */}
              <div className="space-y-1.5">
                <Label htmlFor={actionSelectId}>{t('wo.exec.outcome.actionLabel')}</Label>
                <Select
                  value={actionId || NONE_VALUE}
                  disabled={isReadOnly || savingOutcome || !causeId}
                  onValueChange={(val) => {
                    outcomeDirtyRef.current = true
                    setActionId(val === NONE_VALUE ? '' : val)
                  }}
                >
                  <SelectTrigger
                    id={actionSelectId}
                    className="min-h-11 w-full text-base sm:min-h-9 sm:text-sm"
                  >
                    <SelectValue placeholder={t('wo.exec.outcome.actionPlaceholder')} />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE_VALUE}>{t('wo.exec.outcome.noneOption')}</SelectItem>
                    {actionOptions.map((item) => (
                      <SelectItem key={item.id} value={item.id}>
                        {item.code} — {item.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>

            {/* Post-work asset condition */}
            <div className="space-y-1.5">
              <Label htmlFor={conditionSelectId}>
                {t('wo.exec.outcome.conditionLabel')}
                <FieldRequirement required />
              </Label>
              <Select
                value={conditionId || NONE_VALUE}
                disabled={isReadOnly || savingOutcome}
                onValueChange={(val) => {
                  outcomeDirtyRef.current = true
                  setConditionId(val === NONE_VALUE ? '' : val)
                }}
              >
                <SelectTrigger
                  id={conditionSelectId}
                  className="min-h-11 w-full text-base sm:min-h-9 sm:text-sm"
                >
                  <SelectValue placeholder={t('wo.exec.outcome.conditionPlaceholder')} />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE_VALUE}>{t('wo.exec.outcome.noneOption')}</SelectItem>
                  {conditionOptions.map((cond) => (
                    <SelectItem key={cond.id} value={cond.id}>
                      {cond.code} — {cond.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            {/* Completion notes */}
            <div className="space-y-1.5">
              <Label htmlFor={outcomeNotesId}>
                {t('wo.exec.outcome.notesLabel')}
                <FieldRequirement />
              </Label>
              <Textarea
                id={outcomeNotesId}
                rows={4}
                disabled={isReadOnly || savingOutcome}
                value={completionNotes}
                placeholder={t('wo.exec.outcome.notesPlaceholder')}
                onChange={(e) => {
                  outcomeDirtyRef.current = true
                  setCompletionNotes(e.target.value)
                }}
                className="text-base sm:text-sm"
              />
            </div>

            {!isReadOnly && (
              <Button type="submit" className="min-h-11 w-full" disabled={savingOutcome}>
                <Wrench className="size-4" aria-hidden="true" />
                {savingOutcome ? t('wo.exec.outcome.saving') : t('wo.exec.outcome.save')}
              </Button>
            )}
          </form>
        </TabPanel>
      </Tabs>

      {/* Sticky Bottom Completion Bar (thumb zone) */}
      {detail.status === 'DIKERJAKAN' && (
        <div className="sticky bottom-[calc(4rem+env(safe-area-inset-bottom))] z-20 -mx-1 mt-auto space-y-2 rounded-t-xl border border-border bg-card/95 p-3 shadow-[0_-4px_16px_rgba(17,24,39,0.08)] backdrop-blur-sm md:bottom-0">
          <div id={unmetSummaryId} aria-live="polite" className="flex flex-wrap items-center gap-1.5">
            {tasksIncomplete && (
              <Badge variant="warning">
                {t('wo.exec.complete.unmetChecklist', { remaining: incompleteTaskCount })}
              </Badge>
            )}
            {timerRunning && <Badge variant="danger">{t('wo.exec.complete.unmetTimer')}</Badge>}
            {conditionMissing && (
              <Badge variant="warning">{t('wo.exec.complete.unmetCondition')}</Badge>
            )}
            {!tasksIncomplete && !timerRunning && !conditionMissing && (
              <span className="inline-flex items-center gap-1.5 text-xs font-medium text-[var(--status-success-fg)]">
                <CheckCircle2 className="size-3.5 shrink-0" aria-hidden="true" />
                {t('wo.exec.complete.readyHint')}
              </span>
            )}
          </div>
          <Button
            type="button"
            className="min-h-12 w-full text-base font-semibold"
            disabled={!canCompleteNow || completing}
            aria-describedby={unmetSummaryId}
            onClick={() => void handleCompleteWorkOrder()}
          >
            <CheckCircle2 className="size-5" aria-hidden="true" />
            {completing ? t('wo.exec.complete.completing') : t('wo.exec.complete.cta')}
          </Button>
        </div>
      )}
      {returningTool && (
        <ReturnToolDialog
          open={Boolean(returningTool)}
          onOpenChange={(next) => {
            if (!next) setReturningTool(null)
          }}
          token={token}
          woId={detail.id}
          tool={returningTool}
          conditions={conditions}
          onReturned={handleToolMutationResult}
        />
      )}
    </div>
  )
}
