import {
  AlertTriangle,
  ArrowRight,
  Boxes,
  CheckCircle2,
  ChevronRight,
  ClipboardCheck,
  Package,
  QrCode,
  RefreshCw,
  Wrench,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useAuth } from 'react-oidc-context'

import { approvalApi, formatDocumentType, type ApprovalInboxItem } from '@/approvals/api'
import { assetApi, emptyFilter } from '@/assets/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { formatStatusLabel } from '@/components/ui/status'
import { useT } from '@/i18n'
import { cn } from '@/lib/utils'
import { pmApi } from '@/pm/api'
import { useIsMobile } from '@/shell/hooks'
import { useVisibleRoutes } from '@/shell/navState'
import { usePermissions } from '@/shell/permState'
import { Link } from '@/shell/router'
import type { AppRoute } from '@/shell/routes'
import { formatQty, stockApi, type StockItem } from '@/stock/api'
import {
  formatStocktakeStatus,
  stocktakeApi,
  stocktakeStatusBadgeVariant,
  type Stocktake,
} from '@/stocktakes/api'
import { formatWOStatus, workOrderApi, type WorkOrderStatus } from '@/workorders/api'

type CheckState = 'loading' | 'up' | 'down'

async function probe(path: string, signal: AbortSignal): Promise<CheckState> {
  try {
    const res = await fetch(path, { signal, headers: { Accept: 'application/json' } })
    return res.ok ? 'up' : 'down'
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err
    return 'down'
  }
}

const healthStatusLabelKey: Record<CheckState, string> = {
  loading: 'home.health.loading',
  up: 'home.health.up',
  down: 'home.health.down',
}

function HealthStatusBadge({ state }: { state: CheckState }) {
  const { t } = useT()
  const variant = state === 'up' ? 'success' : state === 'down' ? 'danger' : 'neutral'
  return (
    <Badge variant={variant} dot={state !== 'loading'}>
      {t(healthStatusLabelKey[state])}
    </Badge>
  )
}

const moduleDescriptionKey: Record<string, string> = {
  assets: 'home.module.assets',
  workRequests: 'home.module.workRequests',
  wo: 'home.module.wo',
  approval: 'home.module.approval',
  stocktake: 'home.module.stocktake',
  stock: 'home.module.stock',
  pm: 'home.module.pm',
  transfers: 'home.module.transfers',
  disposals: 'home.module.disposals',
  org: 'home.module.org',
  locations: 'home.module.locations',
  employees: 'home.module.employees',
  categories: 'home.module.categories',
  vendors: 'home.module.vendors',
  jobTemplates: 'home.module.jobTemplates',
  imports: 'home.module.imports',
  config: 'home.module.config',
  roles: 'home.module.roles',
  approvalRules: 'home.module.approvalRules',
  onboarding: 'home.module.onboarding',
}

function ShortcutRow({ route }: { route: AppRoute }) {
  const { t } = useT()
  const Icon = route.icon
  const descKey = moduleDescriptionKey[route.id]
  return (
    <Link
      to={route.path}
      className="flex min-h-11 items-center justify-between gap-3 border-b border-[var(--border-subtle)] px-5 py-3 text-left no-underline transition-colors last:border-b-0 hover:bg-muted focus-visible:ring-[3px] focus-visible:ring-ring/40"
    >
      <div className="flex min-w-0 items-center gap-3">
        {Icon && (
          <span className="inline-flex size-8 shrink-0 items-center justify-center rounded-md border border-border bg-muted text-primary">
            <Icon className="size-4" aria-hidden="true" />
          </span>
        )}
        <div className="min-w-0">
          <p className="truncate text-sm font-semibold text-foreground">{t(route.titleKey)}</p>
          {descKey && <p className="truncate text-xs text-muted-foreground">{t(descKey)}</p>}
        </div>
      </div>
      <div className="flex shrink-0 items-center gap-2">
        {route.placeholder && <Badge variant="neutral">{t('home.comingSoon')}</Badge>}
        <ChevronRight className="size-4 text-muted-foreground" aria-hidden="true" />
      </div>
    </Link>
  )
}

const ASSET_STATUS_ORDER = [
  'AKTIF',
  'IDLE',
  'DALAM_PERBAIKAN',
  'DIPINJAM',
  'DIPESAN',
  'HILANG',
  'DIHAPUSKAN',
] as const

const ASSET_BAR_COLOR: Record<string, string> = {
  AKTIF: 'bg-[var(--status-success-fg)]',
  IDLE: 'bg-[var(--status-neutral-fg)]',
  DALAM_PERBAIKAN: 'bg-[var(--status-warning-fg)]',
  DIPINJAM: 'bg-[var(--status-info-fg)]',
  DIPESAN: 'bg-[var(--primary)]',
  HILANG: 'bg-[var(--status-danger-fg)]',
  DIHAPUSKAN: 'bg-[var(--border-strong)]',
}

const WO_PRIMARY_STAGES: readonly WorkOrderStatus[] = [
  'DRAFT',
  'MENUNGGU_APPROVAL',
  'DISETUJUI',
  'DIKERJAKAN',
  'SELESAI',
]

const WO_EXTRA_STAGES: readonly WorkOrderStatus[] = ['DIJADWALKAN', 'DITUNDA', 'DITUTUP']

const WO_BAR_COLOR: Record<WorkOrderStatus, string> = {
  DRAFT: 'bg-[var(--status-neutral-fg)]',
  MENUNGGU_APPROVAL: 'bg-[var(--status-warning-fg)]',
  DISETUJUI: 'bg-[var(--status-info-fg)]',
  DIJADWALKAN: 'bg-[var(--chart-2)]',
  DIKERJAKAN: 'bg-[var(--primary)]',
  DITUNDA: 'bg-[var(--status-danger-fg)]',
  SELESAI: 'bg-[var(--status-success-fg)]',
  DITUTUP: 'bg-[var(--border-strong)]',
}

