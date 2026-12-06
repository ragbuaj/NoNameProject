import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { Plus } from 'lucide-react'

import { LoadStatus } from '@/components/load'
import { FormDialog } from '@/components/Overlay'
import { buildTree, pathLabel, subtreeIds } from '@/components/tree/tree'
import { TreeSelect } from '@/components/tree/TreeSelect'
import { TreeView } from '@/components/tree/TreeView'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { useLoad } from '@/components/useLoad'
import { orgApi, type Site } from '@/org/api'
import { inputClass } from '@/org/form'
import { Field, RecordForm } from '@/org/RecordForm'

import { locationApi, locationTypes, parentOfLocation, type Location, type LocationInput, type LocationType } from './api'

const parentOfSite = (s: Site) => s.parent_site_id
const typeLabel = (type: LocationType) => locationTypes.find((t) => t.value === type)?.label ?? type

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
      <LoadStatus state={companies} onRetry={reloadCompanies} />
      {companies.kind === 'ok' && !company && (
        <p className="text-sm text-muted-foreground">Belum ada perusahaan yang bisa Anda lihat.</p>
      )}
      {company && (
        <>
          <div className="max-w-sm space-y-1">
            <label htmlFor={selectId} className="text-sm font-medium">
              Perusahaan
            </label>
            <select id={selectId} className={inputClass} value={company.id} onChange={(e) => setCompanyId(e.target.value)}>
              {companyList.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </select>
          </div>
          <CompanyLocations key={company.id} getToken={getToken} companyId={company.id} />
        </>
      )}
    </div>
  )
}

function CompanyLocations({ getToken, companyId }: { getToken: () => string; companyId: string }) {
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
      <LoadStatus state={sites} onRetry={reload} />
      {sites.kind === 'ok' && !site && <p className="text-sm text-muted-foreground">Belum ada site yang bisa Anda lihat.</p>}
      {site && (
        <>
          <div className="max-w-sm space-y-1">
            <label htmlFor={selectId} className="text-sm font-medium">
              Site
            </label>
            <TreeSelect
              id={selectId}
              items={list}
              parentOf={parentOfSite}
              value={site.id}
              onChange={setSiteId}
            />
          </div>
          <SiteLocations key={site.id} getToken={getToken} site={site} />
        </>
      )}
    </>
  )
}

function SiteLocations({ getToken, site }: { getToken: () => string; site: Site }) {
  const fetchLocations = useCallback((signal: AbortSignal) => locationApi.list(getToken(), site.id, signal), [getToken, site.id])
  const [locations, reload] = useLoad(fetchLocations)
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)
  const [editing, setEditing] = useState(false)

  const list = useMemo(() => (locations.kind === 'ok' ? locations.data : []), [locations])
  const roots = useMemo(() => buildTree(list, parentOfLocation), [list])
  const selected = list.find((l) => l.id === selectedId) ?? null

  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between">
        <CardTitle className="text-base">Pohon lokasi</CardTitle>
        <Button size="sm" variant="outline" disabled={locations.kind !== 'ok'} onClick={() => setCreating(true)}>
          <Plus /> Tambah lokasi
        </Button>
      </CardHeader>
      <CardContent className="grid gap-4 md:grid-cols-[minmax(16rem,1fr)_minmax(18rem,24rem)]">
        <section aria-label="Pohon lokasi" className="space-y-3">
          <LoadStatus state={locations} onRetry={reload} />
          {locations.kind === 'ok' && list.length === 0 && (
            <p className="text-sm text-muted-foreground">Belum ada lokasi. Tambahkan gedung atau gudang lebih dulu.</p>
          )}
          {roots.length > 0 && (
            <TreeView
              roots={roots}
              selectedId={selectedId}
              label={`Lokasi ${site.name}`}
              meta={(l) => (
                <Badge variant="outline" className="shrink-0">
                  {typeLabel(l.type)}
                </Badge>
              )}
              onSelect={(id) => {
                setSelectedId(id)
                setCreating(false)
              }}
            />
          )}
        </section>

        <section aria-label="Detail lokasi" className="space-y-3 self-start rounded-md border p-4">
          {selected ? (
            <>
              <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-sm">
                <dt className="text-muted-foreground">Nama</dt>
                <dd className="font-medium">{selected.name}</dd>
                <dt className="text-muted-foreground">Kode</dt>
                <dd>{selected.code}</dd>
                <dt className="text-muted-foreground">Tipe</dt>
                <dd>{typeLabel(selected.type)}</dd>
                <dt className="text-muted-foreground">Letak</dt>
                <dd>{pathLabel(list, parentOfLocation, selected.id)}</dd>
                <dt className="text-muted-foreground">Stok</dt>
                <dd>{selected.warehouse_location_id ? 'Bisa menyimpan stok' : 'Tidak menyimpan stok'}</dd>
                <dt className="text-muted-foreground">Status</dt>
                <dd>
                  <Badge variant={selected.is_active ? 'success' : 'neutral'}>{selected.is_active ? 'Aktif' : 'Nonaktif'}</Badge>
                </dd>
              </dl>
              <Button size="sm" variant="outline" onClick={() => setEditing(true)}>
                Ubah lokasi
              </Button>
            </>
          ) : (
            <p className="text-sm text-muted-foreground">Pilih lokasi di pohon untuk melihat atau mengubahnya.</p>
          )}
        </section>

        <FormDialog open={creating} title="Lokasi baru" onClose={() => setCreating(false)}>
          <LocationForm
            key={`new-${selectedId ?? ''}`}
            title="Lokasi baru"
            locations={list}
            initial={{
              code: '',
              name: '',
              is_active: true,
              type: selected ? 'RUANGAN' : 'GEDUNG',
              parent_location_id: selected?.id ?? null,
            }}
            onCancel={() => setCreating(false)}
            onSubmit={async (input) => {
              const created = await locationApi.create(getToken(), site.id, input)
              setCreating(false)
              setSelectedId(created.id)
              reload()
            }}
          />
        </FormDialog>
        <FormDialog open={editing && selected !== null} title="Ubah lokasi" onClose={() => setEditing(false)}>
          {selected && (
            <LocationForm
              key={`${selected.id}-${selected.version}`}
              title="Ubah lokasi"
              locations={list}
              editing={selected}
              initial={{
                code: selected.code,
                name: selected.name,
                is_active: selected.is_active,
                type: selected.type,
                parent_location_id: selected.parent_location_id,
              }}
              onCancel={() => setEditing(false)}
              onSubmit={async (input) => {
                await locationApi.update(getToken(), selected, input)
                setEditing(false)
                reload()
              }}
              onDelete={async () => {
                await locationApi.remove(getToken(), selected)
                setEditing(false)
                setSelectedId(null)
                reload()
              }}
            />
          )}
        </FormDialog>
      </CardContent>
    </Card>
  )
}

function LocationForm({
  title,
  locations,
  editing,
  initial,
  onSubmit,
  onCancel,
  onDelete,
}: {
  title: string
  locations: Location[]
  editing?: Location
  initial: LocationInput
  onSubmit: (input: LocationInput) => Promise<void>
  onCancel?: () => void
  onDelete?: () => Promise<void>
}) {
  // A location cannot move under itself or its descendants; the server
  // refuses that too, this only keeps them out of the list.
  const blocked = useMemo(
    () => (editing ? subtreeIds(locations, parentOfLocation, editing.id) : new Set<string>()),
    [locations, editing],
  )

  return (
    <RecordForm<LocationInput>
      title={title}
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
