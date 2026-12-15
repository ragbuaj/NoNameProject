import { useCallback, useEffect, useId, useRef, useState } from 'react'
import { AlertTriangle, ArrowLeft, Link2, Pencil, Search, Unlink } from 'lucide-react'

import { LoadStatus } from '@/components/load'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { formatIndonesianDate } from '@/components/ui/date-picker'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { formatStatusLabel, statusBadgeVariant } from '@/components/ui/status'
import { TabButton, TabList, TabPanel, Tabs } from '@/components/ui/tabs'
import { useToast } from '@/components/ui/toast'
import { useLoad } from '@/components/useLoad'
import { useT, type Locale } from '@/i18n'
import { usePermissions } from '@/shell/permState'
import { ReportDamageModal } from '@/workrequests/ReportDamageModal'

import {
  assetApi,
  assetErrorMessage,
  emptyFilter,
  eventDetail,
  eventLabel,
  formatCost,
  type Asset,
  type AssetEvent,
  type AssetInput,
} from './api'
import { AssetForm } from './AssetForm'
import { AttachmentsSection } from './AttachmentsSection'
import { MetersSection } from './MetersSection'

interface Props {
  token: string
  id: string
  canManage: boolean
  onBack: () => void
  onOpen: (id: string) => void
}

function Row({ label, mono = false, children }: { label: string; mono?: boolean; children: React.ReactNode }) {
  return (
    <div className="grid gap-0.5 py-2.5 sm:grid-cols-[12rem_1fr] sm:gap-3">
      <dt className="text-sm text-muted-foreground">{label}</dt>
      <dd className={mono ? 'font-mono text-sm break-words tabular-nums' : 'text-sm break-words'}>{children || '—'}</dd>
    </div>
  )
}

const when = (iso: string, locale: Locale) =>
  new Date(iso).toLocaleString(locale === 'en' ? 'en-US' : 'id-ID', { dateStyle: 'medium', timeStyle: 'short' })

function formatFieldKey(key: string): string {
  const cleaned = key.replace(/[_-]+/g, ' ').trim()
  return cleaned ? cleaned.replace(/\b\w/g, (ch) => ch.toUpperCase()) : key
}

/** Components of an asset, one level down, with a way to open each. */
function Components({ getToken, asset, onOpen }: { getToken: () => string; asset: Asset; onOpen: (id: string) => void }) {
  const { locale, l } = useT()
  const [state, reload] = useLoad(
    useCallback(
      (s: AbortSignal) => assetApi.list(getToken(), { ...emptyFilter, parentId: asset.id, sort: 'code' }, 0, s),
      [getToken, asset.id],
    ),
  )
  return (
    <section aria-labelledby="components-h" className="space-y-3">
      <h3 id="components-h" className="text-sm font-semibold text-foreground">
        {l(`Komponen (${asset.component_count})`, `Components (${asset.component_count})`)}
      </h3>
      <LoadStatus state={state} onRetry={reload} />
      {state.kind === 'ok' && state.data.items.length === 0 && (
        <p className="text-sm text-muted-foreground">{l('Belum ada komponen.', 'No components yet.')}</p>
      )}
      {state.kind === 'ok' && state.data.items.length > 0 && (
        <ul className="divide-y divide-border rounded-lg border border-border bg-card">
          {state.data.items.map((c) => (
            <li key={c.id} className="flex items-center justify-between gap-2 px-3.5 py-2.5 text-sm">
              <button
                type="button"
                className="cursor-pointer text-left font-medium text-foreground underline-offset-2 hover:text-primary hover:underline"
                onClick={() => onOpen(c.id)}
              >
                <span className="font-mono text-xs text-muted-foreground tabular-nums">{c.asset_code}</span> · {c.name}
              </button>
              <Badge variant={statusBadgeVariant(c.status)} dot>
                {formatStatusLabel(c.status, locale)}
              </Badge>
            </li>
          ))}
        </ul>
      )}
      {state.kind === 'ok' && state.data.total > state.data.items.length && (
        <p className="text-sm text-muted-foreground tabular-nums">
          {l(
            `Menampilkan ${state.data.items.length} dari ${state.data.total} komponen.`,
            `Showing ${state.data.items.length} of ${state.data.total} components.`,
          )}
        </p>
      )}
    </section>
  )
}

