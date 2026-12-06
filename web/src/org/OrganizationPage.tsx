import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Plus } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { DataTable, type Column } from '@/components/DataTable'
import { FormDialog } from '@/components/Overlay'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { useLoad } from '@/components/useLoad'
import { LoadStatus } from '@/components/load'
import { buildTree, pathLabel, subtreeIds } from '@/components/tree/tree'
import { TreeSelect } from '@/components/tree/TreeSelect'
import { TreeView } from '@/components/tree/TreeView'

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
    <div className="grid gap-4 lg:grid-cols-[18rem_1fr]">
      <Card className="self-start">
        <CardHeader className="flex flex-row items-center justify-between">
          <CardTitle className="text-base">Perusahaan</CardTitle>
          <Button size="sm" variant="outline" onClick={() => setMode('new')}>
            <Plus /> Tambah
          </Button>
        </CardHeader>
        <CardContent className="space-y-3">
          <LoadStatus state={companies} onRetry={reloadCompanies} />
          {companies.kind === 'ok' && list.length === 0 && (
            <p className="text-sm text-muted-foreground">Belum ada perusahaan yang bisa Anda lihat.</p>
          )}
          <nav aria-label="Daftar perusahaan">
            <ul className="space-y-1">
              {list.map((c) => (
                <li key={c.id}>
                  <button
                    type="button"
                    aria-current={company?.id === c.id ? 'true' : undefined}
                    className="flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-muted aria-[current=true]:bg-accent aria-[current=true]:font-medium"
                    onClick={() => {
                      setSelectedId(c.id)
                      setMode('view')
                    }}
                  >
                    <span className="truncate">{c.name}</span>
                    {!c.is_active && <Badge variant="neutral">Nonaktif</Badge>}
                  </button>
                </li>
              ))}
            </ul>
          </nav>
          <FormDialog open={mode === 'new'} title="Perusahaan baru" onClose={() => setMode('view')}>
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
          </FormDialog>
        </CardContent>
      </Card>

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
  const tabs = [
    { id: 'sites', label: 'Site' },
    { id: 'departments', label: 'Departemen' },
  ] as const

  return (
    <Card>
      <CardHeader className="flex flex-row items-start justify-between gap-4">
        <div>
          <CardTitle className="text-base">{company.name}</CardTitle>
          <p className="text-sm text-muted-foreground">Kode {company.code}</p>
        </div>
        {!editing && (
          <Button size="sm" variant="outline" onClick={() => onEdit(true)}>
            Ubah perusahaan
          </Button>
        )}
      </CardHeader>
      <CardContent className="space-y-4">
        <FormDialog open={editing} title="Ubah perusahaan" onClose={() => onEdit(false)}>
            <RecordForm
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
        </FormDialog>


        <div role="tablist" aria-label="Data organisasi" className="flex gap-1 border-b">
          {tabs.map((t) => (
            <button
              key={t.id}
              id={`tab-${t.id}`}
              type="button"
              role="tab"
              aria-selected={tab === t.id}
              aria-controls={tab === t.id ? `panel-${t.id}` : undefined}
              tabIndex={tab === t.id ? 0 : -1}
              className="-mb-px border-b-2 border-transparent px-3 py-2 text-sm aria-selected:border-primary aria-selected:font-medium"
              onClick={() => setTab(t.id)}
              onKeyDown={(e) => {
                if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
                  const next = tab === 'sites' ? 'departments' : 'sites'
                  setTab(next)
                  document.getElementById(`tab-${next}`)?.focus()
                }
              }}
            >
              {t.label}
            </button>
          ))}
        </div>
        <div role="tabpanel" id={`panel-${tab}`} aria-labelledby={`tab-${tab}`}>
          {tab === 'sites' ? (
            <SitesPanel getToken={getToken} company={company} />
          ) : (
            <DepartmentsPanel getToken={getToken} company={company} />
          )}
        </div>
      </CardContent>
    </Card>
  )
}

