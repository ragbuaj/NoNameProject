import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { MapPin, Pencil, Plus, Search, Warehouse } from 'lucide-react'

import { FormModal } from '@/components/FormModal'
import { LoadStatus } from '@/components/load'
import { PageHeader } from '@/components/PageHeader'
import { StatusPill } from '@/components/StatusPill'
import { buildTree, pathLabel, subtreeIds, type TreeNode } from '@/components/tree/tree'
import { TreeSelect } from '@/components/tree/TreeSelect'
import { TreeView } from '@/components/tree/TreeView'
import { Button } from '@/components/ui/button'
import { useLoad } from '@/components/useLoad'
import { orgApi, type Site } from '@/org/api'
import { inputClass } from '@/org/form'
import { Field, RecordForm } from '@/org/RecordForm'

import { locationApi, locationTypes, parentOfLocation, type Location, type LocationInput, type LocationType } from './api'

const parentOfSite = (s: Site) => s.parent_site_id
const typeLabel = (type: LocationType) => locationTypes.find((t) => t.value === type)?.label ?? type

function filterTree(nodes: TreeNode<Location>[], query: string): TreeNode<Location>[] {
  const q = query.trim().toLowerCase()
  if (!q) return nodes
  const out: TreeNode<Location>[] = []
  for (const n of nodes) {
    const kids = filterTree(n.children, q)
    const hit = n.item.name.toLowerCase().includes(q) || n.item.code.toLowerCase().includes(q)
    if (hit || kids.length > 0) out.push({ ...n, children: kids })
  }
  return out
}

