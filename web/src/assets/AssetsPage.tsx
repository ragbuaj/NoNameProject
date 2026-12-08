import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import {
  Download,
  Eye,
  MapPin,
  Plus,
  QrCode,
  RotateCcw,
  Search,
  SlidersHorizontal,
  Wrench,
} from 'lucide-react'

import { categoryApi } from '@/categories/api'
import { DataTable, Pager, type Column } from '@/components/DataTable'
import { StatusPill } from '@/components/StatusPill'
import { Toast } from '@/components/Toast'
import { TreeSelect } from '@/components/tree/TreeSelect'
import { Button } from '@/components/ui/button'
import { useLoad } from '@/components/useLoad'
import { cn } from '@/lib/utils'
import { locationApi, parentOfLocation, type Location } from '@/locations/api'
import { orgApi } from '@/org/api'
import { inputClass } from '@/org/form'
import {
  MobileFilterSheet,
  type MobileFilterGroup,
  type MobileFilterToggle,
  type MobileFilterValue,
} from '@/shell/MobileFilterSheet'
import { configApi } from '@/tenantconfig/api'

import {
  PAGE_SIZE,
  assetApi,
  assetConditionTone,
  assetErrorMessage,
  assetStatusTone,
  attachmentApi,
  emptyFilter,
  openLabelSheet,
  saveBlob,
  serialOf,
  statusLabels,
  type Asset,
  type AssetFilter,
  type AssetInput,
} from './api'
import { AssetDetail } from './AssetDetail'
import { AssetForm } from './AssetForm'
import { CategoryIcon } from './helpers'

const SEARCH_DELAY_MS = 300

const isAbort = (err: unknown) => err instanceof DOMException && err.name === 'AbortError'

interface ListState {
  key: string
  items: Asset[]
  total: number
  error: string | null
}

function assetColumns(onOpen: (id: string) => void): Column<Asset>[] {
  return [
    {
      id: 'code',
      header: 'Kode',
      sortKey: 'code',
      cell: (a) => <span className="font-mono text-xs font-semibold text-primary">{a.asset_code}</span>,
    },
    {
      id: 'name',
      header: 'Nama',
      sortKey: 'name',
      cell: (a) => {
        const sn = serialOf(a)
        return (
          <div className="min-w-0 space-y-0.5">
            <div className="flex flex-wrap items-center gap-1.5">
              <button
                type="button"
                className="rounded-sm text-left text-[13px] font-semibold text-ink outline-none transition-colors hover:text-primary hover:underline underline-offset-2 focus-visible:ring-[3px] focus-visible:ring-ring/50"
                onClick={() => onOpen(a.id)}
              >
                {a.name}
              </button>
              {a.is_tool && (
                <span className="inline-flex h-[18px] items-center rounded-[5px] bg-soft-surface px-1.5 font-mono text-[10px] font-semibold uppercase text-ink-secondary">
                  ALAT
                </span>
              )}
              {a.component_count > 0 && (
                <span className="inline-flex h-[18px] items-center rounded-[5px] border border-border bg-canvas px-1.5 font-mono text-[10px] font-semibold text-ink-secondary">
                  {a.component_count} komponen
                </span>
              )}
            </div>
            {sn && <p className="font-mono text-[11px] font-medium text-ink-muted">SN {sn}</p>}
          </div>
        )
      },
    },
    {
      id: 'category',
      header: 'Kategori',
      cell: (a) => <span className="font-medium text-ink-secondary">{a.category.name}</span>,
    },
    {
      id: 'location',
      header: 'Lokasi',
      cell: (a) => (
        <span className="font-medium text-ink-secondary">
          {a.site.name} › {a.location.name}
        </span>
      ),
    },
    {
      id: 'condition',
      header: 'Kondisi',
      cell: (a) =>
        a.condition ? (
          <StatusPill tone={assetConditionTone(a.condition.name)}>{a.condition.name}</StatusPill>
        ) : (
          <span className="text-ink-muted">—</span>
        ),
    },
    {
      id: 'status',
      header: 'Status',
      sortKey: 'status',
      cell: (a) => <StatusPill tone={assetStatusTone(a.status)}>{statusLabels[a.status] ?? a.status}</StatusPill>,
    },
    {
      id: 'custodian',
      header: 'PJ',
      cell: (a) => <span className="font-medium text-ink-secondary">{a.custodian?.name ?? '—'}</span>,
    },
  ]
}