interface AssetMetrics {
  total: number
  sampled: number
  counts: Record<string, number>
  activePct: number
  inRepair: number
}

interface WoMetrics {
  total: number
  sampled: number
  counts: Record<WorkOrderStatus, number>
  openCount: number
  pendingApproval: number
  emergencyCount: number
}

interface ApprovalMetrics {
  pendingCount: number
  items: ApprovalInboxItem[]
}

interface StockMetrics {
  totalItems: number
  lowStockItems: number
  warehouseCount: number
  items: StockItem[]
}

interface StocktakeMetrics {
  runningCount: number
  reconcilingCount: number
  activeSessions: Stocktake[]
}

interface PmMetrics {
  activeCount: number
  dueSoonCount: number
  overdueCount: number
}

interface DashboardState {
  fetchKey: string | null
  hasError: boolean
  assets: AssetMetrics | null
  wo: WoMetrics | null
  approvals: ApprovalMetrics | null
  stock: StockMetrics | null
  stocktake: StocktakeMetrics | null
  pm: PmMetrics | null
}

const initialDashboardState: DashboardState = {
  fetchKey: null,
  hasError: false,
  assets: null,
  wo: null,
  approvals: null,
  stock: null,
  stocktake: null,
  pm: null,
}

function emptyWoCounts(): Record<WorkOrderStatus, number> {
  return {
    DRAFT: 0,
    MENUNGGU_APPROVAL: 0,
    DISETUJUI: 0,
    DIJADWALKAN: 0,
    DIKERJAKAN: 0,
    DITUNDA: 0,
    SELESAI: 0,
    DITUTUP: 0,
  }
}

function isAbortError(err: unknown): boolean {
  return err instanceof DOMException && err.name === 'AbortError'
}

interface BarRowProps {
  label: string
  count: number
  pct: number
  barClass: string
  formattedCount: string
}

function DistributionBarRow({ label, pct, barClass, formattedCount }: BarRowProps) {
  return (
    <div className="space-y-1.5">
      <div className="flex items-baseline justify-between gap-2 text-sm">
        <span className="truncate font-medium text-foreground">{label}</span>
        <span className="shrink-0 font-mono text-xs tabular-nums text-muted-foreground">
          <strong className="font-semibold text-foreground">{formattedCount}</strong> · {pct}%
        </span>
      </div>
      <div className="h-2 w-full overflow-hidden rounded-full bg-muted" role="presentation">
        <div
          className={cn('h-full rounded-full transition-[width] duration-300', barClass)}
          style={{ width: `${pct > 0 ? Math.max(pct, 2) : 0}%` }}
        />
      </div>
    </div>
  )
}

function ChartSkeleton() {
  return (
    <div className="space-y-3.5" aria-hidden="true">
      {[0, 1, 2, 3].map((i) => (
        <div key={i} className="space-y-1.5">
          <div className="flex items-center justify-between gap-3">
            <Skeleton className="h-4 w-28" />
            <Skeleton className="h-3.5 w-14" />
          </div>
          <Skeleton className="h-2 w-full rounded-full" />
        </div>
      ))}
    </div>
  )
}

function QueueSkeleton() {
  return (
    <div className="space-y-3 p-5" aria-hidden="true">
      {[0, 1, 2].map((i) => (
        <div key={i} className="space-y-1.5">
          <Skeleton className="h-4 w-3/4" />
          <Skeleton className="h-3 w-1/2" />
        </div>
      ))}
    </div>
  )
}

