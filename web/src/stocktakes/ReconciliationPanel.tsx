import { useEffect, useState } from 'react'
import {
  AlertCircle,
  ArrowRight,
  CheckCircle2,
  ExternalLink,
  Info,
  Pencil,
  RefreshCw,
  Save,
} from 'lucide-react'

import { categoryApi, type Category } from '@/categories/api'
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
import { Textarea } from '@/components/ui/textarea'
import { useToast } from '@/components/ui/toast'
import { useT } from '@/i18n'
import { cn } from '@/lib/utils'
import { locationApi, type Location } from '@/locations/api'
import { orgApi, type Department } from '@/org/api'
import { Link } from '@/shell/router'
import { configApi, type Condition } from '@/tenantconfig/api'

import {
  allowedActionsForFinding,
  DAMAGE_URGENCIES,
  FINDING_TYPES,
  findingBadgeVariant,
  formatDamageUrgency,
  formatFindingType,
  formatProposedAction,
  stocktakeApi,
  stocktakeErrorMessage,
  type DamageUrgency,
  type FindingType,
  type ProposedAction,
  type ReconciliationItem,
  type ReconciliationSummary,
  type StocktakeDetail,
} from './api'

const NONE_VALUE = '__none__'

const EMPTY_SUMMARY: ReconciliationSummary = {
  total_matched: 0,
  total_moved: 0,
  total_missing: 0,
  total_unregistered: 0,
  total_condition_diff: 0,
  total_actionable: 0,
}

function summaryCountForFinding(summary: ReconciliationSummary, finding: FindingType): number {
  switch (finding) {
    case 'SESUAI':
      return summary.total_matched
    case 'PINDAH_LOKASI':
      return summary.total_moved
    case 'TIDAK_DITEMUKAN':
      return summary.total_missing
    case 'TIDAK_TERDAFTAR':
      return summary.total_unregistered
    case 'KONDISI_BERBEDA':
      return summary.total_condition_diff
  }
}

function summaryPillTone(finding: FindingType, active: boolean): string {
  switch (finding) {
    case 'SESUAI':
      return active
        ? 'border-[var(--status-success-fg)] bg-[var(--status-success-bg)] text-[var(--status-success-fg)] ring-1 ring-[var(--status-success-fg)]'
        : 'border-[var(--status-success-border)] bg-[var(--status-success-bg)] text-[var(--status-success-fg)] hover:border-[var(--status-success-fg)]'
    case 'PINDAH_LOKASI':
      return active
        ? 'border-[var(--status-info-fg)] bg-[var(--status-info-bg)] text-[var(--status-info-fg)] ring-1 ring-[var(--status-info-fg)]'
        : 'border-[var(--status-info-border)] bg-[var(--status-info-bg)] text-[var(--status-info-fg)] hover:border-[var(--status-info-fg)]'
    case 'TIDAK_DITEMUKAN':
      return active
        ? 'border-[var(--status-danger-fg)] bg-[var(--status-danger-bg)] text-[var(--status-danger-fg)] ring-1 ring-[var(--status-danger-fg)]'
        : 'border-[var(--status-danger-border)] bg-[var(--status-danger-bg)] text-[var(--status-danger-fg)] hover:border-[var(--status-danger-fg)]'
    case 'TIDAK_TERDAFTAR':
      return active
        ? 'border-[var(--status-warning-fg)] bg-[var(--status-warning-bg)] text-[var(--status-warning-fg)] ring-1 ring-[var(--status-warning-fg)]'
        : 'border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] text-[var(--status-warning-fg)] hover:border-[var(--status-warning-fg)]'
    case 'KONDISI_BERBEDA':
      return active
        ? 'border-primary bg-[var(--accent)] text-primary ring-1 ring-primary'
        : 'border-[var(--accent-border,var(--border))] bg-[var(--accent)] text-primary hover:border-primary'
  }
}

function strFromPayload(payload: Record<string, unknown> | null | undefined, key: string): string {
  if (!payload) return ''
  const v = payload[key]
  return typeof v === 'string' ? v.trim() : ''
}

