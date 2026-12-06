import { useCallback, useEffect, useId, useState } from 'react'
import { ArrowLeft } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { LoadStatus } from '@/components/load'
import { useLoad } from '@/components/useLoad'
import { inputClass } from '@/org/form'

import {
  assetApi,
  assetErrorMessage,
  emptyFilter,
  eventDetail,
  eventLabels,
  formatCost,
  type Asset,
  type AssetEvent,
  type AssetInput,
} from './api'
import { AssetForm } from './AssetForm'
import { AssetStatusBadge } from './StatusBadge'
import { AttachmentsSection } from './AttachmentsSection'
import { MetersSection } from './MetersSection'

interface Props {
  token: string
  id: string
  canManage: boolean
  /** The edit form is its own page (/aset/<id>/ubah), so the address says it. */
  editing: boolean
  onEdit: (on: boolean) => void
  onBack: () => void
  onOpen: (id: string) => void
}

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="grid gap-0.5 py-2 sm:grid-cols-[11rem_1fr] sm:gap-3">
      <dt className="text-sm text-muted-foreground">{label}</dt>
      <dd className="text-sm break-words">{children || '—'}</dd>
    </div>
  )
}

const when = (iso: string) => new Date(iso).toLocaleString('id-ID', { dateStyle: 'medium', timeStyle: 'short' })

/** Components of an asset, one level down, with a way to open each. */
function Components({ token, asset, onOpen }: { token: string; asset: Asset; onOpen: (id: string) => void }) {
  const [state, reload] = useLoad(
    useCallback(
      (s: AbortSignal) => assetApi.list(token, { ...emptyFilter, parentId: asset.id, sort: 'code' }, 0, s),
      [token, asset.id],
    ),
  )
  return (
    <section aria-labelledby="components-h" className="space-y-2">
      <h3 id="components-h" className="font-medium">
        Komponen ({asset.component_count})
      </h3>
      <LoadStatus state={state} onRetry={reload} />
      {state.kind === 'ok' && state.data.items.length === 0 && <p className="text-sm text-muted-foreground">Belum ada komponen.</p>}
      {state.kind === 'ok' && state.data.items.length > 0 && (
        <ul className="divide-y rounded-md border bg-background">
          {state.data.items.map((c) => (
            <li key={c.id} className="flex items-center justify-between gap-2 px-3 py-2 text-sm">
              <button type="button" className="text-left underline underline-offset-2" onClick={() => onOpen(c.id)}>
                {c.asset_code} · {c.name}
              </button>
              <AssetStatusBadge status={c.status} />
            </li>
          ))}
        </ul>
      )}
      {state.kind === 'ok' && state.data.total > state.data.items.length && (
        <p className="text-sm text-muted-foreground">Menampilkan {state.data.items.length} dari {state.data.total} komponen.</p>
      )}
    </section>
  )
}

