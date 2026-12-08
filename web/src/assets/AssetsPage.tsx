import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { Download, Plus, QrCode } from 'lucide-react'

import { categoryApi } from '@/categories/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { DataTable, Pager, type Column } from '@/components/DataTable'
import { useLoad } from '@/components/useLoad'
import { inputClass } from '@/org/form'

import {
  PAGE_SIZE,
  assetApi,
  attachmentApi,
  openLabelSheet,
  assetErrorMessage,
  emptyFilter,
  saveBlob,
  statusLabels,
  type Asset,
  type AssetFilter,
  type AssetInput,
} from './api'
import { AssetDetail } from './AssetDetail'
import { AssetForm } from './AssetForm'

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
    { id: 'code', header: 'Kode', sortKey: 'code', cell: (a) => a.asset_code },
    {
      id: 'name',
      header: 'Nama',
      sortKey: 'name',
      cell: (a) => (
        <>
          <button type="button" className="text-left underline underline-offset-2" onClick={() => onOpen(a.id)}>
            {a.name}
          </button>
          {a.component_count > 0 && (
            <Badge variant="outline" className="ml-2">
              {a.component_count} komponen
            </Badge>
          )}
        </>
      ),
    },
    { id: 'status', header: 'Status', sortKey: 'status', cell: (a) => <Badge variant="secondary">{statusLabels[a.status] ?? a.status}</Badge> },
    { id: 'category', header: 'Kategori', cell: (a) => a.category.name },
    { id: 'location', header: 'Lokasi', cell: (a) => `${a.site.name} · ${a.location.name}` },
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
  const [notice, setNotice] = useState('')
  const [exporting, setExporting] = useState(false)
  const ids = { q: useId(), status: useId(), category: useId(), tool: useId() }
  const key = JSON.stringify([filter, offset, reload])
  const columns = useMemo(() => assetColumns((id) => onOpen(id)), [onOpen])
  const sortable = columns.filter((c) => c.sortKey)

  const [categories] = useLoad(useCallback((s: AbortSignal) => categoryApi.list(token, s), [token]))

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
    const timer = setTimeout(() => {
      setFilter((f) => (f.q === search ? f : { ...f, q: search }))
      setOffset(0)
    }, SEARCH_DELAY_MS)
    return () => clearTimeout(timer)
  }, [search])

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

  const change = (patch: Partial<AssetFilter>) => {
    setFilter((f) => ({ ...f, ...patch }))
    setOffset(0)
  }

  const sortBy = (sort: string) =>
    change({ sort, order: filter.sort === sort && filter.order === 'asc' ? 'desc' : 'asc' })

  const exportCsv = async () => {
    setExporting(true)
    setNotice('')
    try {
      const { blob, truncated } = await assetApi.exportCsv(getToken(), filter)
      saveBlob(blob, 'aset.csv')
      setNotice(truncated ? 'Export dipotong: hanya sebagian pertama yang diunduh. Persempit filter untuk sisanya.' : 'Export selesai.')
    } catch (err) {
      setNotice(`Export gagal. ${assetErrorMessage(err)}`)
    } finally {
      setExporting(false)
    }
  }

  const printLabels = async () => {
    const ids = (list?.items ?? []).slice(0, 100).map((a) => a.id)
    if (ids.length === 0) return
    setNotice('')
    try {
      openLabelSheet(await attachmentApi.labels(getToken(), ids))
    } catch (err) {
      setNotice(`Cetak label gagal. ${assetErrorMessage(err)}`)
    }
  }

  const create = async (input: AssetInput) => {
    const saved = await assetApi.create(getToken(), input)
    setCreating(false)
    setReload((n) => n + 1)
    onOpen(saved.id)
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

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-end gap-2">
        <div className="space-y-1">
          <label htmlFor={ids.q} className="text-sm font-medium">
            Cari kode atau nama
          </label>
          <input id={ids.q} type="search" className={inputClass} value={search} maxLength={100} autoComplete="off" onChange={(e) => setSearch(e.target.value)} />
        </div>
        <div className="space-y-1">
          <label htmlFor={ids.status} className="text-sm font-medium">
            Status
          </label>
          <select id={ids.status} className={inputClass} value={filter.status} onChange={(e) => change({ status: e.target.value })}>
            <option value="">Semua</option>
            {Object.entries(statusLabels).map(([value, label]) => (
              <option key={value} value={value}>
                {label}
              </option>
            ))}
          </select>
        </div>
        <div className="space-y-1">
          <label htmlFor={ids.category} className="text-sm font-medium">
            Kategori
          </label>
          <select id={ids.category} className={inputClass} value={filter.categoryId} onChange={(e) => change({ categoryId: e.target.value })}>
            <option value="">Semua</option>
            {categories.kind === 'ok' &&
              categories.data.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
          </select>
        </div>
        <div className="space-y-1">
          <label htmlFor={ids.tool} className="text-sm font-medium">
            Jenis
          </label>
          <select id={ids.tool} className={inputClass} value={filter.isTool} onChange={(e) => change({ isTool: e.target.value as AssetFilter['isTool'] })}>
            <option value="">Semua</option>
            <option value="true">Alat kerja</option>
            <option value="false">Bukan alat</option>
          </select>
        </div>
        <label className="flex h-9 items-center gap-2 text-sm">
          <input type="checkbox" className="size-4" checked={filter.roots === 'true'} onChange={(e) => change({ roots: e.target.checked ? 'true' : '' })} />
          Hanya aset induk
        </label>
        <div className="ml-auto flex gap-2">
          <Button variant="outline" disabled={exporting} onClick={() => void exportCsv()}>
            <Download aria-hidden="true" /> {exporting ? 'Mengunduh…' : 'Export CSV'}
          </Button>
          <Button variant="outline" disabled={!list?.items.length} onClick={() => void printLabels()}>
            <QrCode aria-hidden="true" /> Cetak label
          </Button>
          {canManage && (
            <Button onClick={() => setCreating(true)}>
              <Plus aria-hidden="true" /> Tambah aset
            </Button>
          )}
        </div>
      </div>

      <p role="status" className="text-sm text-muted-foreground">
        {notice}
      </p>
      {permError && (
        <p role="alert" className="text-sm text-destructive">
          Gagal memeriksa izin. {permError}
        </p>
      )}
      {creating && (
        <Card>
          <CardContent>
            <AssetForm token={token} initial={null} onSubmit={create} onCancel={() => setCreating(false)} />
          </CardContent>
        </Card>
      )}
      {list?.error && (
        <div className="space-y-2">
          <p role="alert" className="text-sm text-destructive">
            {list.error}
          </p>
          <Button size="sm" variant="outline" onClick={() => setReload((n) => n + 1)}>
            Coba lagi
          </Button>
        </div>
      )}

      <DataTable
        caption="Daftar aset"
        columns={columns}
        rows={list?.items}
        rowKey={(a) => a.id}
        loading={loading}
        sort={{ key: filter.sort, order: filter.order }}
        onSort={sortBy}
        renderCard={(a) => (
          <button type="button" className="w-full rounded-md border bg-background p-3 text-left" onClick={() => onOpen(a.id)}>
            <span className="block text-xs text-muted-foreground">{a.asset_code}</span>
            <span className="block font-medium">{a.name}</span>
            <span className="mt-1 flex items-center gap-2 text-xs text-muted-foreground">
              <Badge variant="secondary">{statusLabels[a.status] ?? a.status}</Badge>
              {a.site.name} · {a.location.name}
            </span>
          </button>
        )}
        cardsHeader={
          <div className="flex items-center gap-2">
            <label htmlFor="asset-sort" className="text-sm font-medium">
              Urutkan
            </label>
            <select
              id="asset-sort"
              className={inputClass}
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

      <p role="status" className="text-sm text-muted-foreground">
        {loading ? 'Memuat…' : total === 0 && !list.error ? 'Tidak ada aset yang cocok.' : `${from}–${to} dari ${total} aset`}
      </p>
      {!loading && <Pager offset={offset} pageSize={PAGE_SIZE} total={total} onChange={setOffset} />}
    </div>
  )
}
