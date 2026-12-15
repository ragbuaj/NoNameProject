import { useCallback, useEffect, useId, useRef, useState, type FormEvent } from 'react'
import { Plus, Trash2 } from 'lucide-react'

import { categoryApi, type Category } from '@/categories/api'
import { Alert, AlertDescription } from '@/components/ui/alert'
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
import { Textarea } from '@/components/ui/textarea'
import { useToast } from '@/components/ui/toast'
import { useT } from '@/i18n'
import { ApiError } from '@/org/api'
import { BottomSheet } from '@/shell/BottomSheet'
import { useIsMobile } from '@/shell/hooks'
import {
  formatWOPriority,
  formatWOType,
  WORK_ORDER_PRIORITIES,
  WORK_ORDER_TYPES,
  type WorkOrderPriority,
  type WorkOrderType,
} from '@/workorders/api'

import {
  jobTemplateApi,
  jobTemplateErrorMessage,
  jobTemplateFieldMessage,
  parseJobTemplateItemField,
  type JobTemplateDetail,
} from './api'

type TaskRowError = Partial<Record<'title' | 'description', string>>
type PartRowError = Partial<
  Record<'part_name' | 'part_code' | 'planned_qty' | 'unit' | 'unit_cost' | 'notes', string>
>
type ToolRowError = Partial<Record<'tool_name' | 'planned_qty' | 'notes', string>>

const PART_QTY_RE = /^\d+(?:\.\d{1,3})?$/
const PART_COST_RE = /^\d+(?:\.\d{1,2})?$/
const INTEGER_RE = /^\d+$/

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

export interface JobTemplateFormModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  token: string
  /** Existing template when editing; omit when creating. */
  editing?: JobTemplateDetail | null
  onSaved: (template: JobTemplateDetail) => void
  onConflictReloaded?: (fresh: JobTemplateDetail) => void
}

const NO_CATEGORY = '__none__'

export function JobTemplateFormModal(props: JobTemplateFormModalProps) {
  if (!props.open) return null
  const modalKey = props.editing?.id ?? 'create'
  return <JobTemplateFormModalContent key={modalKey} {...props} />
}