export function DashboardPage() {
  const auth = useAuth()
  const perms = usePermissions()
  const mobile = useIsMobile()
  const { t, locale, formatNumber } = useT()

  const token = auth.user?.access_token ?? null
  const isAuthed = auth.isAuthenticated && Boolean(token)

  const operationalRoutes = useVisibleRoutes((r) => r.section === 'main' && r.id !== 'dashboard')
  const settingsRoutes = useVisibleRoutes((r) => r.section === 'settings')
  const canOpenAssets = operationalRoutes.some((r) => r.id === 'assets')

  const capabilities = useMemo(() => {
    if (!isAuthed || perms.status !== 'ready') {
      return {
        ready: false,
        assets: false,
        wo: false,
        approvals: false,
        stock: false,
        stocktake: false,
        pm: false,
      }
    }
    const h = perms.held
    return {
      ready: true,
      assets: h.has('asset.read'),
      wo: h.has('wo.read') || h.has('wo.create') || h.has('wo.execute'),
      approvals: true,
      stock: h.has('stock.move') || h.has('stock.adjust') || h.has('stock.adjust.request'),
      stocktake: h.has('stocktake.manage') || h.has('stocktake.count'),
      pm: h.has('pm.manage') || h.has('wo.read'),
    }
  }, [isAuthed, perms])

  const [rawData, setRawData] = useState<DashboardState>(initialDashboardState)
  const [refreshTick, setRefreshTick] = useState(0)

  const currentFetchKey = useMemo(() => {
    if (!isAuthed || !token || !capabilities.ready) return null
    return [
      token,
      capabilities.assets ? '1' : '0',
      capabilities.wo ? '1' : '0',
      capabilities.stock ? '1' : '0',
      capabilities.stocktake ? '1' : '0',
      capabilities.pm ? '1' : '0',
      String(refreshTick),
    ].join(':')
  }, [isAuthed, token, capabilities, refreshTick])

  const data = currentFetchKey === null ? initialDashboardState : rawData
  const isFetching = currentFetchKey !== null && rawData.fetchKey !== currentFetchKey

  const [checks, setChecks] = useState<{ backend: CheckState; database: CheckState }>({
    backend: 'loading',
    database: 'loading',
  })
  const [healthAttempt, setHealthAttempt] = useState(0)

  useEffect(() => {
    const ctrl = new AbortController()
    Promise.all([probe('/healthz', ctrl.signal), probe('/readyz', ctrl.signal)])
      .then(([backend, database]) => setChecks({ backend, database }))
      .catch(() => {
        // Aborted because the component unmounted or a re-check started.
      })
    return () => ctrl.abort()
  }, [healthAttempt])

  const recheckHealth = useCallback(() => {
    setChecks({ backend: 'loading', database: 'loading' })
    setHealthAttempt((n) => n + 1)
  }, [])

  useEffect(() => {
    if (!currentFetchKey || !token) return

    const ctrl = new AbortController()
    let active = true

    const tasks: Array<Promise<void>> = []
    let nextAssets: AssetMetrics | null = null
    let nextWo: WoMetrics | null = null
    let nextApprovals: ApprovalMetrics | null = null
    let nextStock: StockMetrics | null = null
    let nextStocktake: StocktakeMetrics | null = null
    let nextPm: PmMetrics | null = null
    let hadError = false

    if (capabilities.assets) {
      tasks.push(
        assetApi
          .list(token, emptyFilter, 0, ctrl.signal, 200)
          .then((res) => {
            const items = Array.isArray(res?.items) ? res.items : []
            const total = typeof res?.total === 'number' ? res.total : items.length
            const counts: Record<string, number> = {}
            for (const s of ASSET_STATUS_ORDER) counts[s] = 0
            for (const a of items) {
              const key = a?.status || 'IDLE'
              counts[key] = (counts[key] ?? 0) + 1
            }
            const denom = items.length > 0 ? items.length : total
            const activeCount = counts.AKTIF ?? 0
            nextAssets = {
              total,
              sampled: items.length,
              counts,
              activePct: denom > 0 ? Math.round((activeCount / denom) * 100) : 0,
              inRepair: counts.DALAM_PERBAIKAN ?? 0,
            }
          })
          .catch((err) => {
            if (!isAbortError(err)) hadError = true
          }),
      )
    }

    if (capabilities.wo) {
      tasks.push(
        workOrderApi
          .list(token, { limit: 100, offset: 0 }, ctrl.signal)
          .then((res) => {
            const items = Array.isArray(res?.items) ? res.items : []
            const total = typeof res?.total === 'number' ? res.total : items.length
            const counts = emptyWoCounts()
            let emergencyCount = 0
            for (const wo of items) {
              if (wo?.status && wo.status in counts) {
                counts[wo.status] += 1
              }
              if (wo?.is_emergency) emergencyCount += 1
            }
            const openCount =
              counts.DISETUJUI + counts.DIJADWALKAN + counts.DIKERJAKAN + counts.DITUNDA
            nextWo = {
              total,
              sampled: items.length,
              counts,
              openCount,
              pendingApproval: counts.MENUNGGU_APPROVAL,
              emergencyCount,
            }
          })
          .catch((err) => {
            if (!isAbortError(err)) hadError = true
          }),
      )
    }

    if (capabilities.approvals) {
      tasks.push(
        approvalApi
          .listInbox(token, ctrl.signal)
          .then((res) => {
            const items = Array.isArray(res) ? res : []
            nextApprovals = {
              pendingCount: items.length,
              items: items.slice(0, 5),
            }
          })
          .catch((err) => {
            if (!isAbortError(err)) hadError = true
          }),
      )
    }

    if (capabilities.stock) {
      tasks.push(
        stockApi
          .listItems(token, { low_stock_only: true, limit: 5, offset: 0 }, ctrl.signal)
          .then((res) => {
            const items = Array.isArray(res?.items) ? res.items : []
            const summary = res?.summary
            nextStock = {
              totalItems: summary?.total_items ?? items.length,
              lowStockItems: summary?.low_stock_items ?? items.length,
              warehouseCount: summary?.warehouse_count ?? 0,
              items: items.slice(0, 5),
            }
          })
          .catch((err) => {
            if (!isAbortError(err)) hadError = true
          }),
      )
    }

    if (capabilities.stocktake) {
      tasks.push(
        stocktakeApi
          .list(token, { limit: 20, offset: 0 }, ctrl.signal)
          .then((res) => {
            const items = Array.isArray(res?.items) ? res.items : []
            const summary = res?.summary
            const activeSessions = items
              .filter((s) => s.status === 'BERJALAN' || s.status === 'REKONSILIASI')
              .slice(0, 5)
            const runningCount =
              summary?.total_running ?? items.filter((s) => s.status === 'BERJALAN').length
            const reconcilingCount =
              summary?.total_reconciling ?? items.filter((s) => s.status === 'REKONSILIASI').length
            nextStocktake = {
              runningCount,
              reconcilingCount,
              activeSessions,
            }
          })
          .catch((err) => {
            if (!isAbortError(err)) hadError = true
          }),
      )
    }

    if (capabilities.pm) {
      tasks.push(
        pmApi
          .list(token, { active_only: true, limit: 50, offset: 0 }, ctrl.signal)
          .then((res) => {
            const items = Array.isArray(res?.items) ? res.items : []
            const summary = res?.summary
            nextPm = {
              activeCount:
                summary?.total_active ?? (typeof res?.total === 'number' ? res.total : items.length),
              dueSoonCount:
                summary?.due_within_7_days ?? items.filter((s) => s.is_due_soon).length,
              overdueCount: summary?.overdue ?? items.filter((s) => s.is_overdue).length,
            }
          })
          .catch((err) => {
            if (!isAbortError(err)) hadError = true
          }),
      )
    }

    Promise.all(tasks).then(() => {
      if (!active || ctrl.signal.aborted) return
      setRawData({
        fetchKey: currentFetchKey,
        hasError: hadError,
        assets: nextAssets,
        wo: nextWo,
        approvals: nextApprovals,
        stock: nextStock,
        stocktake: nextStocktake,
        pm: nextPm,
      })
    })

    return () => {
      active = false
      ctrl.abort()
    }
  }, [currentFetchKey, token, capabilities])

  const handleRefresh = useCallback(() => {
    setRefreshTick((n) => n + 1)
  }, [])

  const isPermsLoading = isAuthed && perms.status === 'loading'
  const showSkeleton = isPermsLoading || isFetching

  const assetDistributionRows = useMemo(() => {
    if (!data.assets || data.assets.sampled === 0) return []
    const denom = data.assets.sampled
    const keys = [
      ...ASSET_STATUS_ORDER,
      ...Object.keys(data.assets.counts).filter(
        (k) => !(ASSET_STATUS_ORDER as readonly string[]).includes(k) && (data.assets?.counts[k] ?? 0) > 0,
      ),
    ]
    return keys
      .map((status) => {
        const count = data.assets?.counts[status] ?? 0
        return {
          status,
          label: formatStatusLabel(status, locale),
          count,
          pct: denom > 0 ? Math.round((count / denom) * 100) : 0,
          barClass: ASSET_BAR_COLOR[status] ?? 'bg-[var(--status-neutral-fg)]',
        }
      })
      .filter((row) => row.count > 0)
  }, [data.assets, locale])

  const woDistributionRows = useMemo(() => {
    if (!data.wo || data.wo.sampled === 0) return []
    const denom = data.wo.sampled
    const stages: WorkOrderStatus[] = [
      ...WO_PRIMARY_STAGES,
      ...WO_EXTRA_STAGES.filter((s) => (data.wo?.counts[s] ?? 0) > 0),
    ]
    return stages.map((status) => {
      const count = data.wo?.counts[status] ?? 0
      return {
        status,
        label: formatWOStatus(status, locale),
        count,
        pct: denom > 0 ? Math.round((count / denom) * 100) : 0,
        barClass: WO_BAR_COLOR[status],
      }
    })
  }, [data.wo, locale])

  const hasPendingApprovals = (data.approvals?.pendingCount ?? 0) > 0
  const activeOpnameCount =
    (data.stocktake?.runningCount ?? 0) + (data.stocktake?.reconcilingCount ?? 0)

  return (
    <div className="min-w-0 space-y-5">
      {/* Header Row */}
      {mobile ? (
        <div className="flex items-center justify-between gap-2">
          <h1 className="sr-only">{t('route.dashboard.title')}</h1>
          {isAuthed && (
            <div className="flex w-full items-center justify-end gap-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-9"
                onClick={handleRefresh}
                disabled={showSkeleton}
              >
                <RefreshCw
                  className={cn('size-4', showSkeleton && 'animate-spin')}
                  aria-hidden="true"
                />
                {showSkeleton ? t('dashboard.refreshing') : t('dashboard.refresh')}
              </Button>
            </div>
          )}
        </div>
      ) : (
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="min-w-0 space-y-1">
            <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">
              {t('home.title')}
            </h1>
            <p className="text-sm text-muted-foreground">
              {isAuthed ? t('dashboard.subtitle') : t('home.subtitle')}
            </p>
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-2">
            {isAuthed && (
              <Button
                type="button"
                variant="outline"
                className="h-9"
                onClick={handleRefresh}
                disabled={showSkeleton}
              >
                <RefreshCw
                  className={cn('size-4', showSkeleton && 'animate-spin')}
                  aria-hidden="true"
                />
                {showSkeleton ? t('dashboard.refreshing') : t('dashboard.refresh')}
              </Button>
            )}
            {canOpenAssets && (
              <Button asChild className="h-9">
                <Link to="/aset" className="no-underline">
                  {t('home.openAssets')}
                  <ArrowRight className="size-4" aria-hidden="true" />
                </Link>
              </Button>
            )}
          </div>
        </div>
      )}

      {/* Authenticated Analytics Sections */}
      {isAuthed && (
        <>
          {data.hasError && (
            <div
              role="status"
              className="flex items-center gap-2 rounded-lg border border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] px-4 py-2.5 text-sm text-[var(--status-warning-fg)]"
            >
              <AlertTriangle className="size-4 shrink-0" aria-hidden="true" />
              <span>{t('dashboard.loadError')}</span>
            </div>
          )}

          {/* 4 High-Contrast Operational KPI Cards */}
          <section
            aria-label={t('dashboard.kpi.regionAria')}
            className="grid grid-cols-2 gap-3 lg:grid-cols-4"
          >
            {/* KPI 1: Total Assets */}
            <KpiCard
              to={capabilities.assets ? '/aset' : undefined}
              title={t('dashboard.kpi.totalAssets')}
              icon={Boxes}
              loading={showSkeleton}
              value={
                capabilities.assets && data.assets ? formatNumber(data.assets.total) : '—'
              }
              subtext={
                !capabilities.assets && capabilities.ready
                  ? t('dashboard.noPermission')
                  : data.assets
                    ? data.assets.inRepair > 0
                      ? `${t('dashboard.kpi.activePct', { pct: data.assets.activePct })} · ${t('dashboard.kpi.inRepair', { count: formatNumber(data.assets.inRepair) })}`
                      : t('dashboard.kpi.activePct', { pct: data.assets.activePct })
                    : '—'
              }
              testId="kpi-assets"
            />

            {/* KPI 2: Active Work Orders */}
            <KpiCard
              to={capabilities.wo ? '/wo' : undefined}
              title={t('dashboard.kpi.openWo')}
              icon={Wrench}
              loading={showSkeleton}
              value={capabilities.wo && data.wo ? formatNumber(data.wo.openCount) : '—'}
              subtext={
                !capabilities.wo && capabilities.ready
                  ? t('dashboard.noPermission')
                  : data.wo
                    ? [
                        t('dashboard.kpi.awaitingApproval', {
                          count: formatNumber(data.wo.pendingApproval),
                        }),
                        capabilities.pm && data.pm
                          ? t('dashboard.kpi.activePm', {
                              count: formatNumber(data.pm.activeCount),
                            })
                          : data.wo.emergencyCount > 0
                            ? t('dashboard.kpi.emergencyWo', {
                                count: formatNumber(data.wo.emergencyCount),
                              })
                            : null,
                      ]
                        .filter(Boolean)
                        .join(' · ')
                    : '—'
              }
              testId="kpi-wo"
            />

            {/* KPI 3: Pending Approvals */}
            <KpiCard
              to="/approval"
              title={t('dashboard.kpi.pendingApprovals')}
              icon={CheckCircle2}
              loading={showSkeleton}
              tone={hasPendingApprovals ? 'warning' : 'default'}
              value={
                data.approvals ? formatNumber(data.approvals.pendingCount) : '—'
              }
              subtext={
                data.approvals
                  ? hasPendingApprovals
                    ? t('dashboard.kpi.pendingApprovalsAction')
                    : t('dashboard.kpi.pendingApprovalsClear')
                  : '—'
              }
              testId="kpi-approvals"
            />

            {/* KPI 4: Low Stock & Opname */}
            <KpiCard
              to={
                capabilities.stock ? '/stok' : capabilities.stocktake ? '/opname' : undefined
              }
              title={t('dashboard.kpi.lowStockAndOpname')}
              icon={Package}
              loading={showSkeleton}
              tone={
                capabilities.stock && (data.stock?.lowStockItems ?? 0) > 0
                  ? 'danger'
                  : 'default'
              }
              value={
                capabilities.stock && data.stock
                  ? formatNumber(data.stock.lowStockItems)
                  : capabilities.stocktake && data.stocktake
                    ? formatNumber(activeOpnameCount)
                    : '—'
              }
              subtext={
                !capabilities.stock && !capabilities.stocktake && capabilities.ready
                  ? t('dashboard.noPermission')
                  : [
                      capabilities.stock && data.stock
                        ? t('dashboard.kpi.lowStockCount', {
                            count: formatNumber(data.stock.lowStockItems),
                          })
                        : null,
                      capabilities.stocktake && data.stocktake
                        ? t('dashboard.kpi.runningOpname', {
                            count: formatNumber(data.stocktake.runningCount),
                          })
                        : null,
                    ]
                      .filter(Boolean)
                      .join(' · ') || '—'
              }
              testId="kpi-stock"
            />
          </section>

          {/* Analytics Charts Grid */}
          <section className="grid grid-cols-1 gap-4 lg:grid-cols-2">
            {/* Asset Status Distribution */}
            <Card className="gap-0 overflow-hidden py-0" data-testid="chart-asset-status">
              <CardHeader className="border-b border-[var(--border-subtle)] py-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="min-w-0">
                    <CardTitle>{t('dashboard.charts.assetStatusTitle')}</CardTitle>
                    <CardDescription>{t('dashboard.charts.assetStatusDesc')}</CardDescription>
                  </div>
                  {capabilities.assets && data.assets && (
                    <Badge variant="neutral" className="font-mono tabular-nums">
                      {formatNumber(data.assets.total)}
                    </Badge>
                  )}
                </div>
              </CardHeader>
              <CardContent className="py-4">
                {showSkeleton ? (
                  <ChartSkeleton />
                ) : !capabilities.assets ? (
                  <p className="py-4 text-sm text-muted-foreground">
                    {t('dashboard.noPermission')}
                  </p>
                ) : assetDistributionRows.length === 0 ? (
                  <p className="py-4 text-sm text-muted-foreground">
                    {t('dashboard.charts.assetStatusEmpty')}
                  </p>
                ) : (
                  <div className="space-y-3">
                    {assetDistributionRows.map((row) => (
                      <DistributionBarRow
                        key={row.status}
                        label={row.label}
                        count={row.count}
                        pct={row.pct}
                        barClass={row.barClass}
                        formattedCount={formatNumber(row.count)}
                      />
                    ))}
                    {data.assets && data.assets.total > data.assets.sampled && (
                      <p className="pt-1 text-xs text-muted-foreground">
                        {t('dashboard.charts.assetStatusSampled', {
                          shown: formatNumber(data.assets.sampled),
                          total: formatNumber(data.assets.total),
                        })}
                      </p>
                    )}
                  </div>
                )}
              </CardContent>
            </Card>

            {/* Work Order Breakdown */}
            <Card className="gap-0 overflow-hidden py-0" data-testid="chart-wo-breakdown">
              <CardHeader className="border-b border-[var(--border-subtle)] py-4">
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div className="min-w-0">
                    <CardTitle>{t('dashboard.charts.woBreakdownTitle')}</CardTitle>
                    <CardDescription>{t('dashboard.charts.woBreakdownDesc')}</CardDescription>
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    {capabilities.pm && data.pm && (
                      <Badge variant="info" className="font-mono tabular-nums">
                        {t('dashboard.kpi.activePm', {
                          count: formatNumber(data.pm.activeCount),
                        })}
                      </Badge>
                    )}
                    {capabilities.pm && data.pm && data.pm.overdueCount > 0 && (
                      <Badge variant="danger" className="font-mono tabular-nums">
                        {t('dashboard.charts.pmOverduePill', {
                          count: formatNumber(data.pm.overdueCount),
                        })}
                      </Badge>
                    )}
                    {capabilities.wo && data.wo && data.wo.emergencyCount > 0 && (
                      <Badge variant="danger" className="font-mono tabular-nums">
                        {t('dashboard.kpi.emergencyWo', {
                          count: formatNumber(data.wo.emergencyCount),
                        })}
                      </Badge>
                    )}
                  </div>
                </div>
              </CardHeader>
              <CardContent className="py-4">
                {showSkeleton ? (
                  <ChartSkeleton />
                ) : !capabilities.wo ? (
                  <p className="py-4 text-sm text-muted-foreground">
                    {t('dashboard.noPermission')}
                  </p>
                ) : woDistributionRows.length === 0 ? (
                  <p className="py-4 text-sm text-muted-foreground">
                    {t('dashboard.charts.woBreakdownEmpty')}
                  </p>
                ) : (
                  <div className="space-y-3">
                    {woDistributionRows.map((row) => (
                      <DistributionBarRow
                        key={row.status}
                        label={row.label}
                        count={row.count}
                        pct={row.pct}
                        barClass={row.barClass}
                        formattedCount={formatNumber(row.count)}
                      />
                    ))}
                  </div>
                )}
              </CardContent>
            </Card>
          </section>

          {/* Action Queue: Perlu Tindakan Segera */}
          <section className="space-y-3" aria-labelledby="dashboard-queue-heading">
            <h2
              id="dashboard-queue-heading"
              className="text-base font-semibold tracking-tight text-foreground"
            >
              {t('dashboard.queue.sectionTitle')}
            </h2>

            <div className="grid grid-cols-1 gap-4 lg:grid-cols-3">
              {/* Queue 1: Approval Inbox */}
              <Card className="gap-0 overflow-hidden py-0" data-testid="queue-approvals">
                <CardHeader className="border-b border-[var(--border-subtle)] py-3.5">
                  <div className="flex items-center justify-between gap-2">
                    <CardTitle className="text-sm">{t('dashboard.queue.approvalsTitle')}</CardTitle>
                    {data.approvals && (
                      <Badge
                        variant={hasPendingApprovals ? 'warning' : 'neutral'}
                        className="font-mono tabular-nums"
                      >
                        {formatNumber(data.approvals.pendingCount)}
                      </Badge>
                    )}
                  </div>
                </CardHeader>
                {showSkeleton ? (
                  <QueueSkeleton />
                ) : !data.approvals || data.approvals.items.length === 0 ? (
                  <CardContent className="py-6 text-sm text-muted-foreground">
                    {t('dashboard.queue.approvalsEmpty')}
                  </CardContent>
                ) : (
                  <div className="divide-y divide-[var(--border-subtle)]">
                    {data.approvals.items.map(({ request }) => (
                      <Link
                        key={request.id}
                        to="/approval"
                        className="flex min-h-11 items-center justify-between gap-3 px-5 py-3 no-underline transition-colors hover:bg-muted focus-visible:ring-[3px] focus-visible:ring-ring/40"
                      >
                        <div className="min-w-0 space-y-1">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <Badge variant="accent">
                              {formatDocumentType(request.document_type, locale)}
                            </Badge>
                            <span className="truncate font-mono text-xs font-semibold text-foreground">
                              {request.document_ref}
                            </span>
                          </div>
                          <p className="truncate text-xs text-muted-foreground">
                            {request.rule_name ||
                              t('dashboard.queue.approvalStep', {
                                current: request.current_step_no,
                                total: request.total_steps,
                              })}
                          </p>
                        </div>
                        <ChevronRight
                          className="size-4 shrink-0 text-muted-foreground"
                          aria-hidden="true"
                        />
                      </Link>
                    ))}
                  </div>
                )}
                <div className="mt-auto border-t border-[var(--border-subtle)] px-5 py-2.5">
                  <Link
                    to="/approval"
                    className="inline-flex items-center gap-1 text-xs font-semibold text-primary no-underline hover:underline"
                  >
                    {t('dashboard.queue.approvalsLink')}
                    <ArrowRight className="size-3.5" aria-hidden="true" />
                  </Link>
                </div>
              </Card>

              {/* Queue 2: Low Stock Spare Parts */}
              <Card className="gap-0 overflow-hidden py-0" data-testid="queue-low-stock">
                <CardHeader className="border-b border-[var(--border-subtle)] py-3.5">
                  <div className="flex items-center justify-between gap-2">
                    <CardTitle className="text-sm">{t('dashboard.queue.lowStockTitle')}</CardTitle>
                    {capabilities.stock && data.stock && (
                      <Badge
                        variant={data.stock.lowStockItems > 0 ? 'danger' : 'neutral'}
                        className="font-mono tabular-nums"
                      >
                        {formatNumber(data.stock.lowStockItems)}
                      </Badge>
                    )}
                  </div>
                </CardHeader>
                {showSkeleton ? (
                  <QueueSkeleton />
                ) : !capabilities.stock ? (
                  <CardContent className="py-6 text-sm text-muted-foreground">
                    {t('dashboard.noPermission')}
                  </CardContent>
                ) : !data.stock || data.stock.items.length === 0 ? (
                  <CardContent className="py-6 text-sm text-muted-foreground">
                    {t('dashboard.queue.lowStockEmpty')}
                  </CardContent>
                ) : (
                  <div className="divide-y divide-[var(--border-subtle)]">
                    {data.stock.items.map((item) => (
                      <Link
                        key={item.id}
                        to="/stok"
                        className="flex min-h-11 items-center justify-between gap-3 px-5 py-3 no-underline transition-colors hover:bg-muted focus-visible:ring-[3px] focus-visible:ring-ring/40"
                      >
                        <div className="min-w-0">
                          <p className="truncate text-sm font-medium text-foreground">{item.name}</p>
                          <p className="truncate font-mono text-xs text-muted-foreground">
                            {item.sku}
                          </p>
                        </div>
                        <div className="shrink-0 text-right font-mono tabular-nums">
                          <p className="text-sm font-semibold text-[var(--status-danger-fg)]">
                            {formatQty(item.total_qty)} {item.base_uom_code}
                          </p>
                          <p className="text-xs text-muted-foreground">
                            {t('dashboard.queue.minStock', { min: formatQty(item.min_stock) })}
                          </p>
                        </div>
                      </Link>
                    ))}
                  </div>
                )}
                {capabilities.stock && (
                  <div className="mt-auto border-t border-[var(--border-subtle)] px-5 py-2.5">
                    <Link
                      to="/stok"
                      className="inline-flex items-center gap-1 text-xs font-semibold text-primary no-underline hover:underline"
                    >
                      {t('dashboard.queue.lowStockLink')}
                      <ArrowRight className="size-3.5" aria-hidden="true" />
                    </Link>
                  </div>
                )}
              </Card>

              {/* Queue 3: Active Stock Opname */}
              <Card className="gap-0 overflow-hidden py-0" data-testid="queue-opname">
                <CardHeader className="border-b border-[var(--border-subtle)] py-3.5">
                  <div className="flex items-center justify-between gap-2">
                    <CardTitle className="text-sm">{t('dashboard.queue.opnameTitle')}</CardTitle>
                    {capabilities.stocktake && data.stocktake && (
                      <Badge
                        variant={activeOpnameCount > 0 ? 'info' : 'neutral'}
                        className="font-mono tabular-nums"
                      >
                        {formatNumber(activeOpnameCount)}
                      </Badge>
                    )}
                  </div>
                </CardHeader>
                {showSkeleton ? (
                  <QueueSkeleton />
                ) : !capabilities.stocktake ? (
                  <CardContent className="py-6 text-sm text-muted-foreground">
                    {t('dashboard.noPermission')}
                  </CardContent>
                ) : !data.stocktake || data.stocktake.activeSessions.length === 0 ? (
                  <CardContent className="py-6 text-sm text-muted-foreground">
                    {t('dashboard.queue.opnameEmpty')}
                  </CardContent>
                ) : (
                  <div className="divide-y divide-[var(--border-subtle)]">
                    {data.stocktake.activeSessions.map((session) => {
                      const expected = Math.max(session.expected_count, 0)
                      const counted = Math.max(session.registered_count, 0)
                      const pct =
                        expected > 0 ? Math.min(100, Math.round((counted / expected) * 100)) : 0
                      return (
                        <Link
                          key={session.id}
                          to="/opname"
                          className="block space-y-2 px-5 py-3 no-underline transition-colors hover:bg-muted focus-visible:ring-[3px] focus-visible:ring-ring/40"
                        >
                          <div className="flex items-start justify-between gap-2">
                            <div className="min-w-0">
                              <p className="truncate text-sm font-medium text-foreground">
                                {session.title}
                              </p>
                              <p className="truncate text-xs text-muted-foreground">
                                {session.site_name}
                              </p>
                            </div>
                            <Badge variant={stocktakeStatusBadgeVariant(session.status)}>
                              {formatStocktakeStatus(session.status, locale)}
                            </Badge>
                          </div>
                          <div className="space-y-1">
                            <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
                              <div
                                className="h-full rounded-full bg-[var(--status-info-fg)] transition-[width] duration-300"
                                style={{ width: `${pct > 0 ? Math.max(pct, 2) : 0}%` }}
                              />
                            </div>
                            <p className="font-mono text-xs tabular-nums text-muted-foreground">
                              {t('dashboard.queue.opnameProgress', {
                                counted: formatNumber(counted),
                                expected: formatNumber(expected),
                                pct,
                              })}
                            </p>
                          </div>
                        </Link>
                      )
                    })}
                  </div>
                )}
                {capabilities.stocktake && (
                  <div className="mt-auto flex flex-wrap items-center justify-between gap-2 border-t border-[var(--border-subtle)] px-5 py-2.5">
                    <Link
                      to="/opname"
                      className="inline-flex items-center gap-1 text-xs font-semibold text-primary no-underline hover:underline"
                    >
                      <ClipboardCheck className="size-3.5" aria-hidden="true" />
                      {t('dashboard.queue.opnameLink')}
                    </Link>
                    <Link
                      to="/scan"
                      className="inline-flex items-center gap-1 text-xs font-semibold text-primary no-underline hover:underline"
                    >
                      <QrCode className="size-3.5" aria-hidden="true" />
                      {t('dashboard.queue.scanLink')}
                    </Link>
                  </div>
                )}
              </Card>
            </div>
          </section>
        </>
      )}

      {/* Compact Bottom Section: Quick Module Shortcuts & Service Health */}
      <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1.55fr)_minmax(0,1fr)]">
        <div className="min-w-0 space-y-5">
          <Card className="gap-0 overflow-hidden py-0">
            <CardHeader className="border-b border-[var(--border-subtle)] py-4">
              <CardTitle>{t('home.operational.title')}</CardTitle>
              <CardDescription>{t('home.operational.description')}</CardDescription>
            </CardHeader>
            {operationalRoutes.length > 0 ? (
              <div className="flex flex-col">
                {operationalRoutes.map((route) => (
                  <ShortcutRow key={route.id} route={route} />
                ))}
              </div>
            ) : (
              <CardContent className="py-6 text-sm text-muted-foreground">
                {auth.isAuthenticated
                  ? t('home.operational.emptyAuthed')
                  : t('home.operational.emptySignedOut')}
              </CardContent>
            )}
          </Card>

          {settingsRoutes.length > 0 && (
            <Card className="gap-0 overflow-hidden py-0">
              <CardHeader className="border-b border-[var(--border-subtle)] py-4">
                <CardTitle>{t('home.settings.title')}</CardTitle>
                <CardDescription>{t('home.settings.description')}</CardDescription>
              </CardHeader>
              <div className="flex flex-col">
                {settingsRoutes.map((route) => (
                  <ShortcutRow key={route.id} route={route} />
                ))}
              </div>
            </Card>
          )}
        </div>

        <div className="min-w-0 space-y-5">
          <Card className="gap-0 overflow-hidden py-0">
            <CardHeader className="border-b border-[var(--border-subtle)] py-4">
              <CardTitle>{t('home.health.title')}</CardTitle>
              <CardDescription>{t('home.health.description')}</CardDescription>
            </CardHeader>
            <CardContent className="space-y-4 py-4">
              <dl className="divide-y divide-[var(--border-subtle)]">
                <div className="flex items-center justify-between py-2.5 first:pt-0">
                  <dt className="text-sm font-medium text-muted-foreground">
                    {t('home.health.backend')}
                  </dt>
                  <dd aria-live="polite" data-testid="status-backend">
                    <HealthStatusBadge state={checks.backend} />
                  </dd>
                </div>
                <div className="flex items-center justify-between py-2.5 last:pb-0">
                  <dt className="text-sm font-medium text-muted-foreground">
                    {t('home.health.database')}
                  </dt>
                  <dd aria-live="polite" data-testid="status-database">
                    <HealthStatusBadge state={checks.database} />
                  </dd>
                </div>
              </dl>
              <Button className="w-full" variant="outline" size="sm" onClick={recheckHealth}>
                <RefreshCw className="size-4" aria-hidden="true" />
                {t('home.health.recheck')}
              </Button>
            </CardContent>
          </Card>
        </div>
      </div>
    </div>
  )
}

