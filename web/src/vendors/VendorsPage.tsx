import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { Plus } from 'lucide-react'

import { DataTable, type Column } from '@/components/DataTable'
import { FilterBar, type FilterChip } from '@/components/FilterBar'
import { FormModal } from '@/components/FormModal'
import { PageHeader } from '@/components/PageHeader'
import { StatusPill } from '@/components/StatusPill'
import { Button } from '@/components/ui/button'
import { employeeApi } from '@/employees/api'
import { ApiError } from '@/org/api'
import { inputClass } from '@/org/form'

import { roleLabels, vendorApi, vendorErrorMessage, type Vendor, type VendorFilter, type VendorInput } from './api'
import { VendorForm } from './VendorForm'

const SEARCH_DELAY_MS = 300

const isAbort = (err: unknown) => err instanceof DOMException && err.name === 'AbortError'

interface ListState {
  key: string
  items: Vendor[]
  next: string | null
  error: string | null
}

/** Master data → Vendor: the list, and the form for whoever may change it. */
export function VendorsPage({ token }: { token: string }) {
  // Calls read the latest access token through getToken, which never changes
  // identity, so a token renewal does not refetch or reset the open form.
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [canManage, setCanManage] = useState(false)
  const [permError, setPermError] = useState<string | null>(null)
  const [filter, setFilter] = useState<VendorFilter>({ role: '', active: 'true', query: '' })
  const [search, setSearch] = useState('')
  const [reload, setReload] = useState(0)
  const [list, setList] = useState<ListState | null>(null)
  // The list a next page is being fetched for.
  const [loadingFor, setLoadingFor] = useState<ListState | null>(null)
  // The open form. seq changes each time one is opened or saved, so a late
  // response cannot take over a form opened after the request was sent.
  const [open, setOpen] = useState<{ seq: number; target: Vendor | 'new' } | null>(null)
  const [notice, setNotice] = useState('')
  const seqRef = useRef(0)
  const addRef = useRef<HTMLButtonElement>(null)
  const ids = { role: useId(), active: useId() }
  const key = JSON.stringify([filter, reload])

  // Only decides what to show; the server checks every write.
  useEffect(() => {
    const ctrl = new AbortController()
    employeeApi
      .myPermissions(getToken(), ctrl.signal)
      .then((p) => {
        setCanManage(p.includes('masterdata.manage'))
        setPermError(null)
      })
      .catch((err: unknown) => {
        if (!isAbort(err)) setPermError(vendorErrorMessage(err))
      })
    return () => ctrl.abort()
  }, [getToken, reload])

  useEffect(() => {
    const timer = setTimeout(() => setFilter((f) => (f.query === search ? f : { ...f, query: search })), SEARCH_DELAY_MS)
    return () => clearTimeout(timer)
  }, [search])

  useEffect(() => {
    const ctrl = new AbortController()
    vendorApi
      .list(getToken(), filter, null, ctrl.signal)
      .then((p) => setList({ key, items: p.items, next: p.next_cursor, error: null }))
      .catch((err: unknown) => {
        if (!isAbort(err)) setList({ key, items: [], next: null, error: vendorErrorMessage(err) })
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
      const p = await vendorApi.list(getToken(), filter, list.next)
      apply({ key: from.key, items: [...from.items, ...p.items], next: p.next_cursor, error: null })
    } catch (err) {
      apply({ ...from, error: vendorErrorMessage(err) })
    } finally {
      setLoadingFor((cur) => (cur === from ? null : cur))
    }
  }

  const show = (target: Vendor | 'new' | null) => {
    seqRef.current += 1
    setNotice('')
    setOpen(target === null ? null : { seq: seqRef.current, target })
  }

  const openForm = (target: Vendor | 'new') => show(target)
  const close = () => show(null)

  /** After a write: update the form that asked for it, and reload the list. */
  const finish = (seq: number, saved: Vendor | null, text: string) => {
    if (seqRef.current === seq) {
      show(saved)
    }
    setNotice(text)
    setReload((n) => n + 1)
  }

  // The form shows its own errors. A stale record is refetched, and a failure
  // of a form that is no longer open is reported on the page.
  const attemptWrite = async (seq: number, name: string, target: Vendor | null, write: () => Promise<void>) => {
    try {
      await write()
    } catch (err) {
      if (err instanceof ApiError && (err.code === 'version_conflict' || err.code === 'not_found')) {
        setReload((n) => n + 1)
        if (target && err.code === 'version_conflict') {
          const fresh = await vendorApi.get(getToken(), target.id).catch(() => null)
          if (fresh && seqRef.current === seq) {
            show(fresh)
            setNotice('Data sudah diubah orang lain; isian dimuat ulang.')
            return
          }
        }
      }
      if (seqRef.current !== seq) setNotice(`Vendor "${name}" gagal disimpan. ${vendorErrorMessage(err)}`)
      throw err
    }
  }

  const submit = (seq: number, target: Vendor | null, input: VendorInput) =>
    attemptWrite(seq, input.name, target, async () => {
      const saved = target ? await vendorApi.update(getToken(), target, input) : await vendorApi.create(getToken(), input)
      finish(seq, saved, `Vendor "${saved.name}" disimpan.`)
    })

  const remove = (seq: number, target: Vendor) =>
    attemptWrite(seq, target.name, target, async () => {
      await vendorApi.delete(getToken(), target)
      finish(seq, null, `Vendor "${target.name}" dihapus.`)
    })

  const chips = useMemo<FilterChip[]>(() => {
    const out: FilterChip[] = []
    if (filter.role) {
      out.push({
        key: 'role',
        label: `Peran: ${roleLabels[filter.role]}`,
        onRemove: () => setFilter((f) => ({ ...f, role: '' })),
      })
    }
    if (filter.active !== 'true') {
      out.push({
        key: 'active',
        label: `Status: ${filter.active === 'false' ? 'Nonaktif' : 'Semua'}`,
        onRemove: () => setFilter((f) => ({ ...f, active: 'true' })),
      })
    }
    return out
  }, [filter.role, filter.active])

  const resetFilters = () => setFilter((f) => ({ ...f, role: '', active: 'true' }))

  const loading = !list || list.key !== key
  const showTaxId = list?.items.some((v) => v.tax_id) ?? false
  const showContact = list?.items.some((v) => v.contact) ?? false
  const columns: Column<Vendor>[] = [
    {
      id: 'name',
      header: 'Nama',
      cell: (v) =>
        canManage ? (
          <button
            type="button"
            className="rounded-sm text-left font-semibold text-ink outline-none transition-colors hover:text-primary hover:underline underline-offset-2 focus-visible:ring-[3px] focus-visible:ring-ring/50"
            onClick={() => openForm(v)}
          >
            {v.name}
          </button>
        ) : (
          <span className="font-semibold text-ink">{v.name}</span>
        ),
    },
    ...(showTaxId
      ? [
          {
            id: 'tax_id',
            header: 'NPWP',
            cell: (v: Vendor) =>
              v.tax_id ? (
                <span className="font-mono text-xs font-semibold text-primary">{v.tax_id}</span>
              ) : (
                <span className="text-xs text-ink-muted">—</span>
              ),
          },
        ]
      : []),
    {
      id: 'roles',
      header: 'Peran',
      cell: (v) => (
        <div className="flex flex-wrap gap-1.5">
          {v.roles.map((r) => (
            <StatusPill key={r} tone={r === 'SUPPLIER' ? 'info' : 'neutral'}>
              {r === 'SUPPLIER' ? 'SUPPLIER' : 'JASA'}
            </StatusPill>
          ))}
        </div>
      ),
    },
    ...(showContact
      ? [
          {
            id: 'contact',
            header: 'Kontak',
            cell: (v: Vendor) => (
              <span className="font-medium text-ink-secondary">
                {[v.contact?.name, v.contact?.phone, v.contact?.email].filter(Boolean).join(' · ') || '—'}
              </span>
            ),
          },
        ]
      : []),
    {
      id: 'status',
      header: 'Status',
      cell: (v) => (
        <StatusPill tone={v.is_active ? 'success' : 'neutral'}>{v.is_active ? 'Aktif' : 'Nonaktif'}</StatusPill>
      ),
    },
  ]

  const modalTitle = open ? (open.target === 'new' ? 'Vendor baru' : 'Ubah vendor') : ''

  return (
    <div className="space-y-4">
      <PageHeader
        kicker="Master data"
        title="Vendor"
        actions={
          canManage ? (
            <Button ref={addRef} onClick={() => openForm('new')}>
              <Plus aria-hidden="true" /> Tambah vendor
            </Button>
          ) : undefined
        }
      />

      <div className="space-y-4 rounded-[18px] border border-border bg-surface p-4 sm:p-5">
        <FilterBar
          searchValue={search}
          onSearchChange={setSearch}
          searchPlaceholder="Cari nama vendor, NPWP…"
          searchAriaLabel="Cari nama"
          chips={chips}
          onReset={resetFilters}
          drawerTitle="Filter vendor"
        >
          <div className="space-y-4">
            <div className="space-y-1.5">
              <label htmlFor={ids.role} className="block text-[13px] font-semibold text-ink">
                Peran
              </label>
              <select
                id={ids.role}
                className={inputClass}
                value={filter.role}
                onChange={(e) => setFilter({ ...filter, role: e.target.value as VendorFilter['role'] })}
              >
                <option value="">Semua</option>
                {Object.entries(roleLabels).map(([value, label]) => (
                  <option key={value} value={value}>
                    {label}
                  </option>
                ))}
              </select>
            </div>
            <div className="space-y-1.5">
              <label htmlFor={ids.active} className="block text-[13px] font-semibold text-ink">
                Status
              </label>
              <select
                id={ids.active}
                className={inputClass}
                value={filter.active}
                onChange={(e) => setFilter({ ...filter, active: e.target.value as VendorFilter['active'] })}
              >
                <option value="true">Aktif</option>
                <option value="false">Nonaktif</option>
                <option value="">Semua</option>
              </select>
            </div>
          </div>
        </FilterBar>

        <p
          role="status"
          className={
            notice
              ? 'rounded-[11px] border border-border bg-canvas px-3 py-2 text-[13px] font-medium text-ink-secondary'
              : 'sr-only'
          }
        >
          {notice}
        </p>
        {permError && (
          <div className="space-y-2 rounded-[12px] border border-danger-outline bg-tone-danger-bg p-3">
            <p role="alert" className="text-[13px] font-medium text-tone-danger-fg">
              Gagal memeriksa izin. {permError}
            </p>
            <Button size="sm" variant="outline" onClick={() => setReload((n) => n + 1)}>
              Periksa izin lagi
            </Button>
          </div>
        )}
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
          caption="Daftar vendor"
          columns={columns}
          rows={list?.items}
          rowKey={(v) => v.id}
          loading={loading}
          renderCard={(v) => (
            <div className="rounded-[16px] border border-border bg-surface p-3.5 space-y-2">
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  {canManage ? (
                    <button
                      type="button"
                      className="text-left text-sm font-bold text-ink hover:text-primary"
                      onClick={() => openForm(v)}
                    >
                      {v.name}
                    </button>
                  ) : (
                    <p className="text-sm font-bold text-ink">{v.name}</p>
                  )}
                  {v.tax_id && <p className="font-mono text-xs text-primary">{v.tax_id}</p>}
                </div>
                <StatusPill tone={v.is_active ? 'success' : 'neutral'}>{v.is_active ? 'Aktif' : 'Nonaktif'}</StatusPill>
              </div>
              <div className="flex flex-wrap gap-1.5">
                {v.roles.map((r) => (
                  <StatusPill key={r} tone={r === 'SUPPLIER' ? 'info' : 'neutral'}>
                    {r === 'SUPPLIER' ? 'SUPPLIER' : 'JASA'}
                  </StatusPill>
                ))}
              </div>
              {v.contact && (
                <p className="text-xs text-ink-secondary">
                  {[v.contact.name, v.contact.phone, v.contact.email].filter(Boolean).join(' · ')}
                </p>
              )}
            </div>
          )}
        />
        <p role="status" className="text-[13px] text-ink-secondary">
          {loading ? 'Memuat…' : list.items.length === 0 && !list.error ? 'Tidak ada vendor yang cocok.' : ''}
        </p>
        {!loading && list.next && (
          <Button variant="outline" disabled={loadingFor === list} onClick={() => void loadMore()}>
            {loadingFor === list ? 'Memuat…' : 'Muat lagi'}
          </Button>
        )}
      </div>

      <FormModal open={open !== null} title={modalTitle} size="lg" onClose={close}>
        {open && (
          <VendorForm
            key={open.seq}
            initial={open.target === 'new' ? null : open.target}
            onSubmit={(input) => submit(open.seq, open.target === 'new' ? null : open.target, input)}
            onDelete={open.target === 'new' ? undefined : () => remove(open.seq, open.target as Vendor)}
            onCancel={close}
            hideTitle
          />
        )}
      </FormModal>
    </div>
  )
}
