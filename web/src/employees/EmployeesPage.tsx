import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { Link2, Pencil, Plus, Search, X } from 'lucide-react'

import { ActiveFilterChip, DataTable, FacetedFilter, type Column } from '@/components/DataTable'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { RowActionsMenu, type RowActionItem } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { formatStatusLabel, statusBadgeVariant } from '@/components/ui/status'
import { useT } from '@/i18n'
import { orgApi } from '@/org/api'

import { AccountLink } from './AccountLink'
import { employeeApi, employeeErrorMessage, type Employee, type EmployeeFilter } from './api'
import { EmployeeForm, type Reference } from './EmployeeForm'

interface Basics {
  canLink: boolean
  canManage: boolean
  reference: Reference
}

const NONE = '__none__'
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
  const { locale, t, l } = useT()
  // Calls read the latest access token through getToken, which never changes
  // identity, so a token renewal does not refetch or reset open forms.
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [basics, setBasics] = useState<Basics | null>(null)
  const [error, setError] = useState<unknown>(null)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const ctrl = new AbortController()
    loadBasics(getToken(), ctrl.signal)
      .then(setBasics)
      .catch((err: unknown) => {
        if (!isAbort(err)) setError(err)
      })
    return () => ctrl.abort()
  }, [getToken, attempt])

  if (error !== null) {
    return (
      <Card>
        <CardContent className="space-y-3">
          <p role="alert" className="text-sm text-destructive">
            {employeeErrorMessage(error, locale)}
          </p>
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              setError(null)
              setAttempt((n) => n + 1)
            }}
          >
            {t('common.retry')}
          </Button>
        </CardContent>
      </Card>
    )
  }
  if (!basics) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('common.loading')}
      </p>
    )
  }
  if (!basics.canManage) {
    return (
      <Card>
        <CardContent>
          <p className="text-sm text-muted-foreground">{l('Anda tidak punya izin untuk melihat data pegawai.', 'You do not have permission to view employee records.')}</p>
        </CardContent>
      </Card>
    )
  }
  return <Directory getToken={getToken} basics={basics} />
}

interface ListState {
  key: string
  items: Employee[]
  next: string | null
  error: unknown
}

type EmployeeModal =
  | { seq: number; kind: 'form'; target: Employee | 'new' }
  | { seq: number; kind: 'link'; target: Employee }