function History({ token, id }: { token: string; id: string }) {
  const [items, setItems] = useState<AssetEvent[]>([])
  const [next, setNext] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)

  // The parent remounts this with a new key on every write, so the history
  // is fetched again.
  useEffect(() => {
    const ctrl = new AbortController()
    assetApi
      .events(token, id, null, ctrl.signal)
      .then((p) => {
        setItems(p.items)
        setNext(p.next_cursor)
        setLoading(false)
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setError(assetErrorMessage(err))
        setLoading(false)
      })
    return () => ctrl.abort()
  }, [token, id])

  const more = async (cursor: string) => {
    setLoading(true)
    try {
      const p = await assetApi.events(token, id, cursor)
      setItems((cur) => [...cur, ...p.items])
      setNext(p.next_cursor)
      setError(null)
    } catch (err) {
      setError(assetErrorMessage(err))
    } finally {
      setLoading(false)
    }
  }

  return (
    <section aria-labelledby="history-h" className="space-y-2">
      <h3 id="history-h" className="font-medium">
        Riwayat
      </h3>
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      <ol className="space-y-2">
        {items.map((e) => (
          <li key={e.id} className="rounded-md border bg-background px-3 py-2 text-sm">
            <span className="font-medium">{eventLabels[e.type] ?? e.type}</span>
            {eventDetail(e) && <span className="block text-muted-foreground">{eventDetail(e)}</span>}
            <span className="block text-xs text-muted-foreground">{when(e.occurred_at)}</span>
          </li>
        ))}
      </ol>
      {loading && <p className="text-sm text-muted-foreground">Memuat…</p>}
      {!loading && items.length === 0 && !error && <p className="text-sm text-muted-foreground">Belum ada riwayat.</p>}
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
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const inputId = useId()

  useEffect(() => {
    if (!q.trim()) return
    const ctrl = new AbortController()
    const timer = setTimeout(() => {
      assetApi
        .list(token, { ...emptyFilter, q, siteId: asset.site.id, sort: 'code' }, 0, ctrl.signal)
        .then((p) => setFound(p.items.filter((a) => a.id !== asset.id)))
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
    <div className="space-y-2 rounded-md border bg-background p-3">
      <label htmlFor={inputId} className="text-sm font-medium">
        Pasang di aset (cari kode atau nama, site yang sama)
      </label>
      <input id={inputId} type="search" className={inputClass} value={q} maxLength={100} autoComplete="off" onChange={(e) => setQ(e.target.value)} />
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      <ul className="divide-y">
        {(q.trim() ? found : []).map((a) => (
          <li key={a.id} className="flex items-center justify-between gap-2 py-2 text-sm">
            <span>
              {a.asset_code} · {a.name}
            </span>
            <Button size="sm" variant="outline" disabled={busy} onClick={() => void install(a)}>
              Pasang di sini
            </Button>
          </li>
        ))}
      </ul>
    </div>
  )
}

/** One asset: its data, components, history, and the actions for who may manage. */
export function AssetDetail({ token, id, canManage, editing, onEdit, onBack, onOpen }: Props) {
  const [state, reload] = useLoad(useCallback((s: AbortSignal) => assetApi.get(token, id, s), [token, id]))
  const [asset, setAsset] = useState<Asset | null>(null)
  const [mode, setMode] = useState<'view' | 'install'>('view')
  const [notice, setNotice] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  // The asset on screen: what the last write returned, else what was loaded.
  const loaded = state.kind === 'ok' ? state.data : null
  const shown = asset ?? loaded

  if (!shown) {
    return (
      <div className="space-y-3">
        <Button variant="outline" size="sm" onClick={onBack}>
          <ArrowLeft aria-hidden="true" /> Kembali ke daftar
        </Button>
        <LoadStatus state={state} onRetry={reload} />
      </div>
    )
  }
  const a = shown
  const writable = canManage && a.status !== 'DIHAPUSKAN'

  const save = async (input: AssetInput) => {
    const saved = await assetApi.update(token, a, input)
    setAsset(saved)
    onEdit(false)
    setNotice('Perubahan disimpan.')
  }

  const detach = async () => {
    setBusy(true)
    setError(null)
    try {
      setAsset(await assetApi.remove(token, a, ''))
      setNotice('Komponen dilepas dari induknya.')
    } catch (err) {
      setError(assetErrorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-4">
      <Button variant="outline" size="sm" onClick={onBack}>
        <ArrowLeft aria-hidden="true" /> Kembali ke daftar
      </Button>

      {editing && writable ? (
        <Card>
          <CardContent>
            <AssetForm token={token} initial={a} onSubmit={save} onCancel={() => onEdit(false)} />
          </CardContent>
        </Card>
      ) : (
        <div className="grid gap-4 lg:grid-cols-[1fr_20rem]">
          <Card>
            <CardContent className="space-y-4">
              <div className="flex flex-wrap items-start justify-between gap-2">
                <div>
                  <p className="text-sm text-muted-foreground">{a.asset_code}</p>
                  <h2 className="text-xl font-semibold">{a.name}</h2>
                </div>
                <AssetStatusBadge status={a.status} />
              </div>
              <p role="status" className="text-sm text-muted-foreground">
                {notice}
              </p>
              {error && (
                <p role="alert" className="text-sm text-destructive">
                  {error}
                </p>
              )}
              {writable && (
                <div className="flex flex-wrap gap-2">
                  <Button size="sm" onClick={() => onEdit(true)}>
                    Ubah
                  </Button>
                  {a.parent ? (
                    <Button size="sm" variant="outline" disabled={busy} onClick={() => void detach()}>
                      Lepas dari induk
                    </Button>
                  ) : (
                    <Button size="sm" variant="outline" aria-expanded={mode === 'install'} onClick={() => setMode(mode === 'install' ? 'view' : 'install')}>
                      Pasang sebagai komponen
                    </Button>
                  )}
                </div>
              )}
              {mode === 'install' && writable && (
                <InstallPanel
                  token={token}
                  asset={a}
                  onDone={(saved) => {
                    setAsset(saved)
                    setMode('view')
                    setNotice('Aset dipasang sebagai komponen.')
                  }}
                />
              )}
              <dl className="divide-y">
                <Row label="Kategori">{a.category.name}</Row>
                <Row label="Induk">
                  {a.parent && (
                    <button type="button" className="underline underline-offset-2" onClick={() => onOpen(a.parent!.id)}>
                      {a.parent.code} · {a.parent.name}
                    </button>
                  )}
                </Row>
                <Row label="Site">{a.site.name}</Row>
                <Row label="Lokasi">{a.location.name}</Row>
                <Row label="Departemen">{a.department.name}</Row>
                <Row label="Custodian">{a.custodian?.name}</Row>
                <Row label="Kondisi">{a.condition?.name}</Row>
                <Row label="Supplier">{a.supplier?.name}</Row>
                <Row label="Vendor servis">{a.service_vendor?.name}</Row>
                <Row label="Alat kerja">{a.is_tool ? 'Ya' : 'Tidak'}</Row>
                {a.acquisition_cost !== undefined && <Row label="Nilai perolehan">{a.acquisition_cost ? formatCost(a.acquisition_cost) : ''}</Row>}
                <Row label="Tanggal perolehan">{a.acquired_at}</Row>
                {Object.entries(a.custom_fields).map(([key, value]) => (
                  <Row key={key} label={key}>
                    {typeof value === 'boolean' ? (value ? 'Ya' : 'Tidak') : String(value)}
                  </Row>
                ))}
              </dl>
            </CardContent>
          </Card>
          <div className="space-y-4">
            <Components key={a.version} token={token} asset={a} onOpen={onOpen} />
            <MetersSection token={token} assetId={a.id} canManage={writable} />
            <AttachmentsSection token={token} assetId={a.id} canManage={writable} />
            <History key={a.version} token={token} id={a.id} />
          </div>
        </div>
      )}
    </div>
  )
}