function History({ getToken, id }: { getToken: () => string; id: string }) {
  const { locale, t, l } = useT()
  const [items, setItems] = useState<AssetEvent[]>([])
  const [next, setNext] = useState<string | null>(null)
  const [error, setError] = useState<unknown>(null)
  const [loading, setLoading] = useState(true)
  const genRef = useRef(0)
  const moreCtrlRef = useRef<AbortController | null>(null)

  // The parent remounts this with a new key on every write, so the history
  // is fetched again.
  useEffect(() => {
    const gen = ++genRef.current
    moreCtrlRef.current?.abort()
    const ctrl = new AbortController()
    assetApi
      .events(getToken(), id, null, ctrl.signal)
      .then((p) => {
        if (genRef.current !== gen) return
        setItems(p.items)
        setNext(p.next_cursor)
        setError(null)
        setLoading(false)
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        if (genRef.current !== gen) return
        setError(err)
        setLoading(false)
      })
    return () => {
      ctrl.abort()
      moreCtrlRef.current?.abort()
    }
  }, [getToken, id])

  const more = async (cursor: string) => {
    const gen = genRef.current
    moreCtrlRef.current?.abort()
    const ctrl = new AbortController()
    moreCtrlRef.current = ctrl
    setLoading(true)
    try {
      const p = await assetApi.events(getToken(), id, cursor, ctrl.signal)
      if (genRef.current !== gen) return
      setItems((cur) => [...cur, ...p.items])
      setNext(p.next_cursor)
      setError(null)
    } catch (err) {
      if (err instanceof DOMException && err.name === 'AbortError') return
      if (genRef.current !== gen) return
      setError(err)
    } finally {
      if (genRef.current === gen) setLoading(false)
    }
  }

  return (
    <section aria-labelledby="history-h" className="space-y-3">
      <h3 id="history-h" className="text-sm font-semibold text-foreground">
        {t('assets.tab.history')}
      </h3>
      {error !== null && (
        <p role="alert" className="text-sm text-destructive">
          {assetErrorMessage(error, locale)}
        </p>
      )}
      {items.length > 0 && (
        <ol className="space-y-2">
          {items.map((e) => {
            const detail = eventDetail(e, locale)
            return (
              <li key={e.id} className="rounded-lg border border-border bg-card px-3.5 py-2.5 text-sm">
                <span className="font-medium text-foreground">{eventLabel(e.type, locale)}</span>
                {detail && <span className="mt-0.5 block text-muted-foreground">{detail}</span>}
                <span className="mt-1 block font-mono text-xs text-muted-foreground tabular-nums">{when(e.occurred_at, locale)}</span>
              </li>
            )
          })}
        </ol>
      )}
      {loading && <p className="text-sm text-muted-foreground">{t('common.loading')}</p>}
      {!loading && items.length === 0 && !error && (
        <p className="text-sm text-muted-foreground">{l('Belum ada riwayat.', 'No history yet.')}</p>
      )}
      {next && !loading && (
        <Button variant="outline" size="sm" onClick={() => void more(next)}>
          {l('Muat lagi', 'Load more')}
        </Button>
      )}
    </section>
  )
}

