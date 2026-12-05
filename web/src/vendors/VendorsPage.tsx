import { useCallback, useEffect, useId, useRef, useState } from 'react'
import { Plus } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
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
  const openerRef = useRef<HTMLElement | null>(null)
  const panelRef = useRef<HTMLDivElement>(null)
  const ids = { role: useId(), active: useId(), search: useId() }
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

  /** Opens a form from a click, remembering where to put the focus back. */
  const openForm = (target: Vendor | 'new') => {
    openerRef.current = document.activeElement as HTMLElement | null
    show(target)
  }

  const close = () => {
    show(null)
    // The row may be gone after a reload.
    const opener = openerRef.current
    const target = opener?.isConnected ? opener : addRef.current
    target?.focus()
  }

  useEffect(() => {
    if (open?.seq) panelRef.current?.focus()
  }, [open?.seq])

  /** After a write: update the form that asked for it, and reload the list. */
  const finish = (seq: number, saved: Vendor | null, text: string) => {
    if (seqRef.current === seq) {
      show(saved)
      if (!saved) addRef.current?.focus()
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

  const loading = !list || list.key !== key
  const showContact = list?.items.some((v) => v.contact) ?? false
  const headers = ['Nama', 'Peran', ...(showContact ? ['Kontak'] : [])]

  return (
    <div className={open ? 'grid gap-4 lg:grid-cols-[1fr_22rem]' : 'grid gap-4'}>
      <div className="space-y-3">
        <div className="flex flex-wrap items-end gap-2">
          <div className="space-y-1">
            <label htmlFor={ids.search} className="text-sm font-medium">
              Cari nama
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
            <label htmlFor={ids.role} className="text-sm font-medium">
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
          <div className="space-y-1">
            <label htmlFor={ids.active} className="text-sm font-medium">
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
          {canManage && (
            <Button ref={addRef} className="ml-auto" onClick={() => openForm('new')}>
              <Plus aria-hidden="true" /> Tambah vendor
            </Button>
          )}
        </div>

        <p role="status" className="text-sm text-muted-foreground">
          {notice}
        </p>
        {permError && (
          <div className="space-y-2">
            <p role="alert" className="text-sm text-destructive">
              Gagal memeriksa izin. {permError}
            </p>
            <Button size="sm" variant="outline" onClick={() => setReload((n) => n + 1)}>
              Periksa izin lagi
            </Button>
          </div>
        )}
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
            <caption className="sr-only">Daftar vendor</caption>
            <thead className="border-b text-left text-muted-foreground">
              <tr>
                {headers.map((h) => (
                  <th key={h} scope="col" className="px-3 py-2 font-medium">
                    {h}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {list?.items.map((v) => (
                <tr key={v.id} className="border-b last:border-0">
                  <td className="px-3 py-2">
                    {canManage ? (
                      <button type="button" className="text-left underline underline-offset-2" onClick={() => openForm(v)}>
                        {v.name}
                      </button>
                    ) : (
                      v.name
                    )}
                    {!v.is_active && (
                      <Badge variant="secondary" className="ml-2">
                        Nonaktif
                      </Badge>
                    )}
                  </td>
                  <td className="px-3 py-2">{v.roles.map((r) => roleLabels[r]).join(', ')}</td>
                  {showContact && (
                    <td className="px-3 py-2">
                      {[v.contact?.name, v.contact?.phone, v.contact?.email].filter(Boolean).join(' · ') || '—'}
                    </td>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <p role="status" className="text-sm text-muted-foreground">
          {loading ? 'Memuat…' : list.items.length === 0 && !list.error ? 'Tidak ada vendor yang cocok.' : ''}
        </p>
        {!loading && list.next && (
          <Button variant="outline" disabled={loadingFor === list} onClick={() => void loadMore()}>
            {loadingFor === list ? 'Memuat…' : 'Muat lagi'}
          </Button>
        )}
      </div>

      {open && (
        <Card className="self-start">
          <CardContent>
            <div ref={panelRef} tabIndex={-1}>
              <VendorForm
                key={open.seq}
                initial={open.target === 'new' ? null : open.target}
                onSubmit={(input) => submit(open.seq, open.target === 'new' ? null : open.target, input)}
                onDelete={open.target === 'new' ? undefined : () => remove(open.seq, open.target as Vendor)}
                onCancel={close}
              />
            </div>
          </CardContent>
        </Card>
      )}
    </div>
  )
}
