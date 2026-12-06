import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { ArrowLeft, Download, Plus, QrCode } from 'lucide-react'

import { categoryApi } from '@/categories/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DataTable, Pager, type Column } from '@/components/DataTable'
import { FilterBar, FilterField, type FilterChip } from '@/components/FilterBar'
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
import { AssetStatusBadge } from './StatusBadge'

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
      primary: true,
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
    { id: 'status', header: 'Status', sortKey: 'status', cell: (a) => <AssetStatusBadge status={a.status} /> },
    { id: 'category', header: 'Kategori', cell: (a) => a.category.name },
    { id: 'location', header: 'Lokasi', cell: (a) => `${a.site.name} · ${a.location.name}` },
  ]
}

interface Props {
  token: string
  /** The asset open in the detail view, from the address. */
  assetId: string | null
  /**
   * Which page of the asset flow is on screen: the detail (default), the
   * form for a new asset (/aset/baru) or the form that edits assetId
   * (/aset/<id>/ubah). Forms with this many fields get their own route.
   */
  view?: 'new' | 'edit'
  /** Goes to an asset, to the list (null), or to one of the form pages. */
  onOpen: (id: string | null, view?: 'new' | 'edit') => void
}

/** Assets → daftar: filter, sort and paging happen on the server. */
export function AssetsPage({ token, assetId, view, onOpen }: Props) {
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [canManage, setCanManage] = useState(false)
  const [permError, setPermError] = useState<string | null>(null)
  const [filter, setFilter] = useState<AssetFilter>(emptyFilter)
  const [search, setSearch] = useState('')
  const [offset, setOffset] = useState(0)
  const [reload, setReload] = useState(0)
  const [list, setList] = useState<ListState | null>(null)
  const [notice, setNotice] = useState('')
  const [exporting, setExporting] = useState(false)
  const key = JSON.stringify([filter, offset, reload])
  const columns = useMemo(() => assetColumns((id) => onOpen(id)), [onOpen])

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

  const reset = () => change({ status: '', categoryId: '', isTool: '', roots: '' })
  const categoryName = categories.kind === 'ok' ? (id: string) => categories.data.find((c) => c.id === id)?.name ?? id : (id: string) => id
  const chips: FilterChip[] = [
    filter.status && { id: 'status', label: `Status: ${statusLabels[filter.status] ?? filter.status}`, onRemove: () => change({ status: '' }) },
    filter.categoryId && { id: 'category', label: `Kategori: ${categoryName(filter.categoryId)}`, onRemove: () => change({ categoryId: '' }) },
    filter.isTool && { id: 'tool', label: filter.isTool === 'true' ? 'Alat kerja' : 'Bukan alat', onRemove: () => change({ isTool: '' }) },
    filter.roots === 'true' && { id: 'roots', label: 'Hanya aset induk', onRemove: () => change({ roots: '' }) },
  ].filter((c): c is FilterChip => Boolean(c))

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
    setReload((n) => n + 1)
    onOpen(saved.id)
  }

  if (view === 'new') {
    return (
      <div className="space-y-4">
        <Button variant="outline" size="sm" onClick={() => onOpen(null)}>
          <ArrowLeft aria-hidden="true" /> Kembali ke daftar
        </Button>
        <div className="max-w-4xl rounded-lg border bg-card p-4">
          <AssetForm token={token} initial={null} onSubmit={create} onCancel={() => onOpen(null)} />
        </div>
      </div>
    )
  }

  if (assetId) {
    return (
      <AssetDetail
        key={assetId}
        token={token}
        id={assetId}
        canManage={canManage}
        editing={view === 'edit'}
        onEdit={(on) => onOpen(assetId, on ? 'edit' : undefined)}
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
      <FilterBar
        searchLabel="Cari kode atau nama"
        search={search}
        onSearch={setSearch}
        chips={chips}
        onReset={reset}
        actions={
          <>
            <Button variant="outline" disabled={exporting} onClick={() => void exportCsv()}>
              <Download aria-hidden="true" /> {exporting ? 'Mengunduh…' : 'Export CSV'}
            </Button>
            <Button variant="outline" disabled={!list?.items.length} onClick={() => void printLabels()}>
              <QrCode aria-hidden="true" /> Cetak label
            </Button>
            {canManage && (
              <Button onClick={() => onOpen(null, 'new')}>
                <Plus aria-hidden="true" /> Tambah aset
              </Button>
            )}
          </>
        }
      >
        <FilterField label="Status">
          {(id) => (
            <select id={id} className={inputClass} value={filter.status} onChange={(e) => change({ status: e.target.value })}>
              <option value="">Semua</option>
              {Object.entries(statusLabels).map(([value, label]) => (
                <option key={value} value={value}>
                  {label}
                </option>
              ))}
            </select>
          )}
        </FilterField>
        <FilterField label="Kategori">
          {(id) => (
            <select id={id} className={inputClass} value={filter.categoryId} onChange={(e) => change({ categoryId: e.target.value })}>
              <option value="">Semua</option>
              {categories.kind === 'ok' &&
                categories.data.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
            </select>
          )}
        </FilterField>
        <FilterField label="Jenis">
          {(id) => (
            <select id={id} className={inputClass} value={filter.isTool} onChange={(e) => change({ isTool: e.target.value as AssetFilter['isTool'] })}>
              <option value="">Semua</option>
              <option value="true">Alat kerja</option>
              <option value="false">Bukan alat</option>
            </select>
          )}
        </FilterField>
        <label className="flex items-center gap-2 text-sm">
          <input type="checkbox" className="size-4" checked={filter.roots === 'true'} onChange={(e) => change({ roots: e.target.checked ? 'true' : '' })} />
          Hanya aset induk
        </label>
      </FilterBar>

      <p role="status" className="text-sm text-muted-foreground">
        {notice}
      </p>
      {permError && (
        <p role="alert" className="text-sm text-destructive">
          Gagal memeriksa izin. {permError}
        </p>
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
        onSort={(next) => change({ sort: next.key, order: next.order })}
      />

      <p role="status" className="text-sm text-muted-foreground">
        {loading ? 'Memuat…' : total === 0 && !list.error ? 'Tidak ada aset yang cocok.' : `${from}–${to} dari ${total} aset`}
      </p>
      {!loading && <Pager offset={offset} pageSize={PAGE_SIZE} total={total} onChange={setOffset} />}
    </div>
  )
}
