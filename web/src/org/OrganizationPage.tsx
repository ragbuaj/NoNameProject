import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { Building2, MapPin, Pencil, Plus } from 'lucide-react'

import { DataTable, type Column } from '@/components/DataTable'
import { FilterBar, type FilterChip } from '@/components/FilterBar'
import { FormModal } from '@/components/FormModal'
import { LoadStatus } from '@/components/load'
import { PageHeader } from '@/components/PageHeader'
import { StatusPill } from '@/components/StatusPill'
import { buildTree, pathLabel, subtreeIds } from '@/components/tree/tree'
import { TreeSelect } from '@/components/tree/TreeSelect'
import { TreeView } from '@/components/tree/TreeView'
import { Button } from '@/components/ui/button'
import { useLoad } from '@/components/useLoad'

import { orgApi, type Company, type Department, type Site, type SiteInput } from './api'
import { inputClass } from './form'
import { Field, RecordForm } from './RecordForm'

const emptyInput = { code: '', name: '', is_active: true }
const parentOfSite = (s: Site) => s.parent_site_id

/** Master data → Organisasi: companies, the site tree, departments. */
export function OrganizationPage({ token }: { token: string }) {
  // The access token is renewed every few minutes. Calls read the latest
  // one through getToken, which never changes identity, so a renewal does
  // not refetch everything or reset open forms.
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const fetchCompanies = useCallback((signal: AbortSignal) => orgApi.listCompanies(getToken(), signal), [getToken])
  const [companies, reloadCompanies] = useLoad(fetchCompanies)
  // undefined: nothing picked yet, show the first company. null: none
  // (right after a delete, until the list reloads).
  const [selectedId, setSelectedId] = useState<string | null | undefined>(undefined)
  const [mode, setMode] = useState<'view' | 'new' | 'edit'>('view')

  const list = companies.kind === 'ok' ? companies.data : []
  const company = selectedId === undefined ? (list[0] ?? null) : (list.find((c) => c.id === selectedId) ?? null)

  return (
    <div className="space-y-4">
      <PageHeader
        kicker="Master data"
        title="Organisasi"
        actions={
          <Button onClick={() => setMode('new')}>
            <Plus aria-hidden="true" /> Tambah perusahaan
          </Button>
        }
      />

      <div className="grid gap-4 lg:grid-cols-[19rem_minmax(0,1fr)]">
        <section className="self-start rounded-[18px] border border-border bg-surface p-4">
          <div className="mb-3 flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <h2 className="text-[15px] font-bold text-ink">Perusahaan</h2>
              {companies.kind === 'ok' && (
                <span className="rounded-full bg-soft-surface px-2 py-0.5 font-mono text-[11px] font-semibold text-ink-secondary">
                  {list.length}
                </span>
              )}
            </div>
          </div>

          <div className="space-y-3">
            <LoadStatus state={companies} onRetry={reloadCompanies} />
            {companies.kind === 'ok' && list.length === 0 && (
              <p className="text-[13px] text-ink-secondary">Belum ada perusahaan yang bisa Anda lihat.</p>
            )}
            <nav aria-label="Daftar perusahaan">
              <ul className="space-y-1">
                {list.map((c) => {
                  const active = company?.id === c.id
                  return (
                    <li key={c.id}>
                      <button
                        type="button"
                        aria-current={active ? 'true' : undefined}
                        className="flex w-full items-center gap-2.5 rounded-[10px] px-2.5 py-2 text-left text-[13px] font-semibold text-ink outline-none transition-colors hover:bg-canvas focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-[current=true]:bg-cobalt-tint aria-[current=true]:font-bold aria-[current=true]:text-primary"
                        onClick={() => {
                          setSelectedId(c.id)
                          setMode('view')
                        }}
                      >
                        <Building2 className="size-4 shrink-0 opacity-75" aria-hidden="true" />
                        <span className="min-w-0 flex-1">
                          <span className="block truncate">{c.name}</span>
                          <span className="block font-mono text-[11px] font-medium text-ink-muted">{c.code}</span>
                        </span>
                        {!c.is_active && (
                          <StatusPill tone="neutral" dot={false}>
                            Nonaktif
                          </StatusPill>
                        )}
                      </button>
                    </li>
                  )
                })}
              </ul>
            </nav>
          </div>
        </section>

        {company && (
          <CompanyDetail
            key={company.id}
            getToken={getToken}
            company={company}
            onEdit={() => setMode('edit')}
          />
        )}
      </div>

      <FormModal open={mode === 'new'} title="Perusahaan baru" onClose={() => setMode('view')}>
        <RecordForm
          title="Perusahaan baru"
          hideTitle
          initial={emptyInput}
          submitLabel="Simpan"
          onCancel={() => setMode('view')}
          onSubmit={async (input) => {
            const created = await orgApi.createCompany(getToken(), input)
            setSelectedId(created.id)
            setMode('view')
            reloadCompanies()
          }}
        />
      </FormModal>

      <FormModal open={mode === 'edit' && company !== null} title="Ubah perusahaan" onClose={() => setMode('view')}>
        {company && (
          <RecordForm
            key={`${company.id}-${company.version}`}
            title="Ubah perusahaan"
            hideTitle
            initial={{ code: company.code, name: company.name, is_active: company.is_active }}
            submitLabel="Simpan"
            onCancel={() => setMode('view')}
            onSubmit={async (input) => {
              await orgApi.updateCompany(getToken(), company, input)
              setMode('view')
              reloadCompanies()
            }}
            deleteLabel="Hapus perusahaan"
            onDelete={async () => {
              await orgApi.deleteCompany(getToken(), company)
              setSelectedId(list.find((c) => c.id !== company.id)?.id ?? null)
              setMode('view')
              reloadCompanies()
            }}
          />
        )}
      </FormModal>
    </div>
  )
}

