import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { ArrowLeft, Plus } from 'lucide-react'

import { DataTable, type Column } from '@/components/DataTable'
import { FilterBar, type FilterChip } from '@/components/FilterBar'
import { PageHeader } from '@/components/PageHeader'
import { StatusPill } from '@/components/StatusPill'
import { Button } from '@/components/ui/button'
import { ApiError } from '@/org/api'
import { inputClass } from '@/org/form'

import { categoryApi, categoryErrorMessage, type Category, type CategoryInput } from './api'
import { CategoryForm } from './CategoryForm'

type Load = { kind: 'loading' } | { kind: 'ok'; items: Category[] } | { kind: 'error'; message: string }

export interface CategoriesPageProps {
  token: string
  /**
   * Sub-route target from the shell router: `'new'` for `/master/kategori/baru`,
   * a category id for `/master/kategori/:id`, or `null`/undefined for the index.
   * When `onNavigate` is omitted, the page manages this state internally.
   */
  formTarget?: string | null
  onNavigate?: (target: string | null) => void
}

/** Master data → Kategori aset. */
export function CategoriesPage({ token, formTarget, onNavigate }: CategoriesPageProps) {
  // Calls read the latest access token through getToken, which never changes
  // identity, so a token renewal does not refetch or reset the open form.
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [load, setLoad] = useState<Load>({ kind: 'loading' })
  const [attempt, setAttempt] = useState(0)
  const [internalTarget, setInternalTarget] = useState<string | null>(null)
  // Saved copy held until the reloaded list contains it so the form doesn't flash empty.
  const [justSaved, setJustSaved] = useState<Category | null>(null)
  // Incremented on save/open to remount CategoryForm with fresh values.
  const [formSeq, setFormSeq] = useState(0)
  const [savedFocus, setSavedFocus] = useState(false)
  const [notice, setNotice] = useState('')
  const [search, setSearch] = useState('')
  const [statusFilter, setStatusFilter] = useState<'all' | 'active' | 'inactive'>('all')
  const statusId = useId()
  const seqRef = useRef(0)

  const activeTarget = onNavigate ? (formTarget ?? null) : internalTarget

  const navigate = useCallback(
    (next: string | null) => {
      seqRef.current += 1
      setFormSeq(seqRef.current)
      setSavedFocus(false)
      if (onNavigate) onNavigate(next)
      else setInternalTarget(next)
    },
    [onNavigate],
  )

  useEffect(() => {
    seqRef.current += 1
  }, [activeTarget])

  useEffect(() => {
    const ctrl = new AbortController()
    categoryApi
      .list(getToken(), ctrl.signal)
      .then((items) => setLoad({ kind: 'ok', items }))
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setLoad({ kind: 'error', message: categoryErrorMessage(err) })
      })
    return () => ctrl.abort()
  }, [getToken, attempt])

  const reload = () => setAttempt((n) => n + 1)

  const openForm = (target: string) => {
    setNotice('')
    navigate(target)
  }

  const closeForm = () => {
    setNotice('')
    navigate(null)
  }

  const items = useMemo(() => (load.kind === 'ok' ? load.items : []), [load])
  const selected = useMemo(() => {
    if (!activeTarget || activeTarget === 'new') return null
    const fromList = items.find((c) => c.id === activeTarget)
    if (justSaved && justSaved.id === activeTarget) {
      if (!fromList || justSaved.version >= fromList.version) return justSaved
    }
    return fromList ?? null
  }, [activeTarget, items, justSaved])

  // A late answer must not take over a form opened after the request went.
  const finish = (seq: number, saved: Category | null, text: string) => {
    if (seqRef.current === seq) {
      if (saved) {
        setJustSaved(saved)
        seqRef.current += 1
        setFormSeq(seqRef.current)
        setSavedFocus(true)
        if (onNavigate) onNavigate(saved.id)
        else setInternalTarget(saved.id)
      } else {
        setJustSaved(null)
        navigate(null)
      }
    }
    setNotice(text)
    reload()
  }

  // The form shows its own errors. The page refetches a list that turned out
  // stale, so picking the category again opens the current version, and it
  // reports failures of a form that is no longer open.
  const attemptWrite = async (seq: number, name: string, write: () => Promise<void>) => {
    try {
      await write()
    } catch (err) {
      if (err instanceof ApiError && (err.code === 'version_conflict' || err.code === 'not_found')) reload()
      if (seqRef.current !== seq) setNotice(`Kategori "${name}" gagal disimpan. ${categoryErrorMessage(err)}`)
      throw err
    }
  }

  const submit = (seq: number, target: Category | null, input: CategoryInput) =>
    attemptWrite(seq, input.name, async () => {
      const saved = target
        ? await categoryApi.update(getToken(), target, input)
        : await categoryApi.create(getToken(), input)
      finish(seq, saved, `Kategori "${saved.name}" disimpan.`)
    })

  const remove = (seq: number, category: Category) =>
    attemptWrite(seq, category.name, async () => {
      await categoryApi.delete(getToken(), category)
      finish(seq, null, `Kategori "${category.name}" dihapus.`)
    })

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    return items.filter((c) => {
      if (statusFilter === 'active' && !c.is_active) return false
      if (statusFilter === 'inactive' && c.is_active) return false
      if (!q) return true
      return c.name.toLowerCase().includes(q) || c.code.toLowerCase().includes(q)
    })
  }, [items, search, statusFilter])

  const chips: FilterChip[] =
    statusFilter === 'all'
      ? []
      : [
          {
            key: 'status',
            label: `Status: ${statusFilter === 'active' ? 'Aktif' : 'Nonaktif'}`,
            onRemove: () => setStatusFilter('all'),
          },
        ]

  const columns: Column<Category>[] = [
    {
      id: 'name',
      header: 'Nama / Kode',
      cell: (c) => (
        <div className="min-w-0">
          <button
            type="button"
            className="rounded-sm text-left font-semibold text-ink outline-none transition-colors hover:text-primary hover:underline underline-offset-2 focus-visible:ring-[3px] focus-visible:ring-ring/50"
            onClick={() => openForm(c.id)}
          >
            {c.name}
          </button>
          <p className="font-mono text-xs font-medium text-ink-muted">{c.code}</p>
        </div>
      ),
    },
    {
      id: 'fields',
      header: 'Jumlah Field Dinamis',
      cell: (c) => (
        <span className="font-mono text-xs font-semibold text-ink-secondary">
          {c.fields.length} field
        </span>
      ),
    },
    {
      id: 'status',
      header: 'Status',
      cell: (c) => (
        <StatusPill tone={c.is_active ? 'success' : 'neutral'}>{c.is_active ? 'Aktif' : 'Nonaktif'}</StatusPill>
      ),
    },
    {
      id: 'actions',
      header: 'Aksi',
      cell: (c) => (
        <div className="text-right">
          <Button size="sm" variant="ghost" aria-label={`Ubah ${c.name}`} onClick={() => openForm(c.id)}>
            Ubah
          </Button>
        </div>
      ),
    },
  ]

  // Full-page form view (/master/kategori/baru or /master/kategori/:id)
  if (activeTarget !== null) {
    const isNew = activeTarget === 'new'
    const pageTitle = isNew ? 'Kategori baru' : selected ? selected.name : 'Ubah kategori'

    return (
      <div className="space-y-4">
        <PageHeader
          kicker="Master data · Kategori aset"
          title={pageTitle}
          actions={
            <Button variant="outline" onClick={closeForm}>
              <ArrowLeft aria-hidden="true" /> Kembali ke daftar
            </Button>
          }
        />

        <p
          role="status"
          className={
            notice
              ? 'rounded-[12px] border border-border bg-surface px-4 py-2.5 text-[13px] font-medium text-ink-secondary'
              : 'sr-only'
          }
        >
          {notice}
        </p>

        {!isNew && !selected && load.kind === 'loading' && (
          <p role="status" className="text-[13px] text-ink-secondary">
            Memuat…
          </p>
        )}

        {!isNew && !selected && load.kind === 'error' && (
          <div className="space-y-2 rounded-[14px] border border-danger-outline bg-tone-danger-bg p-4">
            <p role="alert" className="text-[13px] font-medium text-tone-danger-fg">
              {load.message}
            </p>
            <Button size="sm" variant="outline" onClick={reload}>
              Coba lagi
            </Button>
          </div>
        )}

        {!isNew && !selected && load.kind === 'ok' && (
          <section className="rounded-[18px] border border-border bg-surface p-6 space-y-3">
            <p className="text-[14px] font-semibold text-ink">Kategori tidak ditemukan.</p>
            <Button variant="outline" onClick={closeForm}>
              <ArrowLeft aria-hidden="true" /> Kembali ke daftar
            </Button>
          </section>
        )}

        {(isNew || selected) && (
          <section className="rounded-[18px] border border-border bg-surface p-5 sm:p-6">
            <CategoryForm
              key={`${activeTarget}-${formSeq}-${selected?.version ?? 'new'}`}
              initial={isNew ? null : selected}
              onSubmit={(input) => submit(seqRef.current, isNew ? null : selected, input)}
              onDelete={!isNew && selected ? () => remove(seqRef.current, selected) : undefined}
              onCancel={closeForm}
              focusHeading={savedFocus}
            />
          </section>
        )}
      </div>
    )
  }

  // Index list view (/master/kategori)
  return (
    <div className="space-y-4">
      <PageHeader
        kicker="Master data"
        title="Kategori aset"
        actions={
          <Button onClick={() => openForm('new')}>
            <Plus aria-hidden="true" /> Tambah kategori
          </Button>
        }
      />

      <div className="space-y-4 rounded-[18px] border border-border bg-surface p-4 sm:p-5">
        <FilterBar
          searchValue={search}
          onSearchChange={setSearch}
          searchPlaceholder="Cari kode atau nama kategori…"
          searchAriaLabel="Cari kategori"
          chips={chips}
          onReset={() => setStatusFilter('all')}
          drawerTitle="Filter kategori"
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

        {load.kind === 'error' && (
          <div className="space-y-2 rounded-[12px] border border-danger-outline bg-tone-danger-bg p-3">
            <p role="alert" className="text-[13px] font-medium text-tone-danger-fg">
              {load.message}
            </p>
            <Button size="sm" variant="outline" onClick={reload}>
              Coba lagi
            </Button>
          </div>
        )}

        <DataTable
          caption="Daftar kategori aset"
          columns={columns}
          rows={load.kind === 'ok' ? filtered : undefined}
          rowKey={(c) => c.id}
          loading={load.kind === 'loading'}
          renderCard={(c) => (
            <div className="rounded-[16px] border border-border bg-surface p-3.5 space-y-2">
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <button
                    type="button"
                    className="text-left text-sm font-bold text-ink hover:text-primary"
                    onClick={() => openForm(c.id)}
                  >
                    {c.name}
                  </button>
                  <p className="font-mono text-xs text-ink-muted">{c.code}</p>
                </div>
                <StatusPill tone={c.is_active ? 'success' : 'neutral'}>{c.is_active ? 'Aktif' : 'Nonaktif'}</StatusPill>
              </div>
              <div className="flex items-center justify-between gap-2 pt-1">
                <span className="font-mono text-xs font-semibold text-ink-secondary">{c.fields.length} field dinamis</span>
                <Button size="sm" variant="ghost" onClick={() => openForm(c.id)}>
                  Ubah
                </Button>
              </div>
            </div>
          )}
        />

        {load.kind === 'ok' && items.length === 0 && (
          <p className="text-[13px] text-ink-secondary">Belum ada kategori.</p>
        )}
        {load.kind === 'ok' && items.length > 0 && filtered.length === 0 && (
          <p className="text-[13px] text-ink-secondary">Tidak ada kategori yang cocok.</p>
        )}
      </div>
    </div>
  )
}
