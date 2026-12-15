import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { Pencil, Plus, Warehouse } from 'lucide-react'

import { LoadStatus } from '@/components/load'
import { buildTree, pathLabel, subtreeIds } from '@/components/tree/tree'
import { TreeSelect } from '@/components/tree/TreeSelect'
import { TreeView } from '@/components/tree/TreeView'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { formatStatusLabel, statusBadgeVariant } from '@/components/ui/status'
import { useToast } from '@/components/ui/toast'
import { useLoad } from '@/components/useLoad'
import { useT } from '@/i18n'
import { errorMessage, orgApi, type Site } from '@/org/api'
import { Field, RecordForm } from '@/org/RecordForm'

import { locationApi, locationTypes, parentOfLocation, type Location, type LocationInput, type LocationType } from './api'

const parentOfSite = (s: Site) => s.parent_site_id

/** Master data → Lokasi: pick a company and a site, then edit its tree. */
export function LocationsPage({ token }: { token: string }) {
  const { t } = useT()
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
        <Card>
          <CardContent>
            <p className="text-sm text-muted-foreground">{t('master.noCompanies')}</p>
          </CardContent>
        </Card>
      )}
      {company && (
        <CompanyLocations
          key={company.id}
          getToken={getToken}
          companyId={company.id}
          companySelect={
            <div className="space-y-1.5">
              <Label htmlFor={selectId}>{t('master.company')}</Label>
              <Select value={company.id} onValueChange={setCompanyId}>
                <SelectTrigger id={selectId} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {companyList.map((c) => (
                    <SelectItem key={c.id} value={c.id}>
                      {c.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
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
  const { t, l } = useT()
  const fetchSites = useCallback((signal: AbortSignal) => orgApi.listSites(getToken(), companyId, signal), [getToken, companyId])
  const [sites, reload] = useLoad(fetchSites)
  const [siteId, setSiteId] = useState<string | null>(null)
  const list = useMemo(() => (sites.kind === 'ok' ? sites.data : []), [sites])
  // Until one is picked: the first root of the visible tree.
  const first = useMemo(() => buildTree(list, parentOfSite)[0]?.item, [list])
  const site = list.find((s) => s.id === siteId) ?? first
  const selectId = useId()

  return (
    <div className="space-y-4">
      <Card>
        <CardContent>
          <div className="grid max-w-2xl gap-4 sm:grid-cols-2">
            {companySelect}
            {site && (
              <div className="space-y-1.5">
                <Label htmlFor={selectId}>{t('master.site')}</Label>
                <TreeSelect
                  id={selectId}
                  items={list}
                  parentOf={parentOfSite}
                  value={site.id}
                  onChange={setSiteId}
                />
              </div>
            )}
          </div>
          <div className="mt-3 empty:mt-0">
            <LoadStatus state={sites} onRetry={reload} />
            {sites.kind === 'ok' && !site && (
              <p className="text-sm text-muted-foreground">{l('Belum ada site yang bisa Anda lihat.', 'No sites available to view.')}</p>
            )}
          </div>
        </CardContent>
      </Card>

      {site && <SiteLocations key={site.id} getToken={getToken} site={site} />}
    </div>
  )
}

function SiteLocations({ getToken, site }: { getToken: () => string; site: Site }) {
  const { locale, l } = useT()
  const { toast } = useToast()
  const fetchLocations = useCallback((signal: AbortSignal) => locationApi.list(getToken(), site.id, signal), [getToken, site.id])
  const [locations, reload] = useLoad(fetchLocations)
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [modal, setModal] = useState<'new' | 'edit' | null>(null)
  const [busy, setBusy] = useState(false)
  const seqRef = useRef(0)

  const openModal = (next: 'new' | 'edit') => {
    seqRef.current += 1
    setModal(next)
  }
  const closeModal = () => {
    if (busy) return
    seqRef.current += 1
    setModal(null)
  }

  const list = useMemo(() => (locations.kind === 'ok' ? locations.data : []), [locations])
  const roots = useMemo(() => buildTree(list, parentOfLocation), [list])
  const selected = list.find((loc) => loc.id === selectedId) ?? null
  const typeLabel = (type: LocationType) => formatStatusLabel(type, locale)

  return (
    <>
      <Card>
        <CardHeader className="border-b">
          <CardTitle>{l('Pohon lokasi', 'Location tree')}</CardTitle>
          <CardDescription>
            {l(
              `Hierarki gedung, lantai, ruangan, area, dan gudang pada site ${site.name}.`,
              `Hierarchy of buildings, floors, rooms, areas, and warehouses at site ${site.name}.`,
            )}
          </CardDescription>
          <CardAction>
            <Button size="sm" variant="outline" disabled={locations.kind !== 'ok'} onClick={() => openModal('new')}>
              <Plus aria-hidden="true" /> {l('Tambah lokasi', 'Add location')}
            </Button>
          </CardAction>
        </CardHeader>
        <CardContent className="grid gap-4 md:grid-cols-[minmax(16rem,1fr)_minmax(18rem,22rem)]">
          <section aria-label={l('Pohon lokasi', 'Location tree')} className="space-y-3">
            <LoadStatus state={locations} onRetry={reload} />
            {locations.kind === 'ok' && list.length === 0 && (
              <p className="rounded-lg border border-dashed border-border px-4 py-6 text-center text-sm text-muted-foreground">
                {l('Belum ada lokasi. Tambahkan gedung atau gudang lebih dulu.', 'No locations yet. Add a building or warehouse first.')}
              </p>
            )}
            {roots.length > 0 && (
              <div className="rounded-lg border border-border bg-background p-2">
                <TreeView
                  roots={roots}
                  selectedId={selectedId}
                  label={l(`Lokasi ${site.name}`, `Locations of ${site.name}`)}
                  meta={(loc) => (
                    <span className="inline-flex shrink-0 items-center gap-1.5">
                      {loc.type === 'GUDANG' ? (
                        <Badge variant="accent" className="shrink-0">
                          <Warehouse className="size-3" aria-hidden="true" />
                          {typeLabel(loc.type)}
                        </Badge>
                      ) : (
                        <Badge variant="outline" className="shrink-0">
                          {typeLabel(loc.type)}
                        </Badge>
                      )}
                      {loc.warehouse_location_id && loc.type !== 'GUDANG' && (
                        <Badge variant="info" className="shrink-0">
                          {l('Stok', 'Stock')}
                        </Badge>
                      )}
                    </span>
                  )}
                  onSelect={(id) => {
                    seqRef.current += 1
                    setSelectedId(id)
                  }}
                />
              </div>
            )}
          </section>

          <section aria-label={l('Detail lokasi', 'Location details')} className="self-start rounded-lg border border-border bg-card p-4">
            {selected ? (
              <div className="space-y-3">
                <div className="space-y-1.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <h3 className="text-sm font-semibold text-foreground">{selected.name}</h3>
                    <span className="font-mono text-xs text-muted-foreground">{selected.code}</span>
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Badge variant={selected.type === 'GUDANG' ? 'accent' : 'outline'}>
                      {typeLabel(selected.type)}
                    </Badge>
                    <Badge
                      variant={selected.warehouse_location_id ? statusBadgeVariant('AKTIF') : statusBadgeVariant('NONAKTIF')}
                      dot={Boolean(selected.warehouse_location_id)}
                    >
                      {selected.warehouse_location_id ? l('Simpan stok', 'Holds stock') : l('Non-stok', 'Non-stock')}
                    </Badge>
                    {!selected.is_active && (
                      <Badge variant={statusBadgeVariant('NONAKTIF')}>
                        {formatStatusLabel('NONAKTIF', locale)}
                      </Badge>
                    )}
                  </div>
                  <p className="text-xs text-muted-foreground">
                    {pathLabel(list, parentOfLocation, selected.id)} ·{' '}
                    {selected.warehouse_location_id
                      ? l('Bisa menyimpan stok', 'Can hold stock')
                      : l('Tidak menyimpan stok', 'Does not hold stock')}
                  </p>
                </div>
                <Separator />
                <div className="flex flex-wrap gap-2">
                  <Button size="sm" variant="outline" onClick={() => openModal('edit')}>
                    <Pencil className="size-3.5" aria-hidden="true" /> {l('Ubah lokasi', 'Edit location')}
                  </Button>
                </div>
              </div>
            ) : (
              <p className="text-sm text-muted-foreground">{l('Pilih lokasi di pohon untuk melihat detailnya.', 'Select a location in the tree to view its details.')}</p>
            )}
          </section>
        </CardContent>
      </Card>

      <Dialog open={modal !== null} onOpenChange={(open) => { if (!open) closeModal() }}>
        <DialogContent className="sm:max-w-2xl max-h-[90dvh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>{modal === 'new' ? l('Lokasi baru', 'New location') : l('Ubah lokasi', 'Edit location')}</DialogTitle>
            <DialogDescription>
              {modal === 'new'
                ? selected
                  ? l(`Tambahkan lokasi baru di bawah ${selected.name}.`, `Add a new location under ${selected.name}.`)
                  : l(
                      `Tambahkan gedung, lantai, ruangan, area, atau gudang pada site ${site.name}.`,
                      `Add a building, floor, room, area, or warehouse at site ${site.name}.`,
                    )
                : selected
                  ? l(`Perbarui detail, tipe, atau lokasi induk untuk ${selected.name}.`, `Update details, type, or parent location for ${selected.name}.`)
                  : l('Perbarui detail lokasi.', 'Update location details.')}
            </DialogDescription>
          </DialogHeader>
          {modal === 'new' ? (
            <LocationForm
              key={`new-${selectedId ?? ''}`}
              title={l('Lokasi baru', 'New location')}
              hideTitle
              locations={list}
              initial={{
                code: '',
                name: '',
                is_active: true,
                type: selected ? 'RUANGAN' : 'GEDUNG',
                parent_location_id: selected?.id ?? null,
              }}
              onCancel={closeModal}
              onSubmit={async (input) => {
                const seq = seqRef.current
                setBusy(true)
                try {
                  const created = await locationApi.create(getToken(), site.id, input)
                  if (seqRef.current === seq) {
                    setModal(null)
                    setSelectedId(created.id)
                  }
                  reload()
                  toast({ title: l('Lokasi ditambahkan', 'Location added'), description: created.name, variant: 'success' })
                } catch (err) {
                  toast({ title: l('Gagal menambahkan lokasi', 'Failed to add location'), description: errorMessage(err, locale), variant: 'danger' })
                  throw err
                } finally {
                  setBusy(false)
                }
              }}
            />
          ) : modal === 'edit' && selected ? (
            <LocationForm
              key={`${selected.id}-${selected.version}`}
              title={l('Ubah lokasi', 'Edit location')}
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
              onCancel={closeModal}
              onSubmit={async (input) => {
                const seq = seqRef.current
                setBusy(true)
                try {
                  await locationApi.update(getToken(), selected, input)
                  if (seqRef.current === seq) setModal(null)
                  reload()
                  toast({
                    title: selected.is_active && !input.is_active
                      ? l('Lokasi dinonaktifkan', 'Location deactivated')
                      : l('Lokasi diperbarui', 'Location updated'),
                    description: input.name,
                    variant: 'success',
                  })
                } catch (err) {
                  toast({ title: l('Gagal memperbarui lokasi', 'Failed to update location'), description: errorMessage(err, locale), variant: 'danger' })
                  throw err
                } finally {
                  setBusy(false)
                }
              }}
              onDelete={async () => {
                const seq = seqRef.current
                setBusy(true)
                try {
                  await locationApi.remove(getToken(), selected)
                  if (seqRef.current === seq) {
                    setModal(null)
                    setSelectedId(null)
                  }
                  reload()
                  toast({ title: l('Lokasi dihapus', 'Location deleted'), description: selected.name, variant: 'success' })
                } catch (err) {
                  toast({ title: l('Gagal menghapus lokasi', 'Failed to delete location'), description: errorMessage(err, locale), variant: 'danger' })
                  throw err
                } finally {
                  setBusy(false)
                }
              }}
            />
          ) : null}
        </DialogContent>
      </Dialog>
    </>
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
  const { locale, t, l } = useT()
  // A location cannot move under itself or its descendants; the server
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
      submitLabel={t('common.save')}
      onSubmit={onSubmit}
      onCancel={onCancel}
      onDelete={onDelete}
      deleteLabel={l('Hapus lokasi', 'Delete location')}
      validateExtra={(v) => (!v.type ? { type: 'required' } : {})}
      extra={(value, set, errors) => (
        <>
          <Field
            label={l('Tipe', 'Type')}
            required
            error={errors.type}
            hint={l('Stok hanya bisa disimpan di Gudang dan sublokasinya.', 'Stock can only be stored in a Warehouse and its sublocations.')}
          >
            {(p) => (
              <Select value={value.type} onValueChange={(v) => set({ ...value, type: v as LocationType })}>
                <SelectTrigger {...p} aria-required="true" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {locationTypes.map((item) => (
                    <SelectItem key={item.value} value={item.value}>
                      {formatStatusLabel(item.value, locale)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          </Field>
          <Field
            label={t('master.parent')}
            required={false}
            error={errors.parent_location_id}
            hint={
              value.parent_location_id
                ? pathLabel(locations, parentOfLocation, value.parent_location_id)
                : l('Langsung di bawah site', 'Directly under site')
            }
          >
            {(p) => (
              <TreeSelect
                {...p}
                items={locations}
                parentOf={parentOfLocation}
                value={value.parent_location_id}
                onChange={(parent_location_id) => set({ ...value, parent_location_id })}
                emptyLabel={l('— Tanpa induk —', '— No parent —')}
                exclude={blocked}
              />
            )}
          </Field>
        </>
      )}
    />
  )
}