function Directory({ getToken, basics }: { getToken: () => string; basics: Basics }) {
  const { locale, t, l } = useT()
  const { reference, canLink } = basics

  const statusOptions = useMemo(
    () => [
      { value: 'true', label: formatStatusLabel('AKTIF', locale) },
      { value: 'false', label: formatStatusLabel('NONAKTIF', locale) },
    ],
    [locale],
  )
  const accountOptions = useMemo(
    () => [
      { value: 'linked', label: t('master.account.linked') },
      { value: 'unlinked', label: t('master.account.unlinked') },
    ],
    [t],
  )
  const handoverOptions = useMemo(
    () => [{ value: 'needs_handover', label: l('Nonaktif berakun', 'Inactive with account') }],
    [l],
  )
  const [filter, setFilter] = useState<EmployeeFilter>({ companyId: '', active: 'true', query: '' })
  const [statusFacet, setStatusFacet] = useState<string[]>(['true'])
  const [accountFacet, setAccountFacet] = useState<string[]>([])
  const [handoverFacet, setHandoverFacet] = useState<string[]>([])
  const [search, setSearch] = useState('')
  const [reload, setReload] = useState(0)
  const [list, setList] = useState<ListState | null>(null)
  // The list a next page is being fetched for.
  const [loadingFor, setLoadingFor] = useState<ListState | null>(null)
  // The open modal. seq changes each time one is opened, so a late response
  // cannot take over a modal opened after the request was sent.
  const [open, setOpen] = useState<EmployeeModal | null>(null)
  const [modalNotice, setModalNotice] = useState('')
  const [pageNotice, setPageNotice] = useState('')
  const seqRef = useRef(0)
  const ids = { company: useId(), search: useId() }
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
        if (!isAbort(err)) setList({ key, items: [], next: null, error: err })
      })
    return () => ctrl.abort()
  }, [getToken, filter, key])

  const handleStatusChange = (next: string[]) => {
    setStatusFacet(next)
    const active: EmployeeFilter['active'] = next.length === 1 ? (next[0] as 'true' | 'false') : ''
    setFilter((f) => (f.active === active ? f : { ...f, active }))
  }

  const handleHandoverChange = (next: string[]) => {
    setHandoverFacet(next)
    if (next.includes('needs_handover') && filter.active === 'true') {
      setStatusFacet([])
      setFilter((f) => ({ ...f, active: '' }))
    }
  }

  const resetAllFilters = () => {
    setSearch('')
    setStatusFacet(['true'])
    setAccountFacet([])
    setHandoverFacet([])
    setFilter({ companyId: '', active: 'true', query: '' })
  }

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
      apply({ ...from, error: err })
    } finally {
      setLoadingFor((cur) => (cur === from ? null : cur))
    }
  }

  const openForm = (target: Employee | 'new') => {
    seqRef.current += 1
    setModalNotice('')
    setPageNotice('')
    setOpen({ seq: seqRef.current, kind: 'form', target })
  }

  const openLink = (target: Employee) => {
    seqRef.current += 1
    setModalNotice('')
    setPageNotice('')
    setOpen({ seq: seqRef.current, kind: 'link', target })
  }

  const closeModal = () => {
    seqRef.current += 1
    setOpen(null)
    setModalNotice('')
  }

  /** Closes the employee form after a save (if still active) and reloads the list. */
  const finishFormSave = (seq: number, text: string) => {
    if (seqRef.current === seq) {
      setOpen(null)
      setModalNotice('')
      setPageNotice(text)
    }
    setReload((n) => n + 1)
  }

  /** Shows an updated record in the modal that asked for it, and reloads the list. */
  const updateModalTarget = (seq: number, e: Employee, text: string) => {
    setOpen((cur) => (cur?.seq === seq ? { ...cur, target: e } : cur))
    if (seqRef.current === seq) setModalNotice(text)
    setReload((n) => n + 1)
  }

  /** Someone else changed the record: replace the stale copy in the modal. */
  const refresh = async (seq: number, id: string) => {
    try {
      updateModalTarget(seq, await employeeApi.get(getToken(), id), t('master.staleReloaded'))
    } catch (err) {
      if (seqRef.current === seq) setModalNotice(employeeErrorMessage(err, locale))
    }
  }

  const nameOf = (rows: { id: string; name: string }[], id: string) => rows.find((r) => r.id === id)?.name ?? '—'
  const loading = !list || list.key !== key

  const hasLocalFacet = accountFacet.length === 1 || handoverFacet.includes('needs_handover')

  const visibleRows = useMemo(() => {
    if (!list) return undefined
    return list.items.filter((e) => {
      if (accountFacet.length === 1) {
        const linked = Boolean(e.user)
        if (accountFacet[0] === 'linked' && !linked) return false
        if (accountFacet[0] === 'unlinked' && linked) return false
      }
      if (handoverFacet.includes('needs_handover') && !(!e.is_active && Boolean(e.user))) {
        return false
      }
      return true
    })
  }, [list, accountFacet, handoverFacet])

  const shouldAutoLoadNext =
    !loading && hasLocalFacet && Boolean(list?.next) && !list?.error && (visibleRows?.length ?? 0) === 0

  useEffect(() => {
    if (!shouldAutoLoadNext || !list?.next) return
    const from = list
    const ctrl = new AbortController()
    employeeApi
      .list(getToken(), filter, from.next, ctrl.signal)
      .then((p) => {
        setList((cur) =>
          cur === from ? { key: from.key, items: [...from.items, ...p.items], next: p.next_cursor, error: null } : cur,
        )
      })
      .catch((err: unknown) => {
        if (!isAbort(err)) {
          setList((cur) => (cur === from ? { ...from, error: err } : cur))
        }
      })
    return () => ctrl.abort()
  }, [shouldAutoLoadNext, list, filter, getToken])

  const columns: Column<Employee>[] = [
    {
      id: 'no',
      header: l('Nomor', 'Number'),
      cell: (e) => <span className="font-mono text-xs text-muted-foreground">{e.employee_no}</span>,
    },
    {
      id: 'name',
      header: t('master.name'),
      cell: (e) => (
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            className="cursor-pointer text-left font-medium text-foreground underline-offset-2 hover:text-primary hover:underline"
            onClick={() => openForm(e)}
          >
            {e.name}
          </button>
          {!e.is_active && (
            <Badge variant={statusBadgeVariant('NONAKTIF')}>{formatStatusLabel('NONAKTIF', locale)}</Badge>
          )}
          {!e.is_active && e.user && <Badge variant="warning">{l('Perlu serah terima', 'Needs handover')}</Badge>}
        </div>
      ),
    },
    { id: 'position', header: l('Jabatan', 'Position'), cell: (e) => e.position || '—' },
    { id: 'site', header: t('master.site'), cell: (e) => nameOf(reference.sites, e.site_id) },
    { id: 'department', header: t('master.department'), cell: (e) => nameOf(reference.departments, e.department_id) },
    {
      id: 'account',
      header: l('Akun', 'Account'),
      cell: (e) =>
        e.user ? (
          <Badge variant="info" dot>
            {t('master.account.linked')}
          </Badge>
        ) : (
          <Badge variant="neutral">{t('master.account.unlinked')}</Badge>
        ),
    },
    {
      id: 'actions',
      header: '',
      align: 'right',
      cell: (e) => {
        const items: RowActionItem[] = [
          {
            id: 'edit',
            label: l('Ubah pegawai', 'Edit employee'),
            icon: <Pencil className="size-3.5" aria-hidden="true" />,
            onSelect: () => openForm(e),
          },
        ]
        if (canLink) {
          items.push({
            id: 'link',
            label: e.user ? l('Kelola tautan akun', 'Manage account link') : l('Tautkan akun', 'Link account'),
            icon: <Link2 className="size-3.5" aria-hidden="true" />,
            onSelect: () => openLink(e),
          })
        }
        return <RowActionsMenu ariaLabel={t('master.rowActions', { name: e.name })} items={items} />
      },
    },
  ]

  const hasCustomFilters =
    Boolean(filter.companyId) ||
    !(statusFacet.length === 1 && statusFacet[0] === 'true') ||
    accountFacet.length > 0 ||
    handoverFacet.length > 0

  const toolbar = (
    <>
      <div className="flex flex-wrap items-end gap-2">
        <div className="space-y-1">
          <Label htmlFor={ids.search} className="text-xs text-muted-foreground">
            {l('Cari nama atau nomor', 'Search name or number')}
          </Label>
          <div className="relative w-56">
            <Search
              className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              id={ids.search}
              type="search"
              placeholder={l('Nama atau NIP…', 'Name or employee ID…')}
              className="h-9 bg-card pl-8 text-[13px]"
              value={search}
              maxLength={100}
              autoComplete="off"
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>
        </div>
        <div className="space-y-1">
          <Label htmlFor={ids.company} className="text-xs text-muted-foreground">
            {t('master.company')}
          </Label>
          <Select
            value={filter.companyId || NONE}
            onValueChange={(v) => setFilter({ ...filter, companyId: v === NONE ? '' : v })}
          >
            <SelectTrigger id={ids.company} className="h-9 w-44 bg-card text-[13px]">
              <SelectValue placeholder={t('common.all')} />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={NONE}>{t('common.all')}</SelectItem>
              {reference.companies.map((c) => (
                <SelectItem key={c.id} value={c.id}>
                  {c.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <FacetedFilter
          title={t('master.status')}
          options={statusOptions}
          selected={statusFacet}
          onChange={handleStatusChange}
        />
        <FacetedFilter
          title={l('Tautan akun', 'Account link')}
          options={accountOptions}
          selected={accountFacet}
          onChange={setAccountFacet}
        />
        <FacetedFilter
          title={l('Serah terima', 'Handover')}
          options={handoverOptions}
          selected={handoverFacet}
          onChange={handleHandoverChange}
        />
      </div>
      <Button size="sm" className="h-9" onClick={() => openForm('new')}>
        <Plus aria-hidden="true" /> {l('Tambah pegawai', 'Add employee')}
      </Button>
    </>
  )

  const activeFilters = hasCustomFilters ? (
    <div className="flex flex-wrap items-center gap-1.5">
      {filter.companyId && (
        <ActiveFilterChip
          label={t('master.company')}
          value={nameOf(reference.companies, filter.companyId)}
          onRemove={() => setFilter({ ...filter, companyId: '' })}
        />
      )}
      {statusFacet.map((s) => (
        <ActiveFilterChip
          key={`status-${s}`}
          label={t('master.status')}
          value={s === 'true' ? formatStatusLabel('AKTIF', locale) : formatStatusLabel('NONAKTIF', locale)}
          onRemove={() => handleStatusChange(statusFacet.filter((v) => v !== s))}
        />
      ))}
      {accountFacet.map((a) => (
        <ActiveFilterChip
          key={`account-${a}`}
          label={l('Akun', 'Account')}
          value={a === 'linked' ? t('master.account.linked') : t('master.account.unlinked')}
          onRemove={() => setAccountFacet(accountFacet.filter((v) => v !== a))}
        />
      ))}
      {handoverFacet.includes('needs_handover') && (
        <ActiveFilterChip
          label={l('Serah terima', 'Handover')}
          value={l('Nonaktif berakun', 'Inactive with account')}
          onRemove={() => setHandoverFacet([])}
        />
      )}
      <Button type="button" variant="ghost" size="xs" onClick={resetAllFilters}>
        <X className="size-3" aria-hidden="true" /> {t('common.reset')}
      </Button>
    </div>
  ) : undefined

  return (
    <div className="min-w-0 space-y-3">
      {pageNotice && (
        <p
          role="status"
          className="rounded-md border border-[var(--accent-border)] bg-accent px-3 py-2 text-xs font-medium text-[#153E70]"
        >
          {pageNotice}
        </p>
      )}
      {list?.error != null && (
        <div className="space-y-2 rounded-lg border border-destructive/30 bg-destructive/5 p-3">
          <p role="alert" className="text-sm text-destructive">
            {employeeErrorMessage(list.error, locale)}
          </p>
          <Button size="sm" variant="outline" onClick={() => setReload((n) => n + 1)}>
            {t('common.retry')}
          </Button>
        </div>
      )}
      <DataTable
        caption={l('Daftar pegawai', 'Employee list')}
        columns={columns}
        rows={visibleRows}
        rowKey={(e) => e.id}
        loading={loading || shouldAutoLoadNext}
        toolbar={toolbar}
        activeFilters={activeFilters}
      />
      <p role="status" className="text-sm text-muted-foreground">
        {loading || shouldAutoLoadNext
          ? t('common.loading')
          : (visibleRows?.length ?? 0) === 0 && !list.error
            ? l('Tidak ada pegawai yang cocok.', 'No matching employees.')
            : ''}
      </p>
      {!loading && list.next && (
        <Button
          variant="outline"
          size="sm"
          disabled={loadingFor === list || shouldAutoLoadNext}
          onClick={() => void loadMore()}
        >
          {loadingFor === list || shouldAutoLoadNext ? t('common.loading') : t('master.loadMore')}
        </Button>
      )}

      <Dialog open={open?.kind === 'form'} onOpenChange={(isOpen) => { if (!isOpen) closeModal() }}>
        <DialogContent className="sm:max-w-2xl max-h-[90dvh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>
              {open?.kind === 'form' && open.target !== 'new' ? l('Ubah pegawai', 'Edit employee') : l('Tambah pegawai', 'Add employee')}
            </DialogTitle>
            <DialogDescription>
              {open?.kind === 'form' && open.target !== 'new'
                ? l(`Perbarui data pegawai ${open.target.name}.`, `Update employee details for ${open.target.name}.`)
                : l('Lengkapi informasi untuk menambahkan pegawai baru.', 'Fill in the details to add a new employee.')}
            </DialogDescription>
          </DialogHeader>
          {open?.kind === 'form' && (
            <div className="space-y-4">
              {modalNotice && (
                <p
                  role="status"
                  className="rounded-md border border-[var(--accent-border)] bg-accent px-3 py-2 text-xs font-medium text-[#153E70]"
                >
                  {modalNotice}
                </p>
              )}
              <EmployeeForm
                key={open.target === 'new' ? `new:${open.seq}` : `${open.seq}:${open.target.id}:${open.target.version}`}
                getToken={getToken}
                reference={reference}
                employee={open.target === 'new' ? null : open.target}
                defaultCompanyId={filter.companyId}
                hideTitle
                onSaved={() => finishFormSave(open.seq, l('Tersimpan.', 'Saved.'))}
                onStale={(id) => void refresh(open.seq, id)}
                onCancel={closeModal}
              />
            </div>
          )}
        </DialogContent>
      </Dialog>

      {canLink && (
        <Dialog open={open?.kind === 'link'} onOpenChange={(isOpen) => { if (!isOpen) closeModal() }}>
          <DialogContent className="sm:max-w-2xl max-h-[90dvh] overflow-y-auto">
            <DialogHeader>
              <DialogTitle>{l('Akun pengguna', 'User account')}</DialogTitle>
              <DialogDescription>
                {open?.kind === 'link'
                  ? l(`Hubungkan atau lepas tautan akun login untuk ${open.target.name}.`, `Link or unlink the login account for ${open.target.name}.`)
                  : l('Kelola tautan akun login pegawai.', 'Manage employee login account link.')}
              </DialogDescription>
            </DialogHeader>
            {open?.kind === 'link' && (
              <div className="space-y-4">
                {modalNotice && (
                  <p
                    role="status"
                    className="rounded-md border border-[var(--accent-border)] bg-accent px-3 py-2 text-xs font-medium text-[#153E70]"
                  >
                    {modalNotice}
                  </p>
                )}
                <AccountLink
                  key={`${open.seq}:${open.target.id}`}
                  getToken={getToken}
                  employee={open.target}
                  hideTitle
                  onChanged={(e) => updateModalTarget(open.seq, e, l('Tautan akun diperbarui.', 'Account link updated.'))}
                  onStale={(id) => void refresh(open.seq, id)}
                  onClose={closeModal}
                />
              </div>
            )}
          </DialogContent>
        </Dialog>
      )}
    </div>
  )
}