function CompanyDetail({
  getToken,
  company,
  onEdit,
}: {
  getToken: () => string
  company: Company
  onEdit: () => void
}) {
  const [tab, setTab] = useState<'sites' | 'departments'>('sites')
  const baseId = useId()
  const tabs = [
    { id: 'sites', label: 'Site' },
    { id: 'departments', label: 'Departemen' },
  ] as const

  return (
    <section className="rounded-[18px] border border-border bg-surface p-5">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex items-start gap-3.5">
          <div
            aria-hidden="true"
            className="flex size-12 shrink-0 items-center justify-center rounded-[14px] bg-cobalt-tint text-primary"
          >
            <Building2 className="size-6" />
          </div>
          <div className="space-y-1">
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-xl font-bold text-ink">{company.name}</h2>
              <StatusPill tone={company.is_active ? 'success' : 'neutral'}>
                {company.is_active ? 'Aktif' : 'Nonaktif'}
              </StatusPill>
            </div>
            <p className="text-xs font-medium text-ink-secondary">
              Kode <span className="font-mono font-semibold text-ink">{company.code}</span>
            </p>
          </div>
        </div>
        <Button size="sm" variant="outline" onClick={onEdit}>
          <Pencil aria-hidden="true" /> Ubah perusahaan
        </Button>
      </div>

      <div role="tablist" aria-label="Data organisasi" className="mt-5 flex gap-1 border-b border-border">
        {tabs.map((t) => (
          <button
            key={t.id}
            id={`${baseId}-tab-${t.id}`}
            type="button"
            role="tab"
            aria-selected={tab === t.id}
            aria-controls={tab === t.id ? `${baseId}-panel-${t.id}` : undefined}
            tabIndex={tab === t.id ? 0 : -1}
            className="-mb-px border-b-2 border-transparent px-4 py-2.5 text-[13px] font-semibold text-ink-secondary outline-none transition-colors hover:text-ink focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-selected:border-primary aria-selected:font-bold aria-selected:text-primary"
            onClick={() => setTab(t.id)}
            onKeyDown={(e) => {
              if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
                e.preventDefault()
                const next = tab === 'sites' ? 'departments' : 'sites'
                setTab(next)
                document.getElementById(`${baseId}-tab-${next}`)?.focus()
              } else if (e.key === 'Home') {
                e.preventDefault()
                setTab('sites')
                document.getElementById(`${baseId}-tab-sites`)?.focus()
              } else if (e.key === 'End') {
                e.preventDefault()
                setTab('departments')
                document.getElementById(`${baseId}-tab-departments`)?.focus()
              }
            }}
          >
            {t.label}
          </button>
        ))}
      </div>

      <div role="tabpanel" id={`${baseId}-panel-${tab}`} aria-labelledby={`${baseId}-tab-${tab}`} className="pt-4">
        {tab === 'sites' ? (
          <SitesPanel getToken={getToken} company={company} />
        ) : (
          <DepartmentsPanel getToken={getToken} company={company} />
        )}
      </div>
    </section>
  )
}