interface KpiCardProps {
  to?: string
  title: string
  icon: typeof Boxes
  loading: boolean
  value: string
  subtext: string
  tone?: 'default' | 'warning' | 'danger'
  testId: string
}

function KpiCard({
  to,
  title,
  icon: Icon,
  loading,
  value,
  subtext,
  tone = 'default',
  testId,
}: KpiCardProps) {
  const toneClass =
    tone === 'warning'
      ? 'border-[var(--status-warning-border)] bg-[var(--status-warning-bg)] text-[var(--status-warning-fg)]'
      : tone === 'danger'
        ? 'border-[var(--status-danger-border)] bg-[var(--status-danger-bg)] text-[var(--status-danger-fg)]'
        : 'border-border bg-card text-foreground'

  const subtextClass =
    tone === 'warning'
      ? 'text-[var(--status-warning-fg)]/85'
      : tone === 'danger'
        ? 'text-[var(--status-danger-fg)]/85'
        : 'text-muted-foreground'

  const iconBoxClass =
    tone === 'warning'
      ? 'border-[var(--status-warning-border)] bg-card/60 text-[var(--status-warning-fg)]'
      : tone === 'danger'
        ? 'border-[var(--status-danger-border)] bg-card/60 text-[var(--status-danger-fg)]'
        : 'border-border bg-muted text-primary'

  const content = (
    <>
      <div className="flex items-center justify-between gap-2">
        <span className={cn('truncate text-xs font-semibold', subtextClass)}>{title}</span>
        <span
          className={cn(
            'inline-flex size-7 shrink-0 items-center justify-center rounded-md border',
            iconBoxClass,
          )}
        >
          <Icon className="size-3.5" aria-hidden="true" />
        </span>
      </div>
      <div className="mt-2.5">
        {loading ? (
          <Skeleton className="h-7 w-16" />
        ) : (
          <p className="font-mono text-2xl leading-none font-bold tracking-tight tabular-nums">
            {value}
          </p>
        )}
      </div>
      <div className="mt-2 min-w-0">
        {loading ? (
          <Skeleton className="h-3.5 w-24" />
        ) : (
          <p className={cn('truncate text-xs', subtextClass)}>{subtext}</p>
        )}
      </div>
    </>
  )

  const baseClass = cn(
    'flex min-w-0 flex-col justify-between rounded-lg border p-4 shadow-[0_1px_2px_rgba(17,24,39,0.05)] transition-colors',
    toneClass,
  )

  if (to) {
    return (
      <Link
        to={to}
        data-testid={testId}
        className={cn(
          baseClass,
          'no-underline hover:border-[var(--border-strong)] focus-visible:ring-[3px] focus-visible:ring-ring/40',
        )}
      >
        {content}
      </Link>
    )
  }

  return (
    <div data-testid={testId} className={baseClass}>
      {content}
    </div>
  )
}
