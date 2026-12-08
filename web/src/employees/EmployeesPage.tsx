import { useCallback, useEffect, useId, useRef, useState } from 'react'
import { Plus, Search } from 'lucide-react'

import { DataTable, type Column } from '@/components/DataTable'
import { StatusPill } from '@/components/StatusPill'
import { Button } from '@/components/ui/button'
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
      <div className="space-y-2 rounded-[14px] border border-danger-outline bg-tone-danger-bg p-4">
        <p role="alert" className="text-[13px] font-medium text-tone-danger-fg">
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
      <p role="status" className="text-[13px] text-ink-secondary">
        Memuat…
      </p>
    )
  }
  if (!basics.canManage) {
    return (
      <div className="rounded-[18px] border border-border bg-surface p-5">
        <p className="text-[13px] text-ink-secondary">Anda tidak punya izin untuk melihat data pegawai.</p>
      </div>
    )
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
  const columns: Column<Employee>[] = [
    {
      id: 'no',
      header: 'NIP',
      cell: (e) => <span className="font-mono text-xs font-semibold text-primary">{e.employee_no}</span>,
    },
    {
      id: 'name',
      header: 'Nama',
      cell: (e) => (
        <button
          type="button"
          className="rounded-sm text-left font-semibold text-ink outline-none transition-colors hover:text-primary hover:underline underline-offset-2 focus-visible:ring-[3px] focus-visible:ring-ring/50"
          onClick={() => openForm(e)}
        >
          {e.name}
        </button>
      ),
    },
    {
      id: 'position',
      header: 'Jabatan / Departemen',
      cell: (e) => (
        <div className="min-w-0">
          <p className="truncate font-medium text-ink">{e.position || '—'}</p>
          <p className="truncate text-xs text-ink-muted">{nameOf(reference.departments, e.department_id)}</p>
        </div>
      ),
    },
    {
      id: 'site',
      header: 'Site',
      cell: (e) => <span className="font-medium text-ink-secondary">{nameOf(reference.sites, e.site_id)}</span>,
    },
    {
      id: 'account',
      header: 'Akun Login',
      cell: (e) =>
        e.user ? (
          <div className="min-w-0">
            <p className="truncate font-mono text-xs font-semibold text-ink">{e.user.email}</p>
            <p className="text-[11px] font-medium text-tone-success-fg">Tertaut</p>
          </div>
        ) : (
          <span className="text-xs font-medium text-ink-muted">Tidak ditautkan</span>
        ),
    },
    {
      id: 'status',
      header: 'Status',
      cell: (e) => (
        <StatusPill tone={e.is_active ? 'success' : 'neutral'}>{e.is_active ? 'Aktif' : 'Nonaktif'}</StatusPill>
      ),
    },
  ]

  return (
    <div className={open ? 'grid gap-4 lg:grid-cols-[minmax(0,1fr)_23rem]' : 'space-y-4'}>
      <div className="space-y-4 rounded-[18px] border border-border bg-surface p-4 sm:p-5">
        <div className="flex flex-wrap items-end gap-3">
          <div className="min-w-[14rem] flex-1 space-y-1.5">
            <label htmlFor={ids.search} className="block text-[13px] font-semibold text-ink">
              Cari nama atau nomor
            </label>
            <div className="relative">
              <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-ink-muted" aria-hidden="true" />
              <input
                id={ids.search}
                type="search"
                placeholder="Cari NIP, nama, jabatan…"
                className={`${inputClass} pl-9`}
                value={search}
                maxLength={100}
                autoComplete="off"
                onChange={(e) => setSearch(e.target.value)}
              />
            </div>
          </div>
          <div className="min-w-[11rem] space-y-1.5">
            <label htmlFor={ids.company} className="block text-[13px] font-semibold text-ink">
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
          <div className="min-w-[9rem] space-y-1.5">
            <label htmlFor={ids.active} className="block text-[13px] font-semibold text-ink">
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
          <div className="space-y-2 rounded-[12px] border border-danger-outline bg-tone-danger-bg p-3">
            <p role="alert" className="text-[13px] font-medium text-tone-danger-fg">
              {list.error}
            </p>
            <Button size="sm" variant="outline" onClick={() => setReload((n) => n + 1)}>
              Coba lagi
            </Button>
          </div>
        )}
        <DataTable
          caption="Daftar pegawai"
          columns={columns}
          rows={list?.items}
          rowKey={(e) => e.id}
          loading={loading}
        />
        <p role="status" className="text-[13px] text-ink-secondary">
          {loading ? 'Memuat…' : list.items.length === 0 && !list.error ? 'Tidak ada pegawai yang cocok.' : ''}
        </p>
        {!loading && list.next && (
          <Button variant="outline" disabled={loadingFor === list} onClick={() => void loadMore()}>
            {loadingFor === list ? 'Memuat…' : 'Muat lagi'}
          </Button>
        )}
      </div>

      {open && (
        <section className="self-start rounded-[18px] border border-border bg-surface p-5">
          <div ref={panelRef} tabIndex={-1} className="space-y-4 outline-none">
            <p
              role="status"
              className={
                notice
                  ? 'rounded-[11px] border border-border bg-canvas px-3 py-2 text-xs font-semibold text-ink-secondary'
                  : 'sr-only'
              }
            >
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
        </section>
      )}
    </div>
  )
}
