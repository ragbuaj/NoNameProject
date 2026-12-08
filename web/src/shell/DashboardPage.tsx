import { useEffect, useMemo, useState } from 'react'
import {
  Activity,
  ArrowRight,
  CalendarClock,
  FileCheck2,
  Package,
  RefreshCw,
  ScanLine,
  Server,
  Wrench,
} from 'lucide-react'
import { useAuth } from 'react-oidc-context'

import type { Asset } from '@/assets/api'
import { KpiCard } from '@/components/KpiCard'
import { StatusPill, type StatusTone } from '@/components/StatusPill'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'

import { useIsMobile } from './hooks'
import { allows, usePermissions } from './permState'
import { Link } from './router'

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

const checkLabel: Record<CheckState, string> = {
  loading: 'Memeriksa…',
  up: 'Aktif',
  down: 'Tidak terhubung',
}

const checkTone: Record<CheckState, StatusTone> = {
  loading: 'neutral',
  up: 'success',
  down: 'danger',
}

function SystemStatusBadge({ state }: { state: CheckState }) {
  return <StatusPill tone={checkTone[state]}>{checkLabel[state]}</StatusPill>
}

interface AssetSummary {
  total: number
  sampled: number
  activeCount: number
  conditions: { name: string; count: number; pct: number; barClass: string }[]
}

type AssetFetchResult =
  | { key: string; status: 'ready'; data: AssetSummary }
  | { key: string; status: 'error' }

type AssetSummaryState =
  | { kind: 'disabled'; reason: 'signed-out' | 'forbidden' }
  | { kind: 'perm-error' }
  | { kind: 'loading' }
  | { kind: 'ready'; data: AssetSummary }
  | { kind: 'error' }

function conditionBarClass(name: string): string {
  const lower = name.toLowerCase()
  if (lower.includes('baik')) return 'bg-tone-success-fg'
  if (lower.includes('ringan') || lower.includes('sedang') || lower.includes('perlu')) return 'bg-tone-warning-fg'
  if (lower.includes('berat') || lower.includes('rusak') || lower.includes('hilang')) return 'bg-tone-danger-fg'
  return 'bg-ink-muted'
}

function summarizeAssets(items: Asset[], total: number): AssetSummary {
  const activeCount = items.filter((a) => a.status === 'AKTIF').length
  const counts = new Map<string, number>()
  for (const asset of items) {
    const label = asset.condition?.name?.trim() || 'Belum diatur'
    counts.set(label, (counts.get(label) ?? 0) + 1)
  }
  const base = items.length || 1
  const conditions = [...counts.entries()]
    .sort((a, b) => b[1] - a[1])
    .map(([name, count]) => ({
      name,
      count,
      pct: Math.round((count / base) * 100),
      barClass: conditionBarClass(name),
    }))
  return { total, sampled: items.length, activeCount, conditions }
}

function formatToday(): string {
  try {
    return new Intl.DateTimeFormat('id-ID', {
      weekday: 'long',
      day: 'numeric',
      month: 'long',
      year: 'numeric',
    }).format(new Date())
  } catch {
    return ''
  }
}

