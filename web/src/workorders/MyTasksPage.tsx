import { useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { Play, RefreshCw, Wrench } from 'lucide-react'

import { LoadStatus } from '@/components/load'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useToast } from '@/components/ui/toast'
import { useLoad } from '@/components/useLoad'
import { useT } from '@/i18n'
import { cn } from '@/lib/utils'
import { ApiError } from '@/org/api'
import { useIsMobile } from '@/shell/hooks'
import { usePermissions } from '@/shell/permState'
import { RouterContext } from '@/shell/routerContext'

import {
  formatWOPriority,
  formatWOStatus,
  formatWOType,
  woPriorityBadgeVariant,
  workOrderApi,
  workOrderErrorMessage,
  woStatusBadgeVariant,
  type WorkOrderDetail,
  type WorkOrderStatus,
  type WorkOrderSummary,
} from './api'
import { WorkOrderExecuteView } from './WorkOrderExecuteView'

type TaskStatusFilter = 'ALL' | 'DIKERJAKAN' | 'DIJADWALKAN' | 'DITUNDA'

const QUEUE_STATUSES: readonly WorkOrderStatus[] = ['DIKERJAKAN', 'DIJADWALKAN', 'DITUNDA']

const STATUS_RANK: Record<string, number> = {
  DIKERJAKAN: 0,
  DIJADWALKAN: 1,
  DITUNDA: 2,
}