function isRegisterAssetIncomplete(item: ReconciliationItem, detail: StocktakeDetail): boolean {
  if (item.proposed_action !== 'REGISTER_ASSET') return false
  const p = item.proposed_payload ?? {}
  const name = strFromPayload(p, 'name')
  const categoryId = strFromPayload(p, 'category_id')
  const departmentId = strFromPayload(p, 'department_id')
  const locationId =
    strFromPayload(p, 'location_id') || item.observed_location_id || detail.location_id || ''
  return !name || !categoryId || !departmentId || !locationId
}

interface ProposalDraft {
  proposed_action: ProposedAction
  resolution_notes: string
  regName: string
  regCategoryId: string
  regDepartmentId: string
  regLocationId: string
  regConditionId: string
  dmgTitle: string
  dmgUrgency: DamageUrgency
}

function buildDraft(
  item: ReconciliationItem,
  detail: StocktakeDetail,
  overrideAction?: ProposedAction,
): ProposalDraft {
  const p = item.proposed_payload ?? {}
  const rawUrgency = strFromPayload(p, 'urgency').toUpperCase()
  const urgency: DamageUrgency = (DAMAGE_URGENCIES as readonly string[]).includes(rawUrgency)
    ? (rawUrgency as DamageUrgency)
    : 'MEDIUM'

  return {
    proposed_action: overrideAction ?? item.proposed_action,
    resolution_notes: item.resolution_notes ?? '',
    regName: strFromPayload(p, 'name'),
    regCategoryId: strFromPayload(p, 'category_id') || detail.category_id || '',
    regDepartmentId: strFromPayload(p, 'department_id'),
    regLocationId:
      strFromPayload(p, 'location_id') || item.observed_location_id || detail.location_id || '',
    regConditionId: strFromPayload(p, 'condition_id') || item.observed_condition_id || '',
    dmgTitle: strFromPayload(p, 'title'),
    dmgUrgency: urgency,
  }
}

export interface ReconciliationPanelProps {
  detail: StocktakeDetail
  token: string
  canManage: boolean
  reloadSeq: number
  onNavigateAway?: () => void
  onItemUpdated?: () => void
}

