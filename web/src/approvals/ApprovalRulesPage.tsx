import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  AlertCircle,
  ArrowDown,
  ArrowUp,
  Pencil,
  Plus,
  RefreshCw,
  ShieldCheck,
  Trash2,
} from 'lucide-react'

import { accessApi, type Role, type User } from '@/access/api'
import { categoryApi, type Category } from '@/categories/api'
import { DataTable, type Column } from '@/components/DataTable'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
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
import { Switch } from '@/components/ui/switch'
import { useToast } from '@/components/ui/toast'
import { useT, type Locale } from '@/i18n'
import { ApiError, orgApi, type Site } from '@/org/api'
import { useIsMobile } from '@/shell/hooks'

import {
  APPROVAL_PRIORITIES,
  DOCUMENT_TYPES,
  ESCALATION_TYPES,
  SITE_MODES,
  approvalApi,
  approvalErrorMessage,
  formatDocumentType,
  formatEscalationType,
  formatPriority,
  formatSiteMode,
  type ApprovalPriority,
  type ApprovalRule,
  type ApprovalRuleInput,
  type ApprovalRuleStep,
  type ApproverType,
  type DocumentType,
  type EscalationType,
  type RuleListFilter,
  type SiteMode,
} from './api'

type LoadState =
  | { kind: 'loading' }
  | { kind: 'ok'; items: ApprovalRule[] }
  | { kind: 'error'; error: unknown }

interface StepDraft {
  key: string
  approver_type: ApproverType
  role_id: string
  site_mode: SiteMode
  parent_levels: string
  specific_site_id: string
  user_id: string
  reminder_hours: string
  timeout_hours: string
  escalation_type: EscalationType
  escalation_role_id: string
  escalation_user_id: string
}

interface RuleFormDraft {
  name: string
  document_type: DocumentType
  priority_order: string
  is_active: boolean
  min_cost: string
  max_cost: string
  priority: ApprovalPriority | ''
  site_id: string
  category_id: string
  steps: StepDraft[]
}

interface ReferenceData {
  roles: Role[]
  users: User[]
  categories: Category[]
  sites: Site[]
}

const ALL_VALUE = '__all__'
const NONE_VALUE = '__none__'
const DECIMAL_RE = /^[0-9]{1,16}(\.[0-9]{1,2})?$/
const UUID_RE = /^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$/
const MAX_NAME_LENGTH = 120
const MAX_STEPS = 20

function normalizeServerFieldKey(key: string): string {
  return key.replace(/^steps\[(\d+)\]\./, 'steps.$1.')
}

function translateFieldError(code: string, locale: Locale): string {
  const id = locale === 'id'
  switch (code) {
    case 'required':
      return id ? 'Kolom ini wajib diisi.' : 'This field is required.'
    case 'invalid_id':
      return id ? 'Format ID tidak valid.' : 'Invalid ID format.'
    case 'not_found':
      return id ? 'Data referensi tidak ditemukan.' : 'Referenced record was not found.'
    case 'invalid_length':
      return id
        ? 'Panjang teks melebihi batas yang diizinkan.'
        : 'Text length is out of allowed range.'
    case 'invalid':
      return id ? 'Nilai tidak valid.' : 'Invalid value.'
    case 'out_of_range':
      return id ? 'Nilai di luar rentang yang diizinkan.' : 'Value is out of allowed range.'
    case 'duplicate':
      return id ? 'Nilai sudah digunakan.' : 'Value is already in use.'
    default:
      return code
  }
}

let stepDraftSeq = 0
function nextStepKey(): string {
  stepDraftSeq += 1
  return `step-${stepDraftSeq}`
}

function createEmptyStep(): StepDraft {
  return {
    key: nextStepKey(),
    approver_type: 'ROLE',
    role_id: '',
    site_mode: 'DOCUMENT_SITE',
    parent_levels: '1',
    specific_site_id: '',
    user_id: '',
    reminder_hours: '',
    timeout_hours: '',
    escalation_type: 'NEXT_STEP',
    escalation_role_id: '',
    escalation_user_id: '',
  }
}

function stepToDraft(step: ApprovalRuleStep): StepDraft {
  return {
    key: nextStepKey(),
    approver_type: step.approver_type,
    role_id: step.role_id ?? '',
    site_mode: step.site_mode ?? 'DOCUMENT_SITE',
    parent_levels: step.parent_levels != null ? String(step.parent_levels) : '1',
    specific_site_id: step.specific_site_id ?? '',
    user_id: step.user_id ?? '',
    reminder_hours: step.reminder_hours != null ? String(step.reminder_hours) : '',
    timeout_hours: step.timeout_hours != null ? String(step.timeout_hours) : '',
    escalation_type: step.escalation_type,
    escalation_role_id: step.escalation_role_id ?? '',
    escalation_user_id: step.escalation_user_id ?? '',
  }
}

function createInitialDraft(rule: ApprovalRule | null): RuleFormDraft {
  if (!rule) {
    return {
      name: '',
      document_type: 'WORK_ORDER',
      priority_order: '100',
      is_active: true,
      min_cost: '',
      max_cost: '',
      priority: '',
      site_id: '',
      category_id: '',
      steps: [createEmptyStep()],
    }
  }
  const sortedSteps = [...rule.steps].sort((a, b) => a.step_no - b.step_no)
  return {
    name: rule.name,
    document_type: rule.document_type,
    priority_order: String(rule.priority_order),
    is_active: rule.is_active,
    min_cost: rule.min_cost ?? '',
    max_cost: rule.max_cost ?? '',
    priority: rule.priority ?? '',
    site_id: rule.site_id ?? '',
    category_id: rule.category_id ?? '',
    steps: sortedSteps.length > 0 ? sortedSteps.map(stepToDraft) : [createEmptyStep()],
  }
}

/** Compares two validated non-negative decimal strings with up to 2 fractional digits. */
function compareDecimal(a: string, b: string): number {
  const [aInt, aFrac = ''] = a.split('.')
  const [bInt, bFrac = ''] = b.split('.')
  const aScaled = BigInt(aInt) * 100n + BigInt(aFrac.padEnd(2, '0'))
  const bScaled = BigInt(bInt) * 100n + BigInt(bFrac.padEnd(2, '0'))
  if (aScaled < bScaled) return -1
  if (aScaled > bScaled) return 1
  return 0
}

function parsePositiveInt(raw: string): number | null {
  const trimmed = raw.trim()
  if (!/^\d+$/.test(trimmed)) return null
  return Number(trimmed)
}

function formatCostDisplay(value: string, formatNumber: (n: number) => string): string {
  const num = Number(value)
  if (!Number.isFinite(num)) return value
  return formatNumber(num)
}