export function MyTasksPage({ token }: { token: string }) {
  const { locale, t } = useT()
  const { toast } = useToast()
  const isMobile = useIsMobile()
  const perms = usePermissions()
  const router = useContext(RouterContext)

  const canExecute = perms.status === 'ready' && perms.held.has('wo.execute')

  const currentSearch = router?.search ?? window.location.search

  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const localeRef = useRef(locale)
  useEffect(() => {
    localeRef.current = locale
  }, [locale])

  const actionAbortRef = useRef<AbortController | null>(null)
  useEffect(() => {
    return () => {
      actionAbortRef.current?.abort()
    }
  }, [])

  const [statusFilter, setStatusFilter] = useState<TaskStatusFilter>('ALL')
  const [startingWoId, setStartingWoId] = useState<string | null>(null)
  const [executingWoId, setExecutingWoId] = useState<string | null>(() =>
    new URLSearchParams(currentSearch).get('execute'),
  )
  const [executingInitial, setExecutingInitial] = useState<WorkOrderDetail | null>(null)

  const pushExecuteParam = useCallback(
    (woId: string) => {
      const params = new URLSearchParams(router?.search ?? window.location.search)
      if (params.get('execute') !== woId) {
        params.set('execute', woId)
        const next = `/tugas?${params.toString()}`
        if (router) router.go(next)
        else window.history.pushState({}, '', next)
      }
    },
    [router],
  )

  const clearExecuteParam = useCallback(() => {
    const params = new URLSearchParams(router?.search ?? window.location.search)
    if (!params.has('execute')) return
    params.delete('execute')
    const qs = params.toString()
    const next = qs ? `/tugas?${qs}` : '/tugas'
    if (router) router.go(next, { replace: true })
    else window.history.replaceState({}, '', next)
  }, [router])

  // Keep executingWoId in sync with URL ?execute= (supports mobile Back and header navigation)
  useEffect(() => {
    const syncFromSearch = (searchStr: string) => {
      const urlExec = new URLSearchParams(searchStr).get('execute')
      setExecutingWoId((prev) => {
        if (prev === urlExec) return prev
        if (!urlExec) setExecutingInitial(null)
        return urlExec
      })
    }

    syncFromSearch(currentSearch)

    if (!router) {
      const onPopState = () => syncFromSearch(window.location.search)
      window.addEventListener('popstate', onPopState)
      return () => window.removeEventListener('popstate', onPopState)
    }
  }, [currentSearch, router])

  const fetcher = useCallback(
    async (signal: AbortSignal) => {
      if (statusFilter === 'ALL') {
        const pages = await Promise.all(
          QUEUE_STATUSES.map((st) =>
            workOrderApi.list(getToken(), { status: st, limit: 100 }, signal),
          ),
        )
        const seen = new Set<string>()
        const merged: WorkOrderSummary[] = []
        for (const page of pages) {
          for (const item of page.items) {
            if (!seen.has(item.id)) {
              seen.add(item.id)
              merged.push(item)
            }
          }
        }
        return merged
      }
      const res = await workOrderApi.list(
        getToken(),
        {
          status: statusFilter,
          limit: 100,
        },
        signal,
      )
      return res.items
    },
    [statusFilter, getToken],
  )

  const [state, reload] = useLoad(fetcher)

  const items = useMemo<WorkOrderSummary[]>(() => {
    if (state.kind !== 'ok') return []
    const allowed = statusFilter === 'ALL' ? QUEUE_STATUSES : [statusFilter]
    return state.data
      .filter((wo) => allowed.includes(wo.status))
      .sort((a, b) => (STATUS_RANK[a.status] ?? 9) - (STATUS_RANK[b.status] ?? 9))
  }, [state, statusFilter])

  const handleStartAndExecute = async (wo: WorkOrderSummary) => {
    if (!canExecute || startingWoId) return
    actionAbortRef.current?.abort()
    const ctrl = new AbortController()
    actionAbortRef.current = ctrl
    setStartingWoId(wo.id)
    try {
      const updated = await workOrderApi.transition(
        getToken(),
        wo.id,
        {
          target_status: 'DIKERJAKAN',
          version: wo.version,
        },
        ctrl.signal,
      )
      if (ctrl.signal.aborted) return
      toast({
        title: t('wo.toast.transitionSuccessTitle'),
        description: t('wo.toast.transitionSuccessDesc', {
          woNo: updated.wo_no,
          status: formatWOStatus(updated.status, localeRef.current),
        }),
        variant: 'success',
      })
      setExecutingInitial(updated)
      setExecutingWoId(updated.id)
      pushExecuteParam(updated.id)
    } catch (err) {
      if (ctrl.signal.aborted || (err instanceof DOMException && err.name === 'AbortError')) return
      if (
        err instanceof ApiError &&
        err.status === 409 &&
        (err.code === 'version_conflict' || err.code === 'invalid_status')
      ) {
        reload()
      }
      toast({
        title: t('wo.toast.transitionFailTitle'),
        description: workOrderErrorMessage(err, localeRef.current),
        variant: 'danger',
      })
    } finally {
      if (!ctrl.signal.aborted) setStartingWoId(null)
    }
  }

  const handleOpenExecute = (wo: WorkOrderSummary) => {
    setExecutingInitial(null)
    setExecutingWoId(wo.id)
    pushExecuteParam(wo.id)
  }

  const handleCloseExecute = useCallback(() => {
    setExecutingWoId(null)
    setExecutingInitial(null)
    clearExecuteParam()
    reload()
  }, [clearExecuteParam, reload])

  if (executingWoId) {
    return (
      <WorkOrderExecuteView
        key={executingWoId}
        woId={executingWoId}
        token={token}
        initialDetail={executingInitial}
        onBack={handleCloseExecute}
        onUpdated={(updated) => {
          setExecutingInitial(updated)
        }}
        onCompleted={handleCloseExecute}
      />
    )
  }

  const filterChips: { value: TaskStatusFilter; label: string }[] = [
    { value: 'ALL', label: t('tasks.page.filterAll') },
    { value: 'DIKERJAKAN', label: formatWOStatus('DIKERJAKAN', locale) },
    { value: 'DIJADWALKAN', label: formatWOStatus('DIJADWALKAN', locale) },
    { value: 'DITUNDA', label: formatWOStatus('DITUNDA', locale) },
  ]

  return (
    <div className="space-y-4">
      {isMobile ? (
        <div className="flex items-center justify-between gap-2">
          <h1 className="sr-only">{t('tasks.page.title')}</h1>
          <p className="text-xs font-medium text-muted-foreground tabular-nums">
            {state.kind === 'ok' ? t('wo.page.count', { count: items.length }) : ''}
          </p>
          <Button
            type="button"
            variant="outline"
            size="icon"
            className="min-h-11 min-w-11"
            aria-label={t('wo.page.refresh')}
            onClick={reload}
          >
            <RefreshCw className="size-4" aria-hidden="true" />
          </Button>
        </div>
      ) : (
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-1">
            <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">
              {t('tasks.page.title')}
            </h1>
            <p className="text-sm text-muted-foreground">{t('tasks.page.subtitle')}</p>
          </div>
          <Button type="button" variant="outline" size="sm" onClick={reload}>
            <RefreshCw className="size-4" aria-hidden="true" />
            {t('wo.page.refresh')}
          </Button>
        </div>
      )}

      {!canExecute && perms.status === 'ready' && (
        <Alert>
          <AlertDescription>{t('tasks.page.noExecutePermission')}</AlertDescription>
        </Alert>
      )}

      {/* Status filter chips */}
      <div
        role="group"
        aria-label={t('wo.filter.status')}
        className="flex flex-nowrap gap-1.5 overflow-x-auto pb-1 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
      >
        {filterChips.map((chip) => {
          const active = statusFilter === chip.value
          return (
            <button
              key={chip.value}
              type="button"
              aria-pressed={active}
              onClick={() => setStatusFilter(chip.value)}
              className={cn(
                'min-h-11 shrink-0 rounded-full border px-3.5 text-sm font-medium transition-colors sm:min-h-9',
                active
                  ? 'border-primary bg-accent font-semibold text-primary'
                  : 'border-border bg-card text-muted-foreground hover:bg-muted',
              )}
            >
              {chip.label}
            </button>
          )
        })}
      </div>

      {/* Queue list */}
      {state.kind === 'loading' ? (
        <div className="space-y-3" role="status" aria-label={t('tasks.page.loading')}>
          <Skeleton className="h-32 w-full rounded-lg" />
          <Skeleton className="h-32 w-full rounded-lg" />
        </div>
      ) : state.kind === 'error' ? (
        <LoadStatus state={state} onRetry={reload} />
      ) : items.length === 0 ? (
        <div className="rounded-lg border border-dashed border-border bg-card p-8 text-center text-sm text-muted-foreground">
          {t('tasks.page.empty')}
        </div>
      ) : (
        <ul className="space-y-3">
          {items.map((wo) => {
            const busy = startingWoId === wo.id
            return (
              <li
                key={wo.id}
                className="space-y-3 rounded-lg border border-border bg-card p-4 shadow-xs"
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="font-mono text-xs font-semibold text-muted-foreground tabular-nums">
                    {wo.wo_no}
                  </span>
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Badge variant={woStatusBadgeVariant(wo.status)} dot>
                      {formatWOStatus(wo.status, locale)}
                    </Badge>
                    <Badge variant={woPriorityBadgeVariant(wo.priority)}>
                      {formatWOPriority(wo.priority, locale)}
                    </Badge>
                    {wo.is_emergency && (
                      <Badge variant="danger">{t('wo.badge.emergency')}</Badge>
                    )}
                  </div>
                </div>

                <div className="min-w-0 space-y-1">
                  <h2 className="text-base leading-snug font-semibold text-foreground">
                    {wo.title}
                  </h2>
                  <p className="truncate text-xs text-muted-foreground">
                    <span className="font-mono tabular-nums">{wo.asset_code}</span> ·{' '}
                    {wo.asset_name}
                    {wo.site_name ? ` · ${wo.site_name}` : ''}
                  </p>
                  <p className="text-xs text-muted-foreground">
                    {formatWOType(wo.wo_type, locale)}
                    {wo.assigned_employee_name ? ` · ${wo.assigned_employee_name}` : ''}
                  </p>
                </div>

                {canExecute && (
                  <div className="pt-1">
                    {wo.status === 'DIKERJAKAN' ? (
                      <Button
                        type="button"
                        className="min-h-11 w-full text-sm font-semibold"
                        onClick={() => handleOpenExecute(wo)}
                      >
                        <Wrench className="size-4" aria-hidden="true" />
                        {t('tasks.page.continueExecute')}
                      </Button>
                    ) : wo.status === 'DIJADWALKAN' ? (
                      <Button
                        type="button"
                        className="min-h-11 w-full text-sm font-semibold"
                        disabled={startingWoId !== null}
                        onClick={() => void handleStartAndExecute(wo)}
                      >
                        <Play className="size-4" aria-hidden="true" />
                        {busy ? t('wo.action.processing') : t('tasks.page.startAndExecute')}
                      </Button>
                    ) : (
                      <Button
                        type="button"
                        variant="outline"
                        className="min-h-11 w-full text-sm font-semibold"
                        disabled={startingWoId !== null}
                        onClick={() => void handleStartAndExecute(wo)}
                      >
                        <Play className="size-4" aria-hidden="true" />
                        {busy ? t('wo.action.processing') : t('tasks.page.resumeExecute')}
                      </Button>
                    )}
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