interface Props {
  token: string
  /** The asset open in the detail view, from the address. */
  assetId: string | null
  /** Optional initial search query from URL (?q=...). */
  initialQuery?: string
  onOpen: (id: string | null) => void
}

/** Assets → daftar: filter, sort and paging happen on the server. */
export function AssetsPage({ token, assetId, initialQuery = '', onOpen }: Props) {
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [canManage, setCanManage] = useState(false)
  const [permError, setPermError] = useState<string | null>(null)
  const [filter, setFilter] = useState<AssetFilter>(() => ({ ...emptyFilter, q: initialQuery }))
  const [search, setSearch] = useState(initialQuery)
  const [prevInitialQuery, setPrevInitialQuery] = useState(initialQuery)
  const [offset, setOffset] = useState(0)

  if (initialQuery !== prevInitialQuery) {
    setPrevInitialQuery(initialQuery)
    setSearch(initialQuery)
    setFilter((prev) => (prev.q === initialQuery ? prev : { ...prev, q: initialQuery }))
    setOffset(0)
  }

  const [reload, setReload] = useState(0)
  const [list, setList] = useState<ListState | null>(null)
  const [creating, setCreating] = useState(false)
  const [notice, setNotice] = useState<{ variant: 'success' | 'error'; text: string } | null>(null)
  const [exporting, setExporting] = useState(false)
  const [printing, setPrinting] = useState(false)
  const [filterSheetOpen, setFilterSheetOpen] = useState(false)
  const [draftLocationId, setDraftLocationId] = useState<string | null>(null)
  const [locations, setLocations] = useState<Location[]>([])

  const ids = {
    q: useId(),
    qMobile: useId(),
    location: useId(),
    locationMobile: useId(),
    status: useId(),
    category: useId(),
    condition: useId(),
    sortMobile: useId(),
  }
  const key = JSON.stringify([filter, offset, reload])
  const columns = useMemo(() => assetColumns((id) => onOpen(id)), [onOpen])
  const sortable = useMemo(() => columns.filter((c) => c.sortKey), [columns])

  const [categories] = useLoad(
    useCallback((s: AbortSignal) => (assetId ? Promise.resolve([]) : categoryApi.list(token, s)), [token, assetId]),
  )
  const [conditions] = useLoad(
    useCallback((s: AbortSignal) => (assetId ? Promise.resolve([]) : configApi.listConditions(token, s)), [token, assetId]),
  )

  // Best-effort load of accessible locations across companies/sites for the Location TreeSelect filter.
  useEffect(() => {
    if (assetId) return
    const ctrl = new AbortController()
    ;(async () => {
      try {
        const companies = await orgApi.listCompanies(getToken(), ctrl.signal)
        const siteResults = await Promise.allSettled(companies.map((c) => orgApi.listSites(getToken(), c.id, ctrl.signal)))
        const allSites = siteResults.flatMap((r) => (r.status === 'fulfilled' ? r.value : []))
        const locResults = await Promise.allSettled(allSites.map((s) => locationApi.list(getToken(), s.id, ctrl.signal)))
        if (ctrl.signal.aborted) return
        setLocations(locResults.flatMap((r) => (r.status === 'fulfilled' ? r.value : [])))
      } catch {
        // Callers without org/location read permissions still use the asset list cleanly.
      }
    })()
    return () => ctrl.abort()
  }, [getToken, assetId])

  useEffect(() => {
    const ctrl = new AbortController()
    assetApi
      .myPermissions(getToken(), ctrl.signal)
      .then((p) => {
        setCanManage(p.includes('asset.manage'))
        setPermError(null)
      })
      .catch((err: unknown) => {
        if (!isAbort(err)) setPermError(assetErrorMessage(err))
      })
    return () => ctrl.abort()
  }, [getToken, reload])

  useEffect(() => {
    if (search === filter.q) return
    const timer = setTimeout(() => {
      setFilter((f) => (f.q === search ? f : { ...f, q: search }))
      setOffset(0)
    }, SEARCH_DELAY_MS)
    return () => clearTimeout(timer)
  }, [search, filter.q])

  useEffect(() => {
    if (assetId) return
    const ctrl = new AbortController()
    assetApi
      .list(getToken(), filter, offset, ctrl.signal)
      .then((p) => setList({ key, items: p.items, total: p.total, error: null }))
      .catch((err: unknown) => {
        if (!isAbort(err)) setList({ key, items: [], total: 0, error: assetErrorMessage(err) })
      })
    return () => ctrl.abort()
    // key already holds filter, offset and reload.
  }, [getToken, filter, offset, key, assetId])

  const change = useCallback((patch: Partial<AssetFilter>) => {
    setFilter((f) => ({ ...f, ...patch }))
    setOffset(0)
  }, [])

  const resetFilters = useCallback(() => {
    setSearch('')
    setFilter((f) => ({ ...emptyFilter, sort: f.sort, order: f.order }))
    setOffset(0)
  }, [])

  const sortBy = useCallback(
    (sort: string) => change({ sort, order: filter.sort === sort && filter.order === 'asc' ? 'desc' : 'asc' }),
    [change, filter.sort, filter.order],
  )

  const exportCsv = async () => {
    setExporting(true)
    setNotice(null)
    try {
      const { blob, truncated } = await assetApi.exportCsv(getToken(), filter)
      saveBlob(blob, 'aset.csv')
      setNotice({
        variant: 'success',
        text: truncated
          ? 'Export dipotong: hanya sebagian pertama yang diunduh. Persempit filter untuk sisanya.'
          : 'Export CSV selesai diunduh.',
      })
    } catch (err) {
      setNotice({ variant: 'error', text: `Export gagal. ${assetErrorMessage(err)}` })
    } finally {
      setExporting(false)
    }
  }

  const printLabels = async () => {
    const targetIds = (list?.items ?? []).slice(0, 100).map((a) => a.id)
    if (targetIds.length === 0) return
    setPrinting(true)
    setNotice(null)
    try {
      openLabelSheet(await attachmentApi.labels(getToken(), targetIds))
    } catch (err) {
      setNotice({ variant: 'error', text: `Cetak label gagal. ${assetErrorMessage(err)}` })
    } finally {
      setPrinting(false)
    }
  }

  const create = async (input: AssetInput) => {
    const saved = await assetApi.create(getToken(), input)
    setCreating(false)
    setReload((n) => n + 1)
    onOpen(saved.id)
  }

  const categoryList = useMemo(() => (categories.kind === 'ok' ? categories.data : []), [categories])
  const conditionList = useMemo(() => (conditions.kind === 'ok' ? conditions.data : []), [conditions])

  const mobileFilterGroups = useMemo<MobileFilterGroup[]>(() => {
    const groups: MobileFilterGroup[] = [
      {
        id: 'status',
        label: 'Status',
        multiple: false,
        options: Object.entries(statusLabels).map(([value, label]) => ({ value, label })),
      },
    ]
    if (categoryList.length > 0) {
      groups.push({
        id: 'category',
        label: 'Kategori',
        multiple: false,
        options: categoryList.map((c) => ({ value: c.id, label: c.name })),
      })
    }
    if (conditionList.length > 0) {
      groups.push({
        id: 'condition',
        label: 'Kondisi',
        multiple: false,
        options: conditionList.map((c) => ({ value: c.id, label: c.name })),
      })
    }
    return groups
  }, [categoryList, conditionList])

  const mobileFilterToggles = useMemo<MobileFilterToggle[]>(
    () => [
      { id: 'isTool', label: 'Alat kerja (Tools)', description: 'Hanya tampilkan aset yang ditandai sebagai alat kerja' },
      { id: 'roots', label: 'Hanya aset induk', description: 'Sembunyikan komponen yang terpasang di aset lain' },
    ],
    [],
  )

  const mobileFilterValue = useMemo<MobileFilterValue>(
    () => ({
      chips: {
        status: filter.status ? [filter.status] : [],
        category: filter.categoryId ? [filter.categoryId] : [],
        condition: filter.conditionId ? [filter.conditionId] : [],
      },
      toggles: {
        isTool: filter.isTool === 'true',
        roots: filter.roots === 'true',
      },
    }),
    [filter.status, filter.categoryId, filter.conditionId, filter.isTool, filter.roots],
  )

  const openMobileFilters = () => {
    setDraftLocationId(filter.locationId || null)
    setFilterSheetOpen(true)
  }

  const applyMobileFilters = (next: MobileFilterValue) => {
    change({
      status: next.chips.status?.[0] ?? '',
      categoryId: next.chips.category?.[0] ?? '',
      conditionId: next.chips.condition?.[0] ?? '',
      locationId: draftLocationId ?? '',
      isTool: next.toggles.isTool ? 'true' : '',
      roots: next.toggles.roots ? 'true' : '',
    })
  }

  if (assetId) {
    return (
      <AssetDetail
        key={assetId}
        token={token}
        id={assetId}
        canManage={canManage}
        onBack={() => {
          setReload((n) => n + 1)
          onOpen(null)
        }}
        onOpen={onOpen}
      />
    )
  }

  const loading = !list || list.key !== key
  const total = list?.total ?? 0
  const from = total === 0 ? 0 : offset + 1
  const to = Math.min(offset + PAGE_SIZE, total)
  const hasActiveFilter = Boolean(
    filter.q || filter.status || filter.categoryId || filter.conditionId || filter.locationId || filter.isTool || filter.roots,
  )
  const activeFilterCount = [
    filter.status,
    filter.categoryId,
    filter.conditionId,
    filter.locationId,
    filter.isTool,
    filter.roots,
  ].filter(Boolean).length

  return (
    <div className="space-y-4">
      {/* Page Header */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-[24px] font-bold leading-tight tracking-tight text-ink md:text-[28px]">Aset</h1>
          <p className="mt-0.5 text-[13px] font-medium text-ink-secondary">
            {loading ? 'Memuat daftar aset…' : `${total.toLocaleString('id-ID')} aset terdaftar`}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" className="min-h-11 md:h-[42px] md:min-h-0 md:px-4" disabled={exporting} onClick={() => void exportCsv()}>
            <Download aria-hidden="true" /> {exporting ? 'Mengunduh…' : 'Export CSV'}
          </Button>
          <Button variant="outline" size="sm" className="min-h-11 md:h-[42px] md:min-h-0 md:px-4" disabled={!list?.items.length || printing} onClick={() => void printLabels()}>
            <QrCode aria-hidden="true" /> {printing ? 'Menyiapkan…' : 'Cetak label'}
          </Button>
          {canManage && (
            <Button size="sm" className="min-h-11 md:h-[42px] md:min-h-0 md:px-[18px]" onClick={() => setCreating(true)}>
              <Plus aria-hidden="true" /> Tambah aset
            </Button>
          )}
        </div>
      </div>

      {notice && <Toast variant={notice.variant} title={notice.text} onDismiss={() => setNotice(null)} />}

      {permError && (
        <p role="alert" className="rounded-[12px] border border-danger-outline bg-tone-danger-bg px-3.5 py-2.5 text-sm font-medium text-destructive">
          Gagal memeriksa izin. {permError}
        </p>
      )}

      {creating && (
        <div className="rounded-[18px] border border-border bg-surface p-5">
          <AssetForm token={token} initial={null} onSubmit={create} onCancel={() => setCreating(false)} />
        </div>
      )}

      {list?.error && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-[14px] border border-danger-outline bg-tone-danger-bg px-4 py-3">
          <p role="alert" className="text-sm font-medium text-destructive">
            {list.error}
          </p>
          <Button size="sm" variant="outline" onClick={() => setReload((n) => n + 1)}>
            Coba lagi
          </Button>
        </div>
      )}

      {/* Mobile Search + Filter Button + Quick Filter Chips */}
      <div className="space-y-3 md:hidden">
        <div className="flex items-center gap-2">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute left-3.5 top-1/2 size-5 -translate-y-1/2 text-ink-muted" aria-hidden="true" />
            <input
              id={ids.qMobile}
              type="search"
              aria-label="Cari aset atau kode"
              placeholder="Cari aset atau kode…"
              value={search}
              maxLength={100}
              autoComplete="off"
              onChange={(e) => setSearch(e.target.value)}
              className="min-h-12 w-full rounded-[14px] border border-border bg-surface pl-11 pr-3.5 text-base font-medium text-ink outline-none transition-colors placeholder:text-ink-muted focus-visible:border-primary focus-visible:ring-[3px] focus-visible:ring-ring/50"
            />
          </div>
          <button
            type="button"
            aria-label={activeFilterCount > 0 ? `Filter aset (${activeFilterCount} aktif)` : 'Filter aset'}
            onClick={openMobileFilters}
            className={cn(
              'relative flex size-12 shrink-0 items-center justify-center rounded-[14px] border outline-none transition-colors focus-visible:ring-[3px] focus-visible:ring-ring/50',
              activeFilterCount > 0
                ? 'border-primary bg-cobalt-tint text-primary'
                : 'border-border bg-surface text-ink hover:bg-canvas',
            )}
          >
            <SlidersHorizontal className="size-5" aria-hidden="true" />
            {activeFilterCount > 0 && (
              <span aria-hidden="true" className="absolute right-2 top-2 size-2 rounded-full bg-primary" />
            )}
          </button>
        </div>

        <div className="flex gap-2 overflow-x-auto pb-0.5" role="group" aria-label="Filter cepat aset">
          <button
            type="button"
            aria-pressed={!hasActiveFilter}
            onClick={resetFilters}
            className={cn(
              'inline-flex min-h-11 shrink-0 items-center rounded-full border px-3.5 text-[13px] font-semibold outline-none transition-colors focus-visible:ring-[3px] focus-visible:ring-ring/50',
              !hasActiveFilter
                ? 'border-primary bg-cobalt-tint text-primary'
                : 'border-border bg-surface text-ink-secondary hover:bg-canvas',
            )}
          >
            Semua
          </button>
          {categoryList.slice(0, 4).map((c) => {
            const active = filter.categoryId === c.id
            return (
              <button
                key={c.id}
                type="button"
                aria-pressed={active}
                onClick={() => change({ categoryId: active ? '' : c.id })}
                className={cn(
                  'inline-flex min-h-11 shrink-0 items-center rounded-full border px-3.5 text-[13px] font-semibold outline-none transition-colors focus-visible:ring-[3px] focus-visible:ring-ring/50',
                  active
                    ? 'border-primary bg-cobalt-tint text-primary'
                    : 'border-border bg-surface text-ink-secondary hover:bg-canvas',
                )}
              >
                {c.name}
              </button>
            )
          })}
          <button
            type="button"
            aria-pressed={filter.isTool === 'true'}
            onClick={() => change({ isTool: filter.isTool === 'true' ? '' : 'true' })}
            className={cn(
              'inline-flex min-h-11 shrink-0 items-center gap-1.5 rounded-full border px-3.5 text-[13px] font-semibold outline-none transition-colors focus-visible:ring-[3px] focus-visible:ring-ring/50',
              filter.isTool === 'true'
                ? 'border-primary bg-cobalt-tint text-primary'
                : 'border-border bg-surface text-ink-secondary hover:bg-canvas',
            )}
          >
            <Wrench className="size-3.5" aria-hidden="true" />
            Alat/Tools
          </button>
        </div>
      </div>

      {/* Main Content Surface (Desktop Card wrapper; transparent on mobile so cards float on canvas) */}
      <div className="space-y-4 md:rounded-[18px] md:border md:border-border md:bg-surface md:p-4">
        {/* Desktop Filter Bar */}
        <div className="hidden flex-wrap items-end gap-2.5 md:flex">
          <div className="min-w-[220px] flex-[1.4] space-y-1">
            <label htmlFor={ids.q} className="text-xs font-semibold text-ink-secondary">
              Cari kode atau nama
            </label>
            <div className="relative">
              <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-ink-muted" aria-hidden="true" />
              <input
                id={ids.q}
                type="search"
                placeholder="Cari kode, nama, nomor seri…"
                className={cn(inputClass, 'pl-9')}
                value={search}
                maxLength={100}
                autoComplete="off"
                onChange={(e) => setSearch(e.target.value)}
              />
            </div>
          </div>

          {locations.length > 0 && (
            <div className="min-w-[170px] flex-1 space-y-1">
              <label htmlFor={ids.location} className="text-xs font-semibold text-ink-secondary">
                Lokasi
              </label>
              <div className={cn('rounded-[11px]', filter.locationId && '[&>select]:border-primary [&>select]:bg-cobalt-tint/60 [&>select]:text-primary')}>
                <TreeSelect
                  id={ids.location}
                  items={locations}
                  parentOf={parentOfLocation}
                  value={filter.locationId || null}
                  emptyLabel="Semua lokasi"
                  onChange={(id) => change({ locationId: id ?? '' })}
                />
              </div>
            </div>
          )}

          <div className="min-w-[140px] flex-1 space-y-1">
            <label htmlFor={ids.category} className="text-xs font-semibold text-ink-secondary">
              Kategori
            </label>
            <select
              id={ids.category}
              className={cn(inputClass, filter.categoryId && 'border-primary bg-cobalt-tint/60 font-semibold text-primary')}
              value={filter.categoryId}
              onChange={(e) => change({ categoryId: e.target.value })}
            >
              <option value="">Semua kategori</option>
              {categoryList.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </select>
          </div>

          <div className="min-w-[135px] flex-1 space-y-1">
            <label htmlFor={ids.status} className="text-xs font-semibold text-ink-secondary">
              Status
            </label>
            <select
              id={ids.status}
              className={cn(inputClass, filter.status && 'border-primary bg-cobalt-tint/60 font-semibold text-primary')}
              value={filter.status}
              onChange={(e) => change({ status: e.target.value })}
            >
              <option value="">Semua status</option>
              {Object.entries(statusLabels).map(([value, label]) => (
                <option key={value} value={value}>
                  {label}
                </option>
              ))}
            </select>
          </div>

          {conditionList.length > 0 && (
            <div className="min-w-[135px] flex-1 space-y-1">
              <label htmlFor={ids.condition} className="text-xs font-semibold text-ink-secondary">
                Kondisi
              </label>
              <select
                id={ids.condition}
                className={cn(inputClass, filter.conditionId && 'border-primary bg-cobalt-tint/60 font-semibold text-primary')}
                value={filter.conditionId}
                onChange={(e) => change({ conditionId: e.target.value })}
              >
                <option value="">Semua kondisi</option>
                {conditionList.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
            </div>
          )}

          <div className="flex h-[42px] items-center gap-0.5 rounded-[11px] bg-soft-surface p-[3px]" role="group" aria-label="Filter alat kerja">
            <button
              type="button"
              aria-pressed={filter.isTool === ''}
              onClick={() => change({ isTool: '' })}
              className={cn(
                'flex h-full items-center rounded-[8px] px-2.5 text-xs font-semibold outline-none transition-colors focus-visible:ring-[3px] focus-visible:ring-ring/50',
                filter.isTool === '' ? 'bg-surface font-bold text-ink shadow-xs' : 'text-ink-secondary hover:text-ink',
              )}
            >
              Semua
            </button>
            <button
              type="button"
              aria-pressed={filter.isTool === 'true'}
              onClick={() => change({ isTool: filter.isTool === 'true' ? '' : 'true' })}
              className={cn(
                'flex h-full items-center gap-1 rounded-[8px] px-2.5 text-xs font-semibold outline-none transition-colors focus-visible:ring-[3px] focus-visible:ring-ring/50',
                filter.isTool === 'true' ? 'bg-surface font-bold text-primary shadow-xs' : 'text-ink-secondary hover:text-ink',
              )}
            >
              <Wrench className="size-3.5" aria-hidden="true" />
              Alat/Tools
            </button>
          </div>

          <label className="flex h-[42px] cursor-pointer items-center gap-2 rounded-[11px] border border-border bg-surface px-3 text-xs font-semibold text-ink-secondary">
            <input
              type="checkbox"
              className="size-4 accent-primary"
              checked={filter.roots === 'true'}
              onChange={(e) => change({ roots: e.target.checked ? 'true' : '' })}
            />
            Hanya aset induk
          </label>

          {hasActiveFilter && (
            <Button type="button" variant="outline" onClick={resetFilters}>
              <RotateCcw aria-hidden="true" /> Reset
            </Button>
          )}
        </div>

        <DataTable
          caption="Daftar aset"
          columns={columns}
          rows={list?.items}
          rowKey={(a) => a.id}
          loading={loading}
          sort={{ key: filter.sort, order: filter.order }}
          onSort={sortBy}
          renderCard={(a) => (
            <article className="space-y-3 rounded-[16px] border border-border bg-surface p-3.5">
              <div className="flex items-start gap-3">
                <div className="flex size-11 shrink-0 items-center justify-center rounded-[12px] bg-cobalt-tint text-primary">
                  <CategoryIcon name={a.category.name} isTool={a.is_tool} />
                </div>
                <div className="min-w-0 flex-1 space-y-0.5">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="font-mono text-xs font-semibold text-primary">{a.asset_code}</span>
                    {a.is_tool && (
                      <span className="inline-flex h-[18px] items-center rounded-[5px] bg-soft-surface px-1.5 font-mono text-[10px] font-semibold uppercase text-ink-secondary">
                        ALAT
                      </span>
                    )}
                  </div>
                  <h2 className="truncate text-[15px] font-bold leading-snug text-ink">{a.name}</h2>
                  <p className="flex items-center gap-1 text-xs font-medium text-ink-secondary">
                    <MapPin className="size-3.5 shrink-0 text-ink-muted" aria-hidden="true" />
                    <span className="truncate">
                      {a.site.name} › {a.location.name}
                    </span>
                  </p>
                </div>
              </div>

              <div className="flex flex-wrap items-center gap-1.5">
                <StatusPill tone={assetStatusTone(a.status)}>{statusLabels[a.status] ?? a.status}</StatusPill>
                {a.condition && <StatusPill tone={assetConditionTone(a.condition.name)}>{a.condition.name}</StatusPill>}
                {a.component_count > 0 && (
                  <span className="inline-flex h-6 items-center rounded-full border border-border bg-canvas px-2.5 font-mono text-[11px] font-semibold text-ink-secondary">
                    {a.component_count} komponen
                  </span>
                )}
              </div>

              <div className="flex gap-2">
                <Button
                  type="button"
                  variant="outline"
                  className="min-h-11 flex-1 rounded-[11px] text-sm font-bold"
                  aria-label={`Detail ${a.name}`}
                  onClick={() => onOpen(a.id)}
                >
                  <Eye className="size-4" aria-hidden="true" />
                  Detail
                </Button>
              </div>
            </article>
          )}
          cardsHeader={
            <div className="flex items-center justify-between gap-2">
              <label htmlFor={ids.sortMobile} className="text-xs font-semibold text-ink-secondary">
                Urutkan
              </label>
              <select
                id={ids.sortMobile}
                className={cn(inputClass, 'max-w-[220px]')}
                value={`${filter.sort}:${filter.order}`}
                onChange={(e) => {
                  const [sort, order] = e.target.value.split(':')
                  change({ sort, order: order === 'desc' ? 'desc' : 'asc' })
                }}
              >
                {sortable.flatMap((c) => [
                  <option key={`${c.sortKey}:asc`} value={`${c.sortKey}:asc`}>
                    {c.header} (A–Z)
                  </option>,
                  <option key={`${c.sortKey}:desc`} value={`${c.sortKey}:desc`}>
                    {c.header} (Z–A)
                  </option>,
                ])}
              </select>
            </div>
          }
        />

        <div className="flex flex-wrap items-center justify-between gap-3">
          <p role="status" className="text-[13px] font-medium text-ink-secondary">
            {loading ? 'Memuat…' : total === 0 && !list.error ? 'Tidak ada aset yang cocok.' : `${from}–${to} dari ${total} aset`}
          </p>
          {!loading && <Pager offset={offset} pageSize={PAGE_SIZE} total={total} onChange={setOffset} />}
        </div>
      </div>

      <MobileFilterSheet
        open={filterSheetOpen}
        title="Filter Aset"
        onClose={() => setFilterSheetOpen(false)}
        groups={mobileFilterGroups}
        toggles={mobileFilterToggles}
        value={mobileFilterValue}
        onApply={applyMobileFilters}
        onReset={() => setDraftLocationId(null)}
        extra={
          locations.length > 0 ? (
            <div className="space-y-1.5">
              <label htmlFor={ids.locationMobile} className="text-[13px] font-semibold text-ink-secondary">
                Lokasi
              </label>
              <div className={cn('rounded-[11px]', draftLocationId && '[&>select]:border-primary [&>select]:bg-cobalt-tint/60 [&>select]:text-primary')}>
                <TreeSelect
                  id={ids.locationMobile}
                  items={locations}
                  parentOf={parentOfLocation}
                  value={draftLocationId}
                  emptyLabel="Semua lokasi"
                  onChange={setDraftLocationId}
                />
              </div>
            </div>
          ) : undefined
        }
      />
    </div>
  )
}
