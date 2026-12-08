import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { Building2, MapPin, Pencil, Plus } from 'lucide-react'

import { DataTable, type Column } from '@/components/DataTable'
import { LoadStatus } from '@/components/load'
import { StatusPill } from '@/components/StatusPill'
import { buildTree, pathLabel, subtreeIds } from '@/components/tree/tree'
import { TreeSelect } from '@/components/tree/TreeSelect'
import { TreeView } from '@/components/tree/TreeView'
import { Button } from '@/components/ui/button'
import { useLoad } from '@/components/useLoad'

import { orgApi, type Company, type Department, type Site, type SiteInput } from './api'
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
          <Button size="sm" variant="outline" onClick={() => setMode('new')}>
            <Plus aria-hidden="true" /> Tambah
          </Button>
        </div>

        <div className="space-y-3">
          <LoadStatus state={companies} onRetry={reloadCompanies} />
          {companies.kind === 'ok' && list.length === 0 && mode !== 'new' && (
            <p className="text-[13px] text-ink-secondary">Belum ada perusahaan yang bisa Anda lihat.</p>
          )}
          <nav aria-label="Daftar perusahaan">
            <ul className="space-y-1">
              {list.map((c) => {
                const active = company?.id === c.id && mode !== 'new'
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
          {mode === 'new' && (
            <div className="rounded-[14px] border border-border bg-canvas/60 p-4">
              <RecordForm
                title="Perusahaan baru"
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
            </div>
          )}
        </div>
      </section>

      {company && (
        <CompanyDetail
          key={company.id}
          getToken={getToken}
          company={company}
          editing={mode === 'edit'}
          onEdit={(on) => setMode(on ? 'edit' : 'view')}
          onChanged={reloadCompanies}
          onDeleted={() => {
            setSelectedId(list.find((c) => c.id !== company.id)?.id ?? null)
            setMode('view')
            reloadCompanies()
          }}
        />
      )}
    </div>
  )
}

function CompanyDetail({
  getToken,
  company,
  editing,
  onEdit,
  onChanged,
  onDeleted,
}: {
  getToken: () => string
  company: Company
  editing: boolean
  onEdit: (on: boolean) => void
  onChanged: () => void
  onDeleted: () => void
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
        {!editing && (
          <Button size="sm" variant="outline" onClick={() => onEdit(true)}>
            <Pencil aria-hidden="true" /> Ubah perusahaan
          </Button>
        )}
      </div>

      {editing && (
        <div className="mt-4 max-w-md rounded-[14px] border border-border bg-canvas/60 p-4">
          <RecordForm
            key={`${company.id}-${company.version}`}
            title="Ubah perusahaan"
            initial={{ code: company.code, name: company.name, is_active: company.is_active }}
            submitLabel="Simpan"
            onCancel={() => onEdit(false)}
            onSubmit={async (input) => {
              await orgApi.updateCompany(getToken(), company, input)
              onEdit(false)
              onChanged()
            }}
            deleteLabel="Hapus perusahaan"
            onDelete={async () => {
              await orgApi.deleteCompany(getToken(), company)
              onDeleted()
            }}
          />
        </div>
      )}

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
  const [creating, setCreating] = useState(false)

  const list = useMemo(() => (sites.kind === 'ok' ? sites.data : []), [sites])
  const roots = useMemo(() => buildTree(list, parentOfSite), [list])
  const selected = list.find((s) => s.id === selectedId) ?? null
  const childCount = useMemo(
    () => (selected ? list.filter((s) => s.parent_site_id === selected.id).length : 0),
    [list, selected],
  )

  return (
    <div className="grid gap-4 xl:grid-cols-[minmax(18rem,1.1fr)_minmax(18rem,1fr)]">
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
          <Button size="sm" variant="outline" onClick={() => setCreating(true)}>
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
          onSelect={(id) => {
            setSelectedId(id)
            setCreating(false)
          }}
        />
      </section>

      <section aria-label="Detail site" className="rounded-[14px] border border-border bg-canvas/50 p-4 sm:p-5">
        {creating ? (
          <SiteForm
            key={`new-${selectedId ?? ''}`}
            title={selected ? `Site baru di bawah ${selected.name}` : 'Site baru'}
            sites={list}
            initial={{ ...emptyInput, parent_site_id: selected?.id ?? null }}
            onCancel={() => setCreating(false)}
            onSubmit={async (input) => {
              const created = await orgApi.createSite(getToken(), company.id, input)
              setCreating(false)
              setSelectedId(created.id)
              reload()
            }}
          />
        ) : selected ? (
          <div className="space-y-4">
            <div className="flex items-start gap-3 rounded-[12px] border border-border bg-surface p-3.5">
              <div
                aria-hidden="true"
                className="flex size-10 shrink-0 items-center justify-center rounded-[11px] bg-cobalt-tint text-primary"
              >
                <MapPin className="size-5" />
              </div>
              <div className="min-w-0 flex-1 space-y-1">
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
            <div className="grid grid-cols-2 gap-2.5">
              <div className="rounded-[12px] border border-border bg-surface px-3 py-2.5">
                <p className="text-[11px] font-semibold text-ink-muted">Subsite Langsung</p>
                <p className="font-mono text-lg font-bold text-ink">{childCount}</p>
              </div>
              <div className="rounded-[12px] border border-border bg-surface px-3 py-2.5">
                <p className="text-[11px] font-semibold text-ink-muted">Total Site</p>
                <p className="font-mono text-lg font-bold text-ink">{list.length}</p>
              </div>
            </div>
            <SiteForm
              key={`${selected.id}-${selected.version}`}
              title="Ubah site"
              sites={list}
              editing={selected}
              initial={{
                code: selected.code,
                name: selected.name,
                is_active: selected.is_active,
                parent_site_id: selected.parent_site_id,
              }}
              onSubmit={async (input) => {
                await orgApi.updateSite(getToken(), selected, input)
                reload()
              }}
              onDelete={async () => {
                await orgApi.deleteSite(getToken(), selected)
                setSelectedId(null)
                reload()
              }}
            />
          </div>
        ) : (
          <p className="text-[13px] text-ink-secondary">Pilih site di pohon untuk melihat atau mengubahnya.</p>
        )}
      </section>
    </div>
  )
}

function SiteForm({
  title,
  sites,
  editing,
  initial,
  onSubmit,
  onCancel,
  onDelete,
}: {
  title: string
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
  const list = departments.kind === 'ok' ? departments.data : []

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
    <div className="grid gap-4 xl:grid-cols-[minmax(18rem,1.25fr)_minmax(18rem,1fr)]">
      <section aria-label="Daftar departemen" className="space-y-3">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <h3 className="text-[14px] font-bold text-ink">Departemen</h3>
            {departments.kind === 'ok' && (
              <span className="rounded-full bg-soft-surface px-2 py-0.5 font-mono text-[11px] font-semibold text-ink-secondary">
                {list.length}
              </span>
            )}
          </div>
          <Button size="sm" variant="outline" onClick={() => setEditing('new')}>
            <Plus aria-hidden="true" /> Tambah departemen
          </Button>
        </div>
        <LoadStatus state={departments} onRetry={reload} />
        {departments.kind === 'ok' && list.length === 0 && (
          <p className="text-[13px] text-ink-secondary">Belum ada departemen.</p>
        )}
        {list.length > 0 && (
          <DataTable caption={`Departemen ${company.name}`} columns={columns} rows={list} rowKey={(d) => d.id} />
        )}
      </section>

      <section aria-label="Detail departemen" className="rounded-[14px] border border-border bg-canvas/50 p-4 sm:p-5">
        {editing === 'new' ? (
          <RecordForm
            title="Departemen baru"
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
        ) : (
          <p className="text-[13px] text-ink-secondary">Pilih departemen untuk mengubahnya, atau tambah yang baru.</p>
        )}
      </section>
    </div>
  )
}