/** Master data → Lokasi: pick a company and a site, then edit its tree. */
export function LocationsPage({ token }: { token: string }) {
  // Read the latest access token without refetching on every renewal.
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const fetchCompanies = useCallback((signal: AbortSignal) => orgApi.listCompanies(getToken(), signal), [getToken])
  const [companies, reloadCompanies] = useLoad(fetchCompanies)
  const [companyId, setCompanyId] = useState<string | null>(null)
  const companyList = companies.kind === 'ok' ? companies.data : []
  const company = companyList.find((c) => c.id === companyId) ?? companyList[0] ?? null
  const selectId = useId()

  return (
    <div className="space-y-4">
      <PageHeader kicker="Master data" title="Lokasi" />
      <LoadStatus state={companies} onRetry={reloadCompanies} />
      {companies.kind === 'ok' && !company && (
        <p className="text-[13px] text-ink-secondary">Belum ada perusahaan yang bisa Anda lihat.</p>
      )}
      {company && (
        <CompanyLocations
          key={company.id}
          getToken={getToken}
          companyId={company.id}
          companySelect={
            <div className="space-y-1.5">
              <label htmlFor={selectId} className="block text-[13px] font-semibold text-ink">
                Perusahaan
              </label>
              <select
                id={selectId}
                className={inputClass}
                value={company.id}
                onChange={(e) => setCompanyId(e.target.value)}
              >
                {companyList.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
            </div>
          }
        />
      )}
    </div>
  )
}

function CompanyLocations({
  getToken,
  companyId,
  companySelect,
}: {
  getToken: () => string
  companyId: string
  companySelect: React.ReactNode
}) {
  const fetchSites = useCallback((signal: AbortSignal) => orgApi.listSites(getToken(), companyId, signal), [getToken, companyId])
  const [sites, reload] = useLoad(fetchSites)
  const [siteId, setSiteId] = useState<string | null>(null)
  const list = useMemo(() => (sites.kind === 'ok' ? sites.data : []), [sites])
  // Until one is picked: the first root of the visible tree.
  const first = useMemo(() => buildTree(list, parentOfSite)[0]?.item, [list])
  const site = list.find((s) => s.id === siteId) ?? first
  const selectId = useId()

  return (
    <>
      <div className="rounded-[18px] border border-border bg-surface p-4 sm:p-5">
        <div className="grid max-w-2xl gap-4 sm:grid-cols-2">
          {companySelect}
          <div className="space-y-1.5">
            {site ? (
              <>
                <label htmlFor={selectId} className="block text-[13px] font-semibold text-ink">
                  Site
                </label>
                <TreeSelect id={selectId} items={list} parentOf={parentOfSite} value={site.id} onChange={setSiteId} />
              </>
            ) : (
              <div className="pt-6">
                <LoadStatus state={sites} onRetry={reload} />
                {sites.kind === 'ok' && !site && (
                  <p className="text-[13px] text-ink-secondary">Belum ada site yang bisa Anda lihat.</p>
                )}
              </div>
            )}
          </div>
        </div>
      </div>
      {site && <SiteLocations key={site.id} getToken={getToken} site={site} />}
    </>
  )
}

function SiteLocations({ getToken, site }: { getToken: () => string; site: Site }) {
  const fetchLocations = useCallback((signal: AbortSignal) => locationApi.list(getToken(), site.id, signal), [getToken, site.id])
  const [locations, reload] = useLoad(fetchLocations)
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [modal, setModal] = useState<'new' | 'edit' | null>(null)
  const [search, setSearch] = useState('')
  const searchId = useId()

  const list = useMemo(() => (locations.kind === 'ok' ? locations.data : []), [locations])
  const roots = useMemo(() => buildTree(list, parentOfLocation), [list])
  const visibleRoots = useMemo(() => filterTree(roots, search), [roots, search])
  const selected = list.find((l) => l.id === selectedId) ?? null

  const warehouseCount = useMemo(() => list.filter((l) => l.type === 'GUDANG').length, [list])
  const directChildren = useMemo(
    () => (selected ? list.filter((l) => l.parent_location_id === selected.id).length : 0),
    [list, selected],
  )

  return (
    <div className="grid gap-4 lg:grid-cols-[minmax(20rem,440px)_minmax(0,1fr)]">
      <section aria-label="Pohon lokasi" className="self-start rounded-[18px] border border-border bg-surface p-4 space-y-3">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <h2 className="text-[15px] font-bold text-ink">Pohon lokasi</h2>
            {locations.kind === 'ok' && (
              <span className="rounded-full bg-soft-surface px-2 py-0.5 font-mono text-[11px] font-semibold text-ink-secondary">
                {list.length}
              </span>
            )}
          </div>
          <Button size="sm" disabled={locations.kind !== 'ok'} onClick={() => setModal('new')}>
            <Plus aria-hidden="true" /> Tambah lokasi
          </Button>
        </div>

        <div className="relative">
          <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-ink-muted" aria-hidden="true" />
          <input
            id={searchId}
            type="search"
            aria-label="Cari lokasi"
            placeholder="Cari lokasi…"
            className={`${inputClass} h-10 pl-9`}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
        </div>

        <LoadStatus state={locations} onRetry={reload} />
        {locations.kind === 'ok' && list.length === 0 && (
          <p className="text-[13px] text-ink-secondary">Belum ada lokasi. Tambahkan gedung atau gudang lebih dulu.</p>
        )}
        {locations.kind === 'ok' && list.length > 0 && visibleRoots.length === 0 && (
          <p className="text-[13px] text-ink-secondary">Tidak ada lokasi yang cocok dengan pencarian.</p>
        )}
        {visibleRoots.length > 0 && (
          <TreeView
            key={search.trim() ? 'filtered' : 'all'}
            roots={visibleRoots}
            selectedId={selectedId}
            label={`Lokasi ${site.name}`}
            meta={(l) => {
              const isWarehouse = l.type === 'GUDANG'
              return (
                <span
                  className={
                    isWarehouse
                      ? 'ml-auto shrink-0 rounded-[6px] bg-cobalt-tint px-1.5 py-0.5 font-mono text-[10px] font-semibold uppercase text-primary'
                      : 'ml-auto shrink-0 rounded-[6px] bg-soft-surface px-1.5 py-0.5 font-mono text-[10px] font-semibold uppercase text-ink-secondary'
                  }
                >
                  {typeLabel(l.type)}
                </span>
              )
            }}
            onSelect={(id) => setSelectedId(id)}
          />
        )}
      </section>

      <section aria-label="Detail lokasi" className="self-start rounded-[18px] border border-border bg-surface p-5">
        {selected ? (
          <div className="space-y-5">
            <div className="flex flex-wrap items-start justify-between gap-3.5">
              <div className="flex min-w-0 flex-1 items-start gap-3.5">
                <div
                  aria-hidden="true"
                  className={
                    selected.type === 'GUDANG' || selected.warehouse_location_id
                      ? 'flex size-12 shrink-0 items-center justify-center rounded-[14px] bg-cobalt-tint text-primary'
                      : 'flex size-12 shrink-0 items-center justify-center rounded-[14px] bg-soft-surface text-ink-secondary'
                  }
                >
                  {selected.type === 'GUDANG' || selected.warehouse_location_id ? (
                    <Warehouse className="size-6" />
                  ) : (
                    <MapPin className="size-6" />
                  )}
                </div>
                <div className="min-w-0 flex-1 space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <h3 className="text-xl font-bold text-ink">{selected.name}</h3>
                    <StatusPill tone={selected.type === 'GUDANG' ? 'info' : 'neutral'} dot={false}>
                      {typeLabel(selected.type)}
                    </StatusPill>
                    {!selected.is_active && <StatusPill tone="neutral">Nonaktif</StatusPill>}
                  </div>
                  <p className="text-xs font-medium text-ink-secondary">
                    {pathLabel(list, parentOfLocation, selected.id)} ·{' '}
                    {selected.warehouse_location_id ? 'Bisa menyimpan stok' : 'Tidak menyimpan stok'}
                  </p>
                </div>
              </div>
              <Button size="sm" variant="outline" onClick={() => setModal('edit')}>
                <Pencil aria-hidden="true" /> Ubah lokasi
              </Button>
            </div>

            <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
              <div className="rounded-[12px] bg-canvas px-3.5 py-3">
                <p className="text-[11px] font-semibold text-ink-muted">Kode Lokasi</p>
                <p className="mt-0.5 truncate font-mono text-[15px] font-bold text-primary">{selected.code}</p>
              </div>
              <div className="rounded-[12px] bg-canvas px-3.5 py-3">
                <p className="text-[11px] font-semibold text-ink-muted">Sublokasi Langsung</p>
                <p className="mt-0.5 font-mono text-[15px] font-bold text-ink">{directChildren}</p>
              </div>
              <div className="rounded-[12px] bg-canvas px-3.5 py-3">
                <p className="text-[11px] font-semibold text-ink-muted">Gudang di Site</p>
                <p className="mt-0.5 font-mono text-[15px] font-bold text-ink">{warehouseCount}</p>
              </div>
              <div className="rounded-[12px] bg-canvas px-3.5 py-3">
                <p className="text-[11px] font-semibold text-ink-muted">Simpan Stok</p>
                <p className="mt-0.5 text-[15px] font-bold text-ink">{selected.warehouse_location_id ? 'Ya' : 'Tidak'}</p>
              </div>
            </div>
          </div>
        ) : (
          <div className="flex flex-col items-start gap-2 py-6">
            <p className="text-[14px] font-semibold text-ink">Belum ada lokasi terpilih</p>
            <p className="text-[13px] text-ink-secondary">
              Pilih lokasi di pohon sebelah kiri untuk melihat ringkasan dan mengubahnya, atau klik Tambah lokasi.
            </p>
          </div>
        )}
      </section>

      <FormModal open={modal === 'new'} title="Lokasi baru" onClose={() => setModal(null)}>
        <LocationForm
          key={`new-${selectedId ?? ''}`}
          title="Lokasi baru"
          hideTitle
          locations={list}
          initial={{
            code: '',
            name: '',
            is_active: true,
            type: selected ? 'RUANGAN' : 'GEDUNG',
            parent_location_id: selected?.id ?? null,
          }}
          onCancel={() => setModal(null)}
          onSubmit={async (input) => {
            const created = await locationApi.create(getToken(), site.id, input)
            setModal(null)
            setSelectedId(created.id)
            reload()
          }}
        />
      </FormModal>

      <FormModal open={modal === 'edit' && selected !== null} title="Ubah lokasi" onClose={() => setModal(null)}>
        {selected && (
          <LocationForm
            key={`${selected.id}-${selected.version}`}
            title="Ubah lokasi"
            hideTitle
            locations={list}
            editing={selected}
            initial={{
              code: selected.code,
              name: selected.name,
              is_active: selected.is_active,
              type: selected.type,
              parent_location_id: selected.parent_location_id,
            }}
            onCancel={() => setModal(null)}
            onSubmit={async (input) => {
              await locationApi.update(getToken(), selected, input)
              setModal(null)
              reload()
            }}
            onDelete={async () => {
              await locationApi.remove(getToken(), selected)
              setModal(null)
              setSelectedId(null)
              reload()
            }}
          />
        )}
      </FormModal>
    </div>
  )
}

function LocationForm({
  title,
  hideTitle = false,
  locations,
  editing,
  initial,
  onSubmit,
  onCancel,
  onDelete,
}: {
  title: string
  hideTitle?: boolean
  locations: Location[]
  editing?: Location
  initial: LocationInput
  onSubmit: (input: LocationInput) => Promise<void>
  onCancel?: () => void
  onDelete?: () => Promise<void>
}) {
  // A location cannot move under itself or its own descendants; the server
  // refuses that too, this only keeps them out of the list.
  const blocked = useMemo(
    () => (editing ? subtreeIds(locations, parentOfLocation, editing.id) : new Set<string>()),
    [locations, editing],
  )

  return (
    <RecordForm<LocationInput>
      title={title}
      hideTitle={hideTitle}
      initial={initial}
      submitLabel="Simpan"
      onSubmit={onSubmit}
      onCancel={onCancel}
      onDelete={onDelete}
      deleteLabel="Hapus lokasi"
      extra={(value, set, errors) => (
        <>
          <Field label="Tipe" error={errors.type} hint="Stok hanya bisa disimpan di Gudang dan sublokasinya.">
            {(p) => (
              <select
                {...p}
                className={inputClass}
                value={value.type}
                onChange={(e) => set({ ...value, type: e.target.value as LocationType })}
              >
                {locationTypes.map((t) => (
                  <option key={t.value} value={t.value}>
                    {t.label}
                  </option>
                ))}
              </select>
            )}
          </Field>
          <Field
            label="Induk"
            error={errors.parent_location_id}
            hint={
              value.parent_location_id
                ? pathLabel(locations, parentOfLocation, value.parent_location_id)
                : 'Langsung di bawah site'
            }
          >
            {(p) => (
              <TreeSelect
                {...p}
                items={locations}
                parentOf={parentOfLocation}
                value={value.parent_location_id}
                onChange={(parent_location_id) => set({ ...value, parent_location_id })}
                emptyLabel="— Tanpa induk —"
                exclude={blocked}
              />
            )}
          </Field>
        </>
      )}
    />
  )
}