function JobTemplateFormModalContent({
  open,
  onOpenChange,
  token,
  editing,
  onSaved,
  onConflictReloaded,
}: JobTemplateFormModalProps) {
  const { locale, t } = useT()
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
  const codeId = useId()
  const codeErrId = useId()
  const nameId = useId()
  const nameErrId = useId()
  const categoryId = useId()
  const categoryErrId = useId()
  const woTypeId = useId()
  const priorityId = useId()
  const durationId = useId()
  const durationErrId = useId()
  const descId = useId()
  const descErrId = useId()

  const [currentEditing, setCurrentEditing] = useState<JobTemplateDetail | null>(
    () => editing ?? null,
  )
  const isEdit = Boolean(currentEditing)

  const [categories, setCategories] = useState<Category[]>([])

  const [code, setCode] = useState(() => editing?.code ?? '')
  const [name, setName] = useState(() => editing?.name ?? '')
  const [selectedCategoryId, setSelectedCategoryId] = useState<string>(
    () => editing?.category_id ?? '',
  )
  const [woType, setWoType] = useState<WorkOrderType>(() => editing?.wo_type ?? 'MAINTENANCE')
  const [defaultPriority, setDefaultPriority] = useState<WorkOrderPriority>(
    () => editing?.default_priority ?? 'MEDIUM',
  )
  const [durationMinutes, setDurationMinutes] = useState<string>(() =>
    editing?.estimated_duration_minutes != null && editing.estimated_duration_minutes > 0
      ? String(editing.estimated_duration_minutes)
      : '',
  )
  const [description, setDescription] = useState(() => editing?.description ?? '')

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

  const [codeError, setCodeError] = useState<string | null>(null)
  const [nameError, setNameError] = useState<string | null>(null)
  const [categoryError, setCategoryError] = useState<string | null>(null)
  const [durationError, setDurationError] = useState<string | null>(null)
  const [descriptionError, setDescriptionError] = useState<string | null>(null)
  const [tasksError, setTasksError] = useState<string | null>(null)
  const [partsError, setPartsError] = useState<string | null>(null)
  const [toolsError, setToolsError] = useState<string | null>(null)
  const [taskRowErrors, setTaskRowErrors] = useState<Record<string, TaskRowError>>({})
  const [partRowErrors, setPartRowErrors] = useState<Record<string, PartRowError>>({})
  const [toolRowErrors, setToolRowErrors] = useState<Record<string, ToolRowError>>({})
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const [validationTick, setValidationTick] = useState(0)

  useEffect(() => {
    if (validationTick === 0) return
    const firstInvalid = formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')
    firstInvalid?.focus()
  }, [validationTick])

  useEffect(() => {
    if (!open) return
    const ctrl = new AbortController()
    categoryApi
      .list(getToken(), ctrl.signal)
      .then((items) => {
        if (!ctrl.signal.aborted) setCategories(items)
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setCategories([])
      })
    return () => ctrl.abort()
  }, [open, getToken])

  const activeCategories = categories.filter((c) => c.is_active)

  const handleClose = useCallback(() => {
    if (submitting) return
    onOpenChange(false)
  }, [submitting, onOpenChange])

  const hydrateFromDetail = useCallback((fresh: JobTemplateDetail) => {
    setCurrentEditing(fresh)
    setCode(fresh.code)
    setName(fresh.name)
    setSelectedCategoryId(fresh.category_id ?? '')
    setWoType(fresh.wo_type)
    setDefaultPriority(fresh.default_priority)
    setDurationMinutes(
      fresh.estimated_duration_minutes != null && fresh.estimated_duration_minutes > 0
        ? String(fresh.estimated_duration_minutes)
        : '',
    )
    setDescription(fresh.description ?? '')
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
    setCodeError(null)
    setNameError(null)
    setCategoryError(null)
    setDurationError(null)
    setDescriptionError(null)
    setTasksError(null)
    setPartsError(null)
    setToolsError(null)
    setTaskRowErrors({})
    setPartRowErrors({})
    setToolRowErrors({})
  }, [])

  const clearTaskRowFieldError = useCallback((rowKey: string, field: keyof TaskRowError) => {
    setTaskRowErrors((prev) => {
      if (!prev[rowKey]?.[field]) return prev
      const nextRow = { ...prev[rowKey] }
      delete nextRow[field]
      if (Object.keys(nextRow).length === 0) {
        const next = { ...prev }
        delete next[rowKey]
        return next
      }
      return { ...prev, [rowKey]: nextRow }
    })
  }, [])

  const clearPartRowFieldError = useCallback((rowKey: string, field: keyof PartRowError) => {
    setPartRowErrors((prev) => {
      if (!prev[rowKey]?.[field]) return prev
      const nextRow = { ...prev[rowKey] }
      delete nextRow[field]
      if (Object.keys(nextRow).length === 0) {
        const next = { ...prev }
        delete next[rowKey]
        return next
      }
      return { ...prev, [rowKey]: nextRow }
    })
  }, [])

  const clearToolRowFieldError = useCallback((rowKey: string, field: keyof ToolRowError) => {
    setToolRowErrors((prev) => {
      if (!prev[rowKey]?.[field]) return prev
      const nextRow = { ...prev[rowKey] }
      delete nextRow[field]
      if (Object.keys(nextRow).length === 0) {
        const next = { ...prev }
        delete next[rowKey]
        return next
      }
      return { ...prev, [rowKey]: nextRow }
    })
  }, [])

  const handleSubmit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (submitting) return

    let valid = true
    const trimmedCode = code.trim()
    if (!trimmedCode) {
      setCodeError(t('jt.form.codeRequired'))
      valid = false
    } else if (trimmedCode.length > 64) {
      setCodeError(t('jt.form.codeTooLong'))
      valid = false
    } else {
      setCodeError(null)
    }

    const trimmedName = name.trim()
    if (!trimmedName) {
      setNameError(t('jt.form.nameRequired'))
      valid = false
    } else if (trimmedName.length > 200) {
      setNameError(t('jt.form.nameTooLong'))
      valid = false
    } else {
      setNameError(null)
    }

    let parsedDuration: number | null = null
    if (durationMinutes.trim() !== '') {
      const n = Number(durationMinutes.trim())
      if (!Number.isInteger(n) || n < 1 || n > 525600) {
        setDurationError(t('jt.form.durationInvalid'))
        valid = false
      } else {
        parsedDuration = n
        setDurationError(null)
      }
    } else {
      setDurationError(null)
    }

    const nextPartRowErrors: Record<string, PartRowError> = {}
    for (const item of parts) {
      if (item.part_name.trim() === '') continue
      const qtyStr = item.planned_qty.trim() || '1'
      if (!PART_QTY_RE.test(qtyStr) || !(Number(qtyStr) > 0)) {
        nextPartRowErrors[item.key] = {
          ...nextPartRowErrors[item.key],
          planned_qty: t('jt.form.partQtyInvalid'),
        }
        valid = false
      }
      const costStr = item.unit_cost.trim() || '0'
      if (!PART_COST_RE.test(costStr) || !Number.isFinite(Number(costStr)) || Number(costStr) < 0) {
        nextPartRowErrors[item.key] = {
          ...nextPartRowErrors[item.key],
          unit_cost: t('jt.form.partCostInvalid'),
        }
        valid = false
      }
    }

    const nextToolRowErrors: Record<string, ToolRowError> = {}
    for (const item of tools) {
      if (item.tool_name.trim() === '') continue
      const qtyStr = item.planned_qty.trim() || '1'
      const qtyNum = Number(qtyStr)
      if (!INTEGER_RE.test(qtyStr) || !Number.isInteger(qtyNum) || qtyNum < 1 || qtyNum > 10000) {
        nextToolRowErrors[item.key] = {
          ...nextToolRowErrors[item.key],
          planned_qty: t('jt.form.toolQtyInvalid'),
        }
        valid = false
      }
    }

    setTaskRowErrors({})
    setPartRowErrors(nextPartRowErrors)
    setToolRowErrors(nextToolRowErrors)

    if (!valid) {
      setValidationTick((n) => n + 1)
      return
    }

    setCategoryError(null)
    setDescriptionError(null)
    setTasksError(null)
    setPartsError(null)
    setToolsError(null)
    setSubmitError(null)

    const submittedTasks = tasks.filter((item) => item.title.trim() !== '')
    const submittedTaskKeys = submittedTasks.map((item) => item.key)
    const cleanTasks = submittedTasks.map((item, idx) => ({
      seq: idx + 1,
      title: item.title.trim(),
      description: item.description.trim(),
    }))

    const submittedParts = parts.filter((item) => item.part_name.trim() !== '')
    const submittedPartKeys = submittedParts.map((item) => item.key)
    const cleanParts = submittedParts.map((item) => ({
      part_name: item.part_name.trim(),
      part_code: item.part_code.trim(),
      planned_qty: item.planned_qty.trim() || '1',
      unit: item.unit.trim() || 'pcs',
      unit_cost: item.unit_cost.trim() || '0',
      notes: item.notes.trim(),
    }))

    const submittedTools = tools.filter((item) => item.tool_name.trim() !== '')
    const submittedToolKeys = submittedTools.map((item) => item.key)
    const cleanTools = submittedTools.map((item) => ({
      tool_name: item.tool_name.trim(),
      planned_qty: Number(item.planned_qty.trim() || '1'),
      notes: item.notes.trim(),
    }))

    const payload = {
      code: trimmedCode,
      name: trimmedName,
      description: description.trim(),
      category_id: selectedCategoryId || null,
      wo_type: woType,
      default_priority: defaultPriority,
      estimated_duration_minutes: parsedDuration,
      tasks: cleanTasks,
      parts: cleanParts,
      tools: cleanTools,
    }

    submitAbortRef.current?.abort()
    const ctrl = new AbortController()
    submitAbortRef.current = ctrl

    setSubmitting(true)
    try {
      if (currentEditing) {
        const updated = await jobTemplateApi.update(
          getToken(),
          currentEditing.id,
          {
            version: currentEditing.version,
            ...payload,
          },
          ctrl.signal,
        )
        if (ctrl.signal.aborted) return
        toast({
          title: t('jt.toast.updateSuccessTitle'),
          description: t('jt.toast.updateSuccessDesc', { code: updated.code }),
          variant: 'success',
        })
        onSaved(updated)
        onOpenChange(false)
      } else {
        const created = await jobTemplateApi.create(getToken(), payload, ctrl.signal)
        if (ctrl.signal.aborted) return
        toast({
          title: t('jt.toast.createSuccessTitle'),
          description: t('jt.toast.createSuccessDesc', { code: created.code }),
          variant: 'success',
        })
        onSaved(created)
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
          const fresh = await jobTemplateApi.get(getToken(), currentEditing.id, ctrl.signal)
          if (ctrl.signal.aborted) return
          hydrateFromDetail(fresh)
          onConflictReloaded?.(fresh)
          const reloadMsg = t('jt.form.conflictReloaded')
          setSubmitError(reloadMsg)
          toast({
            title: t('jt.form.conflictTitle'),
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
          const failMsg = t('jt.form.conflictReloadFailed')
          setSubmitError(failMsg)
          toast({
            title: t('jt.form.conflictTitle'),
            description: failMsg,
            variant: 'danger',
          })
        }
        return
      }

      const activeLocale = localeRef.current
      const msg = jobTemplateErrorMessage(err, activeLocale)

      if (err instanceof ApiError) {
        if (err.code === 'duplicate_code') {
          setCodeError(jobTemplateFieldMessage('code', 'duplicate_code', activeLocale) ?? msg)
          setValidationTick((n) => n + 1)
        } else if (err.code === 'category_not_found' || err.code === 'category_inactive') {
          setCategoryError(jobTemplateFieldMessage('category_id', err.code, activeLocale) ?? msg)
          setValidationTick((n) => n + 1)
        } else if (
          (err.status === 422 || err.status === 400) &&
          err.code === 'validation_failed'
        ) {
          if (err.fields.code) {
            setCodeError(jobTemplateFieldMessage('code', err.fields.code, activeLocale) ?? msg)
          }
          if (err.fields.name) {
            setNameError(jobTemplateFieldMessage('name', err.fields.name, activeLocale) ?? msg)
          }
          if (err.fields.category_id) {
            setCategoryError(
              jobTemplateFieldMessage('category_id', err.fields.category_id, activeLocale) ?? msg,
            )
          }
          if (err.fields.estimated_duration_minutes) {
            setDurationError(
              jobTemplateFieldMessage(
                'estimated_duration_minutes',
                err.fields.estimated_duration_minutes,
                activeLocale,
              ) ?? msg,
            )
          }
          if (err.fields.description) {
            setDescriptionError(
              jobTemplateFieldMessage('description', err.fields.description, activeLocale) ?? msg,
            )
          }
          const serverTaskRowErrors: Record<string, TaskRowError> = {}
          const serverPartRowErrors: Record<string, PartRowError> = {}
          const serverToolRowErrors: Record<string, ToolRowError> = {}

          for (const [field, fieldCode] of Object.entries(err.fields)) {
            const parsedItem = parseJobTemplateItemField(field)
            if (!parsedItem) continue
            const fieldMsg = jobTemplateFieldMessage(field, fieldCode, activeLocale) ?? msg

            if (parsedItem.section === 'tasks') {
              const rowKey =
                parsedItem.index !== null ? submittedTaskKeys[parsedItem.index] : undefined
              if (rowKey) {
                const sub: keyof TaskRowError =
                  parsedItem.subField === 'description' ? 'description' : 'title'
                serverTaskRowErrors[rowKey] = { ...serverTaskRowErrors[rowKey], [sub]: fieldMsg }
              } else {
                setTasksError(fieldMsg)
              }
            } else if (parsedItem.section === 'parts') {
              const rowKey =
                parsedItem.index !== null ? submittedPartKeys[parsedItem.index] : undefined
              if (rowKey) {
                const sub: keyof PartRowError =
                  parsedItem.subField === 'part_code' ||
                  parsedItem.subField === 'planned_qty' ||
                  parsedItem.subField === 'unit' ||
                  parsedItem.subField === 'unit_cost' ||
                  parsedItem.subField === 'notes'
                    ? parsedItem.subField
                    : 'part_name'
                serverPartRowErrors[rowKey] = { ...serverPartRowErrors[rowKey], [sub]: fieldMsg }
              } else {
                setPartsError(fieldMsg)
              }
            } else if (parsedItem.section === 'tools') {
              const rowKey =
                parsedItem.index !== null ? submittedToolKeys[parsedItem.index] : undefined
              if (rowKey) {
                const sub: keyof ToolRowError =
                  parsedItem.subField === 'planned_qty' || parsedItem.subField === 'notes'
                    ? parsedItem.subField
                    : 'tool_name'
                serverToolRowErrors[rowKey] = { ...serverToolRowErrors[rowKey], [sub]: fieldMsg }
              } else {
                setToolsError(fieldMsg)
              }
            }
          }

          if (Object.keys(serverTaskRowErrors).length > 0) setTaskRowErrors(serverTaskRowErrors)
          if (Object.keys(serverPartRowErrors).length > 0) setPartRowErrors(serverPartRowErrors)
          if (Object.keys(serverToolRowErrors).length > 0) setToolRowErrors(serverToolRowErrors)
          setValidationTick((n) => n + 1)
        }
      }

      setSubmitError(msg)
      toast({
        title: currentEditing ? t('jt.toast.updateFailTitle') : t('jt.toast.createFailTitle'),
        description: msg,
        variant: 'danger',
      })
    } finally {
      if (!ctrl.signal.aborted) setSubmitting(false)
    }
  }

  const formBody = (
    <form id={formId} ref={formRef} noValidate onSubmit={handleSubmit} className="space-y-4">
      {submitError && (
        <Alert variant="destructive">
          <AlertDescription>{submitError}</AlertDescription>
        </Alert>
      )}

      {/* Code & Name */}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label htmlFor={codeId}>
            {t('jt.form.codeLabel')}
            <FieldRequirement required />
          </Label>
          <Input
            id={codeId}
            maxLength={64}
            className="min-h-11 font-mono text-base sm:min-h-9 sm:text-sm"
            placeholder={t('jt.form.codePlaceholder')}
            value={code}
            disabled={submitting}
            aria-required="true"
            aria-invalid={codeError ? 'true' : undefined}
            aria-describedby={codeError ? codeErrId : undefined}
            onChange={(e) => {
              setCode(e.target.value)
              if (codeError) setCodeError(null)
            }}
          />
          {codeError && (
            <p id={codeErrId} role="alert" className="text-sm text-destructive">
              {codeError}
            </p>
          )}
        </div>

        <div className="space-y-1.5">
          <Label htmlFor={nameId}>
            {t('jt.form.nameLabel')}
            <FieldRequirement required />
          </Label>
          <Input
            id={nameId}
            maxLength={200}
            className="min-h-11 text-base sm:min-h-9 sm:text-sm"
            placeholder={t('jt.form.namePlaceholder')}
            value={name}
            disabled={submitting}
            aria-required="true"
            aria-invalid={nameError ? 'true' : undefined}
            aria-describedby={nameError ? nameErrId : undefined}
            onChange={(e) => {
              setName(e.target.value)
              if (nameError) setNameError(null)
            }}
          />
          {nameError && (
            <p id={nameErrId} role="alert" className="text-sm text-destructive">
              {nameError}
            </p>
          )}
        </div>
      </div>

      {/* Category & Duration */}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label htmlFor={categoryId}>
            {t('jt.form.categoryLabel')}
            <FieldRequirement />
          </Label>
          <Select
            value={selectedCategoryId || NO_CATEGORY}
            onValueChange={(v) => {
              setSelectedCategoryId(v === NO_CATEGORY ? '' : v)
              if (categoryError) setCategoryError(null)
            }}
            disabled={submitting}
          >
            <SelectTrigger
              id={categoryId}
              aria-invalid={categoryError ? 'true' : undefined}
              aria-describedby={categoryError ? categoryErrId : undefined}
              className="min-h-11 w-full text-base sm:min-h-9 sm:text-sm"
            >
              <SelectValue placeholder={t('jt.form.categoryNone')} />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={NO_CATEGORY}>{t('jt.form.categoryNone')}</SelectItem>
              {selectedCategoryId &&
                !activeCategories.some((c) => c.id === selectedCategoryId) && (
                  <SelectItem value={selectedCategoryId}>
                    {t('jt.form.inactiveFallback', {
                      name: currentEditing?.category_name || selectedCategoryId,
                    })}
                  </SelectItem>
                )}
              {activeCategories.map((c) => (
                <SelectItem key={c.id} value={c.id}>
                  {c.name} ({c.code})
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {categoryError && (
            <p id={categoryErrId} role="alert" className="text-sm text-destructive">
              {categoryError}
            </p>
          )}
        </div>

        <div className="space-y-1.5">
          <Label htmlFor={durationId}>
            {t('jt.form.durationLabel')}
            <FieldRequirement />
          </Label>
          <Input
            id={durationId}
            type="number"
            min={1}
            max={525600}
            step={1}
            inputMode="numeric"
            className="min-h-11 text-base sm:min-h-9 sm:text-sm"
            placeholder={t('jt.form.durationPlaceholder')}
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
      </div>

      {/* WO Type & Default Priority */}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label htmlFor={woTypeId}>
            {t('jt.form.woTypeLabel')}
            <FieldRequirement />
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
            {t('jt.form.priorityLabel')}
            <FieldRequirement />
          </Label>
          <Select
            value={defaultPriority}
            onValueChange={(v) => setDefaultPriority(v as WorkOrderPriority)}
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

      {/* Description */}
      <div className="space-y-1.5">
        <Label htmlFor={descId}>
          {t('jt.form.descriptionLabel')}
          <FieldRequirement />
        </Label>
        <Textarea
          id={descId}
          rows={3}
          className="text-base sm:text-sm"
          placeholder={t('jt.form.descriptionPlaceholder')}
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

      {/* Tasks */}
      <div className="space-y-2 rounded-lg border border-border p-3">
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-foreground">{t('jt.form.tasksTitle')}</h3>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="min-h-11 sm:min-h-8"
            disabled={submitting}
            onClick={() =>
              setTasks((prev) => [...prev, { key: nextKey('task'), title: '', description: '' }])
            }
          >
            <Plus className="size-3.5" aria-hidden="true" />
            {t('jt.form.addTask')}
          </Button>
        </div>
        {tasksError && (
          <p role="alert" className="text-sm text-destructive">
            {tasksError}
          </p>
        )}
        {tasks.length > 0 && (
          <div className="space-y-2">
            {tasks.map((item, idx) => {
              const rowErr = taskRowErrors[item.key]
              const titleErrId = `${formId}-${item.key}-title-err`
              const taskDescErrId = `${formId}-${item.key}-description-err`
              return (
                <div
                  key={item.key}
                  className="flex items-start gap-2 rounded-md border border-border bg-muted/20 p-2"
                >
                  <span className="mt-2 font-mono text-xs text-muted-foreground tabular-nums">
                    {idx + 1}.
                  </span>
                  <div className="min-w-0 flex-1 space-y-1.5">
                    <div className="space-y-1">
                      <Input
                        aria-label={`${t('jt.form.taskTitlePlaceholder')} ${idx + 1}`}
                        placeholder={t('jt.form.taskTitlePlaceholder')}
                        value={item.title}
                        disabled={submitting}
                        aria-invalid={rowErr?.title ? 'true' : undefined}
                        aria-describedby={rowErr?.title ? titleErrId : undefined}
                        className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                        onChange={(e) => {
                          setTasks((prev) =>
                            prev.map((row) =>
                              row.key === item.key ? { ...row, title: e.target.value } : row,
                            ),
                          )
                          clearTaskRowFieldError(item.key, 'title')
                          if (tasksError) setTasksError(null)
                        }}
                      />
                      {rowErr?.title && (
                        <p id={titleErrId} role="alert" className="text-xs text-destructive">
                          {rowErr.title}
                        </p>
                      )}
                    </div>
                    <div className="space-y-1">
                      <Input
                        aria-label={`${t('jt.form.taskDescPlaceholder')} ${idx + 1}`}
                        placeholder={t('jt.form.taskDescPlaceholder')}
                        value={item.description}
                        disabled={submitting}
                        aria-invalid={rowErr?.description ? 'true' : undefined}
                        aria-describedby={rowErr?.description ? taskDescErrId : undefined}
                        className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                        onChange={(e) => {
                          setTasks((prev) =>
                            prev.map((row) =>
                              row.key === item.key ? { ...row, description: e.target.value } : row,
                            ),
                          )
                          clearTaskRowFieldError(item.key, 'description')
                        }}
                      />
                      {rowErr?.description && (
                        <p id={taskDescErrId} role="alert" className="text-xs text-destructive">
                          {rowErr.description}
                        </p>
                      )}
                    </div>
                  </div>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    className="min-h-11 min-w-11 shrink-0 sm:min-h-8 sm:min-w-8"
                    aria-label={`${t('jt.form.removeRow')} ${idx + 1}`}
                    disabled={submitting}
                    onClick={() => {
                      setTasks((prev) => prev.filter((row) => row.key !== item.key))
                      setTaskRowErrors((prev) => {
                        if (!prev[item.key]) return prev
                        const next = { ...prev }
                        delete next[item.key]
                        return next
                      })
                    }}
                  >
                    <Trash2 className="size-4 text-muted-foreground" aria-hidden="true" />
                  </Button>
                </div>
              )
            })}
          </div>
        )}
      </div>

      {/* Parts */}
      <div className="space-y-2 rounded-lg border border-border p-3">
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-foreground">{t('jt.form.partsTitle')}</h3>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="min-h-11 sm:min-h-8"
            disabled={submitting}
            onClick={() =>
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
            }
          >
            <Plus className="size-3.5" aria-hidden="true" />
            {t('jt.form.addPart')}
          </Button>
        </div>
        {partsError && (
          <p role="alert" className="text-sm text-destructive">
            {partsError}
          </p>
        )}
        {parts.length > 0 && (
          <div className="space-y-2">
            {parts.map((item, idx) => {
              const rowErr = partRowErrors[item.key]
              const partNameErrId = `${formId}-${item.key}-part_name-err`
              const partCodeErrId = `${formId}-${item.key}-part_code-err`
              const partQtyErrId = `${formId}-${item.key}-planned_qty-err`
              const partUnitErrId = `${formId}-${item.key}-unit-err`
              const partCostErrId = `${formId}-${item.key}-unit_cost-err`
              const partNotesErrId = `${formId}-${item.key}-notes-err`
              return (
                <div
                  key={item.key}
                  className="space-y-2 rounded-md border border-border bg-muted/20 p-2.5"
                >
                  <div className="flex items-start gap-2">
                    <div className="grid min-w-0 flex-1 grid-cols-1 gap-2 sm:grid-cols-2">
                      <div className="space-y-1">
                        <Input
                          aria-label={`${t('jt.form.partNamePlaceholder')} ${idx + 1}`}
                          placeholder={t('jt.form.partNamePlaceholder')}
                          value={item.part_name}
                          disabled={submitting}
                          aria-invalid={rowErr?.part_name ? 'true' : undefined}
                          aria-describedby={rowErr?.part_name ? partNameErrId : undefined}
                          className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                          onChange={(e) => {
                            setParts((prev) =>
                              prev.map((row) =>
                                row.key === item.key ? { ...row, part_name: e.target.value } : row,
                              ),
                            )
                            clearPartRowFieldError(item.key, 'part_name')
                            if (partsError) setPartsError(null)
                          }}
                        />
                        {rowErr?.part_name && (
                          <p id={partNameErrId} role="alert" className="text-xs text-destructive">
                            {rowErr.part_name}
                          </p>
                        )}
                      </div>
                      <div className="space-y-1">
                        <Input
                          aria-label={`${t('jt.form.partCodePlaceholder')} ${idx + 1}`}
                          placeholder={t('jt.form.partCodePlaceholder')}
                          value={item.part_code}
                          disabled={submitting}
                          aria-invalid={rowErr?.part_code ? 'true' : undefined}
                          aria-describedby={rowErr?.part_code ? partCodeErrId : undefined}
                          className="min-h-11 font-mono text-base sm:min-h-8 sm:text-sm"
                          onChange={(e) => {
                            setParts((prev) =>
                              prev.map((row) =>
                                row.key === item.key ? { ...row, part_code: e.target.value } : row,
                              ),
                            )
                            clearPartRowFieldError(item.key, 'part_code')
                          }}
                        />
                        {rowErr?.part_code && (
                          <p id={partCodeErrId} role="alert" className="text-xs text-destructive">
                            {rowErr.part_code}
                          </p>
                        )}
                      </div>
                    </div>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      className="min-h-11 min-w-11 shrink-0 sm:min-h-8 sm:min-w-8"
                      aria-label={`${t('jt.form.removeRow')} ${idx + 1}`}
                      disabled={submitting}
                      onClick={() => {
                        setParts((prev) => prev.filter((row) => row.key !== item.key))
                        setPartRowErrors((prev) => {
                          if (!prev[item.key]) return prev
                          const next = { ...prev }
                          delete next[item.key]
                          return next
                        })
                      }}
                    >
                      <Trash2 className="size-4 text-muted-foreground" aria-hidden="true" />
                    </Button>
                  </div>
                  <div className="grid grid-cols-3 gap-2">
                    <div className="space-y-1">
                      <Input
                        type="number"
                        min={0}
                        step="any"
                        aria-label={`${t('jt.form.partQtyPlaceholder')} ${idx + 1}`}
                        placeholder={t('jt.form.partQtyPlaceholder')}
                        value={item.planned_qty}
                        disabled={submitting}
                        aria-invalid={rowErr?.planned_qty ? 'true' : undefined}
                        aria-describedby={rowErr?.planned_qty ? partQtyErrId : undefined}
                        className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                        onChange={(e) => {
                          setParts((prev) =>
                            prev.map((row) =>
                              row.key === item.key ? { ...row, planned_qty: e.target.value } : row,
                            ),
                          )
                          clearPartRowFieldError(item.key, 'planned_qty')
                          if (partsError) setPartsError(null)
                        }}
                      />
                      {rowErr?.planned_qty && (
                        <p id={partQtyErrId} role="alert" className="text-xs text-destructive">
                          {rowErr.planned_qty}
                        </p>
                      )}
                    </div>
                    <div className="space-y-1">
                      <Input
                        aria-label={`${t('jt.form.partUnitPlaceholder')} ${idx + 1}`}
                        placeholder={t('jt.form.partUnitPlaceholder')}
                        value={item.unit}
                        disabled={submitting}
                        aria-invalid={rowErr?.unit ? 'true' : undefined}
                        aria-describedby={rowErr?.unit ? partUnitErrId : undefined}
                        className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                        onChange={(e) => {
                          setParts((prev) =>
                            prev.map((row) =>
                              row.key === item.key ? { ...row, unit: e.target.value } : row,
                            ),
                          )
                          clearPartRowFieldError(item.key, 'unit')
                        }}
                      />
                      {rowErr?.unit && (
                        <p id={partUnitErrId} role="alert" className="text-xs text-destructive">
                          {rowErr.unit}
                        </p>
                      )}
                    </div>
                    <div className="space-y-1">
                      <Input
                        type="number"
                        min={0}
                        step="any"
                        aria-label={`${t('jt.form.partCostPlaceholder')} ${idx + 1}`}
                        placeholder={t('jt.form.partCostPlaceholder')}
                        value={item.unit_cost}
                        disabled={submitting}
                        aria-invalid={rowErr?.unit_cost ? 'true' : undefined}
                        aria-describedby={rowErr?.unit_cost ? partCostErrId : undefined}
                        className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                        onChange={(e) => {
                          setParts((prev) =>
                            prev.map((row) =>
                              row.key === item.key ? { ...row, unit_cost: e.target.value } : row,
                            ),
                          )
                          clearPartRowFieldError(item.key, 'unit_cost')
                          if (partsError) setPartsError(null)
                        }}
                      />
                      {rowErr?.unit_cost && (
                        <p id={partCostErrId} role="alert" className="text-xs text-destructive">
                          {rowErr.unit_cost}
                        </p>
                      )}
                    </div>
                  </div>
                  <div className="space-y-1">
                    <Input
                      aria-label={`${t('jt.form.partNotesPlaceholder')} ${idx + 1}`}
                      placeholder={t('jt.form.partNotesPlaceholder')}
                      value={item.notes}
                      disabled={submitting}
                      aria-invalid={rowErr?.notes ? 'true' : undefined}
                      aria-describedby={rowErr?.notes ? partNotesErrId : undefined}
                      className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                      onChange={(e) => {
                        setParts((prev) =>
                          prev.map((row) =>
                            row.key === item.key ? { ...row, notes: e.target.value } : row,
                          ),
                        )
                        clearPartRowFieldError(item.key, 'notes')
                      }}
                    />
                    {rowErr?.notes && (
                      <p id={partNotesErrId} role="alert" className="text-xs text-destructive">
                        {rowErr.notes}
                      </p>
                    )}
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </div>

      {/* Tools */}
      <div className="space-y-2 rounded-lg border border-border p-3">
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-foreground">{t('jt.form.toolsTitle')}</h3>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="min-h-11 sm:min-h-8"
            disabled={submitting}
            onClick={() =>
              setTools((prev) => [
                ...prev,
                { key: nextKey('tool'), tool_name: '', planned_qty: '1', notes: '' },
              ])
            }
          >
            <Plus className="size-3.5" aria-hidden="true" />
            {t('jt.form.addTool')}
          </Button>
        </div>
        {toolsError && (
          <p role="alert" className="text-sm text-destructive">
            {toolsError}
          </p>
        )}
        {tools.length > 0 && (
          <div className="space-y-2">
            {tools.map((item, idx) => {
              const rowErr = toolRowErrors[item.key]
              const toolNameErrId = `${formId}-${item.key}-tool_name-err`
              const toolQtyErrId = `${formId}-${item.key}-planned_qty-err`
              const toolNotesErrId = `${formId}-${item.key}-notes-err`
              return (
                <div
                  key={item.key}
                  className="space-y-2 rounded-md border border-border bg-muted/20 p-2.5"
                >
                  <div className="flex items-start gap-2">
                    <div className="grid min-w-0 flex-1 grid-cols-1 gap-2 sm:grid-cols-[1fr_6rem]">
                      <div className="space-y-1">
                        <Input
                          aria-label={`${t('jt.form.toolNamePlaceholder')} ${idx + 1}`}
                          placeholder={t('jt.form.toolNamePlaceholder')}
                          value={item.tool_name}
                          disabled={submitting}
                          aria-invalid={rowErr?.tool_name ? 'true' : undefined}
                          aria-describedby={rowErr?.tool_name ? toolNameErrId : undefined}
                          className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                          onChange={(e) => {
                            setTools((prev) =>
                              prev.map((row) =>
                                row.key === item.key ? { ...row, tool_name: e.target.value } : row,
                              ),
                            )
                            clearToolRowFieldError(item.key, 'tool_name')
                            if (toolsError) setToolsError(null)
                          }}
                        />
                        {rowErr?.tool_name && (
                          <p id={toolNameErrId} role="alert" className="text-xs text-destructive">
                            {rowErr.tool_name}
                          </p>
                        )}
                      </div>
                      <div className="space-y-1">
                        <Input
                          type="number"
                          min={1}
                          max={10000}
                          step={1}
                          inputMode="numeric"
                          aria-label={`${t('jt.form.toolQtyPlaceholder')} ${idx + 1}`}
                          placeholder={t('jt.form.toolQtyPlaceholder')}
                          value={item.planned_qty}
                          disabled={submitting}
                          aria-invalid={rowErr?.planned_qty ? 'true' : undefined}
                          aria-describedby={rowErr?.planned_qty ? toolQtyErrId : undefined}
                          className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                          onChange={(e) => {
                            setTools((prev) =>
                              prev.map((row) =>
                                row.key === item.key ? { ...row, planned_qty: e.target.value } : row,
                              ),
                            )
                            clearToolRowFieldError(item.key, 'planned_qty')
                            if (toolsError) setToolsError(null)
                          }}
                        />
                        {rowErr?.planned_qty && (
                          <p id={toolQtyErrId} role="alert" className="text-xs text-destructive">
                            {rowErr.planned_qty}
                          </p>
                        )}
                      </div>
                    </div>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      className="min-h-11 min-w-11 shrink-0 sm:min-h-8 sm:min-w-8"
                      aria-label={`${t('jt.form.removeRow')} ${idx + 1}`}
                      disabled={submitting}
                      onClick={() => {
                        setTools((prev) => prev.filter((row) => row.key !== item.key))
                        setToolRowErrors((prev) => {
                          if (!prev[item.key]) return prev
                          const next = { ...prev }
                          delete next[item.key]
                          return next
                        })
                      }}
                    >
                      <Trash2 className="size-4 text-muted-foreground" aria-hidden="true" />
                    </Button>
                  </div>
                  <div className="space-y-1">
                    <Input
                      aria-label={`${t('jt.form.toolNotesPlaceholder')} ${idx + 1}`}
                      placeholder={t('jt.form.toolNotesPlaceholder')}
                      value={item.notes}
                      disabled={submitting}
                      aria-invalid={rowErr?.notes ? 'true' : undefined}
                      aria-describedby={rowErr?.notes ? toolNotesErrId : undefined}
                      className="min-h-11 text-base sm:min-h-8 sm:text-sm"
                      onChange={(e) => {
                        setTools((prev) =>
                          prev.map((row) =>
                            row.key === item.key ? { ...row, notes: e.target.value } : row,
                          ),
                        )
                        clearToolRowFieldError(item.key, 'notes')
                      }}
                    />
                    {rowErr?.notes && (
                      <p id={toolNotesErrId} role="alert" className="text-xs text-destructive">
                        {rowErr.notes}
                      </p>
                    )}
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </div>

      {/* Desktop footer */}
      {!isMobile && (
        <DialogFooter className="pt-2">
          <Button type="button" variant="outline" disabled={submitting} onClick={handleClose}>
            {t('common.cancel')}
          </Button>
          <Button type="submit" disabled={submitting}>
            {submitting
              ? t('jt.form.saving')
              : isEdit
                ? t('jt.form.saveEdit')
                : t('jt.form.saveCreate')}
          </Button>
        </DialogFooter>
      )}

      {/* Mobile sticky bottom CTA */}
      {isMobile && (
        <div className="sticky -bottom-3 z-10 -mx-3 -mb-3 flex gap-2 border-t border-border bg-card px-3 py-3">
          <Button
            type="button"
            variant="outline"
            className="min-h-11 flex-1"
            disabled={submitting}
            onClick={handleClose}
          >
            {t('common.cancel')}
          </Button>
          <Button type="submit" form={formId} className="min-h-11 flex-1" disabled={submitting}>
            {submitting
              ? t('jt.form.saving')
              : isEdit
                ? t('jt.form.saveEdit')
                : t('jt.form.saveCreate')}
          </Button>
        </div>
      )}
    </form>
  )

  const modalTitle = isEdit ? t('jt.form.editTitle') : t('jt.form.createTitle')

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
        className="max-h-[90dvh] overflow-y-auto sm:max-w-3xl"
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
            {isEdit ? t('jt.form.editDesc') : t('jt.form.createDesc')}
          </DialogDescription>
        </DialogHeader>
        {formBody}
      </DialogContent>
    </Dialog>
  )
}
