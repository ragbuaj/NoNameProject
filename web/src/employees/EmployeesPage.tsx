import { useCallback, useEffect, useId, useRef, useState } from 'react'
import { Plus } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { orgApi } from '@/org/api'
import { inputClass } from '@/org/form'

import { AccountLink } from './AccountLink'
import { employeeApi, employeeErrorMessage, type Employee, type EmployeeFilter } from './api'
import { EmployeeForm, type Reference } from './EmployeeForm'

interface Basics {
  canLink: boolean
  canManage: boolean
  reference: Reference
}

const SEARCH_DELAY_MS = 300

const isAbort = (err: unknown) => err instanceof DOMException && err.name === 'AbortError'

async function loadBasics(token: string, signal: AbortSignal): Promise<Basics> {
  const permissions = await employeeApi.myPermissions(token, signal)
  const canManage = permissions.includes('masterdata.manage')
  const empty = { companies: [], sites: [], departments: [] }
  if (!canManage) return { canManage, canLink: false, reference: empty }
  const companies = await orgApi.listCompanies(token, signal)
  const [sites, departments] = await Promise.all([
    Promise.all(companies.map((c) => orgApi.listSites(token, c.id, signal))),
    Promise.all(companies.map((c) => orgApi.listDepartments(token, c.id, signal))),
  ])
  return {
    canManage,
    canLink: permissions.includes('user.manage'),
    reference: { companies, sites: sites.flat(), departments: departments.flat() },
  }
}

/** Master data → Pegawai: the employee list, its form, and the account link. */
export function EmployeesPage({ token }: { token: string }) {
  // Calls read the latest access token through getToken, which never changes
  // identity, so a token renewal does not refetch or reset open forms.
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [basics, setBasics] = useState<Basics | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const ctrl = new AbortController()
    loadBasics(getToken(), ctrl.signal)
      .then(setBasics)
      .catch((err: unknown) => {
        if (!isAbort(err)) setError(employeeErrorMessage(err))
      })
    return () => ctrl.abort()
  }, [getToken, attempt])

  if (error) {
    return (
      <div className="space-y-2">
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
        <Button
          size="sm"
          variant="outline"
          onClick={() => {
            setError(null)
            setAttempt((n) => n + 1)
          }}
        >
          Coba lagi
        </Button>
      </div>
    )
  }
  if (!basics) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        Memuat…
      </p>
    )
  }
  if (!basics.canManage) {
    return <p className="text-sm text-muted-foreground">Anda tidak punya izin untuk melihat data pegawai.</p>
  }
  return <Directory getToken={getToken} basics={basics} />
}

interface ListState {
  key: string
  items: Employee[]
  next: string | null
  error: string | null
}