/** Pengaturan -> Aturan approval. */
export function ApprovalRulesPage({ token }: { token: string }) {
  const { locale, t, l, formatNumber } = useT()
  const { toast } = useToast()
  const isMobile = useIsMobile()

  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [docFilter, setDocFilter] = useState<DocumentType | ''>('')
  const [activeFilter, setActiveFilter] = useState<'all' | 'active' | 'inactive'>('all')
  const [attempt, setAttempt] = useState(0)
  const [load, setLoad] = useState<LoadState>({ kind: 'loading' })

  const [refs, setRefs] = useState<ReferenceData>({
    roles: [],
    users: [],
    categories: [],
    sites: [],
  })

  // Editor modal state
  const [editorOpen, setEditorOpen] = useState(false)
  const [editingRule, setEditingRule] = useState<ApprovalRule | null>(null)
  const [draft, setDraft] = useState<RuleFormDraft>(() => createInitialDraft(null))
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})
  const [formError, setFormError] = useState('')
  const [modalNotice, setModalNotice] = useState('')
  const [saving, setSaving] = useState(false)
  const [focusInvalidSeq, setFocusInvalidSeq] = useState(0)
  const formRef = useRef<HTMLFormElement>(null)
  const editorSeqRef = useRef(0)

  useEffect(() => {
    if (focusInvalidSeq === 0) return
    const firstInvalid = formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')
    firstInvalid?.focus()
  }, [focusInvalidSeq])

  // Delete confirmation modal state
  const [deleteTarget, setDeleteTarget] = useState<ApprovalRule | null>(null)
  const [deleting, setDeleting] = useState(false)

  const reload = useCallback(() => {
    setLoad((prev) => (prev.kind === 'error' ? { kind: 'loading' } : prev))
    setAttempt((n) => n + 1)
  }, [])

  // Load approval rules when filter or attempt changes.
  useEffect(() => {
    const ctrl = new AbortController()
    const filter: RuleListFilter = {
      document_type: docFilter,
      is_active: activeFilter === 'all' ? '' : activeFilter === 'active',
    }
    approvalApi
      .listRules(getToken(), filter, ctrl.signal)
      .then((items) => {
        setLoad({ kind: 'ok', items })
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setLoad({ kind: 'error', error: err })
      })
    return () => ctrl.abort()
  }, [getToken, docFilter, activeFilter, attempt])

  // Best-effort load reference lookups (roles, users, categories, sites).
  useEffect(() => {
    const ctrl = new AbortController()
    const tok = getToken()

    const loadSites = async (): Promise<Site[]> => {
      const companies = await orgApi.listCompanies(tok, ctrl.signal).catch(() => [])
      if (companies.length === 0) return []
      const siteLists = await Promise.all(
        companies.map((c) => orgApi.listSites(tok, c.id, ctrl.signal).catch(() => [])),
      )
      return siteLists.flat()
    }

    Promise.all([
      accessApi.listRoles(tok, ctrl.signal).catch(() => []),
      accessApi.listUsers(tok, ctrl.signal).catch(() => []),
      categoryApi.list(tok, ctrl.signal).catch(() => []),
      loadSites().catch(() => []),
    ]).then(([roles, users, categories, sites]) => {
      if (ctrl.signal.aborted) return
      setRefs({ roles, users, categories, sites })
    })

    return () => ctrl.abort()
  }, [getToken])

  const siteById = useMemo(() => new Map(refs.sites.map((s) => [s.id, s])), [refs.sites])
  const categoryById = useMemo(() => new Map(refs.categories.map((c) => [c.id, c])), [refs.categories])

  const openCreate = () => {
    editorSeqRef.current += 1
    setEditingRule(null)
    setDraft(createInitialDraft(null))
    setFieldErrors({})
    setFormError('')
    setModalNotice('')
    setEditorOpen(true)
  }

  const openEdit = (rule: ApprovalRule) => {
    editorSeqRef.current += 1
    setEditingRule(rule)
    setDraft(createInitialDraft(rule))
    setFieldErrors({})
    setFormError('')
    setModalNotice('')
    setEditorOpen(true)
  }

  const closeEditor = () => {
    if (saving) return
    editorSeqRef.current += 1
    setEditorOpen(false)
    setFieldErrors({})
    setFormError('')
    setModalNotice('')
  }

  const clearFieldError = (...keys: string[]) => {
    setFieldErrors((prev) => {
      if (!keys.some((k) => k in prev)) return prev
      const next = { ...prev }
      for (const k of keys) delete next[k]
      return next
    })
  }

  const clearStepErrors = () => {
    setFieldErrors((prev) => {
      const hasStepErr = Object.keys(prev).some((k) => k === 'steps' || k.startsWith('steps.'))
      if (!hasStepErr) return prev
      const next: Record<string, string> = {}
      for (const [k, v] of Object.entries(prev)) {
        if (k !== 'steps' && !k.startsWith('steps.')) {
          next[k] = v
        }
      }
      return next
    })
  }

  const updateStep = (index: number, patch: Partial<StepDraft>) => {
    setDraft((prev) => ({
      ...prev,
      steps: prev.steps.map((s, i) => (i === index ? { ...s, ...patch } : s)),
    }))
    const prefix = `steps.${index}`
    const keysToClear: string[] = Object.keys(patch).map((k) => `${prefix}.${k}`)
    if ('reminder_hours' in patch || 'timeout_hours' in patch) {
      keysToClear.push(`${prefix}.reminder_hours`, `${prefix}.timeout_hours`)
    }
    if ('approver_type' in patch) {
      keysToClear.push(
        `${prefix}.role_id`,
        `${prefix}.parent_levels`,
        `${prefix}.specific_site_id`,
        `${prefix}.user_id`,
      )
    }
    if ('site_mode' in patch) {
      keysToClear.push(`${prefix}.parent_levels`, `${prefix}.specific_site_id`)
    }
    if ('escalation_type' in patch) {
      keysToClear.push(`${prefix}.escalation_role_id`, `${prefix}.escalation_user_id`)
    }
    clearFieldError(...keysToClear)
  }

  const addStep = () => {
    setDraft((prev) => {
      if (prev.steps.length >= MAX_STEPS) return prev
      return { ...prev, steps: [...prev.steps, createEmptyStep()] }
    })
    clearFieldError('steps')
  }

  const removeStep = (index: number) => {
    setDraft((prev) => {
      if (prev.steps.length <= 1) return prev
      return { ...prev, steps: prev.steps.filter((_, i) => i !== index) }
    })
    clearStepErrors()
  }

  const moveStep = (index: number, direction: -1 | 1) => {
    setDraft((prev) => {
      const target = index + direction
      if (target < 0 || target >= prev.steps.length) return prev
      const next = [...prev.steps]
      const [moved] = next.splice(index, 1)
      next.splice(target, 0, moved)
      return { ...prev, steps: next }
    })
    clearStepErrors()
  }

  const validateDraft = (d: RuleFormDraft): Record<string, string> => {
    const errors: Record<string, string> = {}

    const trimmedName = d.name.trim()
    if (!trimmedName) {
      errors.name = l('Nama aturan wajib diisi.', 'Rule name is required.')
    } else if (trimmedName.length > MAX_NAME_LENGTH) {
      errors.name = l(
        `Nama aturan maksimal ${MAX_NAME_LENGTH} karakter.`,
        `Rule name must be at most ${MAX_NAME_LENGTH} characters.`,
      )
    }

    const order = parsePositiveInt(d.priority_order)
    if (order === null || order < 1 || order > 10000) {
      errors.priority_order = l(
        'Urutan evaluasi harus berupa angka bulat antara 1 dan 10000.',
        'Evaluation order must be a whole number between 1 and 10000.',
      )
    }

    const minCost = d.min_cost.trim()
    const maxCost = d.max_cost.trim()
    const minValid = !minCost || DECIMAL_RE.test(minCost)
    const maxValid = !maxCost || DECIMAL_RE.test(maxCost)

    if (!minValid) {
      errors.min_cost = l(
        'Biaya minimum tidak valid (maks. 16 digit dan 2 desimal).',
        'Minimum cost is invalid (max 16 digits and 2 decimals).',
      )
    }
    if (!maxValid) {
      errors.max_cost = l(
        'Biaya maksimum tidak valid (maks. 16 digit dan 2 desimal).',
        'Maximum cost is invalid (max 16 digits and 2 decimals).',
      )
    }
    if (minCost && maxCost && minValid && maxValid && compareDecimal(maxCost, minCost) < 0) {
      errors.max_cost = l(
        'Biaya maksimum harus lebih besar atau sama dengan biaya minimum.',
        'Maximum cost must be greater than or equal to minimum cost.',
      )
    }

    if (d.steps.length < 1 || d.steps.length > MAX_STEPS) {
      errors.steps = l(
        `Jumlah langkah harus antara 1 dan ${MAX_STEPS}.`,
        `Number of steps must be between 1 and ${MAX_STEPS}.`,
      )
    }

    d.steps.forEach((step, idx) => {
      const prefix = `steps.${idx}`
      if (step.approver_type === 'ROLE') {
        const roleId = step.role_id.trim()
        if (!roleId) {
          errors[`${prefix}.role_id`] = l('Role wajib dipilih.', 'Role is required.')
        } else if (refs.roles.length === 0 && !UUID_RE.test(roleId)) {
          errors[`${prefix}.role_id`] = l(
            'Format UUID role tidak valid.',
            'Role UUID format is invalid.',
          )
        }
        if (step.site_mode === 'PARENT_SITE') {
          const levels = parsePositiveInt(step.parent_levels)
          if (levels === null || levels < 1 || levels > 10) {
            errors[`${prefix}.parent_levels`] = l(
              'Naik tingkat harus antara 1 dan 10.',
              'Levels up must be between 1 and 10.',
            )
          }
        }
        if (step.site_mode === 'SPECIFIC_SITE') {
          const siteId = step.specific_site_id.trim()
          if (!siteId) {
            errors[`${prefix}.specific_site_id`] = l(
              'Site tertentu wajib dipilih.',
              'Specific site is required.',
            )
          } else if (refs.sites.length === 0 && !UUID_RE.test(siteId)) {
            errors[`${prefix}.specific_site_id`] = l(
              'Format UUID site tidak valid.',
              'Site UUID format is invalid.',
            )
          }
        }
      } else {
        const userId = step.user_id.trim()
        if (!userId) {
          errors[`${prefix}.user_id`] = l('Pengguna wajib dipilih.', 'User is required.')
        } else if (refs.users.length === 0 && !UUID_RE.test(userId)) {
          errors[`${prefix}.user_id`] = l(
            'Format UUID pengguna tidak valid.',
            'User UUID format is invalid.',
          )
        }
      }

      const remRaw = step.reminder_hours.trim()
      const timeoutRaw = step.timeout_hours.trim()
      const rem = remRaw ? parsePositiveInt(remRaw) : null
      const timeout = timeoutRaw ? parsePositiveInt(timeoutRaw) : null

      if (remRaw && (rem === null || rem < 1 || rem > 720)) {
        errors[`${prefix}.reminder_hours`] = l(
          'Pengingat harus antara 1 dan 720 jam.',
          'Reminder must be between 1 and 720 hours.',
        )
      }
      if (timeoutRaw && (timeout === null || timeout < 1 || timeout > 720)) {
        errors[`${prefix}.timeout_hours`] = l(
          'Timeout eskalasi harus antara 1 dan 720 jam.',
          'Escalation timeout must be between 1 and 720 hours.',
        )
      }
      if (
        rem !== null &&
        timeout !== null &&
        rem >= 1 &&
        rem <= 720 &&
        timeout >= 1 &&
        timeout <= 720 &&
        rem >= timeout
      ) {
        errors[`${prefix}.reminder_hours`] = l(
          'Pengingat harus lebih kecil dari timeout eskalasi.',
          'Reminder hours must be less than escalation timeout.',
        )
      }

      if (step.escalation_type === 'ROLE') {
        const escRoleId = step.escalation_role_id.trim()
        if (!escRoleId) {
          errors[`${prefix}.escalation_role_id`] = l(
            'Role eskalasi wajib dipilih.',
            'Escalation role is required.',
          )
        } else if (refs.roles.length === 0 && !UUID_RE.test(escRoleId)) {
          errors[`${prefix}.escalation_role_id`] = l(
            'Format UUID role eskalasi tidak valid.',
            'Escalation role UUID format is invalid.',
          )
        }
      }
      if (step.escalation_type === 'USER') {
        const escUserId = step.escalation_user_id.trim()
        if (!escUserId) {
          errors[`${prefix}.escalation_user_id`] = l(
            'Pengguna eskalasi wajib dipilih.',
            'Escalation user is required.',
          )
        } else if (refs.users.length === 0 && !UUID_RE.test(escUserId)) {
          errors[`${prefix}.escalation_user_id`] = l(
            'Format UUID pengguna eskalasi tidak valid.',
            'Escalation user UUID format is invalid.',
          )
        }
      }
    })

    return errors
  }

  const buildPayload = (d: RuleFormDraft): ApprovalRuleInput => ({
    name: d.name.trim(),
    document_type: d.document_type,
    min_cost: d.min_cost.trim() || null,
    max_cost: d.max_cost.trim() || null,
    site_id: d.site_id || null,
    category_id: d.category_id || null,
    priority: d.priority || null,
    priority_order: Number(d.priority_order.trim()),
    is_active: d.is_active,
    steps: d.steps.map((s, idx) => ({
      step_no: idx + 1,
      approver_type: s.approver_type,
      role_id: s.approver_type === 'ROLE' ? s.role_id.trim() : null,
      site_mode: s.approver_type === 'ROLE' ? s.site_mode : null,
      parent_levels:
        s.approver_type === 'ROLE' && s.site_mode === 'PARENT_SITE'
          ? Number(s.parent_levels.trim())
          : null,
      specific_site_id:
        s.approver_type === 'ROLE' && s.site_mode === 'SPECIFIC_SITE'
          ? s.specific_site_id.trim()
          : null,
      user_id: s.approver_type === 'USER' ? s.user_id.trim() : null,
      reminder_hours: s.reminder_hours.trim() ? Number(s.reminder_hours.trim()) : null,
      timeout_hours: s.timeout_hours.trim() ? Number(s.timeout_hours.trim()) : null,
      escalation_type: s.escalation_type,
      escalation_role_id: s.escalation_type === 'ROLE' ? s.escalation_role_id.trim() : null,
      escalation_user_id: s.escalation_type === 'USER' ? s.escalation_user_id.trim() : null,
    })),
  })

  const handleSubmit = async (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const errors = validateDraft(draft)
    setFieldErrors(errors)
    if (Object.keys(errors).length > 0) {
      setFormError(
        l(
          'Periksa kembali kolom yang ditandai sebelum menyimpan.',
          'Please fix the highlighted fields before saving.',
        ),
      )
      setFocusInvalidSeq((n) => n + 1)
      return
    }

    setFormError('')
    setModalNotice('')
    setSaving(true)
    const seq = editorSeqRef.current
    const payload = buildPayload(draft)

    try {
      if (editingRule) {
        await approvalApi.updateRule(getToken(), editingRule.id, editingRule.version, payload)
      } else {
        await approvalApi.createRule(getToken(), payload)
      }
      if (editorSeqRef.current === seq) {
        setEditorOpen(false)
      }
      toast({ title: t('approvals.rules.savedToast'), variant: 'success' })
      reload()
    } catch (err: unknown) {
      const msg = approvalErrorMessage(err, locale)
      toast({
        title: editingRule
          ? l('Gagal mengubah aturan approval', 'Failed to update approval rule')
          : l('Gagal membuat aturan approval', 'Failed to create approval rule'),
        description: msg,
        variant: 'danger',
      })
      if (editingRule && err instanceof ApiError && err.code === 'version_conflict') {
        reload()
        const fresh = await approvalApi.getRule(getToken(), editingRule.id).catch(() => null)
        if (fresh && editorSeqRef.current === seq) {
          setEditingRule(fresh)
          setModalNotice(msg)
        } else if (editorSeqRef.current === seq) {
          setFormError(msg)
        }
      } else if (editorSeqRef.current === seq) {
        if (err instanceof ApiError && Object.keys(err.fields).length > 0) {
          const mapped: Record<string, string> = {}
          for (const [rawKey, rawCode] of Object.entries(err.fields)) {
            if (!rawCode) continue
            mapped[normalizeServerFieldKey(rawKey)] = translateFieldError(rawCode, locale)
          }
          if (Object.keys(mapped).length > 0) {
            setFieldErrors(mapped)
            setFocusInvalidSeq((n) => n + 1)
          }
        }
        setFormError(msg)
      }
    } finally {
      if (editorSeqRef.current === seq) {
        setSaving(false)
      }
    }
  }

  const handleDelete = async () => {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await approvalApi.deleteRule(getToken(), deleteTarget.id)
      setDeleteTarget(null)
      toast({ title: t('approvals.rules.deletedToast'), variant: 'success' })
      reload()
    } catch (err: unknown) {
      toast({
        title: l('Gagal menghapus aturan approval', 'Failed to delete approval rule'),
        description: approvalErrorMessage(err, locale),
        variant: 'danger',
      })
    } finally {
      setDeleting(false)
    }
  }

  const formatConditions = useCallback(
    (rule: ApprovalRule): string[] => {
      const parts: string[] = []
      if (rule.min_cost && rule.max_cost) {
        parts.push(
          `${formatCostDisplay(rule.min_cost, formatNumber)} – ${formatCostDisplay(rule.max_cost, formatNumber)}`,
        )
      } else if (rule.min_cost) {
        parts.push(`≥ ${formatCostDisplay(rule.min_cost, formatNumber)}`)
      } else if (rule.max_cost) {
        parts.push(`≤ ${formatCostDisplay(rule.max_cost, formatNumber)}`)
      }
      if (rule.priority) {
        parts.push(`${t('approvals.rules.priority')}: ${formatPriority(rule.priority, locale)}`)
      }
      if (rule.site_id) {
        const site = siteById.get(rule.site_id)
        parts.push(`${t('approvals.rules.site')}: ${site ? site.name : rule.site_id}`)
      }
      if (rule.category_id) {
        const cat = categoryById.get(rule.category_id)
        parts.push(`${t('approvals.rules.category')}: ${cat ? cat.name : rule.category_id}`)
      }
      return parts
    },
    [categoryById, formatNumber, locale, siteById, t],
  )

  const columns = useMemo<Column<ApprovalRule>[]>(
    () => [
      {
        id: 'name',
        header: t('approvals.rules.name'),
        cell: (rule) => (
          <div className="min-w-0">
            <div className="font-medium text-foreground">{rule.name}</div>
            <div className="text-xs text-muted-foreground">
              {l('Urutan', 'Order')} #{rule.priority_order}
            </div>
          </div>
        ),
      },
      {
        id: 'document_type',
        header: t('approvals.rules.documentType'),
        cell: (rule) => (
          <Badge variant="outline">{formatDocumentType(rule.document_type, locale)}</Badge>
        ),
      },
      {
        id: 'conditions',
        header: t('approvals.rules.conditions'),
        cell: (rule) => {
          const items = formatConditions(rule)
          if (items.length === 0) {
            return (
              <span className="text-xs text-muted-foreground">
                {l('Semua dokumen', 'All documents')}
              </span>
            )
          }
          return (
            <div className="flex flex-wrap gap-1">
              {items.map((text) => (
                <Badge key={text} variant="secondary" className="font-normal">
                  {text}
                </Badge>
              ))}
            </div>
          )
        },
      },
      {
        id: 'steps',
        header: l('Tahapan', 'Steps'),
        cell: (rule) => (
          <span className="font-mono text-xs tabular-nums">
            {l(`${rule.steps.length} langkah`, `${rule.steps.length} steps`)}
          </span>
        ),
      },
      {
        id: 'status',
        header: l('Status', 'Status'),
        cell: (rule) => (
          <Badge variant={rule.is_active ? 'success' : 'neutral'} dot>
            {rule.is_active ? t('approvals.rules.active') : l('Nonaktif', 'Inactive')}
          </Badge>
        ),
      },
      {
        id: 'actions',
        header: t('common.actions'),
        align: 'right',
        cell: (rule) => (
          <div className="inline-flex items-center justify-end gap-1.5">
            <Button type="button" variant="outline" size="sm" onClick={() => openEdit(rule)}>
              <Pencil className="size-3.5" aria-hidden="true" />
              {t('common.edit')}
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="text-destructive hover:text-destructive"
              onClick={() => setDeleteTarget(rule)}
            >
              <Trash2 className="size-3.5" aria-hidden="true" />
              {t('common.delete')}
            </Button>
          </div>
        ),
      },
    ],
    [formatConditions, l, locale, t],
  )

  const rules = load.kind === 'ok' ? load.items : undefined
  const isEmpty = load.kind === 'ok' && load.items.length === 0
  const hasFilters = docFilter !== '' || activeFilter !== 'all'

  return (
    <section className="space-y-4">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-foreground">
            {t('approvals.rules.title')}
          </h1>
          <p className="mt-1 text-sm text-muted-foreground">{t('approvals.rules.subtitle')}</p>
        </div>
        <Button type="button" onClick={openCreate}>
          <Plus className="size-4" aria-hidden="true" />
          {t('approvals.rules.add')}
        </Button>
      </div>

      {/* Filters toolbar */}
      <div className="flex flex-wrap items-end gap-3">
        <div className="w-full space-y-1.5 sm:w-56">
          <Label htmlFor="rules-filter-doctype">{t('approvals.rules.documentType')}</Label>
          <Select
            value={docFilter || ALL_VALUE}
            onValueChange={(v) => setDocFilter(v === ALL_VALUE ? '' : (v as DocumentType))}
          >
            <SelectTrigger id="rules-filter-doctype" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL_VALUE}>{t('approvals.delegation.allDocuments')}</SelectItem>
              {DOCUMENT_TYPES.map((dt) => (
                <SelectItem key={dt} value={dt}>
                  {formatDocumentType(dt, locale)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <div className="w-full space-y-1.5 sm:w-44">
          <Label htmlFor="rules-filter-active">{l('Status', 'Status')}</Label>
          <Select
            value={activeFilter}
            onValueChange={(v) => setActiveFilter(v as 'all' | 'active' | 'inactive')}
          >
            <SelectTrigger id="rules-filter-active" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t('common.all')}</SelectItem>
              <SelectItem value="active">{t('approvals.rules.active')}</SelectItem>
              <SelectItem value="inactive">{l('Nonaktif', 'Inactive')}</SelectItem>
            </SelectContent>
          </Select>
        </div>

        {hasFilters && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => {
              setDocFilter('')
              setActiveFilter('all')
            }}
          >
            {t('common.reset')}
          </Button>
        )}
      </div>

      {load.kind === 'error' && (
        <Alert variant="destructive">
          <AlertCircle className="size-4" aria-hidden="true" />
          <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
            <span>{approvalErrorMessage(load.error, locale)}</span>
            <Button type="button" variant="outline" size="sm" onClick={reload}>
              <RefreshCw className="size-3.5" aria-hidden="true" />
              {t('common.retry')}
            </Button>
          </AlertDescription>
        </Alert>
      )}

      {isEmpty ? (
        <Card>
          <CardContent className="flex flex-col items-center justify-center py-12 text-center">
            <ShieldCheck className="mb-3 size-10 text-muted-foreground/60" aria-hidden="true" />
            <h2 className="text-base font-semibold text-foreground">
              {t('approvals.rules.emptyTitle')}
            </h2>
            <p className="mt-1 max-w-md text-sm text-muted-foreground">
              {t('approvals.rules.emptyDesc')}
            </p>
            {!hasFilters && (
              <Button type="button" className="mt-4" onClick={openCreate}>
                <Plus className="size-4" aria-hidden="true" />
                {t('approvals.rules.add')}
              </Button>
            )}
          </CardContent>
        </Card>
      ) : isMobile ? (
        <div className="space-y-3" aria-busy={load.kind === 'loading'}>
          {load.kind === 'loading'
            ? Array.from({ length: 3 }, (_, i) => <Skeleton key={i} className="h-32 w-full" />)
            : rules?.map((rule) => {
                const conditions = formatConditions(rule)
                return (
                  <Card key={rule.id}>
                    <CardContent className="space-y-3 p-4">
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0">
                          <div className="font-semibold text-foreground">{rule.name}</div>
                          <div className="text-xs text-muted-foreground">
                            {l('Urutan', 'Order')} #{rule.priority_order} ·{' '}
                            {l(`${rule.steps.length} langkah`, `${rule.steps.length} steps`)}
                          </div>
                        </div>
                        <Badge variant={rule.is_active ? 'success' : 'neutral'} dot>
                          {rule.is_active ? t('approvals.rules.active') : l('Nonaktif', 'Inactive')}
                        </Badge>
                      </div>

                      <div className="flex flex-wrap gap-1.5">
                        <Badge variant="outline">
                          {formatDocumentType(rule.document_type, locale)}
                        </Badge>
                        {conditions.length === 0 ? (
                          <span className="self-center text-xs text-muted-foreground">
                            {l('Semua dokumen', 'All documents')}
                          </span>
                        ) : (
                          conditions.map((text) => (
                            <Badge key={text} variant="secondary" className="font-normal">
                              {text}
                            </Badge>
                          ))
                        )}
                      </div>

                      <div className="flex items-center justify-end gap-2 pt-1">
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          className="min-h-11 md:min-h-8"
                          onClick={() => openEdit(rule)}
                        >
                          <Pencil className="size-3.5" aria-hidden="true" />
                          {t('common.edit')}
                        </Button>
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          className="min-h-11 text-destructive hover:text-destructive md:min-h-8"
                          onClick={() => setDeleteTarget(rule)}
                        >
                          <Trash2 className="size-3.5" aria-hidden="true" />
                          {t('common.delete')}
                        </Button>
                      </div>
                    </CardContent>
                  </Card>
                )
              })}
        </div>
      ) : (
        <DataTable
          caption={t('approvals.rules.title')}
          columns={columns}
          rows={rules}
          rowKey={(r) => r.id}
          loading={load.kind === 'loading'}
        />
      )}

      {/* Create / Edit Rule Modal */}
      <Dialog open={editorOpen} onOpenChange={(open) => (!open ? closeEditor() : undefined)}>
        <DialogContent className="flex max-h-[90vh] flex-col overflow-hidden sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle>
              {editingRule ? t('approvals.rules.edit') : t('approvals.rules.add')}
            </DialogTitle>
            <DialogDescription>{t('approvals.rules.subtitle')}</DialogDescription>
          </DialogHeader>

          <form
            ref={formRef}
            noValidate
            aria-label={editingRule ? t('approvals.rules.edit') : t('approvals.rules.add')}
            onSubmit={handleSubmit}
            className="flex min-h-0 flex-1 flex-col gap-4 overflow-hidden"
          >
            <div className="flex-1 space-y-5 overflow-y-auto pr-1">
              {modalNotice && (
                <Alert>
                  <AlertCircle className="size-4" aria-hidden="true" />
                  <AlertDescription>{modalNotice}</AlertDescription>
                </Alert>
              )}

              {formError && (
                <Alert variant="destructive">
                  <AlertCircle className="size-4" aria-hidden="true" />
                  <AlertDescription>{formError}</AlertDescription>
                </Alert>
              )}

              {/* Basic & Conditions Section */}
              <div className="space-y-4">
                <h3 className="text-sm font-semibold text-foreground">
                  {t('approvals.rules.conditions')}
                </h3>

                <div className="grid gap-4 sm:grid-cols-2">
                  <div className="space-y-1.5 sm:col-span-2">
                    <Label htmlFor="rule-name">
                      {t('approvals.rules.name')}
                      <FieldRequirement required />
                    </Label>
                    <Input
                      id="rule-name"
                      value={draft.name}
                      onChange={(e) => {
                        setDraft((p) => ({ ...p, name: e.target.value }))
                        clearFieldError('name')
                      }}
                      aria-invalid={Boolean(fieldErrors.name)}
                      aria-describedby={fieldErrors.name ? 'rule-name-error' : undefined}
                      placeholder={l(
                        'Contoh: WO biaya tinggi (> 10 jt)',
                        'Example: High-cost WO (> 10M)',
                      )}
                    />
                    {fieldErrors.name && (
                      <p id="rule-name-error" role="alert" className="text-xs text-destructive">
                        {fieldErrors.name}
                      </p>
                    )}
                  </div>

                  <div className="space-y-1.5">
                    <Label htmlFor="rule-document-type">
                      {t('approvals.rules.documentType')}
                      <FieldRequirement required />
                    </Label>
                    <Select
                      value={draft.document_type}
                      onValueChange={(v) => {
                        setDraft((p) => ({ ...p, document_type: v as DocumentType }))
                        clearFieldError('document_type')
                      }}
                    >
                      <SelectTrigger
                        id="rule-document-type"
                        className="w-full"
                        aria-invalid={Boolean(fieldErrors.document_type)}
                        aria-describedby={
                          fieldErrors.document_type ? 'rule-document-type-error' : undefined
                        }
                      >
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {DOCUMENT_TYPES.map((dt) => (
                          <SelectItem key={dt} value={dt}>
                            {formatDocumentType(dt, locale)}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    {fieldErrors.document_type && (
                      <p
                        id="rule-document-type-error"
                        role="alert"
                        className="text-xs text-destructive"
                      >
                        {fieldErrors.document_type}
                      </p>
                    )}
                  </div>

                  <div className="space-y-1.5">
                    <Label htmlFor="rule-priority-order">
                      {t('approvals.rules.priorityOrder')}
                      <FieldRequirement required />
                    </Label>
                    <Input
                      id="rule-priority-order"
                      type="number"
                      inputMode="numeric"
                      min={1}
                      max={10000}
                      value={draft.priority_order}
                      onChange={(e) => {
                        setDraft((p) => ({ ...p, priority_order: e.target.value }))
                        clearFieldError('priority_order')
                      }}
                      aria-invalid={Boolean(fieldErrors.priority_order)}
                      aria-describedby={
                        fieldErrors.priority_order ? 'rule-priority-order-error' : undefined
                      }
                    />
                    {fieldErrors.priority_order && (
                      <p
                        id="rule-priority-order-error"
                        role="alert"
                        className="text-xs text-destructive"
                      >
                        {fieldErrors.priority_order}
                      </p>
                    )}
                  </div>

                  <div className="space-y-1.5">
                    <Label htmlFor="rule-min-cost">
                      {t('approvals.rules.minCost')}
                      <FieldRequirement />
                    </Label>
                    <Input
                      id="rule-min-cost"
                      inputMode="decimal"
                      value={draft.min_cost}
                      onChange={(e) => {
                        setDraft((p) => ({ ...p, min_cost: e.target.value }))
                        clearFieldError('min_cost', 'max_cost')
                      }}
                      aria-invalid={Boolean(fieldErrors.min_cost)}
                      aria-describedby={fieldErrors.min_cost ? 'rule-min-cost-error' : undefined}
                      placeholder="0.00"
                    />
                    {fieldErrors.min_cost && (
                      <p id="rule-min-cost-error" role="alert" className="text-xs text-destructive">
                        {fieldErrors.min_cost}
                      </p>
                    )}
                  </div>

                  <div className="space-y-1.5">
                    <Label htmlFor="rule-max-cost">
                      {t('approvals.rules.maxCost')}
                      <FieldRequirement />
                    </Label>
                    <Input
                      id="rule-max-cost"
                      inputMode="decimal"
                      value={draft.max_cost}
                      onChange={(e) => {
                        setDraft((p) => ({ ...p, max_cost: e.target.value }))
                        clearFieldError('max_cost')
                      }}
                      aria-invalid={Boolean(fieldErrors.max_cost)}
                      aria-describedby={fieldErrors.max_cost ? 'rule-max-cost-error' : undefined}
                      placeholder="10000000.00"
                    />
                    {fieldErrors.max_cost && (
                      <p id="rule-max-cost-error" role="alert" className="text-xs text-destructive">
                        {fieldErrors.max_cost}
                      </p>
                    )}
                  </div>

                  <div className="space-y-1.5">
                    <Label htmlFor="rule-priority">
                      {t('approvals.rules.priority')}
                      <FieldRequirement />
                    </Label>
                    <Select
                      value={draft.priority || NONE_VALUE}
                      onValueChange={(v) => {
                        setDraft((p) => ({
                          ...p,
                          priority: v === NONE_VALUE ? '' : (v as ApprovalPriority),
                        }))
                        clearFieldError('priority')
                      }}
                    >
                      <SelectTrigger
                        id="rule-priority"
                        className="w-full"
                        aria-invalid={Boolean(fieldErrors.priority)}
                        aria-describedby={fieldErrors.priority ? 'rule-priority-error' : undefined}
                      >
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value={NONE_VALUE}>{t('common.all')}</SelectItem>
                        {APPROVAL_PRIORITIES.map((pr) => (
                          <SelectItem key={pr} value={pr}>
                            {formatPriority(pr, locale)}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    {fieldErrors.priority && (
                      <p id="rule-priority-error" role="alert" className="text-xs text-destructive">
                        {fieldErrors.priority}
                      </p>
                    )}
                  </div>

                  {(refs.sites.length > 0 || draft.site_id) && (
                    <div className="space-y-1.5">
                      <Label htmlFor="rule-site">
                        {t('approvals.rules.site')}
                        <FieldRequirement />
                      </Label>
                      <Select
                        value={draft.site_id || NONE_VALUE}
                        onValueChange={(v) => {
                          setDraft((p) => ({ ...p, site_id: v === NONE_VALUE ? '' : v }))
                          clearFieldError('site_id')
                        }}
                      >
                        <SelectTrigger
                          id="rule-site"
                          className="w-full"
                          aria-invalid={Boolean(fieldErrors.site_id)}
                          aria-describedby={fieldErrors.site_id ? 'rule-site-error' : undefined}
                        >
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value={NONE_VALUE}>{t('common.all')}</SelectItem>
                          {draft.site_id && !siteById.has(draft.site_id) && (
                            <SelectItem value={draft.site_id}>{draft.site_id}</SelectItem>
                          )}
                          {refs.sites.map((s) => (
                            <SelectItem key={s.id} value={s.id}>
                              {s.code ? `${s.code} — ${s.name}` : s.name}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      {fieldErrors.site_id && (
                        <p id="rule-site-error" role="alert" className="text-xs text-destructive">
                          {fieldErrors.site_id}
                        </p>
                      )}
                    </div>
                  )}

                  {(refs.categories.length > 0 || draft.category_id) && (
                    <div className="space-y-1.5">
                      <Label htmlFor="rule-category">
                        {t('approvals.rules.category')}
                        <FieldRequirement />
                      </Label>
                      <Select
                        value={draft.category_id || NONE_VALUE}
                        onValueChange={(v) => {
                          setDraft((p) => ({ ...p, category_id: v === NONE_VALUE ? '' : v }))
                          clearFieldError('category_id')
                        }}
                      >
                        <SelectTrigger
                          id="rule-category"
                          className="w-full"
                          aria-invalid={Boolean(fieldErrors.category_id)}
                          aria-describedby={
                            fieldErrors.category_id ? 'rule-category-error' : undefined
                          }
                        >
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value={NONE_VALUE}>{t('common.all')}</SelectItem>
                          {draft.category_id && !categoryById.has(draft.category_id) && (
                            <SelectItem value={draft.category_id}>{draft.category_id}</SelectItem>
                          )}
                          {refs.categories.map((c) => (
                            <SelectItem key={c.id} value={c.id}>
                              {c.code ? `${c.code} — ${c.name}` : c.name}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      {fieldErrors.category_id && (
                        <p
                          id="rule-category-error"
                          role="alert"
                          className="text-xs text-destructive"
                        >
                          {fieldErrors.category_id}
                        </p>
                      )}
                    </div>
                  )}

                  <div className="flex items-center gap-3 sm:col-span-2">
                    <Switch
                      id="rule-active"
                      checked={draft.is_active}
                      onCheckedChange={(checked) => setDraft((p) => ({ ...p, is_active: checked }))}
                    />
                    <Label htmlFor="rule-active" className="cursor-pointer">
                      {t('approvals.rules.active')}
                    </Label>
                  </div>
                </div>
              </div>

              <Separator />

              {/* Sequential Approval Steps Builder */}
              <div className="space-y-3">
                <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
                  <div className="min-w-0">
                    <h3 className="text-sm font-semibold text-foreground">
                      {t('approvals.rules.steps')}
                    </h3>
                    <p className="text-xs text-muted-foreground">
                      {l(
                        `Minimal 1 langkah, maksimal ${MAX_STEPS} langkah berurutan.`,
                        `Minimum 1 step, maximum ${MAX_STEPS} sequential steps.`,
                      )}
                    </p>
                  </div>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={addStep}
                    disabled={draft.steps.length >= MAX_STEPS}
                    aria-describedby={fieldErrors.steps ? 'rule-steps-error' : undefined}
                  >
                    <Plus className="size-3.5" aria-hidden="true" />
                    {t('approvals.rules.addStep')}
                  </Button>
                </div>

                {fieldErrors.steps && (
                  <p id="rule-steps-error" role="alert" className="text-xs text-destructive">
                    {fieldErrors.steps}
                  </p>
                )}

                <div className="space-y-3">
                  {draft.steps.map((step, idx) => {
                    const stepLabel = l(`Langkah ${idx + 1}`, `Step ${idx + 1}`)
                    const errPrefix = `steps.${idx}`
                    return (
                      <Card key={step.key} role="region" aria-label={stepLabel}>
                        <CardContent className="space-y-4 p-4">
                          <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
                            <span className="text-sm font-semibold text-foreground">
                              {stepLabel}
                            </span>
                            <div className="flex items-center gap-1">
                              <Button
                                type="button"
                                variant="ghost"
                                size="icon-xs"
                                className="min-h-11 min-w-11 md:min-h-7 md:min-w-7"
                                aria-label={l(
                                  `Pindahkan ${stepLabel} ke atas`,
                                  `Move ${stepLabel} up`,
                                )}
                                disabled={idx === 0}
                                onClick={() => moveStep(idx, -1)}
                              >
                                <ArrowUp className="size-3.5" aria-hidden="true" />
                              </Button>
                              <Button
                                type="button"
                                variant="ghost"
                                size="icon-xs"
                                className="min-h-11 min-w-11 md:min-h-7 md:min-w-7"
                                aria-label={l(
                                  `Pindahkan ${stepLabel} ke bawah`,
                                  `Move ${stepLabel} down`,
                                )}
                                disabled={idx === draft.steps.length - 1}
                                onClick={() => moveStep(idx, 1)}
                              >
                                <ArrowDown className="size-3.5" aria-hidden="true" />
                              </Button>
                              <Button
                                type="button"
                                variant="ghost"
                                size="icon-xs"
                                className="min-h-11 min-w-11 md:min-h-7 md:min-w-7"
                                aria-label={`${t('approvals.rules.removeStep')} ${idx + 1}`}
                                disabled={draft.steps.length <= 1}
                                onClick={() => removeStep(idx)}
                              >
                                <Trash2 className="size-3.5 text-destructive" aria-hidden="true" />
                              </Button>
                            </div>
                          </div>

                          <div className="grid gap-3 sm:grid-cols-2">
                            {/* Approver type */}
                            <div className="space-y-1.5">
                              <Label htmlFor={`step-${idx}-approver-type`}>
                                {t('approvals.rules.approverType')}
                                <FieldRequirement required />
                              </Label>
                              <Select
                                value={step.approver_type}
                                onValueChange={(v) =>
                                  updateStep(idx, { approver_type: v as ApproverType })
                                }
                              >
                                <SelectTrigger id={`step-${idx}-approver-type`} className="w-full">
                                  <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                  <SelectItem value="ROLE">{t('approvals.rules.role')}</SelectItem>
                                  <SelectItem value="USER">{t('approvals.rules.user')}</SelectItem>
                                </SelectContent>
                              </Select>
                            </div>

                            {step.approver_type === 'ROLE' ? (
                              <>
                                <div className="space-y-1.5">
                                  <Label htmlFor={`step-${idx}-role`}>
                                    {t('approvals.rules.role')}
                                    <FieldRequirement required />
                                  </Label>
                                  {refs.roles.length > 0 ? (
                                    <Select
                                      value={step.role_id || NONE_VALUE}
                                      onValueChange={(v) =>
                                        updateStep(idx, { role_id: v === NONE_VALUE ? '' : v })
                                      }
                                    >
                                      <SelectTrigger
                                        id={`step-${idx}-role`}
                                        className="w-full"
                                        aria-invalid={Boolean(fieldErrors[`${errPrefix}.role_id`])}
                                        aria-describedby={
                                          fieldErrors[`${errPrefix}.role_id`]
                                            ? `step-${idx}-role-error`
                                            : undefined
                                        }
                                      >
                                        <SelectValue
                                          placeholder={l('Pilih role…', 'Select role…')}
                                        />
                                      </SelectTrigger>
                                      <SelectContent>
                                        <SelectItem value={NONE_VALUE}>
                                          {l('Pilih role…', 'Select role…')}
                                        </SelectItem>
                                        {step.role_id &&
                                          !refs.roles.some((r) => r.id === step.role_id) && (
                                            <SelectItem value={step.role_id}>
                                              {step.role_id}
                                            </SelectItem>
                                          )}
                                        {refs.roles.map((r) => (
                                          <SelectItem key={r.id} value={r.id}>
                                            {r.name}
                                          </SelectItem>
                                        ))}
                                      </SelectContent>
                                    </Select>
                                  ) : (
                                    <Input
                                      id={`step-${idx}-role`}
                                      value={step.role_id}
                                      onChange={(e) => updateStep(idx, { role_id: e.target.value })}
                                      aria-invalid={Boolean(fieldErrors[`${errPrefix}.role_id`])}
                                      aria-describedby={
                                        fieldErrors[`${errPrefix}.role_id`]
                                          ? `step-${idx}-role-error`
                                          : undefined
                                      }
                                      placeholder={l('UUID role', 'Role UUID')}
                                    />
                                  )}
                                  {fieldErrors[`${errPrefix}.role_id`] && (
                                    <p
                                      id={`step-${idx}-role-error`}
                                      role="alert"
                                      className="text-xs text-destructive"
                                    >
                                      {fieldErrors[`${errPrefix}.role_id`]}
                                    </p>
                                  )}
                                </div>

                                <div className="space-y-1.5">
                                  <Label htmlFor={`step-${idx}-site-mode`}>
                                    {t('approvals.rules.siteMode')}
                                    <FieldRequirement required />
                                  </Label>
                                  <Select
                                    value={step.site_mode}
                                    onValueChange={(v) =>
                                      updateStep(idx, { site_mode: v as SiteMode })
                                    }
                                  >
                                    <SelectTrigger id={`step-${idx}-site-mode`} className="w-full">
                                      <SelectValue />
                                    </SelectTrigger>
                                    <SelectContent>
                                      {SITE_MODES.map((m) => (
                                        <SelectItem key={m} value={m}>
                                          {formatSiteMode(m, locale)}
                                        </SelectItem>
                                      ))}
                                    </SelectContent>
                                  </Select>
                                </div>

                                {step.site_mode === 'PARENT_SITE' && (
                                  <div className="space-y-1.5">
                                    <Label htmlFor={`step-${idx}-parent-levels`}>
                                      {t('approvals.rules.parentLevels')}
                                      <FieldRequirement required />
                                    </Label>
                                    <Input
                                      id={`step-${idx}-parent-levels`}
                                      type="number"
                                      inputMode="numeric"
                                      min={1}
                                      max={10}
                                      value={step.parent_levels}
                                      onChange={(e) =>
                                        updateStep(idx, { parent_levels: e.target.value })
                                      }
                                      aria-invalid={Boolean(
                                        fieldErrors[`${errPrefix}.parent_levels`],
                                      )}
                                      aria-describedby={
                                        fieldErrors[`${errPrefix}.parent_levels`]
                                          ? `step-${idx}-parent-levels-error`
                                          : undefined
                                      }
                                    />
                                    {fieldErrors[`${errPrefix}.parent_levels`] && (
                                      <p
                                        id={`step-${idx}-parent-levels-error`}
                                        role="alert"
                                        className="text-xs text-destructive"
                                      >
                                        {fieldErrors[`${errPrefix}.parent_levels`]}
                                      </p>
                                    )}
                                  </div>
                                )}

                                {step.site_mode === 'SPECIFIC_SITE' && (
                                  <div className="space-y-1.5">
                                    <Label htmlFor={`step-${idx}-specific-site`}>
                                      {t('approvals.rules.specificSite')}
                                      <FieldRequirement required />
                                    </Label>
                                    {refs.sites.length > 0 ? (
                                      <Select
                                        value={step.specific_site_id || NONE_VALUE}
                                        onValueChange={(v) =>
                                          updateStep(idx, {
                                            specific_site_id: v === NONE_VALUE ? '' : v,
                                          })
                                        }
                                      >
                                        <SelectTrigger
                                          id={`step-${idx}-specific-site`}
                                          className="w-full"
                                          aria-invalid={Boolean(
                                            fieldErrors[`${errPrefix}.specific_site_id`],
                                          )}
                                          aria-describedby={
                                            fieldErrors[`${errPrefix}.specific_site_id`]
                                              ? `step-${idx}-specific-site-error`
                                              : undefined
                                          }
                                        >
                                          <SelectValue
                                            placeholder={l('Pilih site…', 'Select site…')}
                                          />
                                        </SelectTrigger>
                                        <SelectContent>
                                          <SelectItem value={NONE_VALUE}>
                                            {l('Pilih site…', 'Select site…')}
                                          </SelectItem>
                                          {step.specific_site_id &&
                                            !siteById.has(step.specific_site_id) && (
                                              <SelectItem value={step.specific_site_id}>
                                                {step.specific_site_id}
                                              </SelectItem>
                                            )}
                                          {refs.sites.map((s) => (
                                            <SelectItem key={s.id} value={s.id}>
                                              {s.code ? `${s.code} — ${s.name}` : s.name}
                                            </SelectItem>
                                          ))}
                                        </SelectContent>
                                      </Select>
                                    ) : (
                                      <Input
                                        id={`step-${idx}-specific-site`}
                                        value={step.specific_site_id}
                                        onChange={(e) =>
                                          updateStep(idx, { specific_site_id: e.target.value })
                                        }
                                        aria-invalid={Boolean(
                                          fieldErrors[`${errPrefix}.specific_site_id`],
                                        )}
                                        aria-describedby={
                                          fieldErrors[`${errPrefix}.specific_site_id`]
                                            ? `step-${idx}-specific-site-error`
                                            : undefined
                                        }
                                        placeholder={l('UUID site', 'Site UUID')}
                                      />
                                    )}
                                    {fieldErrors[`${errPrefix}.specific_site_id`] && (
                                      <p
                                        id={`step-${idx}-specific-site-error`}
                                        role="alert"
                                        className="text-xs text-destructive"
                                      >
                                        {fieldErrors[`${errPrefix}.specific_site_id`]}
                                      </p>
                                    )}
                                  </div>
                                )}
                              </>
                            ) : (
                              <div className="space-y-1.5">
                                <Label htmlFor={`step-${idx}-user`}>
                                  {t('approvals.rules.user')}
                                  <FieldRequirement required />
                                </Label>
                                {refs.users.length > 0 ? (
                                  <Select
                                    value={step.user_id || NONE_VALUE}
                                    onValueChange={(v) =>
                                      updateStep(idx, { user_id: v === NONE_VALUE ? '' : v })
                                    }
                                  >
                                    <SelectTrigger
                                      id={`step-${idx}-user`}
                                      className="w-full"
                                      aria-invalid={Boolean(fieldErrors[`${errPrefix}.user_id`])}
                                      aria-describedby={
                                        fieldErrors[`${errPrefix}.user_id`]
                                          ? `step-${idx}-user-error`
                                          : undefined
                                      }
                                    >
                                      <SelectValue
                                        placeholder={l('Pilih pengguna…', 'Select user…')}
                                      />
                                    </SelectTrigger>
                                    <SelectContent>
                                      <SelectItem value={NONE_VALUE}>
                                        {l('Pilih pengguna…', 'Select user…')}
                                      </SelectItem>
                                      {step.user_id &&
                                        !refs.users.some((u) => u.id === step.user_id) && (
                                          <SelectItem value={step.user_id}>
                                            {step.user_id}
                                          </SelectItem>
                                        )}
                                      {refs.users.map((u) => (
                                        <SelectItem key={u.id} value={u.id}>
                                          {u.display_name ? `${u.display_name} (${u.email})` : u.email}
                                        </SelectItem>
                                      ))}
                                    </SelectContent>
                                  </Select>
                                ) : (
                                  <Input
                                    id={`step-${idx}-user`}
                                    value={step.user_id}
                                    onChange={(e) => updateStep(idx, { user_id: e.target.value })}
                                    aria-invalid={Boolean(fieldErrors[`${errPrefix}.user_id`])}
                                    aria-describedby={
                                      fieldErrors[`${errPrefix}.user_id`]
                                        ? `step-${idx}-user-error`
                                        : undefined
                                    }
                                    placeholder={l('UUID pengguna', 'User UUID')}
                                  />
                                )}
                                {fieldErrors[`${errPrefix}.user_id`] && (
                                  <p
                                    id={`step-${idx}-user-error`}
                                    role="alert"
                                    className="text-xs text-destructive"
                                  >
                                    {fieldErrors[`${errPrefix}.user_id`]}
                                  </p>
                                )}
                              </div>
                            )}

                            {/* SLA fields */}
                            <div className="space-y-1.5">
                              <Label htmlFor={`step-${idx}-reminder`}>
                                {t('approvals.rules.reminderHours')}
                                <FieldRequirement />
                              </Label>
                              <Input
                                id={`step-${idx}-reminder`}
                                type="number"
                                inputMode="numeric"
                                min={1}
                                max={720}
                                value={step.reminder_hours}
                                onChange={(e) =>
                                  updateStep(idx, { reminder_hours: e.target.value })
                                }
                                aria-invalid={Boolean(fieldErrors[`${errPrefix}.reminder_hours`])}
                                aria-describedby={
                                  fieldErrors[`${errPrefix}.reminder_hours`]
                                    ? `step-${idx}-reminder-error`
                                    : undefined
                                }
                                placeholder="1–720"
                              />
                              {fieldErrors[`${errPrefix}.reminder_hours`] && (
                                <p
                                  id={`step-${idx}-reminder-error`}
                                  role="alert"
                                  className="text-xs text-destructive"
                                >
                                  {fieldErrors[`${errPrefix}.reminder_hours`]}
                                </p>
                              )}
                            </div>

                            <div className="space-y-1.5">
                              <Label htmlFor={`step-${idx}-timeout`}>
                                {t('approvals.rules.timeoutHours')}
                                <FieldRequirement />
                              </Label>
                              <Input
                                id={`step-${idx}-timeout`}
                                type="number"
                                inputMode="numeric"
                                min={1}
                                max={720}
                                value={step.timeout_hours}
                                onChange={(e) => updateStep(idx, { timeout_hours: e.target.value })}
                                aria-invalid={Boolean(fieldErrors[`${errPrefix}.timeout_hours`])}
                                aria-describedby={
                                  fieldErrors[`${errPrefix}.timeout_hours`]
                                    ? `step-${idx}-timeout-error`
                                    : undefined
                                }
                                placeholder="1–720"
                              />
                              {fieldErrors[`${errPrefix}.timeout_hours`] && (
                                <p
                                  id={`step-${idx}-timeout-error`}
                                  role="alert"
                                  className="text-xs text-destructive"
                                >
                                  {fieldErrors[`${errPrefix}.timeout_hours`]}
                                </p>
                              )}
                            </div>

                            {/* Escalation */}
                            <div className="space-y-1.5">
                              <Label htmlFor={`step-${idx}-escalation`}>
                                {t('approvals.rules.escalationType')}
                                <FieldRequirement required />
                              </Label>
                              <Select
                                value={step.escalation_type}
                                onValueChange={(v) =>
                                  updateStep(idx, { escalation_type: v as EscalationType })
                                }
                              >
                                <SelectTrigger id={`step-${idx}-escalation`} className="w-full">
                                  <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                  {ESCALATION_TYPES.map((esc) => (
                                    <SelectItem key={esc} value={esc}>
                                      {formatEscalationType(esc, locale)}
                                    </SelectItem>
                                  ))}
                                </SelectContent>
                              </Select>
                            </div>

                            {step.escalation_type === 'ROLE' && (
                              <div className="space-y-1.5">
                                <Label htmlFor={`step-${idx}-escalation-role`}>
                                  {l('Role eskalasi', 'Escalation role')}
                                  <FieldRequirement required />
                                </Label>
                                {refs.roles.length > 0 ? (
                                  <Select
                                    value={step.escalation_role_id || NONE_VALUE}
                                    onValueChange={(v) =>
                                      updateStep(idx, {
                                        escalation_role_id: v === NONE_VALUE ? '' : v,
                                      })
                                    }
                                  >
                                    <SelectTrigger
                                      id={`step-${idx}-escalation-role`}
                                      className="w-full"
                                      aria-invalid={Boolean(
                                        fieldErrors[`${errPrefix}.escalation_role_id`],
                                      )}
                                      aria-describedby={
                                        fieldErrors[`${errPrefix}.escalation_role_id`]
                                          ? `step-${idx}-escalation-role-error`
                                          : undefined
                                      }
                                    >
                                      <SelectValue
                                        placeholder={l('Pilih role…', 'Select role…')}
                                      />
                                    </SelectTrigger>
                                    <SelectContent>
                                      <SelectItem value={NONE_VALUE}>
                                        {l('Pilih role…', 'Select role…')}
                                      </SelectItem>
                                      {step.escalation_role_id &&
                                        !refs.roles.some(
                                          (r) => r.id === step.escalation_role_id,
                                        ) && (
                                          <SelectItem value={step.escalation_role_id}>
                                            {step.escalation_role_id}
                                          </SelectItem>
                                        )}
                                      {refs.roles.map((r) => (
                                        <SelectItem key={r.id} value={r.id}>
                                          {r.name}
                                        </SelectItem>
                                      ))}
                                    </SelectContent>
                                  </Select>
                                ) : (
                                  <Input
                                    id={`step-${idx}-escalation-role`}
                                    value={step.escalation_role_id}
                                    onChange={(e) =>
                                      updateStep(idx, { escalation_role_id: e.target.value })
                                    }
                                    aria-invalid={Boolean(
                                      fieldErrors[`${errPrefix}.escalation_role_id`],
                                    )}
                                    aria-describedby={
                                      fieldErrors[`${errPrefix}.escalation_role_id`]
                                        ? `step-${idx}-escalation-role-error`
                                        : undefined
                                    }
                                    placeholder={l('UUID role', 'Role UUID')}
                                  />
                                )}
                                {fieldErrors[`${errPrefix}.escalation_role_id`] && (
                                  <p
                                    id={`step-${idx}-escalation-role-error`}
                                    role="alert"
                                    className="text-xs text-destructive"
                                  >
                                    {fieldErrors[`${errPrefix}.escalation_role_id`]}
                                  </p>
                                )}
                              </div>
                            )}

                            {step.escalation_type === 'USER' && (
                              <div className="space-y-1.5">
                                <Label htmlFor={`step-${idx}-escalation-user`}>
                                  {l('Pengguna eskalasi', 'Escalation user')}
                                  <FieldRequirement required />
                                </Label>
                                {refs.users.length > 0 ? (
                                  <Select
                                    value={step.escalation_user_id || NONE_VALUE}
                                    onValueChange={(v) =>
                                      updateStep(idx, {
                                        escalation_user_id: v === NONE_VALUE ? '' : v,
                                      })
                                    }
                                  >
                                    <SelectTrigger
                                      id={`step-${idx}-escalation-user`}
                                      className="w-full"
                                      aria-invalid={Boolean(
                                        fieldErrors[`${errPrefix}.escalation_user_id`],
                                      )}
                                      aria-describedby={
                                        fieldErrors[`${errPrefix}.escalation_user_id`]
                                          ? `step-${idx}-escalation-user-error`
                                          : undefined
                                      }
                                    >
                                      <SelectValue
                                        placeholder={l('Pilih pengguna…', 'Select user…')}
                                      />
                                    </SelectTrigger>
                                    <SelectContent>
                                      <SelectItem value={NONE_VALUE}>
                                        {l('Pilih pengguna…', 'Select user…')}
                                      </SelectItem>
                                      {step.escalation_user_id &&
                                        !refs.users.some(
                                          (u) => u.id === step.escalation_user_id,
                                        ) && (
                                          <SelectItem value={step.escalation_user_id}>
                                            {step.escalation_user_id}
                                          </SelectItem>
                                        )}
                                      {refs.users.map((u) => (
                                        <SelectItem key={u.id} value={u.id}>
                                          {u.display_name ? `${u.display_name} (${u.email})` : u.email}
                                        </SelectItem>
                                      ))}
                                    </SelectContent>
                                  </Select>
                                ) : (
                                  <Input
                                    id={`step-${idx}-escalation-user`}
                                    value={step.escalation_user_id}
                                    onChange={(e) =>
                                      updateStep(idx, { escalation_user_id: e.target.value })
                                    }
                                    aria-invalid={Boolean(
                                      fieldErrors[`${errPrefix}.escalation_user_id`],
                                    )}
                                    aria-describedby={
                                      fieldErrors[`${errPrefix}.escalation_user_id`]
                                        ? `step-${idx}-escalation-user-error`
                                        : undefined
                                    }
                                    placeholder={l('UUID pengguna', 'User UUID')}
                                  />
                                )}
                                {fieldErrors[`${errPrefix}.escalation_user_id`] && (
                                  <p
                                    id={`step-${idx}-escalation-user-error`}
                                    role="alert"
                                    className="text-xs text-destructive"
                                  >
                                    {fieldErrors[`${errPrefix}.escalation_user_id`]}
                                  </p>
                                )}
                              </div>
                            )}
                          </div>
                        </CardContent>
                      </Card>
                    )
                  })}
                </div>
              </div>
            </div>

            <DialogFooter className="border-t pt-4">
              <Button type="button" variant="outline" onClick={closeEditor} disabled={saving}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={saving}>
                {saving ? t('common.saving') : t('common.save')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Delete Confirmation Dialog */}
      <Dialog
        open={Boolean(deleteTarget)}
        onOpenChange={(open) => (!open && !deleting ? setDeleteTarget(null) : undefined)}
      >
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t('approvals.rules.delete')}</DialogTitle>
            <DialogDescription>
              {deleteTarget
                ? l(
                    `Hapus aturan "${deleteTarget.name}"? Pengajuan yang sudah berjalan tetap menggunakan snapshot tahapan sebelumnya.`,
                    `Delete rule "${deleteTarget.name}"? Existing in-flight requests will keep their saved step snapshot.`,
                  )
                : ''}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => setDeleteTarget(null)}
              disabled={deleting}
            >
              {t('common.cancel')}
            </Button>
            <Button type="button" variant="destructive" onClick={handleDelete} disabled={deleting}>
              {deleting ? t('common.deleting') : t('common.delete')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  )
}