export function ReconciliationPanel({
  detail,
  token,
  canManage,
  reloadSeq,
  onNavigateAway,
  onItemUpdated,
}: ReconciliationPanelProps) {
  const { locale, t, formatDate } = useT()
  const { toast } = useToast()

  const [findingFilter, setFindingFilter] = useState<FindingType | ''>('')
  const [localReload, setLocalReload] = useState(0)
  const [listState, setListState] = useState<{
    loaded: boolean
    items: ReconciliationItem[]
    total: number
    summary: ReconciliationSummary
    error: unknown
  }>({
    loaded: false,
    items: [],
    total: 0,
    summary: EMPTY_SUMMARY,
    error: null,
  })

  // Reference data for REGISTER_ASSET proposals
  const [categories, setCategories] = useState<Category[]>([])
  const [departments, setDepartments] = useState<Department[]>([])
  const [locations, setLocations] = useState<Location[]>([])
  const [conditions, setConditions] = useState<Condition[]>([])

  // Active inline editor state (one row at a time)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [draft, setDraft] = useState<ProposalDraft | null>(null)
  const [draftErrors, setDraftErrors] = useState<Record<string, string>>({})
  const [savingId, setSavingId] = useState<string | null>(null)

  const canEdit = canManage && detail.status === 'REKONSILIASI'

  // Fetch reconciliation items & summary
  useEffect(() => {
    const ctrl = new AbortController()
    stocktakeApi
      .listReconciliations(
        token,
        detail.id,
        { finding_type: findingFilter || undefined, limit: 100, offset: 0 },
        ctrl.signal,
      )
      .then((res) => {
        if (!ctrl.signal.aborted) {
          setListState({
            loaded: true,
            items: res.items,
            total: res.total,
            summary: res.summary,
            error: null,
          })
        }
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        if (!ctrl.signal.aborted) {
          setListState((prev) => ({ ...prev, loaded: true, error: err }))
        }
      })
    return () => ctrl.abort()
  }, [token, detail.id, detail.status, detail.version, findingFilter, reloadSeq, localReload])

  // Load reference data when editable
  useEffect(() => {
    if (!canEdit) return
    const ctrl = new AbortController()

    categoryApi
      .list(token, ctrl.signal)
      .then((list) => {
        if (!ctrl.signal.aborted) {
          setCategories(list.filter((c) => c.is_active).sort((a, b) => a.name.localeCompare(b.name)))
        }
      })
      .catch(() => {})

    if (detail.company_id) {
      orgApi
        .listDepartments(token, detail.company_id, ctrl.signal)
        .then((list) => {
          if (!ctrl.signal.aborted) {
            setDepartments(
              list.filter((d) => d.is_active).sort((a, b) => a.name.localeCompare(b.name)),
            )
          }
        })
        .catch(() => {})
    }

    if (detail.site_id) {
      locationApi
        .list(token, detail.site_id, ctrl.signal)
        .then((list) => {
          if (!ctrl.signal.aborted) {
            setLocations(
              list.filter((l) => l.is_active).sort((a, b) => a.name.localeCompare(b.name)),
            )
          }
        })
        .catch(() => {})
    }

    configApi
      .listConditions(token, ctrl.signal)
      .then((list) => {
        if (!ctrl.signal.aborted) {
          setConditions(
            list.filter((c) => c.is_active).sort((a, b) => a.severity - b.severity),
          )
        }
      })
      .catch(() => {})

    return () => ctrl.abort()
  }, [canEdit, token, detail.company_id, detail.site_id])

  const openEditor = (item: ReconciliationItem, overrideAction?: ProposedAction) => {
    setEditingId(item.id)
    setDraft(buildDraft(item, detail, overrideAction))
    setDraftErrors({})
  }

  const closeEditor = () => {
    setEditingId(null)
    setDraft(null)
    setDraftErrors({})
  }

  const handleSaveProposal = async (item: ReconciliationItem) => {
    if (!draft || savingId) return

    const errs: Record<string, string> = {}
    let proposedPayload: Record<string, unknown> = {}

    if (draft.proposed_action === 'REGISTER_ASSET') {
      if (!draft.regName.trim()) {
        errs.regName = t('stocktakes.reconcile.errRegNameRequired')
      }
      if (!draft.regCategoryId) {
        errs.regCategoryId = t('stocktakes.reconcile.errRegCategoryRequired')
      }
      if (!draft.regDepartmentId) {
        errs.regDepartmentId = t('stocktakes.reconcile.errRegDepartmentRequired')
      }
      if (!draft.regLocationId) {
        errs.regLocationId = t('stocktakes.reconcile.errRegLocationRequired')
      }
      proposedPayload = {
        name: draft.regName.trim(),
        category_id: draft.regCategoryId,
        department_id: draft.regDepartmentId,
        location_id: draft.regLocationId,
        ...(draft.regConditionId ? { condition_id: draft.regConditionId } : {}),
      }
    } else if (draft.proposed_action === 'CREATE_DAMAGE_REPORT') {
      proposedPayload = {
        urgency: draft.dmgUrgency,
        ...(draft.dmgTitle.trim() ? { title: draft.dmgTitle.trim() } : {}),
      }
    }

    if (Object.keys(errs).length > 0) {
      setDraftErrors(errs)
      return
    }

    setSavingId(item.id)
    setDraftErrors({})
    try {
      const updated = await stocktakeApi.updateReconciliation(token, detail.id, item.id, {
        proposed_action: draft.proposed_action,
        resolution_notes: draft.resolution_notes.trim() || undefined,
        proposed_payload: proposedPayload,
      })
      setListState((prev) => ({
        ...prev,
        items: prev.items.map((row) => (row.id === updated.id ? updated : row)),
      }))
      closeEditor()
      toast({
        title: t('stocktakes.toast.proposalSavedTitle'),
        description: t('stocktakes.toast.proposalSavedDesc', {
          code: updated.asset_code || updated.scanned_code,
        }),
        variant: 'success',
      })
      setLocalReload((n) => n + 1)
      onItemUpdated?.()
    } catch (err) {
      const msg = stocktakeErrorMessage(err, locale)
      toast({
        title: t('stocktakes.toast.proposalSaveFailTitle'),
        description: msg,
        variant: 'danger',
      })
    } finally {
      setSavingId(null)
    }
  }

  const summary = listState.summary
  const totalAll =
    summary.total_matched +
    summary.total_moved +
    summary.total_missing +
    summary.total_unregistered +
    summary.total_condition_diff

  return (
    <div className="space-y-4" data-testid="reconciliation-panel">
      {/* ADR-0012 notice */}
      {(detail.status === 'REKONSILIASI' || detail.status === 'MENUNGGU_APPROVAL') && (
        <div
          role="note"
          data-testid="reconciliation-adr-notice"
          className="flex flex-col gap-3 rounded-lg border border-[var(--status-info-border)] bg-[var(--status-info-bg)] px-3.5 py-3 text-[var(--status-info-fg)] sm:flex-row sm:items-center sm:justify-between"
        >
          <div className="flex items-start gap-2.5">
            <Info className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
            <p className="text-xs font-medium leading-relaxed">
              {detail.status === 'MENUNGGU_APPROVAL'
                ? t('stocktakes.reconcile.pendingApprovalNotice')
                : t('stocktakes.reconcile.adrNotice')}
            </p>
          </div>
          {detail.status === 'MENUNGGU_APPROVAL' && (
            <Button
              asChild
              size="sm"
              variant="outline"
              className="min-h-11 shrink-0 border-[var(--status-info-fg)] bg-card text-[var(--status-info-fg)] hover:bg-card/90 sm:min-h-8"
            >
              <Link to="/approval" onNavigate={onNavigateAway} className="no-underline">
                <ExternalLink className="size-3.5" aria-hidden="true" />
                {t('stocktakes.reconcile.viewApprovalInbox')}
              </Link>
            </Button>
          )}
        </div>
      )}

      {/* Summary pills / filter buttons for all 5 finding types */}
      <div
        role="group"
        aria-label={t('stocktakes.reconcile.summaryAria')}
        data-testid="reconciliation-summary"
        className="flex flex-wrap gap-2"
      >
        <button
          type="button"
          aria-pressed={findingFilter === ''}
          onClick={() => {
            setListState((prev) => ({ ...prev, loaded: false }))
            setFindingFilter('')
          }}
          data-testid="finding-filter-ALL"
          className={cn(
            'inline-flex min-h-11 items-center gap-2 rounded-md border px-3 py-1.5 text-xs font-semibold transition-colors sm:min-h-9',
            findingFilter === ''
              ? 'border-foreground bg-foreground text-background'
              : 'border-border bg-card text-foreground hover:bg-muted/60',
          )}
        >
          <span>{t('stocktakes.reconcile.filterAll')}</span>
          <span className="font-mono tabular-nums">{totalAll}</span>
        </button>

        {FINDING_TYPES.map((ft) => {
          const count = summaryCountForFinding(summary, ft)
          const active = findingFilter === ft
          return (
            <button
              key={ft}
              type="button"
              aria-pressed={active}
              data-testid={`finding-filter-${ft}`}
              onClick={() => {
                setListState((prev) => ({ ...prev, loaded: false }))
                setFindingFilter(active ? '' : ft)
              }}
              className={cn(
                'inline-flex min-h-11 items-center gap-2 rounded-md border px-3 py-1.5 text-xs font-semibold transition-colors sm:min-h-9',
                summaryPillTone(ft, active),
              )}
            >
              <span>{formatFindingType(ft, locale)}</span>
              <span className="font-mono tabular-nums">{count}</span>
            </button>
          )
        })}
      </div>

      {/* Findings list */}
      {!listState.loaded ? (
        <div
          className="space-y-2"
          role="status"
          aria-label={t('stocktakes.reconcile.loading')}
        >
          <Skeleton className="h-16 w-full" />
          <Skeleton className="h-16 w-full" />
          <Skeleton className="h-16 w-full" />
        </div>
      ) : listState.error ? (
        <Alert variant="destructive">
          <AlertCircle className="size-4" aria-hidden="true" />
          <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
            <span>{stocktakeErrorMessage(listState.error, locale)}</span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="min-h-11 sm:min-h-8"
              onClick={() => {
                setListState((prev) => ({ ...prev, loaded: false, error: null }))
                setLocalReload((n) => n + 1)
              }}
            >
              <RefreshCw className="size-3.5" aria-hidden="true" />
              {t('common.retry')}
            </Button>
          </AlertDescription>
        </Alert>
      ) : listState.items.length === 0 ? (
        <p className="rounded-lg border border-border bg-muted/20 py-6 text-center text-xs text-muted-foreground">
          {t('stocktakes.reconcile.empty')}
        </p>
      ) : (
        <ul
          className="divide-y divide-[var(--border-subtle)] rounded-lg border border-border bg-card"
          data-testid="reconciliation-list"
        >
          {listState.items.map((item) => {
            const isEditing = editingId === item.id && draft !== null
            const itemCode = item.asset_code || item.scanned_code
            const allowedActions = allowedActionsForFinding(item.finding_type)
            const editableRow = canEdit && item.finding_type !== 'SESUAI'
            const incompleteReg =
              detail.status === 'REKONSILIASI' && isRegisterAssetIncomplete(item, detail)

            const appliedAssetCode = strFromPayload(item.applied_result, 'asset_code')
            const appliedDamageCode =
              strFromPayload(item.applied_result, 'request_no') ||
              strFromPayload(item.applied_result, 'report_no') ||
              strFromPayload(item.applied_result, 'work_request_no')

            const showLocationDiff =
              item.finding_type === 'PINDAH_LOKASI' ||
              Boolean(item.expected_location_name && item.observed_location_name && item.expected_location_id !== item.observed_location_id) ||
              (item.finding_type === 'TIDAK_TERDAFTAR' && Boolean(item.observed_location_name))

            const showConditionDiff =
              item.finding_type === 'KONDISI_BERBEDA' ||
              Boolean(
                item.expected_condition_name &&
                  item.observed_condition_name &&
                  item.expected_condition_id !== item.observed_condition_id,
              )

            return (
              <li
                key={item.id}
                data-testid={`reconciliation-item-${item.id}`}
                className="space-y-3 p-3.5"
              >
                <div className="flex flex-col gap-2.5 sm:flex-row sm:items-start sm:justify-between">
                  <div className="min-w-0 flex-1 space-y-1.5">
                    {/* Header line: code, name, finding badge */}
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="break-all font-mono text-xs font-semibold text-foreground tabular-nums">
                        {itemCode}
                      </span>
                      {item.asset_name && (
                        <span className="truncate text-xs font-medium text-foreground">
                          · {item.asset_name}
                        </span>
                      )}
                      <Badge variant={findingBadgeVariant(item.finding_type)}>
                        {formatFindingType(item.finding_type, locale)}
                      </Badge>
                      {incompleteReg && (
                        <Badge variant="warning">
                          {t('stocktakes.reconcile.incompleteBadge')}
                        </Badge>
                      )}
                    </div>

                    {/* Expected -> Observed diffs */}
                    <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
                      {showLocationDiff && (
                        <span className="inline-flex flex-wrap items-center gap-1">
                          <span className="font-medium text-foreground">
                            {t('stocktakes.reconcile.locationDiff')}:
                          </span>
                          <span>
                            {item.expected_location_name || t('stocktakes.reconcile.unspecified')}
                          </span>
                          <ArrowRight className="size-3 shrink-0" aria-hidden="true" />
                          <span className="font-medium text-foreground">
                            {item.observed_location_name || t('stocktakes.reconcile.unspecified')}
                          </span>
                        </span>
                      )}
                      {showConditionDiff && (
                        <span className="inline-flex flex-wrap items-center gap-1">
                          <span className="font-medium text-foreground">
                            {t('stocktakes.reconcile.conditionDiff')}:
                          </span>
                          <span>
                            {item.expected_condition_name || t('stocktakes.reconcile.unspecified')}
                          </span>
                          <ArrowRight className="size-3 shrink-0" aria-hidden="true" />
                          <span className="font-medium text-foreground">
                            {item.observed_condition_name || t('stocktakes.reconcile.unspecified')}
                          </span>
                        </span>
                      )}
                    </div>

                    {/* Current proposed action & applied status */}
                    <div className="flex flex-wrap items-center gap-2 pt-0.5">
                      <Badge
                        variant={
                          item.proposed_action === 'IGNORE' || item.proposed_action === 'NONE'
                            ? 'neutral'
                            : 'secondary'
                        }
                      >
                        {formatProposedAction(item.proposed_action, locale)}
                      </Badge>

                      {item.applied_at && (
                        <Badge variant="success">
                          <CheckCircle2 className="mr-1 size-3" aria-hidden="true" />
                          {t('stocktakes.reconcile.appliedBadge')} · {formatDate(item.applied_at)}
                        </Badge>
                      )}

                      {appliedAssetCode && (
                        <span className="font-mono text-[11px] text-muted-foreground tabular-nums">
                          {t('stocktakes.reconcile.appliedAssetCode', { code: appliedAssetCode })}
                        </span>
                      )}
                      {appliedDamageCode && (
                        <span className="font-mono text-[11px] text-muted-foreground tabular-nums">
                          {t('stocktakes.reconcile.appliedDamageCode', { code: appliedDamageCode })}
                        </span>
                      )}
                    </div>

                    {item.resolution_notes && !isEditing && (
                      <p className="text-xs text-muted-foreground">{item.resolution_notes}</p>
                    )}
                  </div>

                  {/* Inline action selector & edit button when REKONSILIASI */}
                  {editableRow && !isEditing && (
                    <div className="flex flex-wrap items-center gap-2 sm:shrink-0">
                      <Select
                        value={item.proposed_action}
                        onValueChange={(next) => openEditor(item, next as ProposedAction)}
                      >
                        <SelectTrigger
                          aria-label={`${t('stocktakes.reconcile.proposedActionLabel')} ${itemCode}`}
                          className="min-h-11 w-full min-w-[11rem] text-xs sm:min-h-9 sm:w-48"
                        >
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {allowedActions.map((act) => (
                            <SelectItem key={act} value={act}>
                              {formatProposedAction(act, locale)}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        onClick={() => openEditor(item)}
                        className="min-h-11 sm:min-h-9"
                      >
                        <Pencil className="size-3.5" aria-hidden="true" />
                        {t('stocktakes.reconcile.editProposal')}
                      </Button>
                    </div>
                  )}
                </div>

                {/* Expanded inline proposal editor */}
                {isEditing && draft && (
                  <div
                    data-testid={`reconciliation-editor-${item.id}`}
                    className="space-y-3 rounded-md border border-border bg-muted/25 p-3.5"
                  >
                    <div className="space-y-1.5">
                      <Label htmlFor={`rec-action-${item.id}`}>
                        {t('stocktakes.reconcile.proposedActionLabel')}
                      </Label>
                      <Select
                        value={draft.proposed_action}
                        onValueChange={(next) => {
                          setDraft((prev) =>
                            prev ? { ...prev, proposed_action: next as ProposedAction } : prev,
                          )
                          setDraftErrors({})
                        }}
                      >
                        <SelectTrigger
                          id={`rec-action-${item.id}`}
                          className="min-h-11 w-full bg-card sm:min-h-9 sm:max-w-xs"
                        >
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {allowedActions.map((act) => (
                            <SelectItem key={act} value={act}>
                              {formatProposedAction(act, locale)}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>

                    {/* REGISTER_ASSET fields */}
                    {draft.proposed_action === 'REGISTER_ASSET' && (
                      <div className="grid gap-3 sm:grid-cols-2">
                        <div className="space-y-1.5 sm:col-span-2">
                          <Label htmlFor={`rec-reg-name-${item.id}`}>
                            {t('stocktakes.reconcile.regNameLabel')}
                            <FieldRequirement required />
                          </Label>
                          <Input
                            id={`rec-reg-name-${item.id}`}
                            value={draft.regName}
                            onChange={(e) => {
                              setDraft((prev) =>
                                prev ? { ...prev, regName: e.target.value } : prev,
                              )
                              setDraftErrors((prev) => {
                                const next = { ...prev }
                                delete next.regName
                                return next
                              })
                            }}
                            placeholder={t('stocktakes.reconcile.regNamePlaceholder')}
                            aria-invalid={Boolean(draftErrors.regName)}
                            className="min-h-11 bg-card text-base sm:min-h-9 sm:text-sm"
                          />
                          {draftErrors.regName && (
                            <p role="alert" className="text-xs text-destructive">
                              {draftErrors.regName}
                            </p>
                          )}
                        </div>

                        <div className="space-y-1.5">
                          <Label htmlFor={`rec-reg-cat-${item.id}`}>
                            {t('stocktakes.reconcile.regCategoryLabel')}
                            <FieldRequirement required />
                          </Label>
                          <Select
                            value={draft.regCategoryId}
                            onValueChange={(v) => {
                              setDraft((prev) => (prev ? { ...prev, regCategoryId: v } : prev))
                              setDraftErrors((prev) => {
                                const next = { ...prev }
                                delete next.regCategoryId
                                return next
                              })
                            }}
                          >
                            <SelectTrigger
                              id={`rec-reg-cat-${item.id}`}
                              aria-invalid={Boolean(draftErrors.regCategoryId)}
                              className="min-h-11 w-full bg-card sm:min-h-9"
                            >
                              <SelectValue
                                placeholder={t('stocktakes.reconcile.regCategoryPlaceholder')}
                              />
                            </SelectTrigger>
                            <SelectContent>
                              {categories.map((cat) => (
                                <SelectItem key={cat.id} value={cat.id}>
                                  {cat.code} · {cat.name}
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                          {draftErrors.regCategoryId && (
                            <p role="alert" className="text-xs text-destructive">
                              {draftErrors.regCategoryId}
                            </p>
                          )}
                        </div>

                        <div className="space-y-1.5">
                          <Label htmlFor={`rec-reg-dept-${item.id}`}>
                            {t('stocktakes.reconcile.regDepartmentLabel')}
                            <FieldRequirement required />
                          </Label>
                          <Select
                            value={draft.regDepartmentId}
                            onValueChange={(v) => {
                              setDraft((prev) => (prev ? { ...prev, regDepartmentId: v } : prev))
                              setDraftErrors((prev) => {
                                const next = { ...prev }
                                delete next.regDepartmentId
                                return next
                              })
                            }}
                          >
                            <SelectTrigger
                              id={`rec-reg-dept-${item.id}`}
                              aria-invalid={Boolean(draftErrors.regDepartmentId)}
                              className="min-h-11 w-full bg-card sm:min-h-9"
                            >
                              <SelectValue
                                placeholder={t('stocktakes.reconcile.regDepartmentPlaceholder')}
                              />
                            </SelectTrigger>
                            <SelectContent>
                              {departments.map((dept) => (
                                <SelectItem key={dept.id} value={dept.id}>
                                  {dept.code} · {dept.name}
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                          {draftErrors.regDepartmentId && (
                            <p role="alert" className="text-xs text-destructive">
                              {draftErrors.regDepartmentId}
                            </p>
                          )}
                        </div>

                        <div className="space-y-1.5">
                          <Label htmlFor={`rec-reg-loc-${item.id}`}>
                            {t('stocktakes.reconcile.regLocationLabel')}
                            <FieldRequirement required />
                          </Label>
                          <Select
                            value={draft.regLocationId}
                            onValueChange={(v) => {
                              setDraft((prev) => (prev ? { ...prev, regLocationId: v } : prev))
                              setDraftErrors((prev) => {
                                const next = { ...prev }
                                delete next.regLocationId
                                return next
                              })
                            }}
                          >
                            <SelectTrigger
                              id={`rec-reg-loc-${item.id}`}
                              aria-invalid={Boolean(draftErrors.regLocationId)}
                              className="min-h-11 w-full bg-card sm:min-h-9"
                            >
                              <SelectValue
                                placeholder={t('stocktakes.reconcile.regLocationPlaceholder')}
                              />
                            </SelectTrigger>
                            <SelectContent>
                              {locations.map((loc) => (
                                <SelectItem key={loc.id} value={loc.id}>
                                  {loc.code} · {loc.name}
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                          {draftErrors.regLocationId && (
                            <p role="alert" className="text-xs text-destructive">
                              {draftErrors.regLocationId}
                            </p>
                          )}
                        </div>

                        <div className="space-y-1.5">
                          <Label htmlFor={`rec-reg-cond-${item.id}`}>
                            {t('stocktakes.reconcile.regConditionLabel')}
                            <FieldRequirement />
                          </Label>
                          <Select
                            value={draft.regConditionId || NONE_VALUE}
                            onValueChange={(v) =>
                              setDraft((prev) =>
                                prev ? { ...prev, regConditionId: v === NONE_VALUE ? '' : v } : prev,
                              )
                            }
                          >
                            <SelectTrigger
                              id={`rec-reg-cond-${item.id}`}
                              className="min-h-11 w-full bg-card sm:min-h-9"
                            >
                              <SelectValue
                                placeholder={t('stocktakes.reconcile.regConditionPlaceholder')}
                              />
                            </SelectTrigger>
                            <SelectContent>
                              <SelectItem value={NONE_VALUE}>
                                {t('stocktakes.reconcile.unspecified')}
                              </SelectItem>
                              {conditions.map((cond) => (
                                <SelectItem key={cond.id} value={cond.id}>
                                  {cond.name}
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                        </div>
                      </div>
                    )}

                    {/* CREATE_DAMAGE_REPORT fields */}
                    {draft.proposed_action === 'CREATE_DAMAGE_REPORT' && (
                      <div className="grid gap-3 sm:grid-cols-2">
                        <div className="space-y-1.5">
                          <Label htmlFor={`rec-dmg-title-${item.id}`}>
                            {t('stocktakes.reconcile.dmgTitleLabel')}
                            <FieldRequirement />
                          </Label>
                          <Input
                            id={`rec-dmg-title-${item.id}`}
                            value={draft.dmgTitle}
                            onChange={(e) =>
                              setDraft((prev) =>
                                prev ? { ...prev, dmgTitle: e.target.value } : prev,
                              )
                            }
                            placeholder={t('stocktakes.reconcile.dmgTitlePlaceholder')}
                            className="min-h-11 bg-card text-base sm:min-h-9 sm:text-sm"
                          />
                        </div>

                        <div className="space-y-1.5">
                          <Label htmlFor={`rec-dmg-urgency-${item.id}`}>
                            {t('stocktakes.reconcile.dmgUrgencyLabel')}
                          </Label>
                          <Select
                            value={draft.dmgUrgency}
                            onValueChange={(v) =>
                              setDraft((prev) =>
                                prev ? { ...prev, dmgUrgency: v as DamageUrgency } : prev,
                              )
                            }
                          >
                            <SelectTrigger
                              id={`rec-dmg-urgency-${item.id}`}
                              className="min-h-11 w-full bg-card sm:min-h-9"
                            >
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                              {DAMAGE_URGENCIES.map((u) => (
                                <SelectItem key={u} value={u}>
                                  {formatDamageUrgency(u, locale)}
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                        </div>
                      </div>
                    )}

                    {/* Resolution notes */}
                    <div className="space-y-1.5">
                      <Label htmlFor={`rec-notes-${item.id}`}>
                        {t('stocktakes.reconcile.notesLabel')}
                        <FieldRequirement />
                      </Label>
                      <Textarea
                        id={`rec-notes-${item.id}`}
                        rows={2}
                        value={draft.resolution_notes}
                        onChange={(e) =>
                          setDraft((prev) =>
                            prev ? { ...prev, resolution_notes: e.target.value } : prev,
                          )
                        }
                        placeholder={t('stocktakes.reconcile.notesPlaceholder')}
                        className="bg-card"
                      />
                    </div>

                    <div className="flex flex-wrap items-center justify-end gap-2 pt-1">
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        disabled={savingId === item.id}
                        onClick={closeEditor}
                        className="min-h-11 sm:min-h-9"
                      >
                        {t('stocktakes.reconcile.cancelEdit')}
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        disabled={savingId === item.id}
                        onClick={() => void handleSaveProposal(item)}
                        className="min-h-11 sm:min-h-9"
                      >
                        <Save className="size-3.5" aria-hidden="true" />
                        {savingId === item.id
                          ? t('stocktakes.reconcile.savingProposal')
                          : t('stocktakes.reconcile.saveProposal')}
                      </Button>
                    </div>
                  </div>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}
