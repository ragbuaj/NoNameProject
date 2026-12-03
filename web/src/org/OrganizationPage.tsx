import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Plus } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'

import { errorMessage, orgApi, type Company, type Department, type Site, type SiteInput } from './api'
import { inputClass } from './form'
import { Field, RecordForm } from './RecordForm'
import { SiteTree } from './SiteTree'
import { buildTree, flatten, pathLabel, subtreeIds } from './tree'

type Load<T> = { kind: 'loading' } | { kind: 'ok'; data: T } | { kind: 'error'; message: string }

/**
 * Loads with fetcher whenever its identity changes; reload() fetches again.
 * While a reload of the same fetcher runs, the previous data stays on screen.
 */
function useLoad<T>(fetcher: (signal: AbortSignal) => Promise<T>) {
  const [attempt, setAttempt] = useState(0)
  const [result, setResult] = useState<{ fetcher: typeof fetcher; attempt: number; load: Load<T> } | null>(null)
  useEffect(() => {
    const ctrl = new AbortController()
    fetcher(ctrl.signal)
      .then((data) => setResult({ fetcher, attempt, load: { kind: 'ok', data } }))
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setResult({ fetcher, attempt, load: { kind: 'error', message: errorMessage(err) } })
      })
    return () => ctrl.abort()
  }, [fetcher, attempt])
  const reload = useCallback(() => setAttempt((n) => n + 1), [])

  let state: Load<T> = { kind: 'loading' }
  if (result && result.fetcher === fetcher) {
    if (result.attempt === attempt || result.load.kind === 'ok') state = result.load
  }
  return [state, reload] as const
}

function Status({ state, onRetry }: { state: Load<unknown>; onRetry: () => void }) {
  if (state.kind === 'loading') {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        Memuat…
      </p>
    )
  }
  if (state.kind === 'error') {
    return (
      <div className="space-y-2">
        <p role="alert" className="text-sm text-destructive">
          {state.message}
        </p>
        <Button size="sm" variant="outline" onClick={onRetry}>
          Coba lagi
        </Button>
      </div>
    )
  }
  return null
}

const emptyInput = { code: '', name: '', is_active: true }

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
          <Status state={companies} onRetry={reloadCompanies} />
          {companies.kind === 'ok' && list.length === 0 && mode !== 'new' && (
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
                    {!c.is_active && <Badge variant="secondary">Nonaktif</Badge>}
                  </button>
                </li>
              ))}
            </ul>
          </nav>
          {mode === 'new' && (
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
          )}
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
        {editing && (
          <div className="max-w-md rounded-md border p-4">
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
          </div>
        )}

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

  const list = useMemo(() => (sites.kind === 'ok' ? sites.data : []), [sites])
  const roots = useMemo(() => buildTree(list), [list])
  const ordered = useMemo(() => flatten(roots), [roots])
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
        <Status state={sites} onRetry={reload} />
        {sites.kind === 'ok' && list.length === 0 && (
          <p className="text-sm text-muted-foreground">Belum ada site. Tambahkan kantor pusat lebih dulu.</p>
        )}
        <SiteTree
          roots={roots}
          selectedId={selectedId}
          label={`Site ${company.name}`}
          onSelect={(id) => {
            setSelectedId(id)
            setCreating(false)
          }}
        />
      </section>

      <section aria-label="Detail site" className="rounded-md border p-4">
        {creating ? (
          <SiteForm
            key={`new-${selectedId ?? ''}`}
            title={selected ? `Site baru di bawah ${selected.name}` : 'Site baru'}
            sites={list}
            ordered={ordered.map((n) => n.site)}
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
          <SiteForm
            key={`${selected.id}-${selected.version}`}
            title="Ubah site"
            sites={list}
            ordered={ordered.map((n) => n.site)}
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
        ) : (
          <p className="text-sm text-muted-foreground">Pilih site di pohon untuk melihat atau mengubahnya.</p>
        )}
      </section>
    </div>
  )
}

function SiteForm({
  title,
  sites,
  ordered,
  editing,
  initial,
  onSubmit,
  onCancel,
  onDelete,
}: {
  title: string
  sites: Site[]
  ordered: Site[]
  editing?: Site
  initial: SiteInput
  onSubmit: (input: SiteInput) => Promise<void>
  onCancel?: () => void
  onDelete?: () => Promise<void>
}) {
  // A site cannot move under itself or its own descendants; the server
  // refuses that too, this only keeps them out of the list.
  const blocked = useMemo(() => (editing ? subtreeIds(sites, editing.id) : new Set<string>()), [sites, editing])
  const depth = useMemo(() => {
    const byId = new Map(sites.map((s) => [s.id, s]))
    return (s: Site) => {
      let d = 0
      for (let p = s.parent_site_id; p && d < 100; p = byId.get(p)?.parent_site_id ?? null) d++
      return d
    }
  }, [sites])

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
          hint={value.parent_site_id ? pathLabel(sites, value.parent_site_id) : 'Site utama (tanpa induk)'}
        >
          {(p) => (
            <select
              {...p}
              className={inputClass}
              value={value.parent_site_id ?? ''}
              onChange={(e) => set({ ...value, parent_site_id: e.target.value || null })}
            >
              <option value="">— Tanpa induk (site utama) —</option>
              {value.parent_site_id && !sites.some((s) => s.id === value.parent_site_id) && (
                <option value={value.parent_site_id}>Induk di luar cakupan Anda</option>
              )}
              {ordered
                .filter((s) => !blocked.has(s.id))
                .map((s) => (
                  <option key={s.id} value={s.id}>
                    {`${'  '.repeat(depth(s))}${s.name} (${s.code})`}
                  </option>
                ))}
            </select>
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

  return (
    <div className="grid gap-4 md:grid-cols-[minmax(16rem,1fr)_minmax(18rem,24rem)]">
      <section aria-label="Daftar departemen" className="space-y-3">
        <div className="flex items-center justify-between">
          <h3 className="font-medium">Departemen</h3>
          <Button size="sm" variant="outline" onClick={() => setEditing('new')}>
            <Plus /> Tambah departemen
          </Button>
        </div>
        <Status state={departments} onRetry={reload} />
        {departments.kind === 'ok' && list.length === 0 && (
          <p className="text-sm text-muted-foreground">Belum ada departemen.</p>
        )}
        {list.length > 0 && (
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b text-left text-muted-foreground">
                <th scope="col" className="py-2 font-medium">
                  Kode
                </th>
                <th scope="col" className="py-2 font-medium">
                  Nama
                </th>
                <th scope="col" className="py-2 font-medium">
                  Status
                </th>
                <th scope="col" className="py-2">
                  <span className="sr-only">Aksi</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {list.map((d) => (
                <tr key={d.id} className="border-b last:border-0">
                  <td className="py-2">{d.code}</td>
                  <td className="py-2">{d.name}</td>
                  <td className="py-2">
                    <Badge variant={d.is_active ? 'default' : 'secondary'}>{d.is_active ? 'Aktif' : 'Nonaktif'}</Badge>
                  </td>
                  <td className="py-2 text-right">
                    <Button size="sm" variant="ghost" aria-label={`Ubah ${d.name}`} onClick={() => setEditing(d)}>
                      Ubah
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      <section aria-label="Detail departemen" className="rounded-md border p-4">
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
          <p className="text-sm text-muted-foreground">Pilih departemen untuk mengubahnya, atau tambah yang baru.</p>
        )}
      </section>
    </div>
  )
}
