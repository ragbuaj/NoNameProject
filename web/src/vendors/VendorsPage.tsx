import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { Pencil, Plus, Search, Trash2, X } from 'lucide-react'

import { ActiveFilterChip, DataTable, FacetedFilter, type Column } from '@/components/DataTable'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { RowActionsMenu } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { formatStatusLabel, statusBadgeVariant } from '@/components/ui/status'
import { useToast } from '@/components/ui/toast'
import { employeeApi } from '@/employees/api'
import { useT } from '@/i18n'
import { ApiError } from '@/org/api'

import { vendorApi, vendorErrorMessage, type Vendor, type VendorFilter, type VendorInput, type VendorRole } from './api'
import { VendorForm } from './VendorForm'

const SEARCH_DELAY_MS = 300

const isAbort = (err: unknown) => err instanceof DOMException && err.name === 'AbortError'

interface ListState {
  key: string
  items: Vendor[]
  next: string | null
  error: unknown
}

type RoleFacetValue = VendorRole | 'BOTH'

/** Master data → Vendor: the list, and the form for whoever may change it. */
export function VendorsPage({ token }: { token: string }) {
  const { locale, t, l } = useT()
  // Calls read the latest access token through getToken, which never changes
  // identity, so a token renewal does not refetch or reset the open form.
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const roleFacetLabel: Record<RoleFacetValue, string> = useMemo(
    () => ({
      SUPPLIER: t('master.vendor.role.SUPPLIER'),
      SERVICE: t('master.vendor.role.SERVICE'),
      BOTH: t('master.vendor.role.BOTH'),
    }),
    [t],
  )

  const roleFacetOptions = useMemo(
    () => [
      { value: 'SUPPLIER', label: roleFacetLabel.SUPPLIER },
      { value: 'SERVICE', label: roleFacetLabel.SERVICE },
      { value: 'BOTH', label: roleFacetLabel.BOTH },
    ],
    [roleFacetLabel],
  )

  const statusOptions = useMemo(
    () => [
      { value: 'true', label: formatStatusLabel('AKTIF', locale) },
      { value: 'false', label: formatStatusLabel('NONAKTIF', locale) },
    ],
    [locale],
  )

  const { toast } = useToast()
  const [canManage, setCanManage] = useState(false)
  const [permError, setPermError] = useState<unknown>(null)
  const [filter, setFilter] = useState<VendorFilter>({ role: '', active: 'true', query: '' })
  const [roleFacet, setRoleFacet] = useState<RoleFacetValue[]>([])
  const [statusFacet, setStatusFacet] = useState<string[]>(['true'])
  const [search, setSearch] = useState('')
  const [reload, setReload] = useState(0)
  const [list, setList] = useState<ListState | null>(null)
  // The list a next page is being fetched for.
  const [loadingFor, setLoadingFor] = useState<ListState | null>(null)
  // The open form. seq changes each time one is opened or saved, so a late
  // response cannot take over a form opened after the request was sent.
  const [open, setOpen] = useState<{ seq: number; target: Vendor | 'new' } | null>(null)
  const [notice, setNotice] = useState('')
  const [modalNotice, setModalNotice] = useState('')
  const seqRef = useRef(0)
  const searchId = useId()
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
        if (!isAbort(err)) setPermError(err)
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
        if (!isAbort(err)) setList({ key, items: [], next: null, error: err })
      })
    return () => ctrl.abort()
  }, [getToken, filter, key])

  const handleRoleChange = (next: string[]) => {
    const typed = next as RoleFacetValue[]
    setRoleFacet(typed)
    const serverRole: VendorFilter['role'] =
      typed.length === 1 && (typed[0] === 'SUPPLIER' || typed[0] === 'SERVICE') ? typed[0] : ''
    setFilter((f) => (f.role === serverRole ? f : { ...f, role: serverRole }))
  }

  const handleStatusChange = (next: string[]) => {
    setStatusFacet(next)
    const active: VendorFilter['active'] = next.length === 1 ? (next[0] as 'true' | 'false') : ''
    setFilter((f) => (f.active === active ? f : { ...f, active }))
  }

  const resetAllFilters = () => {
    setSearch('')
    setRoleFacet([])
    setStatusFacet(['true'])
    setFilter({ role: '', active: 'true', query: '' })
  }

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
      apply({ ...from, error: err })
    } finally {
      setLoadingFor((cur) => (cur === from ? null : cur))
    }
  }

  const show = (target: Vendor | 'new' | null) => {
    seqRef.current += 1
    setNotice('')
    setModalNotice('')
    setOpen(target === null ? null : { seq: seqRef.current, target })
  }

  const openForm = (target: Vendor | 'new') => {
    show(target)
  }

  const close = () => {
    show(null)
  }

  /** After a write: close the dialog that asked for it, and reload the list. */
  const finish = (seq: number, text: string) => {
    if (seqRef.current === seq) {
      show(null)
    }
    setNotice(text)
    setReload((n) => n + 1)
  }

  // The form shows its own errors. A stale record is refetched, and a failure
  // of a form that is no longer open is reported on the page.
  const attemptWrite = async (
    seq: number,
    name: string,
    target: Vendor | null,
    errorTitle: string,
    write: () => Promise<void>,
    refreshOnConflict = true,
  ) => {
    try {
      await write()
    } catch (err) {
      const msg = vendorErrorMessage(err, locale)
      toast({ title: errorTitle, description: msg, variant: 'danger' })
      if (err instanceof ApiError && (err.code === 'version_conflict' || err.code === 'not_found')) {
        setReload((n) => n + 1)
        if (refreshOnConflict && target && err.code === 'version_conflict') {
          const fresh = await vendorApi.get(getToken(), target.id).catch(() => null)
          if (fresh && seqRef.current === seq) {
            show(fresh)
            setModalNotice(t('master.staleReloaded'))
            return
          }
        }
      }
      if (seqRef.current !== seq) {
        setNotice(l(`Vendor "${name}" gagal disimpan. ${msg}`, `Failed to save vendor "${name}". ${msg}`))
      }
      throw err
    }
  }

  const submit = (seq: number, target: Vendor | null, input: VendorInput) =>
    attemptWrite(
      seq,
      input.name,
      target,
      target ? l('Gagal memperbarui vendor', 'Failed to update vendor') : l('Gagal menambahkan vendor', 'Failed to add vendor'),
      async () => {
        const saved = target ? await vendorApi.update(getToken(), target, input) : await vendorApi.create(getToken(), input)
        finish(seq, l(`Vendor "${saved.name}" disimpan.`, `Vendor "${saved.name}" saved.`))
        const title = !target
          ? l('Vendor ditambahkan', 'Vendor added')
          : target.is_active && !input.is_active
            ? l('Vendor dinonaktifkan', 'Vendor deactivated')
            : l('Vendor diperbarui', 'Vendor updated')
        toast({ title, description: saved.name, variant: 'success' })
      },
    )

  const remove = (seq: number, target: Vendor, refreshOnConflict = true) =>
    attemptWrite(
      seq,
      target.name,
      target,
      l('Gagal menghapus vendor', 'Failed to delete vendor'),
      async () => {
        await vendorApi.delete(getToken(), target)
        finish(seq, l(`Vendor "${target.name}" dihapus.`, `Vendor "${target.name}" deleted.`))
        toast({ title: l('Vendor dihapus', 'Vendor deleted'), description: target.name, variant: 'success' })
      },
      refreshOnConflict,
    )

  const removeFromRow = (target: Vendor) => {
    if (!window.confirm(t('master.confirmDelete', { action: l('Hapus vendor', 'Delete vendor'), name: target.name }))) return
    const seq = seqRef.current + 1
    seqRef.current = seq
    void remove(seq, target, false).catch((err: unknown) => {
      const msg = vendorErrorMessage(err, locale)
      setNotice(l(`Vendor "${target.name}" gagal dihapus. ${msg}`, `Failed to delete vendor "${target.name}". ${msg}`))
    })
  }

  const loading = !list || list.key !== key
  const hasLocalRoleFilter =
    roleFacet.length > 0 &&
    !(roleFacet.length === 1 && (roleFacet[0] === 'SUPPLIER' || roleFacet[0] === 'SERVICE'))

  const visibleRows = useMemo(() => {
    if (!list) return undefined
    if (!hasLocalRoleFilter) {
      return list.items
    }
    return list.items.filter((v) =>
      roleFacet.some((r) => {
        if (r === 'BOTH') return v.roles.includes('SUPPLIER') && v.roles.includes('SERVICE')
        return v.roles.includes(r)
      }),
    )
  }, [list, roleFacet, hasLocalRoleFilter])

  const shouldAutoLoadNext =
    !loading &&
    hasLocalRoleFilter &&
    Boolean(list?.next) &&
    !list?.error &&
    loadingFor !== list &&
    (visibleRows?.length ?? 0) === 0

  useEffect(() => {
    if (!shouldAutoLoadNext || !list?.next) return
    const from = list
    const ctrl = new AbortController()
    vendorApi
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

  const showContact = list?.items.some((v) => v.contact) ?? false
  const columns: Column<Vendor>[] = [
    {
      id: 'name',
      header: t('master.name'),
      cell: (v) => (
        <div className="flex flex-wrap items-center gap-2">
          {canManage ? (
            <button
              type="button"
              className="cursor-pointer text-left font-medium text-foreground underline-offset-2 hover:text-primary hover:underline"
              onClick={() => openForm(v)}
            >
              {v.name}
            </button>
          ) : (
            v.name
          )}
          {!v.is_active && (
            <Badge variant={statusBadgeVariant('NONAKTIF')}>{formatStatusLabel('NONAKTIF', locale)}</Badge>
          )}
        </div>
      ),
    },
    {
      id: 'roles',
      header: l('Peran', 'Roles'),
      cell: (v) => (
        <div className="flex flex-wrap gap-1">
          {v.roles.map((r) => (
            <Badge key={r} variant={r === 'SUPPLIER' ? 'accent' : 'info'}>
              {roleFacetLabel[r]}
            </Badge>
          ))}
        </div>
      ),
    },
    ...(showContact
      ? [
          {
            id: 'contact',
            header: l('Kontak', 'Contact'),
            cell: (v: Vendor) => [v.contact?.name, v.contact?.phone, v.contact?.email].filter(Boolean).join(' · ') || '—',
          },
        ]
      : []),
    ...(canManage
      ? [
          {
            id: 'actions',
            header: '',
            align: 'right' as const,
            cell: (v: Vendor) => (
              <RowActionsMenu
                ariaLabel={t('master.rowActions', { name: v.name })}
                items={[
                  {
                    id: 'edit',
                    label: l('Ubah vendor', 'Edit vendor'),
                    icon: <Pencil className="size-3.5" aria-hidden="true" />,
                    onSelect: () => openForm(v),
                  },
                  {
                    id: 'delete',
                    label: l('Hapus vendor', 'Delete vendor'),
                    icon: <Trash2 className="size-3.5" aria-hidden="true" />,
                    variant: 'destructive',
                    separatorBefore: true,
                    onSelect: () => removeFromRow(v),
                  },
                ]}
              />
            ),
          },
        ]
      : []),
  ]

  const hasCustomFilters = roleFacet.length > 0 || !(statusFacet.length === 1 && statusFacet[0] === 'true')

  const toolbar = (
    <>
      <div className="flex flex-wrap items-end gap-2">
        <div className="space-y-1">
          <Label htmlFor={searchId} className="text-xs text-muted-foreground">
            {l('Cari nama', 'Search name')}
          </Label>
          <div className="relative w-56">
            <Search
              className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              id={searchId}
              type="search"
              placeholder={l('Cari vendor…', 'Search vendors…')}
              className="h-9 bg-card pl-8 text-[13px]"
              value={search}
              maxLength={100}
              autoComplete="off"
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>
        </div>
        <FacetedFilter
          title={l('Peran', 'Role')}
          options={roleFacetOptions}
          selected={roleFacet}
          onChange={handleRoleChange}
        />
        <FacetedFilter
          title={t('master.status')}
          options={statusOptions}
          selected={statusFacet}
          onChange={handleStatusChange}
        />
      </div>
      {canManage && (
        <Button size="sm" className="h-9" onClick={() => openForm('new')}>
          <Plus aria-hidden="true" /> {l('Tambah vendor', 'Add vendor')}
        </Button>
      )}
    </>
  )

  const activeFilters = hasCustomFilters ? (
    <div className="flex flex-wrap items-center gap-1.5">
      {roleFacet.map((r) => (
        <ActiveFilterChip
          key={`role-${r}`}
          label={l('Peran', 'Role')}
          value={roleFacetLabel[r]}
          onRemove={() => handleRoleChange(roleFacet.filter((v) => v !== r))}
        />
      ))}
      {statusFacet.map((s) => (
        <ActiveFilterChip
          key={`status-${s}`}
          label={t('master.status')}
          value={s === 'true' ? formatStatusLabel('AKTIF', locale) : formatStatusLabel('NONAKTIF', locale)}
          onRemove={() => handleStatusChange(statusFacet.filter((v) => v !== s))}
        />
      ))}
      <Button type="button" variant="ghost" size="xs" onClick={resetAllFilters}>
        <X className="size-3" aria-hidden="true" /> {t('common.reset')}
      </Button>
    </div>
  ) : undefined

  return (
    <div className="min-w-0 space-y-3">
      {notice && (
        <p
          role="status"
          className="rounded-md border border-[var(--accent-border)] bg-accent px-3 py-2 text-xs font-medium text-[#153E70]"
        >
          {notice}
        </p>
      )}
      {permError !== null && (
        <div className="space-y-2 rounded-lg border border-destructive/30 bg-destructive/5 p-3">
          <p role="alert" className="text-sm text-destructive">
            {l('Gagal memeriksa izin.', 'Failed to check permissions.')} {vendorErrorMessage(permError, locale)}
          </p>
          <Button size="sm" variant="outline" onClick={() => setReload((n) => n + 1)}>
            {l('Periksa izin lagi', 'Recheck permissions')}
          </Button>
        </div>
      )}
      {list?.error != null && (
        <div className="space-y-2 rounded-lg border border-destructive/30 bg-destructive/5 p-3">
          <p role="alert" className="text-sm text-destructive">
            {vendorErrorMessage(list.error, locale)}
          </p>
          <Button size="sm" variant="outline" onClick={() => setReload((n) => n + 1)}>
            {t('common.retry')}
          </Button>
        </div>
      )}
      <DataTable
        caption={l('Daftar vendor', 'Vendor list')}
        columns={columns}
        rows={visibleRows}
        rowKey={(v) => v.id}
        loading={loading || shouldAutoLoadNext}
        toolbar={toolbar}
        activeFilters={activeFilters}
      />
      <p role="status" className="text-sm text-muted-foreground">
        {loading || shouldAutoLoadNext
          ? t('common.loading')
          : (visibleRows?.length ?? 0) === 0 && !list.error
            ? l('Tidak ada vendor yang cocok.', 'No matching vendors.')
            : ''}
      </p>
      {!loading && !shouldAutoLoadNext && list.next && (
        <Button variant="outline" size="sm" disabled={loadingFor === list} onClick={() => void loadMore()}>
          {loadingFor === list ? t('common.loading') : t('master.loadMore')}
        </Button>
      )}

      <Dialog open={open !== null} onOpenChange={(isOpen) => { if (!isOpen) close() }}>
        <DialogContent className="sm:max-w-2xl max-h-[90dvh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>{open?.target === 'new' ? l('Vendor baru', 'New vendor') : l('Ubah vendor', 'Edit vendor')}</DialogTitle>
            <DialogDescription>
              {open?.target === 'new'
                ? l('Tambahkan data vendor, peran, dan kontak kerja.', 'Add vendor details, roles, and work contact.')
                : open
                  ? l(`Perbarui informasi untuk ${open.target.name}.`, `Update details for ${open.target.name}.`)
                  : l('Perbarui informasi vendor.', 'Update vendor details.')}
            </DialogDescription>
          </DialogHeader>
          {open && (
            <div className="space-y-4">
              {modalNotice && (
                <p
                  role="status"
                  className="rounded-md border border-[var(--accent-border)] bg-accent px-3 py-2 text-xs font-medium text-[#153E70]"
                >
                  {modalNotice}
                </p>
              )}
              <VendorForm
                key={open.seq}
                initial={open.target === 'new' ? null : open.target}
                hideTitle
                onSubmit={(input) => submit(open.seq, open.target === 'new' ? null : open.target, input)}
                onDelete={open.target === 'new' ? undefined : () => remove(open.seq, open.target as Vendor)}
                onCancel={close}
              />
            </div>
          )}
        </DialogContent>
      </Dialog>
    </div>
  )
}