function Directory({ getToken, basics }: { getToken: () => string; basics: Basics }) {
  const { reference, canLink } = basics
  const [filter, setFilter] = useState<EmployeeFilter>({ companyId: '', active: 'true', query: '' })
  const [search, setSearch] = useState('')
  const [reload, setReload] = useState(0)
  const [list, setList] = useState<ListState | null>(null)
  // The list a next page is being fetched for.
  const [loadingFor, setLoadingFor] = useState<ListState | null>(null)
  // The open form. seq changes each time one is opened, so a late response
  // cannot take over a form opened after the request was sent.
  const [open, setOpen] = useState<{ seq: number; target: Employee | 'new' } | null>(null)
  const [notice, setNotice] = useState('')
  const seqRef = useRef(0)
  const openerRef = useRef<HTMLElement | null>(null)
  const panelRef = useRef<HTMLDivElement>(null)
  const ids = { company: useId(), active: useId(), search: useId() }
  const key = JSON.stringify([filter, reload])

  useEffect(() => {
    const timer = setTimeout(
      () => setFilter((f) => (f.query === search ? f : { ...f, query: search })),
      SEARCH_DELAY_MS,
    )
    return () => clearTimeout(timer)
  }, [search])

  useEffect(() => {
    const ctrl = new AbortController()
    employeeApi
      .list(getToken(), filter, null, ctrl.signal)
      .then((p) => setList({ key, items: p.items, next: p.next_cursor, error: null }))
      .catch((err: unknown) => {
        if (!isAbort(err)) setList({ key, items: [], next: null, error: employeeErrorMessage(err) })
      })
    return () => ctrl.abort()
  }, [getToken, filter, key])

  const loadMore = async () => {
    if (!list?.next) return
    const from = list
    setLoadingFor(from)
    // Applied only if the list is still the one this page continues.
    const apply = (next: ListState) => setList((cur) => (cur === from ? next : cur))
    try {
      const p = await employeeApi.list(getToken(), filter, list.next)
      apply({ key: from.key, items: [...from.items, ...p.items], next: p.next_cursor, error: null })
    } catch (err) {
      apply({ ...from, error: employeeErrorMessage(err) })
    } finally {
      setLoadingFor((cur) => (cur === from ? null : cur))
    }
  }

  const openForm = (target: Employee | 'new') => {
    openerRef.current = document.activeElement as HTMLElement | null
    seqRef.current += 1
    setNotice('')
    setOpen({ seq: seqRef.current, target })
  }

  const closeForm = () => {
    setOpen(null)
    setNotice('')
    openerRef.current?.focus()
  }

  useEffect(() => {
    if (open?.seq) panelRef.current?.focus()
  }, [open?.seq])

  /** Shows a record in the form that asked for it, and reloads the list. */
  const show = (seq: number, e: Employee, text: string) => {
    setOpen((cur) => (cur?.seq === seq ? { seq, target: e } : cur))
    if (seqRef.current === seq) setNotice(text)
    setReload((n) => n + 1)
  }

  /** Someone else changed the record: replace the stale copy in the form. */
  const refresh = async (seq: number, id: string) => {
    try {
      show(seq, await employeeApi.get(getToken(), id), 'Data sudah diubah orang lain; isian dimuat ulang.')
    } catch (err) {
      if (seqRef.current === seq) setNotice(employeeErrorMessage(err))
    }
  }

  const nameOf = (rows: { id: string; name: string }[], id: string) => rows.find((r) => r.id === id)?.name ?? '—'
  const loading = !list || list.key !== key

  return (
    <div className="grid gap-4 lg:grid-cols-[1fr_22rem]">
      <div className="space-y-3">
        <div className="flex flex-wrap items-end gap-2">
          <div className="space-y-1">
            <label htmlFor={ids.search} className="text-sm font-medium">
              Cari nama atau nomor
            </label>
            <input
              id={ids.search}
              type="search"
              className={inputClass}
              value={search}
              maxLength={100}
              autoComplete="off"
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>
          <div className="space-y-1">
            <label htmlFor={ids.company} className="text-sm font-medium">
              Perusahaan
            </label>
            <select
              id={ids.company}
              className={inputClass}
              value={filter.companyId}
              onChange={(e) => setFilter({ ...filter, companyId: e.target.value })}
            >
              <option value="">Semua</option>
              {reference.companies.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </select>
          </div>
          <div className="space-y-1">
            <label htmlFor={ids.active} className="text-sm font-medium">
              Status
            </label>
            <select
              id={ids.active}
              className={inputClass}
              value={filter.active}
              onChange={(e) => setFilter({ ...filter, active: e.target.value as EmployeeFilter['active'] })}
            >
              <option value="true">Aktif</option>
              <option value="false">Nonaktif</option>
              <option value="">Semua</option>
            </select>
          </div>
          <Button className="ml-auto" onClick={() => openForm('new')}>
            <Plus aria-hidden="true" /> Tambah pegawai
          </Button>
        </div>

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
        <div className="overflow-x-auto rounded-md border bg-background">
          <table className="w-full text-sm" aria-busy={loading}>
            <caption className="sr-only">Daftar pegawai</caption>
            <thead className="border-b text-left text-muted-foreground">
              <tr>
                {['Nomor', 'Nama', 'Jabatan', 'Site', 'Departemen', 'Akun'].map((h) => (
                  <th key={h} scope="col" className="px-3 py-2 font-medium">
                    {h}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {list?.items.map((e) => (
                <tr key={e.id} className="border-b last:border-0">
                  <td className="px-3 py-2">{e.employee_no}</td>
                  <td className="px-3 py-2">
                    <button
                      type="button"
                      className="text-left underline underline-offset-2"
                      onClick={() => openForm(e)}
                    >
                      {e.name}
                    </button>
                    {!e.is_active && (
                      <Badge variant="secondary" className="ml-2">
                        Nonaktif
                      </Badge>
                    )}
                  </td>
                  <td className="px-3 py-2">{e.position || '—'}</td>
                  <td className="px-3 py-2">{nameOf(reference.sites, e.site_id)}</td>
                  <td className="px-3 py-2">{nameOf(reference.departments, e.department_id)}</td>
                  <td className="px-3 py-2">{e.user ? 'Tertaut' : '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <p role="status" className="text-sm text-muted-foreground">
          {loading ? 'Memuat…' : list.items.length === 0 && !list.error ? 'Tidak ada pegawai yang cocok.' : ''}
        </p>
        {!loading && list.next && (
          <Button variant="outline" disabled={loadingFor === list} onClick={() => void loadMore()}>
            {loadingFor === list ? 'Memuat…' : 'Muat lagi'}
          </Button>
        )}
      </div>

      {open && (
        <Card>
          <CardContent>
            <div ref={panelRef} tabIndex={-1} className="space-y-4">
              <p role="status" className="text-sm text-muted-foreground">
                {notice}
              </p>
              <EmployeeForm
                key={open.target === 'new' ? `new:${open.seq}` : `${open.seq}:${open.target.id}:${open.target.version}`}
                getToken={getToken}
                reference={reference}
                employee={open.target === 'new' ? null : open.target}
                defaultCompanyId={filter.companyId}
                onSaved={(e) => show(open.seq, e, 'Tersimpan.')}
                onStale={(id) => void refresh(open.seq, id)}
                onCancel={closeForm}
              />
              {canLink && open.target !== 'new' && (
                <AccountLink
                  key={`${open.seq}:${open.target.id}`}
                  getToken={getToken}
                  employee={open.target}
                  onChanged={(e) => show(open.seq, e, 'Tautan akun diperbarui.')}
                  onStale={(id) => void refresh(open.seq, id)}
                />
              )}
            </div>
          </CardContent>
        </Card>
      )}
    </div>
  )
}