function SitesPanel({ getToken, company }: { getToken: () => string; company: Company }) {
  const fetchSites = useCallback((signal: AbortSignal) => orgApi.listSites(getToken(), company.id, signal), [getToken, company.id])
  const [sites, reload] = useLoad(fetchSites)
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [modal, setModal] = useState<'new' | 'edit' | null>(null)

  const list = useMemo(() => (sites.kind === 'ok' ? sites.data : []), [sites])
  const roots = useMemo(() => buildTree(list, parentOfSite), [list])
  const selected = list.find((s) => s.id === selectedId) ?? null
  const childSites = useMemo(
    () => (selected ? list.filter((s) => s.parent_site_id === selected.id) : []),
    [list, selected],
  )

  const childColumns: Column<Site>[] = [
    {
      id: 'code',
      header: 'Kode',
      cell: (s) => <span className="font-mono text-xs font-semibold text-primary">{s.code}</span>,
    },
    {
      id: 'name',
      header: 'Nama Subsite',
      cell: (s) => (
        <button
          type="button"
          className="rounded-sm text-left font-semibold text-ink outline-none transition-colors hover:text-primary hover:underline underline-offset-2 focus-visible:ring-[3px] focus-visible:ring-ring/50"
          onClick={() => setSelectedId(s.id)}
        >
          {s.name}
        </button>
      ),
    },
    {
      id: 'status',
      header: 'Status',
      cell: (s) => (
        <StatusPill tone={s.is_active ? 'success' : 'neutral'}>{s.is_active ? 'Aktif' : 'Nonaktif'}</StatusPill>
      ),
    },
    {
      id: 'actions',
      header: 'Aksi',
      cell: (s) => (
        <div className="text-right">
          <Button
            size="sm"
            variant="ghost"
            aria-label={`Ubah ${s.name}`}
            onClick={() => {
              setSelectedId(s.id)
              setModal('edit')
            }}
          >
            Ubah
          </Button>
        </div>
      ),
    },
  ]

  const createTitle = selected ? `Site baru di bawah ${selected.name}` : 'Site baru'

  return (
    <div className="grid gap-4 xl:grid-cols-[minmax(18rem,1fr)_minmax(20rem,1.2fr)]">
      <section aria-label="Pohon site" className="space-y-3 rounded-[14px] border border-border bg-surface p-4">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <h3 className="text-[14px] font-bold text-ink">Pohon site</h3>
            {sites.kind === 'ok' && (
              <span className="rounded-full bg-soft-surface px-2 py-0.5 font-mono text-[11px] font-semibold text-ink-secondary">
                {list.length}
              </span>
            )}
          </div>
          <Button size="sm" variant="outline" onClick={() => setModal('new')}>
            <Plus aria-hidden="true" /> Tambah site
          </Button>
        </div>
        <LoadStatus state={sites} onRetry={reload} />
        {sites.kind === 'ok' && list.length === 0 && (
          <p className="text-[13px] text-ink-secondary">Belum ada site. Tambahkan kantor pusat lebih dulu.</p>
        )}
        <TreeView
          roots={roots}
          selectedId={selectedId}
          label={`Site ${company.name}`}
          meta={() => (
            <span className="ml-auto shrink-0 rounded-[6px] bg-soft-surface px-1.5 py-0.5 font-mono text-[10px] font-semibold uppercase text-ink-secondary">
              SITE
            </span>
          )}
          onSelect={(id) => setSelectedId(id)}
        />
      </section>

      <section aria-label="Detail site" className="rounded-[14px] border border-border bg-canvas/50 p-4 sm:p-5">
        {selected ? (
          <div className="space-y-4">
            <div className="flex flex-wrap items-start justify-between gap-3 rounded-[12px] border border-border bg-surface p-3.5">
              <div className="flex min-w-0 items-start gap-3">
                <div
                  aria-hidden="true"
                  className="flex size-10 shrink-0 items-center justify-center rounded-[11px] bg-cobalt-tint text-primary"
                >
                  <MapPin className="size-5" />
                </div>
                <div className="min-w-0 space-y-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <p className="truncate text-[15px] font-bold text-ink">{selected.name}</p>
                    <StatusPill tone={selected.is_active ? 'success' : 'neutral'}>
                      {selected.is_active ? 'Aktif' : 'Nonaktif'}
                    </StatusPill>
                  </div>
                  <p className="text-xs text-ink-secondary">
                    {pathLabel(list, parentOfSite, selected.id)} ·{' '}
                    <span className="font-mono font-semibold text-primary">{selected.code}</span>
                  </p>
                </div>
              </div>
              <Button size="sm" variant="outline" onClick={() => setModal('edit')}>
                <Pencil aria-hidden="true" /> Ubah site
              </Button>
            </div>

            <div className="grid grid-cols-2 gap-2.5">
              <div className="rounded-[12px] border border-border bg-surface px-3 py-2.5">
                <p className="text-[11px] font-semibold text-ink-muted">Subsite Langsung</p>
                <p className="font-mono text-lg font-bold text-ink">{childSites.length}</p>
              </div>
              <div className="rounded-[12px] border border-border bg-surface px-3 py-2.5">
                <p className="text-[11px] font-semibold text-ink-muted">Total Site</p>
                <p className="font-mono text-lg font-bold text-ink">{list.length}</p>
              </div>
            </div>

            <div className="space-y-2.5">
              <h4 className="text-[13px] font-bold text-ink">Subsite langsung</h4>
              {childSites.length === 0 ? (
                <p className="text-[13px] text-ink-secondary">Belum ada subsite di bawah {selected.name}.</p>
              ) : (
                <DataTable
                  caption={`Subsite di bawah ${selected.name}`}
                  columns={childColumns}
                  rows={childSites}
                  rowKey={(s) => s.id}
                  renderCard={(s) => (
                    <div className="rounded-[14px] border border-border bg-surface p-3.5 space-y-2">
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0">
                          <p className="font-mono text-xs font-semibold text-primary">{s.code}</p>
                          <p className="truncate text-sm font-bold text-ink">{s.name}</p>
                        </div>
                        <StatusPill tone={s.is_active ? 'success' : 'neutral'}>
                          {s.is_active ? 'Aktif' : 'Nonaktif'}
                        </StatusPill>
                      </div>
                      <div className="flex justify-end gap-2">
                        <Button size="sm" variant="outline" onClick={() => setSelectedId(s.id)}>
                          Lihat
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          onClick={() => {
                            setSelectedId(s.id)
                            setModal('edit')
                          }}
                        >
                          Ubah
                        </Button>
                      </div>
                    </div>
                  )}
                />
              )}
            </div>
          </div>
        ) : (
          <p className="text-[13px] text-ink-secondary">Pilih site di pohon untuk melihat atau mengubahnya.</p>
        )}
      </section>

      <FormModal open={modal === 'new'} title={createTitle} onClose={() => setModal(null)}>
        <SiteForm
          key={`new-${selectedId ?? ''}`}
          title={createTitle}
          hideTitle
          sites={list}
          initial={{ ...emptyInput, parent_site_id: selected?.id ?? null }}
          onCancel={() => setModal(null)}
          onSubmit={async (input) => {
            const created = await orgApi.createSite(getToken(), company.id, input)
            setModal(null)
            setSelectedId(created.id)
            reload()
          }}
        />
      </FormModal>

      <FormModal open={modal === 'edit' && selected !== null} title="Ubah site" onClose={() => setModal(null)}>
        {selected && (
          <SiteForm
            key={`${selected.id}-${selected.version}`}
            title="Ubah site"
            hideTitle
            sites={list}
            editing={selected}
            initial={{
              code: selected.code,
              name: selected.name,
              is_active: selected.is_active,
              parent_site_id: selected.parent_site_id,
            }}
            onCancel={() => setModal(null)}
            onSubmit={async (input) => {
              await orgApi.updateSite(getToken(), selected, input)
              setModal(null)
              reload()
            }}
            onDelete={async () => {
              await orgApi.deleteSite(getToken(), selected)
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

function SiteForm({
  title,
  hideTitle = false,
  sites,
  editing,
  initial,
  onSubmit,
  onCancel,
  onDelete,
}: {
  title: string
  hideTitle?: boolean
  sites: Site[]
  editing?: Site
  initial: SiteInput
  onSubmit: (input: SiteInput) => Promise<void>
  onCancel?: () => void
  onDelete?: () => Promise<void>
}) {
  // A site cannot move under itself or its own descendants; the server
  // refuses that too, this only keeps them out of the list.
  const blocked = useMemo(
    () => (editing ? subtreeIds(sites, parentOfSite, editing.id) : new Set<string>()),
    [sites, editing],
  )

  return (
    <RecordForm<SiteInput>
      title={title}
      hideTitle={hideTitle}
      initial={initial}
      submitLabel="Simpan"
      onSubmit={onSubmit}
      onCancel={onCancel}
      onDelete={onDelete}
      deleteLabel="Hapus site"
      extra={(value, set, errors) => (
        <Field
          label="Induk"
          error={errors.parent_site_id}
          hint={value.parent_site_id ? pathLabel(sites, parentOfSite, value.parent_site_id) : 'Site utama (tanpa induk)'}
        >
          {(p) => (
            <TreeSelect
              {...p}
              items={sites}
              parentOf={parentOfSite}
              value={value.parent_site_id}
              onChange={(parent_site_id) => set({ ...value, parent_site_id })}
              emptyLabel="— Tanpa induk (site utama) —"
              exclude={blocked}
            />
          )}
        </Field>
      )}
    />
  )
}

function DepartmentsPanel({ getToken, company }: { getToken: () => string; company: Company }) {
  const fetchDepartments = useCallback(
    (signal: AbortSignal) => orgApi.listDepartments(getToken(), company.id, signal),
    [getToken, company.id],
  )
  const [departments, reload] = useLoad(fetchDepartments)
  const [editing, setEditing] = useState<Department | 'new' | null>(null)
  const [search, setSearch] = useState('')
  const [statusFilter, setStatusFilter] = useState<'all' | 'active' | 'inactive'>('all')
  const statusId = useId()

  const list = useMemo(() => (departments.kind === 'ok' ? departments.data : []), [departments])
  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    return list.filter((d) => {
      if (statusFilter === 'active' && !d.is_active) return false
      if (statusFilter === 'inactive' && d.is_active) return false
      if (!q) return true
      return d.code.toLowerCase().includes(q) || d.name.toLowerCase().includes(q)
    })
  }, [list, search, statusFilter])

  const chips: FilterChip[] = statusFilter === 'all'
    ? []
    : [
        {
          key: 'status',
          label: `Status: ${statusFilter === 'active' ? 'Aktif' : 'Nonaktif'}`,
          onRemove: () => setStatusFilter('all'),
        },
      ]

  const columns: Column<Department>[] = [
    {
      id: 'code',
      header: 'Kode',
      cell: (d) => <span className="font-mono text-xs font-semibold text-primary">{d.code}</span>,
    },
    {
      id: 'name',
      header: 'Nama',
      cell: (d) => <span className="font-semibold text-ink">{d.name}</span>,
    },
    {
      id: 'status',
      header: 'Status',
      cell: (d) => (
        <StatusPill tone={d.is_active ? 'success' : 'neutral'}>{d.is_active ? 'Aktif' : 'Nonaktif'}</StatusPill>
      ),
    },
    {
      id: 'actions',
      header: 'Aksi',
      cell: (d) => (
        <div className="text-right">
          <Button size="sm" variant="ghost" aria-label={`Ubah ${d.name}`} onClick={() => setEditing(d)}>
            Ubah
          </Button>
        </div>
      ),
    },
  ]

  return (
    <section aria-label="Daftar departemen" className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <h3 className="text-[14px] font-bold text-ink">Departemen</h3>
          {departments.kind === 'ok' && (
            <span className="rounded-full bg-soft-surface px-2 py-0.5 font-mono text-[11px] font-semibold text-ink-secondary">
              {list.length}
            </span>
          )}
        </div>
      </div>

      <FilterBar
        searchValue={search}
        onSearchChange={setSearch}
        searchPlaceholder="Cari kode atau nama departemen…"
        searchAriaLabel="Cari departemen"
        chips={chips}
        onReset={() => setStatusFilter('all')}
        extra={
          <Button size="sm" variant="outline" onClick={() => setEditing('new')}>
            <Plus aria-hidden="true" /> Tambah departemen
          </Button>
        }
      >
        <div className="space-y-1.5">
          <label htmlFor={statusId} className="block text-[13px] font-semibold text-ink">
            Status
          </label>
          <select
            id={statusId}
            className={inputClass}
            value={statusFilter}
            onChange={(e) => setStatusFilter(e.target.value as 'all' | 'active' | 'inactive')}
          >
            <option value="all">Semua</option>
            <option value="active">Aktif</option>
            <option value="inactive">Nonaktif</option>
          </select>
        </div>
      </FilterBar>

      <LoadStatus state={departments} onRetry={reload} />
      {departments.kind === 'ok' && list.length === 0 && (
        <p className="text-[13px] text-ink-secondary">Belum ada departemen.</p>
      )}
      {departments.kind === 'ok' && list.length > 0 && filtered.length === 0 && (
        <p className="text-[13px] text-ink-secondary">Tidak ada departemen yang cocok.</p>
      )}
      {filtered.length > 0 && (
        <DataTable
          caption={`Departemen ${company.name}`}
          columns={columns}
          rows={filtered}
          rowKey={(d) => d.id}
          renderCard={(d) => (
            <div className="rounded-[14px] border border-border bg-surface p-3.5 space-y-2">
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <p className="font-mono text-xs font-semibold text-primary">{d.code}</p>
                  <p className="truncate text-sm font-bold text-ink">{d.name}</p>
                </div>
                <StatusPill tone={d.is_active ? 'success' : 'neutral'}>{d.is_active ? 'Aktif' : 'Nonaktif'}</StatusPill>
              </div>
              <div className="flex justify-end">
                <Button size="sm" variant="ghost" onClick={() => setEditing(d)}>
                  Ubah
                </Button>
              </div>
            </div>
          )}
        />
      )}

      <FormModal
        open={editing !== null}
        title={editing === 'new' ? 'Departemen baru' : 'Ubah departemen'}
        onClose={() => setEditing(null)}
      >
        {editing === 'new' ? (
          <RecordForm
            title="Departemen baru"
            hideTitle
            initial={emptyInput}
            submitLabel="Simpan"
            onCancel={() => setEditing(null)}
            onSubmit={async (input) => {
              await orgApi.createDepartment(getToken(), company.id, input)
              setEditing(null)
              reload()
            }}
          />
        ) : editing ? (
          <RecordForm
            key={`${editing.id}-${editing.version}`}
            title="Ubah departemen"
            hideTitle
            initial={{ code: editing.code, name: editing.name, is_active: editing.is_active }}
            submitLabel="Simpan"
            onCancel={() => setEditing(null)}
            onSubmit={async (input) => {
              await orgApi.updateDepartment(getToken(), editing, input)
              setEditing(null)
              reload()
            }}
            deleteLabel="Hapus departemen"
            onDelete={async () => {
              await orgApi.deleteDepartment(getToken(), editing)
              setEditing(null)
              reload()
            }}
          />
        ) : null}
      </FormModal>
    </section>
  )
}