export function DashboardPage() {
  const auth = useAuth()
  const perms = usePermissions()
  const mobile = useIsMobile()

  const token = auth.user?.access_token
  const assetAccess = allows(perms, ['asset.read'])
  const canReadAssets = Boolean(token) && assetAccess === true

  const [checks, setChecks] = useState<{ backend: CheckState; database: CheckState }>({
    backend: 'loading',
    database: 'loading',
  })
  const [checkAttempt, setCheckAttempt] = useState(0)
  const [assetAttempt, setAssetAttempt] = useState(0)
  const [fetched, setFetched] = useState<AssetFetchResult | null>(null)

  const fetchKey = canReadAssets && token ? `${token}:${assetAttempt}` : null

  useEffect(() => {
    const ctrl = new AbortController()
    Promise.all([probe('/healthz', ctrl.signal), probe('/readyz', ctrl.signal)])
      .then(([backend, database]) => setChecks({ backend, database }))
      .catch(() => {
        // Aborted on unmount or recheck.
      })
    return () => ctrl.abort()
  }, [checkAttempt])

  useEffect(() => {
    if (!fetchKey || !token) return

    const ctrl = new AbortController()
    fetch('/api/v1/assets?limit=100&offset=0', {
      signal: ctrl.signal,
      headers: { Accept: 'application/json', Authorization: `Bearer ${token}` },
    })
      .then(async (res) => {
        if (!res.ok) throw new Error(`status ${res.status}`)
        const body = (await res.json()) as { items?: unknown; total?: unknown }
        const items = Array.isArray(body?.items) ? (body.items as Asset[]) : []
        const total = typeof body?.total === 'number' ? body.total : items.length
        setFetched({ key: fetchKey, status: 'ready', data: summarizeAssets(items, total) })
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setFetched({ key: fetchKey, status: 'error' })
      })

    return () => ctrl.abort()
  }, [fetchKey, token])

  const assetState: AssetSummaryState = (() => {
    if (!token) return { kind: 'disabled', reason: 'signed-out' }
    if (assetAccess === null) return { kind: 'loading' }
    if (perms.status === 'error') return { kind: 'perm-error' }
    if (!assetAccess) return { kind: 'disabled', reason: 'forbidden' }
    if (fetched && fetched.key === fetchKey) {
      return fetched.status === 'ready' ? { kind: 'ready', data: fetched.data } : { kind: 'error' }
    }
    return { kind: 'loading' }
  })()

  const checkingSystem = checks.backend === 'loading' || checks.database === 'loading'

  const recheckSystem = () => {
    setChecks({ backend: 'loading', database: 'loading' })
    setCheckAttempt((n) => n + 1)
  }

  const today = useMemo(() => formatToday(), [])
  const profile = auth.user?.profile as { name?: string; email?: string; preferred_username?: string } | undefined
  const greetingName = profile?.name || profile?.preferred_username || profile?.email || 'Pengguna'

  const assetKpiValue =
    assetState.kind === 'loading' ? (
      <Skeleton className="h-9 w-20" />
    ) : assetState.kind === 'ready' ? (
      assetState.data.total.toLocaleString('id-ID')
    ) : (
      '—'
    )

  const assetKpiTrend =
    assetState.kind === 'loading'
      ? 'Memuat ringkasan aset…'
      : assetState.kind === 'ready'
        ? assetState.data.total === 0
          ? 'Belum ada aset terdaftar'
          : assetState.data.total > assetState.data.sampled
            ? `${assetState.data.activeCount} dari ${assetState.data.sampled} sampel berstatus Aktif`
            : `${assetState.data.activeCount} berstatus Aktif`
        : assetState.kind === 'error'
          ? 'Gagal memuat data aset'
          : assetState.kind === 'perm-error'
            ? 'Izin tidak bisa diperiksa'
            : assetState.reason === 'signed-out'
              ? 'Masuk untuk melihat data aset'
              : 'Butuh izin baca aset'

  const assetKpiTrendTone: StatusTone =
    assetState.kind === 'ready'
      ? 'success'
      : assetState.kind === 'error' || assetState.kind === 'perm-error'
        ? 'danger'
        : 'neutral'

  const systemCard = (
    <section
      aria-labelledby="system-health-heading"
      className="flex flex-col gap-4 rounded-[18px] border border-border bg-surface p-5"
    >
      <div className="flex items-start justify-between gap-3">
        <div>
          <h2 id="system-health-heading" className="text-[15px] font-bold text-ink">
            Status Sistem
          </h2>
          <p className="mt-0.5 text-xs font-medium text-ink-muted">Pemeriksaan langsung /healthz &amp; /readyz</p>
        </div>
        <div
          aria-hidden="true"
          className="flex size-9 shrink-0 items-center justify-center rounded-[11px] bg-canvas text-ink-secondary"
        >
          <Server className="size-[18px]" />
        </div>
      </div>

      <dl className="divide-y divide-border">
        <div className="flex items-center justify-between py-2.5">
          <dt className="text-sm font-medium text-ink-secondary">Backend</dt>
          <dd aria-live="polite" data-testid="status-backend">
            <SystemStatusBadge state={checks.backend} />
          </dd>
        </div>
        <div className="flex items-center justify-between py-2.5">
          <dt className="text-sm font-medium text-ink-secondary">Database</dt>
          <dd aria-live="polite" data-testid="status-database">
            <SystemStatusBadge state={checks.database} />
          </dd>
        </div>
      </dl>

      <Button type="button" variant="outline" className="w-full" disabled={checkingSystem} aria-busy={checkingSystem} onClick={recheckSystem}>
        <RefreshCw className="size-4" aria-hidden="true" />
        Periksa ulang
      </Button>
    </section>
  )

  const conditionCard = (
    <section
      aria-labelledby="asset-health-heading"
      className="flex flex-col gap-4 rounded-[18px] border border-border bg-surface p-5"
    >
      <div className="flex items-start justify-between gap-3">
        <div>
          <h2 id="asset-health-heading" className="text-[15px] font-bold text-ink">
            Kesehatan Kondisi Aset
          </h2>
          <p className="mt-0.5 text-xs font-medium text-ink-muted">
            {assetState.kind === 'ready'
              ? assetState.data.total > assetState.data.sampled
                ? `${assetState.data.total.toLocaleString('id-ID')} aset terdaftar · breakdown kondisi (sampel ${assetState.data.sampled} aset pertama)`
                : `${assetState.data.total.toLocaleString('id-ID')} aset terdaftar · breakdown kondisi terbaru`
              : 'Ringkasan kondisi berdasarkan data master aset'}
          </p>
        </div>
        {canReadAssets && (
          <Link
            to="/aset"
            className="inline-flex min-h-11 items-center gap-1 rounded-[10px] px-2 text-xs font-semibold text-primary hover:underline md:min-h-0 md:px-0"
          >
            Semua aset
            <ArrowRight className="size-3.5" aria-hidden="true" />
          </Link>
        )}
      </div>

      {assetState.kind === 'loading' && (
        <div role="status" aria-label="Memuat kondisi aset" className="space-y-3">
          <Skeleton className="h-3.5 w-full rounded-full" />
          <Skeleton className="h-9 w-full" />
          <Skeleton className="h-9 w-full" />
        </div>
      )}

      {assetState.kind === 'perm-error' && perms.status === 'error' && (
        <div role="alert" className="flex flex-col items-start gap-3 rounded-[14px] border border-danger-outline bg-tone-danger-bg/50 p-4">
          <p className="text-sm font-medium text-ink">Izin akses aset tidak bisa diperiksa.</p>
          <Button type="button" variant="outline" size="sm" onClick={perms.retry}>
            Coba lagi
          </Button>
        </div>
      )}

      {assetState.kind === 'error' && (
        <div role="alert" className="flex flex-col items-start gap-3 rounded-[14px] border border-danger-outline bg-tone-danger-bg/50 p-4">
          <p className="text-sm font-medium text-ink">Ringkasan kondisi aset gagal dimuat.</p>
          <Button type="button" variant="outline" size="sm" onClick={() => setAssetAttempt((n) => n + 1)}>
            Coba lagi
          </Button>
        </div>
      )}

      {assetState.kind === 'disabled' && (
        <div className="rounded-[14px] border border-border bg-canvas p-4">
          <p className="text-sm font-medium text-ink-secondary">
            {assetState.reason === 'signed-out'
              ? 'Masuk ke akun Anda untuk melihat ringkasan kondisi aset.'
              : 'Akun Anda belum memiliki izin baca aset (asset.read).'}
          </p>
        </div>
      )}

      {assetState.kind === 'ready' && assetState.data.sampled === 0 && (
        <div className="rounded-[14px] border border-border bg-canvas p-4 text-sm font-medium text-ink-secondary">
          Belum ada aset yang tercatat di organisasi ini.
        </div>
      )}

      {assetState.kind === 'ready' && assetState.data.sampled > 0 && (
        <>
          <div className="flex h-3.5 w-full gap-1 overflow-hidden rounded-full bg-soft-surface" aria-hidden="true">
            {assetState.data.conditions.map((c) => (
              <div
                key={c.name}
                style={{ width: `${Math.max(c.pct, 4)}%` }}
                className={`h-full first:rounded-l-full last:rounded-r-full ${c.barClass}`}
              />
            ))}
          </div>

          <ul className="divide-y divide-border">
            {assetState.data.conditions.map((c) => (
              <li key={c.name} className="flex items-center gap-2.5 py-2.5 text-[13px]">
                <span aria-hidden="true" className={`size-2.5 shrink-0 rounded-full ${c.barClass}`} />
                <span className="min-w-0 flex-1 truncate font-semibold text-ink">{c.name}</span>
                <span className="font-mono font-semibold text-ink">{c.count.toLocaleString('id-ID')}</span>
                <span className="w-11 text-right text-xs font-semibold text-ink-muted">{c.pct}%</span>
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  )

  if (mobile) {
    return (
      <div className="space-y-4">
        <h1 className="sr-only">Beranda</h1>
        <section className="rounded-[18px] border border-border bg-surface p-4">
          <p className="text-xs font-medium text-ink-secondary">Selamat datang,</p>
          <p className="mt-0.5 truncate text-xl font-bold text-ink">{auth.isAuthenticated ? greetingName : 'NoNameProject'}</p>
          {today && <p className="mt-1 text-xs font-medium text-ink-muted">{today}</p>}

          <div className="mt-4 grid grid-cols-2 gap-2.5">
            {canReadAssets ? (
              <>
                <Link
                  to="/aset"
                  className="flex min-h-12 items-center justify-center gap-2 rounded-[12px] bg-primary px-3 text-sm font-bold text-primary-foreground outline-none transition-colors hover:bg-primary-hover focus-visible:ring-[3px] focus-visible:ring-ring/50"
                >
                  <Package className="size-[18px]" aria-hidden="true" />
                  <span>Daftar Aset</span>
                </Link>
                <Link
                  to="/scan"
                  className="flex min-h-12 items-center justify-center gap-2 rounded-[12px] border border-border bg-surface px-3 text-sm font-bold text-ink outline-none transition-colors hover:bg-canvas focus-visible:ring-[3px] focus-visible:ring-ring/50"
                >
                  <ScanLine className="size-[18px]" aria-hidden="true" />
                  <span>Scan QR</span>
                </Link>
              </>
            ) : (
              <div className="col-span-2 text-xs font-medium text-ink-secondary">
                {auth.isAuthenticated
                  ? 'Akses cepat Aset dan Scan muncul bila akun memiliki izin baca aset.'
                  : 'Masuk untuk mengakses daftar aset dan fitur operasional.'}
              </div>
            )}
          </div>
        </section>

        <div className="grid grid-cols-2 gap-3">
          <KpiCard
            label="Aset Terdaftar"
            value={assetKpiValue}
            trend={assetKpiTrend}
            trendTone={assetKpiTrendTone}
            icon={<Package className="size-[18px]" />}
            iconTone="info"
          />
          <KpiCard
            label="Work Order"
            value="—"
            trend="Modul belum aktif"
            trendTone="neutral"
            icon={<Wrench className="size-[18px]" />}
            iconTone="neutral"
          />
        </div>

        {conditionCard}
        {systemCard}
      </div>
    )
  }

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-[28px] font-bold leading-[34px] tracking-tight text-ink">Beranda Operasional</h1>
          {today && <p className="mt-1 text-[13px] font-medium text-ink-secondary">{today}</p>}
        </div>
      </div>

      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <KpiCard
          label="Aset Terdaftar"
          value={assetKpiValue}
          trend={assetKpiTrend}
          trendTone={assetKpiTrendTone}
          icon={<Package className="size-[19px]" />}
          iconTone="info"
        />
        <KpiCard
          label="Work Order Aktif"
          value="—"
          trend="Modul belum aktif"
          trendTone="neutral"
          icon={<Wrench className="size-[19px]" />}
          iconTone="neutral"
        />
        <KpiCard
          label="Menunggu Approval"
          value="—"
          trend="Modul belum aktif"
          trendTone="neutral"
          icon={<FileCheck2 className="size-[19px]" />}
          iconTone="neutral"
        />
        <KpiCard
          label="Jadwal PM"
          value="—"
          trend="Modul belum aktif"
          trendTone="neutral"
          icon={<CalendarClock className="size-[19px]" />}
          iconTone="neutral"
        />
      </div>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
        <div className="space-y-4 lg:col-span-7">
          {conditionCard}

          <section
            aria-labelledby="ops-modules-heading"
            className="rounded-[18px] border border-border bg-surface p-5"
          >
            <div className="flex items-start justify-between gap-3">
              <div>
                <h2 id="ops-modules-heading" className="text-[15px] font-bold text-ink">
                  Modul Operasional
                </h2>
                <p className="mt-0.5 text-xs font-medium text-ink-muted">
                  Status kesiapan fitur operasional di lingkungan ini
                </p>
              </div>
              <div
                aria-hidden="true"
                className="flex size-9 shrink-0 items-center justify-center rounded-[11px] bg-canvas text-ink-secondary"
              >
                <Activity className="size-[18px]" />
              </div>
            </div>

            <ul className="mt-4 divide-y divide-border text-sm">
              <li className="flex items-center justify-between gap-3 py-2.5">
                <span className="font-medium text-ink">Work Order &amp; Perbaikan</span>
                <StatusPill tone="neutral">Belum aktif</StatusPill>
              </li>
              <li className="flex items-center justify-between gap-3 py-2.5">
                <span className="font-medium text-ink">Persetujuan (Approval)</span>
                <StatusPill tone="neutral">Belum aktif</StatusPill>
              </li>
              <li className="flex items-center justify-between gap-3 py-2.5">
                <span className="font-medium text-ink">Jadwal Perawatan (PM)</span>
                <StatusPill tone="neutral">Belum aktif</StatusPill>
              </li>
            </ul>
          </section>
        </div>

        <div className="lg:col-span-5">{systemCard}</div>
      </div>
    </div>
  )
}
