import { useCallback, useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import {
  ArrowLeft,
  ChevronRight,
  Cpu,
  Gauge,
  GitBranch,
  History as HistoryIcon,
  LayoutGrid,
  Link2,
  Lock,
  Paperclip,
  Pencil,
  QrCode,
  Unlink,
} from 'lucide-react'

import { LoadStatus } from '@/components/load'
import { StatusPill } from '@/components/StatusPill'
import { Toast } from '@/components/Toast'
import { Button } from '@/components/ui/button'
import { useLoad } from '@/components/useLoad'
import { cn } from '@/lib/utils'
import { inputClass } from '@/org/form'

import {
  assetApi,
  assetConditionTone,
  assetErrorMessage,
  assetStatusTone,
  attachmentApi,
  emptyFilter,
  eventDetail,
  eventLabels,
  eventTone,
  formatCost,
  openLabelSheet,
  serialOf,
  statusLabels,
  type Asset,
  type AssetEvent,
  type AssetInput,
} from './api'
import { AssetForm } from './AssetForm'
import { AttachmentsSection } from './AttachmentsSection'
import { CategoryIcon } from './helpers'
import { MetersSection } from './MetersSection'

interface Props {
  token: string
  id: string
  canManage: boolean
  onBack: () => void
  onOpen: (id: string) => void
}

type TabKey = 'summary' | 'components' | 'meters' | 'attachments' | 'history'

const TAB_LIST: readonly { key: TabKey; label: string; icon: typeof LayoutGrid }[] = [
  { key: 'summary', label: 'Ringkasan & Field Dinamis', icon: LayoutGrid },
  { key: 'components', label: 'Pohon Komponen', icon: GitBranch },
  { key: 'meters', label: 'Meter', icon: Gauge },
  { key: 'attachments', label: 'Lampiran', icon: Paperclip },
  { key: 'history', label: 'Riwayat', icon: HistoryIcon },
]

const when = (iso: string) => new Date(iso).toLocaleString('id-ID', { dateStyle: 'medium', timeStyle: 'short' })

function IdentityItem({
  label,
  locked = false,
  mono = false,
  children,
}: {
  label: string
  locked?: boolean
  mono?: boolean
  children: ReactNode
}) {
  return (
    <div className="min-w-0 space-y-1">
      <dt className="flex items-center gap-1 text-[11px] font-semibold text-ink-muted">
        <span>{label}</span>
        {locked && <Lock className="size-3 shrink-0 text-ink-muted" aria-hidden="true" />}
      </dt>
      <dd className={cn('break-words text-[13px] font-semibold text-ink', mono && 'font-mono')}>
        {children || <span className="text-ink-muted">—</span>}
      </dd>
    </div>
  )
}

/** Component hierarchy: parent (if any) → this asset → installed children. */
function ComponentsTree({ token, asset, onOpen }: { token: string; asset: Asset; onOpen: (id: string) => void }) {
  const [state, reload] = useLoad(
    useCallback(
      (s: AbortSignal) => assetApi.list(token, { ...emptyFilter, parentId: asset.id, sort: 'code' }, 0, s),
      [token, asset.id],
    ),
  )
  const headingId = useId()

  return (
    <section aria-labelledby={headingId} className="space-y-3 rounded-[18px] border border-border bg-surface p-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id={headingId} className="text-[15px] font-bold text-ink">
          Pohon Komponen ({asset.component_count})
        </h2>
        <span className="font-mono text-[11px] font-semibold text-ink-muted">parent_asset_id</span>
      </div>

      <LoadStatus state={state} onRetry={reload} />

      <div className="divide-y divide-border rounded-[14px] border border-border bg-canvas/40">
        {asset.parent && (
          <div className="flex items-center justify-between gap-3 px-3.5 py-2.5">
            <div className="flex min-w-0 items-center gap-2.5">
              <GitBranch className="size-4 shrink-0 text-primary" aria-hidden="true" />
              <div className="min-w-0">
                <button
                  type="button"
                  className="block truncate rounded-sm text-left text-[13px] font-semibold text-primary outline-none hover:underline underline-offset-2 focus-visible:ring-[3px] focus-visible:ring-ring/50"
                  onClick={() => onOpen(asset.parent!.id)}
                >
                  {asset.parent.name}
                </button>
                {asset.parent.code && <span className="block font-mono text-[11px] font-medium text-ink-muted">{asset.parent.code}</span>}
              </div>
            </div>
            <StatusPill tone="info" dot={false}>
              INDUK
            </StatusPill>
          </div>
        )}

        <div className={cn('flex items-center justify-between gap-3 bg-surface px-3.5 py-2.5', asset.parent && 'pl-7')}>
          <div className="flex min-w-0 items-center gap-2.5">
            <Cpu className="size-4 shrink-0 text-ink-secondary" aria-hidden="true" />
            <div className="min-w-0">
              <p className="truncate text-[13px] font-bold text-ink">{asset.name}</p>
              <p className="font-mono text-[11px] font-semibold text-primary">{asset.asset_code}</p>
            </div>
          </div>
          <StatusPill tone={asset.parent ? 'success' : 'info'}>
            {asset.parent ? 'TERPASANG' : 'INDUK'}
          </StatusPill>
        </div>

        {state.kind === 'ok' &&
          state.data.items.map((c) => (
            <div key={c.id} className={cn('flex items-center justify-between gap-3 px-3.5 py-2.5', asset.parent ? 'pl-11' : 'pl-8')}>
              <div className="flex min-w-0 items-center gap-2.5">
                <ChevronRight className="size-3.5 shrink-0 text-ink-muted" aria-hidden="true" />
                <div className="min-w-0">
                  <button
                    type="button"
                    className="block truncate rounded-sm text-left text-[13px] font-semibold text-ink outline-none transition-colors hover:text-primary hover:underline underline-offset-2 focus-visible:ring-[3px] focus-visible:ring-ring/50"
                    onClick={() => onOpen(c.id)}
                  >
                    {c.name}
                  </button>
                  <span className="block font-mono text-[11px] font-medium text-ink-muted">{c.asset_code}</span>
                </div>
              </div>
              <div className="flex shrink-0 items-center gap-1.5">
                <StatusPill tone="success">TERPASANG</StatusPill>
                <StatusPill tone={assetStatusTone(c.status)}>{statusLabels[c.status] ?? c.status}</StatusPill>
              </div>
            </div>
          ))}
      </div>

      {state.kind === 'ok' && state.data.items.length === 0 && (
        <p className="text-xs font-medium text-ink-muted">Belum ada komponen yang terpasang di aset ini.</p>
      )}
      {state.kind === 'ok' && state.data.total > state.data.items.length && (
        <p className="text-xs font-medium text-ink-muted">
          Menampilkan {state.data.items.length} dari {state.data.total} komponen.
        </p>
      )}
    </section>
  )
}

function HistoryTimeline({ token, id }: { token: string; id: string }) {
  const [items, setItems] = useState<AssetEvent[]>([])
  const [next, setNext] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const moreCtrlRef = useRef<AbortController | null>(null)
  const headingId = useId()

  // The parent remounts this with a new key on every write, so the history
  // is fetched again.
  useEffect(() => {
    const ctrl = new AbortController()
    assetApi
      .events(token, id, null, ctrl.signal)
      .then((p) => {
        setItems(p.items)
        setNext(p.next_cursor)
        setError(null)
        setLoading(false)
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setError(assetErrorMessage(err))
        setLoading(false)
      })
    return () => {
      ctrl.abort()
      moreCtrlRef.current?.abort()
    }
  }, [token, id])

  const more = async (cursor: string) => {
    moreCtrlRef.current?.abort()
    const ctrl = new AbortController()
    moreCtrlRef.current = ctrl
    setLoading(true)
    try {
      const p = await assetApi.events(token, id, cursor, ctrl.signal)
      if (ctrl.signal.aborted) return
      setItems((cur) => [...cur, ...p.items])
      setNext(p.next_cursor)
      setError(null)
    } catch (err) {
      if (err instanceof DOMException && err.name === 'AbortError') return
      setError(assetErrorMessage(err))
    } finally {
      if (!ctrl.signal.aborted) setLoading(false)
    }
  }

  return (
    <section aria-labelledby={headingId} className="space-y-4 rounded-[18px] border border-border bg-surface p-5">
      <div className="space-y-0.5">
        <h2 id={headingId} className="text-[15px] font-bold text-ink">
          Linimasa Riwayat
        </h2>
        <p className="flex items-center gap-1 text-[11px] font-semibold text-ink-muted">
          <Lock className="size-3 shrink-0" aria-hidden="true" />
          Append-only · tidak dapat diubah/dihapus
        </p>
      </div>

      {error && (
        <p role="alert" className="rounded-[11px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-sm font-medium text-destructive">
          {error}
        </p>
      )}

      {items.length > 0 && (
        <ol className="space-y-0">
          {items.map((e, idx) => {
            const detail = eventDetail(e)
            const isLast = idx === items.length - 1
            return (
              <li key={e.id} className="flex gap-3">
                <div className="flex w-3.5 shrink-0 flex-col items-center">
                  <span aria-hidden="true" className="mt-1.5 size-2.5 rounded-full bg-primary ring-4 ring-cobalt-tint" />
                  {!isLast && <span aria-hidden="true" className="my-1 w-0.5 flex-1 bg-border" />}
                </div>
                <div className={cn('min-w-0 flex-1 space-y-1', !isLast && 'pb-4')}>
                  <div className="flex flex-wrap items-center gap-2">
                    <StatusPill tone={eventTone(e.type)} dot={false}>
                      {eventLabels[e.type] ?? e.type}
                    </StatusPill>
                    <span className="font-mono text-[11px] font-medium text-ink-muted">{when(e.occurred_at)}</span>
                  </div>
                  {detail && <p className="text-[13px] font-semibold leading-snug text-ink">{detail}</p>}
                </div>
              </li>
            )
          })}
        </ol>
      )}

      {loading && <p className="text-xs font-medium text-ink-muted">Memuat…</p>}
      {!loading && items.length === 0 && !error && (
        <p className="text-sm font-medium text-ink-muted">Belum ada riwayat.</p>
      )}
      {next && !loading && (
        <Button variant="outline" size="sm" onClick={() => void more(next)}>
          Muat lagi
        </Button>
      )}
    </section>
  )
}

/** Picks the asset this one is installed in: search by name or code. */
function InstallPanel({ token, asset, onDone }: { token: string; asset: Asset; onDone: (a: Asset) => void }) {
  const [q, setQ] = useState('')
  const [found, setFound] = useState<Asset[]>([])
  const [searchedFor, setSearchedFor] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const inputId = useId()

  useEffect(() => {
    const trimmed = q.trim()
    if (!trimmed) return
    const ctrl = new AbortController()
    const timer = setTimeout(() => {
      assetApi
        .list(token, { ...emptyFilter, q: trimmed, siteId: asset.site.id, sort: 'code' }, 0, ctrl.signal)
        .then((p) => {
          setFound(p.items.filter((a) => a.id !== asset.id))
          setSearchedFor(trimmed)
          setError(null)
        })
        .catch((err: unknown) => {
          if (!(err instanceof DOMException && err.name === 'AbortError')) setError(assetErrorMessage(err))
        })
    }, 300)
    return () => {
      clearTimeout(timer)
      ctrl.abort()
    }
  }, [q, token, asset.id, asset.site.id])

  const install = async (parent: Asset) => {
    setBusy(true)
    setError(null)
    try {
      onDone(await assetApi.install(token, asset, parent.id))
    } catch (err) {
      setError(assetErrorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-3 rounded-[14px] border border-border bg-canvas/60 p-4">
      <label htmlFor={inputId} className="block text-xs font-semibold text-ink-secondary">
        Pasang di aset (cari kode atau nama, site yang sama)
      </label>
      <input
        id={inputId}
        type="search"
        placeholder="Ketik kode atau nama aset induk…"
        className={inputClass}
        value={q}
        maxLength={100}
        autoComplete="off"
        onChange={(e) => setQ(e.target.value)}
      />
      {error && (
        <p role="alert" className="text-xs font-medium text-destructive">
          {error}
        </p>
      )}
      {q.trim() && (
        <ul className="divide-y divide-border rounded-[11px] border border-border bg-surface">
          {searchedFor !== q.trim() ? (
            <li className="px-3 py-2.5 text-xs font-medium text-ink-muted">Mencari…</li>
          ) : found.length === 0 ? (
            <li className="px-3 py-2.5 text-xs font-medium text-ink-muted">Tidak ada aset induk yang cocok di site ini.</li>
          ) : (
            found.map((a) => (
              <li key={a.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm">
                <span className="min-w-0 truncate">
                  <span className="font-mono text-xs font-semibold text-primary">{a.asset_code}</span> ·{' '}
                  <span className="font-medium text-ink">{a.name}</span>
                </span>
                <Button size="sm" variant="outline" disabled={busy} onClick={() => void install(a)}>
                  Pasang di sini
                </Button>
              </li>
            ))
          )}
        </ul>
      )}
    </div>
  )
}

/** One asset: its data, components, meters, attachments, history, and management actions. */
export function AssetDetail({ token, id, canManage, onBack, onOpen }: Props) {
  const [state, reload] = useLoad(useCallback((s: AbortSignal) => assetApi.get(token, id, s), [token, id]))
  const [asset, setAsset] = useState<Asset | null>(null)
  const [mode, setMode] = useState<'view' | 'edit' | 'install'>('view')
  const [activeTab, setActiveTab] = useState<TabKey>('summary')
  const [notice, setNotice] = useState<{ variant: 'success' | 'error'; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const tabBaseId = useId()
  const tabRefs = useRef<Array<HTMLButtonElement | null>>([])

  // The asset on screen: what the last write returned, else what was loaded.
  const loaded = state.kind === 'ok' ? state.data : null
  const shown = asset ?? loaded

  if (!shown) {
    return (
      <div className="space-y-4">
        <Button variant="outline" size="sm" onClick={onBack}>
          <ArrowLeft aria-hidden="true" /> Kembali ke daftar
        </Button>
        <LoadStatus state={state} onRetry={reload} />
      </div>
    )
  }

  const a = shown
  const writable = canManage && a.status !== 'DIHAPUSKAN'
  const serial = serialOf(a)
  const customEntries = Object.entries(a.custom_fields)

  const save = async (input: AssetInput) => {
    const saved = await assetApi.update(token, a, input)
    setAsset(saved)
    setMode('view')
    setNotice({ variant: 'success', text: 'Perubahan disimpan.' })
  }

  const detach = async () => {
    setBusy(true)
    setNotice(null)
    try {
      setAsset(await assetApi.remove(token, a, ''))
      setNotice({ variant: 'success', text: 'Komponen dilepas dari induknya.' })
    } catch (err) {
      setNotice({ variant: 'error', text: assetErrorMessage(err) })
    } finally {
      setBusy(false)
    }
  }

  const printLabel = async () => {
    setBusy(true)
    setNotice(null)
    try {
      openLabelSheet(await attachmentApi.labels(token, [a.id]))
    } catch (err) {
      setNotice({ variant: 'error', text: `Cetak label gagal. ${assetErrorMessage(err)}` })
    } finally {
      setBusy(false)
    }
  }

  const onTabKeyDown = (e: KeyboardEvent<HTMLButtonElement>, index: number) => {
    let next = -1
    if (e.key === 'ArrowRight') next = (index + 1) % TAB_LIST.length
    else if (e.key === 'ArrowLeft') next = (index - 1 + TAB_LIST.length) % TAB_LIST.length
    else if (e.key === 'Home') next = 0
    else if (e.key === 'End') next = TAB_LIST.length - 1
    if (next >= 0) {
      e.preventDefault()
      setActiveTab(TAB_LIST[next].key)
      tabRefs.current[next]?.focus()
    }
  }

  return (
    <div className="space-y-4 pb-36 md:pb-0">
      {/* Breadcrumb & Back */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2 text-[13px] font-semibold text-ink-secondary">
          <Button variant="outline" size="sm" className="min-h-11 md:min-h-9" onClick={onBack}>
            <ArrowLeft aria-hidden="true" /> Kembali ke daftar
          </Button>
          <ChevronRight className="hidden size-4 text-ink-muted sm:inline" aria-hidden="true" />
          <span className="hidden font-mono text-ink sm:inline">{a.asset_code}</span>
        </div>
      </div>

      {notice && <Toast variant={notice.variant} title={notice.text} onDismiss={() => setNotice(null)} />}

      {mode === 'edit' ? (
        <div className="rounded-[18px] border border-border bg-surface p-5">
          <AssetForm token={token} initial={a} onSubmit={save} onCancel={() => setMode('view')} />
        </div>
      ) : (
        <>
          {/* Asset Header Card */}
          <div className="space-y-5 rounded-[18px] border border-border bg-surface p-5 md:p-6">
            <div className="flex flex-wrap items-start justify-between gap-4">
              <div className="flex min-w-0 items-start gap-4">
                <div className="flex size-14 shrink-0 items-center justify-center rounded-[16px] bg-cobalt-tint text-primary">
                  <CategoryIcon name={a.category.name} isTool={a.is_tool} className="size-7" />
                </div>
                <div className="min-w-0 space-y-1.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-mono text-[13px] font-semibold text-primary">{a.asset_code}</span>
                    <span className="inline-flex h-[22px] items-center rounded-[6px] bg-soft-surface px-2 font-mono text-[11px] font-semibold uppercase text-ink-secondary">
                      {a.category.name}
                    </span>
                    {a.is_tool && (
                      <span className="inline-flex h-[22px] items-center rounded-[6px] bg-cobalt-tint px-2 font-mono text-[11px] font-semibold uppercase text-primary">
                        ALAT KERJA
                      </span>
                    )}
                  </div>
                  <h1 className="break-words text-xl font-bold leading-tight text-ink md:text-[26px]">{a.name}</h1>
                  <div className="flex flex-wrap items-center gap-2 pt-0.5">
                    <StatusPill tone={assetStatusTone(a.status)}>{statusLabels[a.status] ?? a.status}</StatusPill>
                    {a.condition && <StatusPill tone={assetConditionTone(a.condition.name)}>{a.condition.name}</StatusPill>}
                  </div>
                </div>
              </div>

              {/* Action Buttons */}
              <div className="flex flex-wrap items-center gap-2">
                <Button variant="outline" size="sm" className="hidden md:inline-flex" disabled={busy} onClick={() => void printLabel()}>
                  <QrCode aria-hidden="true" /> Cetak Label QR
                </Button>
                {writable && (
                  <>
                    {a.parent ? (
                      <Button variant="outline" size="sm" className="min-h-11 md:min-h-9" disabled={busy} onClick={() => void detach()}>
                        <Unlink aria-hidden="true" /> Lepas dari induk
                      </Button>
                    ) : (
                      <Button
                        variant="outline"
                        size="sm"
                        className="min-h-11 md:min-h-9"
                        aria-expanded={mode === 'install'}
                        onClick={() => setMode(mode === 'install' ? 'view' : 'install')}
                      >
                        <Link2 aria-hidden="true" /> Pasang sebagai komponen
                      </Button>
                    )}
                    <Button size="sm" className="hidden md:inline-flex" onClick={() => setMode('edit')}>
                      <Pencil aria-hidden="true" /> Ubah
                    </Button>
                  </>
                )}
              </div>
            </div>

            {mode === 'install' && writable && (
              <InstallPanel
                token={token}
                asset={a}
                onDone={(saved) => {
                  setAsset(saved)
                  setMode('view')
                  setNotice({ variant: 'success', text: 'Aset dipasang sebagai komponen.' })
                }}
              />
            )}

            {/* Identity Grid */}
            <dl className="grid gap-x-5 gap-y-4 border-t border-border pt-4 sm:grid-cols-2 lg:grid-cols-4">
              <IdentityItem label="Lokasi">
                {a.site.name} › {a.location.name}
              </IdentityItem>
              <IdentityItem label="Departemen">{a.department.name}</IdentityItem>
              <IdentityItem label="PJ / Custodian">{a.custodian?.name}</IdentityItem>
              {serial ? (
                <IdentityItem label="Nomor seri" mono>
                  {serial}
                </IdentityItem>
              ) : (
                <IdentityItem label="Alat kerja">{a.is_tool ? 'Ya (bisa dipinjam)' : 'Tidak'}</IdentityItem>
              )}
              <IdentityItem label="Tanggal perolehan" mono>
                {a.acquired_at}
              </IdentityItem>
              {a.acquisition_cost !== undefined && (
                <IdentityItem label="Nilai perolehan" locked mono>
                  {a.acquisition_cost ? formatCost(a.acquisition_cost) : ''}
                </IdentityItem>
              )}
              <IdentityItem label="Supplier">{a.supplier?.name}</IdentityItem>
              <IdentityItem label="Vendor servis">{a.service_vendor?.name}</IdentityItem>
              {a.parent && (
                <IdentityItem label="Terpasang di induk">
                  <button
                    type="button"
                    className="rounded-sm text-left text-primary outline-none hover:underline underline-offset-2 focus-visible:ring-[3px] focus-visible:ring-ring/50"
                    onClick={() => onOpen(a.parent!.id)}
                  >
                    {a.parent.code ? `${a.parent.code} · ` : ''}
                    {a.parent.name}
                  </button>
                </IdentityItem>
              )}
            </dl>
          </div>

          {/* 5 WAI-ARIA Tabs */}
          <div className="border-b border-border">
            <div role="tablist" aria-label="Bagian detail aset" className="-mb-px flex gap-1 overflow-x-auto">
              {TAB_LIST.map((t, index) => {
                const selected = activeTab === t.key
                const Icon = t.icon
                return (
                  <button
                    key={t.key}
                    ref={(el) => {
                      tabRefs.current[index] = el
                    }}
                    id={`${tabBaseId}-tab-${t.key}`}
                    role="tab"
                    type="button"
                    aria-selected={selected}
                    aria-controls={`${tabBaseId}-panel-${t.key}`}
                    tabIndex={selected ? 0 : -1}
                    onClick={() => setActiveTab(t.key)}
                    onKeyDown={(e) => onTabKeyDown(e, index)}
                    className={cn(
                      'inline-flex min-h-11 shrink-0 items-center gap-2 border-b-2 px-3.5 text-[13px] whitespace-nowrap outline-none transition-colors focus-visible:ring-[3px] focus-visible:ring-ring/50',
                      selected
                        ? 'border-primary font-bold text-primary'
                        : 'border-transparent font-semibold text-ink-secondary hover:text-ink',
                    )}
                  >
                    <Icon className="size-4" aria-hidden="true" />
                    <span>{t.label}</span>
                    {t.key === 'components' && a.component_count > 0 && (
                      <span className="rounded-full bg-soft-surface px-1.5 py-0.5 font-mono text-[10px] font-semibold text-ink-secondary">
                        {a.component_count}
                      </span>
                    )}
                  </button>
                )
              })}
            </div>
          </div>

          {/* Tab Panels */}
          <div
            id={`${tabBaseId}-panel-${activeTab}`}
            role="tabpanel"
            aria-labelledby={`${tabBaseId}-tab-${activeTab}`}
            tabIndex={0}
            className="outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 rounded-[18px]"
          >
            {activeTab === 'summary' && (
              <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_340px]">
                <div className="space-y-4">
                  {/* Dynamic Fields Card */}
                  <section aria-labelledby={`${tabBaseId}-dyn-h`} className="space-y-4 rounded-[18px] border border-border bg-surface p-5">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <h2 id={`${tabBaseId}-dyn-h`} className="text-[15px] font-bold text-ink">
                        Field Dinamis · {a.category.name}
                      </h2>
                      {writable && (
                        <button
                          type="button"
                          onClick={() => setMode('edit')}
                          className="inline-flex min-h-11 items-center gap-1 rounded-md px-2.5 py-1 text-xs font-semibold text-primary outline-none hover:bg-cobalt-tint focus-visible:ring-[3px] focus-visible:ring-ring/50 md:min-h-8"
                        >
                          <Pencil className="size-3.5" aria-hidden="true" /> Ubah
                        </button>
                      )}
                    </div>

                    {customEntries.length === 0 ? (
                      <p className="rounded-[12px] border border-dashed border-border bg-canvas/50 px-4 py-5 text-sm font-medium text-ink-muted">
                        Belum ada field dinamis yang terisi untuk aset ini.
                      </p>
                    ) : (
                      <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                        {customEntries.map(([key, value]) => (
                          <div key={key} className="space-y-0.5 rounded-[12px] bg-canvas px-3 py-2.5">
                            <dt className="font-mono text-[11px] font-medium text-ink-muted">{key}</dt>
                            <dd className="break-words text-sm font-bold text-ink">
                              {value == null || value === '' ? '—' : typeof value === 'boolean' ? (value ? 'Ya' : 'Tidak') : String(value)}
                            </dd>
                          </div>
                        ))}
                      </dl>
                    )}
                  </section>

                  <ComponentsTree key={`sum-comp-${a.version}`} token={token} asset={a} onOpen={onOpen} />
                </div>

                <HistoryTimeline key={`sum-hist-${a.version}`} token={token} id={a.id} />
              </div>
            )}

            {activeTab === 'components' && <ComponentsTree key={`tab-comp-${a.version}`} token={token} asset={a} onOpen={onOpen} />}

            {activeTab === 'meters' && <MetersSection token={token} assetId={a.id} canManage={writable} />}

            {activeTab === 'attachments' && <AttachmentsSection token={token} assetId={a.id} canManage={writable} />}

            {activeTab === 'history' && <HistoryTimeline key={`tab-hist-${a.version}`} token={token} id={a.id} />}
          </div>

          {/* Mobile Sticky Thumb-Zone Action Bar */}
          <div className="fixed inset-x-0 bottom-[84px] z-30 flex items-center gap-2.5 border-t border-border bg-surface/95 px-4 py-2.5 backdrop-blur-xs md:hidden">
            <Button
              type="button"
              variant="outline"
              className="min-h-12 flex-1 rounded-[12px] text-sm font-bold"
              disabled={busy}
              onClick={() => void printLabel()}
            >
              <QrCode aria-hidden="true" /> Cetak QR
            </Button>
            {writable && (
              <Button
                type="button"
                className="min-h-12 flex-[1.4] rounded-[12px] text-sm font-bold"
                onClick={() => setMode('edit')}
              >
                <Pencil aria-hidden="true" /> Ubah Aset
              </Button>
            )}
          </div>
        </>
      )}
    </div>
  )
}