/** Picks the asset this one is installed in: search by name or code. */
function InstallPanel({ getToken, asset, onDone }: { getToken: () => string; asset: Asset; onDone: (a: Asset) => void }) {
  const { locale, l } = useT()
  const [q, setQ] = useState('')
  const [found, setFound] = useState<Asset[]>([])
  const [error, setError] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  const { toast } = useToast()
  const inputId = useId()

  useEffect(() => {
    if (!q.trim()) return
    const ctrl = new AbortController()
    const timer = setTimeout(() => {
      assetApi
        .list(getToken(), { ...emptyFilter, q, siteId: asset.site.id, sort: 'code' }, 0, ctrl.signal)
        .then((p) => {
          setFound(p.items.filter((a) => a.id !== asset.id))
          setError(null)
        })
        .catch((err: unknown) => {
          if (!(err instanceof DOMException && err.name === 'AbortError')) setError(err)
        })
    }, 300)
    return () => {
      clearTimeout(timer)
      ctrl.abort()
    }
  }, [q, getToken, asset.id, asset.site.id])

  const install = async (parent: Asset) => {
    setBusy(true)
    setError(null)
    try {
      onDone(await assetApi.install(getToken(), asset, parent.id))
    } catch (err) {
      setError(err)
      toast({
        title: l('Gagal memasang komponen', 'Failed to install component'),
        description: assetErrorMessage(err, locale),
        variant: 'danger',
      })
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-2.5 rounded-lg border border-border bg-muted/30 p-3.5">
      <Label htmlFor={inputId}>
        {l('Pasang di aset (cari kode atau nama, site yang sama)', 'Install on asset (search code or name, same site)')}
      </Label>
      <div className="relative">
        <Search
          className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground"
          aria-hidden="true"
        />
        <Input
          id={inputId}
          type="search"
          className="bg-card pl-8"
          value={q}
          maxLength={100}
          autoComplete="off"
          onChange={(e) => setQ(e.target.value)}
        />
      </div>
      {error !== null && (
        <p role="alert" className="text-sm text-destructive">
          {assetErrorMessage(error, locale)}
        </p>
      )}
      <ul className="divide-y divide-border">
        {(q.trim() ? found : []).map((a) => (
          <li key={a.id} className="flex items-center justify-between gap-2 py-2 text-sm">
            <span>
              <span className="font-mono text-xs text-muted-foreground tabular-nums">{a.asset_code}</span> · {a.name}
            </span>
            <Button size="sm" variant="outline" disabled={busy} onClick={() => void install(a)}>
              {l('Pasang di sini', 'Install here')}
            </Button>
          </li>
        ))}
      </ul>
    </div>
  )
}

/** One asset: its data, components, history, and the actions for who may manage. */
export function AssetDetail({ token, id, canManage, onBack, onOpen }: Props) {
  const { locale, t, l, formatDate } = useT()
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [state, reload] = useLoad(useCallback((s: AbortSignal) => assetApi.get(getToken(), id, s), [getToken, id]))
  const [asset, setAsset] = useState<Asset | null>(null)
  const [mode, setMode] = useState<'view' | 'edit' | 'install'>('view')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [reportOpen, setReportOpen] = useState(false)
  const [historyBump, setHistoryBump] = useState(0)
  const perms = usePermissions()
  const { toast } = useToast()

  // The asset on screen: what the last write returned, else what was loaded.
  const loaded = state.kind === 'ok' ? state.data : null
  const shown = asset ?? loaded

  if (!shown) {
    return (
      <div className="space-y-3">
        <Button variant="outline" size="sm" onClick={onBack}>
          <ArrowLeft aria-hidden="true" /> {t('assets.backToListShort')}
        </Button>
        <LoadStatus state={state} onRetry={reload} />
      </div>
    )
  }
  const a = shown
  const writable = canManage && a.status !== 'DIHAPUSKAN'
  const canReportDamage = perms.status === 'ready' && perms.held.has('damage_report.create') && a.status !== 'DIHAPUSKAN'

  const save = async (input: AssetInput) => {
    try {
      const saved = await assetApi.update(getToken(), a, input)
      setAsset(saved)
      setMode('view')
      toast({
        title: l('Perubahan aset disimpan', 'Asset changes saved'),
        description: `${saved.asset_code} · ${saved.name}`,
        variant: 'success',
      })
    } catch (err) {
      toast({
        title: l('Gagal menyimpan perubahan aset', 'Failed to save asset changes'),
        description: assetErrorMessage(err, locale),
        variant: 'danger',
      })
      throw err
    }
  }

  const detach = async () => {
    setBusy(true)
    setError(null)
    try {
      setAsset(await assetApi.remove(getToken(), a, ''))
      toast({ title: l('Komponen dilepas dari induknya.', 'Component detached from parent.'), variant: 'success' })
    } catch (err) {
      const msg = assetErrorMessage(err, locale)
      setError(msg)
      toast({ title: l('Gagal melepas komponen', 'Failed to detach component'), description: msg, variant: 'danger' })
    } finally {
      setBusy(false)
    }
  }

  if (mode === 'edit') {
    return (
      <div className="space-y-4">
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" onClick={() => setMode('view')}>
            <ArrowLeft aria-hidden="true" /> {t('assets.backToDetail')}
          </Button>
          <Button variant="ghost" size="sm" onClick={onBack}>
            {t('assets.backToList')}
          </Button>
        </div>
        <div className="space-y-1">
          <p className="font-mono text-xs text-muted-foreground tabular-nums">{a.asset_code}</p>
          <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">{t('assets.edit')}</h1>
        </div>
        <Card>
          <CardContent>
            <AssetForm token={token} initial={a} hideHeading onSubmit={save} onCancel={() => setMode('view')} />
          </CardContent>
        </Card>
      </div>
    )
  }

  return (
    <div className="space-y-4">
      <Button variant="outline" size="sm" onClick={onBack}>
        <ArrowLeft aria-hidden="true" /> {t('assets.backToList')}
      </Button>

      <Card>
        <CardContent className="space-y-4">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="space-y-1">
                <p className="font-mono text-xs text-muted-foreground tabular-nums">{a.asset_code}</p>
                <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">{a.name}</h1>
                <div className="flex flex-wrap items-center gap-2 pt-0.5">
                  <Badge variant={statusBadgeVariant(a.status)} dot>
                    {formatStatusLabel(a.status, locale)}
                  </Badge>
                  {a.condition && (
                    <Badge variant={statusBadgeVariant(a.condition.name)}>
                      {formatStatusLabel(a.condition.name, locale)}
                    </Badge>
                  )}
                  {a.is_tool && <Badge variant="info">{t('assets.tool.badge')}</Badge>}
                </div>
              </div>
              {(writable || canReportDamage) && (
                <div className="flex flex-wrap gap-2">
                  {canReportDamage && (
                    <Button size="sm" variant="outline" onClick={() => setReportOpen(true)}>
                      <AlertTriangle aria-hidden="true" /> {t('wr.page.reportCta')}
                    </Button>
                  )}
                  {writable && (
                    <>
                      <Button size="sm" onClick={() => setMode('edit')}>
                        <Pencil aria-hidden="true" /> {t('common.edit')}
                      </Button>
                      {a.parent ? (
                        <Button size="sm" variant="outline" disabled={busy} onClick={() => void detach()}>
                          <Unlink aria-hidden="true" /> {l('Lepas dari induk', 'Detach from parent')}
                        </Button>
                      ) : (
                        <Button
                          size="sm"
                          variant="outline"
                          aria-expanded={mode === 'install'}
                          onClick={() => setMode(mode === 'install' ? 'view' : 'install')}
                        >
                          <Link2 aria-hidden="true" /> {l('Pasang sebagai komponen', 'Install as component')}
                        </Button>
                      )}
                    </>
                  )}
                </div>
              )}
            </div>

            {error && (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            )}
            {mode === 'install' && writable && (
              <InstallPanel
                getToken={getToken}
                asset={a}
                onDone={(saved) => {
                  setAsset(saved)
                  setMode('view')
                  toast({ title: l('Aset dipasang sebagai komponen.', 'Asset installed as component.'), variant: 'success' })
                }}
              />
            )}

            <Tabs defaultValue="summary">
              <TabList>
                <TabButton value="summary">{t('assets.tab.summary')}</TabButton>
                <TabButton value="components" badge={a.component_count}>
                  {t('assets.tab.components')}
                </TabButton>
                <TabButton value="meters">{t('assets.tab.meters')}</TabButton>
                <TabButton value="attachments">{t('assets.tab.attachments')}</TabButton>
                <TabButton value="history">{t('assets.tab.history')}</TabButton>
              </TabList>

              <TabPanel value="summary">
                <dl className="divide-y divide-border">
                  <Row label={t('assets.col.category')}>{a.category.name}</Row>
                  <Row label={l('Induk', 'Parent')}>
                    {a.parent && (
                      <button
                        type="button"
                        className="cursor-pointer underline underline-offset-2 hover:text-primary"
                        onClick={() => onOpen(a.parent!.id)}
                      >
                        <span className="font-mono text-xs tabular-nums">{a.parent.code}</span> · {a.parent.name}
                      </button>
                    )}
                  </Row>
                  <Row label={t('assets.filter.site')}>{a.site.name}</Row>
                  <Row label={t('assets.col.location')}>{a.location.name}</Row>
                  <Row label={l('Departemen', 'Department')}>{a.department.name}</Row>
                  <Row label={l('Penanggung jawab', 'Custodian')}>{a.custodian?.name}</Row>
                  <Row label={t('assets.col.condition')}>
                    {a.condition ? (
                      <Badge variant={statusBadgeVariant(a.condition.name)}>
                        {formatStatusLabel(a.condition.name, locale)}
                      </Badge>
                    ) : null}
                  </Row>
                  <Row label={l('Pemasok', 'Supplier')}>{a.supplier?.name}</Row>
                  <Row label={l('Vendor servis', 'Service vendor')}>{a.service_vendor?.name}</Row>
                  <Row label={t('assets.tool.yes')}>{a.is_tool ? t('common.yes') : t('common.no')}</Row>
                  {a.acquisition_cost !== undefined && (
                    <Row label={l('Nilai perolehan', 'Acquisition cost')} mono>
                      {a.acquisition_cost ? formatCost(a.acquisition_cost) : ''}
                    </Row>
                  )}
                  <Row label={l('Tanggal perolehan', 'Acquisition date')} mono>
                    {a.acquired_at
                      ? locale === 'en'
                        ? formatDate(a.acquired_at) || a.acquired_at
                        : formatIndonesianDate(a.acquired_at) || a.acquired_at
                      : ''}
                  </Row>
                  {Object.entries(a.custom_fields).map(([key, value]) => (
                    <Row key={key} label={formatFieldKey(key)}>
                      {typeof value === 'boolean' ? (value ? t('common.yes') : t('common.no')) : String(value)}
                    </Row>
                  ))}
                </dl>
              </TabPanel>

              <TabPanel value="components">
                <Components key={`components-${a.version}`} getToken={getToken} asset={a} onOpen={onOpen} />
              </TabPanel>

              <TabPanel value="meters">
                <MetersSection token={token} assetId={a.id} canManage={writable} />
              </TabPanel>

              <TabPanel value="attachments">
                <AttachmentsSection token={token} assetId={a.id} canManage={writable} />
              </TabPanel>

              <TabPanel value="history">
                <History key={`history-${a.version}-${historyBump}`} getToken={getToken} id={a.id} />
              </TabPanel>
            </Tabs>
          </CardContent>
        </Card>

      {canReportDamage && (
        <ReportDamageModal
          open={reportOpen}
          onOpenChange={setReportOpen}
          token={token}
          asset={{ id: a.id, asset_code: a.asset_code, name: a.name }}
          onCreated={() => setHistoryBump((n) => n + 1)}
        />
      )}
    </div>
  )
}