function SitesPanel({ getToken, company }: { getToken: () => string; company: Company }) {
  const fetchSites = useCallback((signal: AbortSignal) => orgApi.listSites(getToken(), company.id, signal), [getToken, company.id])
  const [sites, reload] = useLoad(fetchSites)
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)
  const [editing, setEditing] = useState(false)

  const list = useMemo(() => (sites.kind === 'ok' ? sites.data : []), [sites])
  const roots = useMemo(() => buildTree(list, parentOfSite), [list])
  const selected = list.find((s) => s.id === selectedId) ?? null

  return (
    <div className="grid gap-4 md:grid-cols-[minmax(16rem,1fr)_minmax(18rem,24rem)]">
      <section aria-label="Pohon site" className="space-y-3">
        <div className="flex items-center justify-between">
          <h3 className="font-medium">Pohon site</h3>
          <Button size="sm" variant="outline" onClick={() => setCreating(true)}>
            <Plus /> Tambah site
          </Button>
        </div>
        <LoadStatus state={sites} onRetry={reload} />
        {sites.kind === 'ok' && list.length === 0 && (
          <p className="text-sm text-muted-foreground">Belum ada site. Tambahkan kantor pusat lebih dulu.</p>
        )}
        <TreeView
          roots={roots}
          selectedId={selectedId}
          label={`Site ${company.name}`}
          onSelect={(id) => {
            setSelectedId(id)
            setCreating(false)
          }}
        />
      </section>

      <section aria-label="Detail site" className="space-y-3 self-start rounded-md border p-4">
        {selected ? (
          <>
            <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-sm">
              <dt className="text-muted-foreground">Nama</dt>
              <dd className="font-medium">{selected.name}</dd>
              <dt className="text-muted-foreground">Kode</dt>
              <dd>{selected.code}</dd>
              <dt className="text-muted-foreground">Induk</dt>
              <dd>{selected.parent_site_id ? pathLabel(list, parentOfSite, selected.parent_site_id) : 'Site utama'}</dd>
              <dt className="text-muted-foreground">Status</dt>
              <dd>
                <Badge variant={selected.is_active ? 'success' : 'neutral'}>{selected.is_active ? 'Aktif' : 'Nonaktif'}</Badge>
              </dd>
            </dl>
            <Button size="sm" variant="outline" onClick={() => setEditing(true)}>
              Ubah site
            </Button>
          </>
        ) : (
          <p className="text-sm text-muted-foreground">Pilih site di pohon untuk melihat atau mengubahnya.</p>
        )}
      </section>

      <FormDialog open={creating} title={selected ? `Site baru di bawah ${selected.name}` : 'Site baru'} onClose={() => setCreating(false)}>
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
      </FormDialog>
      <FormDialog open={editing && selected !== null} title="Ubah site" onClose={() => setEditing(false)}>
        {selected && (
          <SiteForm
            key={`${selected.id}-${selected.version}`}
            title="Ubah site"
            sites={list}
            editing={selected}
            initial={{ code: selected.code, name: selected.name, is_active: selected.is_active, parent_site_id: selected.parent_site_id }}
            onCancel={() => setEditing(false)}
            onSubmit={async (input) => {
              await orgApi.updateSite(getToken(), selected, input)
              setEditing(false)
              reload()
            }}
            onDelete={async () => {
              await orgApi.deleteSite(getToken(), selected)
              setEditing(false)
              setSelectedId(null)
              reload()
            }}
          />
        )}
      </FormDialog>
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
    { id: 'code', header: 'Kode', cell: (d) => d.code },
    { id: 'name', header: 'Nama', primary: true, cell: (d) => d.name },
    { id: 'status', header: 'Status', cell: (d) => <Badge variant={d.is_active ? 'success' : 'neutral'}>{d.is_active ? 'Aktif' : 'Nonaktif'}</Badge> },
    {
      id: 'actions',
      header: 'Aksi',
      actions: true,
      cell: (d) => (
        <Button size="sm" variant="ghost" aria-label={`Ubah ${d.name}`} onClick={() => setEditing(d)}>
          Ubah
        </Button>
      ),
    },
  ]

  return (
    <div className="space-y-3">
      <section aria-label="Daftar departemen" className="space-y-3">
        <div className="flex items-center justify-between">
          <h3 className="font-medium">Departemen</h3>
          <Button size="sm" variant="outline" onClick={() => setEditing('new')}>
            <Plus /> Tambah departemen
          </Button>
        </div>
        <LoadStatus state={departments} onRetry={reload} />
        {departments.kind === 'ok' && list.length === 0 && (
          <p className="text-sm text-muted-foreground">Belum ada departemen.</p>
        )}
        {list.length > 0 && <DataTable caption="Daftar departemen" columns={columns} rows={list} rowKey={(d) => d.id} />}
      </section>

      <FormDialog open={editing !== null} title={editing === 'new' ? 'Departemen baru' : 'Ubah departemen'} onClose={() => setEditing(null)}>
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
        ) : null}
      </FormDialog>
    </div>
  )
}
