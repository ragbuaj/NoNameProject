import { useCallback, useEffect, useRef, useState } from 'react'
import { Plus, Tag } from 'lucide-react'

import { DataTable, type Column } from '@/components/DataTable'
import { StatusPill } from '@/components/StatusPill'
import { Button } from '@/components/ui/button'
import type { FieldDef, FieldType } from '@/fields/values'
import { ApiError } from '@/org/api'

import { categoryApi, categoryErrorMessage, type Category, type CategoryInput } from './api'
import { CategoryForm } from './CategoryForm'

type Load = { kind: 'loading' } | { kind: 'ok'; items: Category[] } | { kind: 'error'; message: string }

const typeBadgeLabel: Record<FieldType, string> = {
  text: 'TEXT',
  number: 'NUMBER',
  date: 'DATE',
  choice: 'SELECT',
  boolean: 'BOOLEAN',
}

/** Master data → Kategori aset. */
export function CategoriesPage({ token }: { token: string }) {
  // Calls read the latest access token through getToken, which never changes
  // identity, so a token renewal does not refetch or reset the open form.
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [load, setLoad] = useState<Load>({ kind: 'loading' })
  const [attempt, setAttempt] = useState(0)
  // The open form. seq changes each time one is opened or saved, which
  // remounts it with the saved values.
  const [open, setOpen] = useState<{ seq: number; target: Category | 'new'; saved?: boolean } | null>(null)
  const [notice, setNotice] = useState('')
  const seqRef = useRef(0)
  const addRef = useRef<HTMLButtonElement>(null)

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
  const show = (target: Category | 'new' | null) => {
    setOpen(target === null ? null : { seq: ++seqRef.current, target })
    setNotice('')
  }
  const close = () => {
    show(null)
    addRef.current?.focus()
  }
  // A late answer must not take over a form opened after the request went.
  const finish = (seq: number, saved: Category | null, text: string) => {
    if (seqRef.current === seq) {
      setOpen(saved ? { seq: ++seqRef.current, target: saved, saved: true } : null)
      if (!saved) addRef.current?.focus()
    }
    setNotice(text)
    reload()
  }

  const items = load.kind === 'ok' ? load.items : []
  const selected = open && open.target !== 'new' ? open.target : null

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
  const submit = (seq: number, input: CategoryInput) =>
    attemptWrite(seq, input.name, async () => {
      const saved = selected ? await categoryApi.update(getToken(), selected, input) : await categoryApi.create(getToken(), input)
      finish(seq, saved, `Kategori "${saved.name}" disimpan.`)
    })
  const remove = (seq: number, category: Category) =>
    attemptWrite(seq, category.name, async () => {
      await categoryApi.delete(getToken(), category)
      finish(seq, null, `Kategori "${category.name}" dihapus.`)
    })

  const fieldColumns: Column<FieldDef>[] = [
    {
      id: 'key',
      header: 'Kunci Field',
      cell: (f) => <span className="font-mono text-xs font-semibold text-ink">{f.key}</span>,
    },
    {
      id: 'label',
      header: 'Label',
      cell: (f) => <span className="font-semibold text-ink">{f.label}</span>,
    },
    {
      id: 'type',
      header: 'Tipe',
      cell: (f) => (
        <StatusPill tone="neutral" dot={false}>
          {typeBadgeLabel[f.type]}
        </StatusPill>
      ),
    },
    {
      id: 'required',
      header: 'Wajib',
      cell: (f) => (
        <span className={f.required ? 'font-semibold text-tone-success-fg' : 'text-ink-muted'}>
          {f.required ? 'Ya' : 'Tidak'}
        </span>
      ),
    },
    {
      id: 'options',
      header: 'Opsi / Status',
      cell: (f) => (
        <div className="flex flex-wrap items-center gap-1.5">
          {f.type === 'choice' && f.options && f.options.length > 0 ? (
            <span className="text-xs text-ink-secondary">{f.options.join(' · ')}</span>
          ) : (
            <span className="text-xs text-ink-muted">—</span>
          )}
          {f.archived && (
            <StatusPill tone="neutral" dot={false}>
              Diarsipkan
            </StatusPill>
          )}
        </div>
      ),
    },
  ]

  return (
    <div className="grid gap-4 lg:grid-cols-[19rem_minmax(0,1fr)]">
      <section className="self-start rounded-[18px] border border-border bg-surface p-4 space-y-3">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <h2 className="text-[15px] font-bold text-ink">Kategori</h2>
            {load.kind === 'ok' && (
              <span className="rounded-full bg-soft-surface px-2 py-0.5 font-mono text-[11px] font-semibold text-ink-secondary">
                {items.length}
              </span>
            )}
          </div>
          <Button ref={addRef} size="sm" variant="outline" onClick={() => show('new')}>
            <Plus aria-hidden="true" /> Tambah
          </Button>
        </div>

        {load.kind === 'loading' && (
          <p role="status" className="text-[13px] text-ink-secondary">
            Memuat…
          </p>
        )}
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
        {load.kind === 'ok' && items.length === 0 && (
          <p className="text-[13px] text-ink-secondary">Belum ada kategori.</p>
        )}
        <nav aria-label="Daftar kategori">
          <ul className="space-y-1">
            {items.map((c) => (
              <li key={c.id}>
                <button
                  type="button"
                  aria-current={selected?.id === c.id ? 'true' : undefined}
                  className="flex w-full items-center gap-2.5 rounded-[10px] px-2.5 py-2 text-left text-[13px] font-semibold text-ink outline-none transition-colors hover:bg-canvas focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-[current=true]:bg-cobalt-tint aria-[current=true]:font-bold aria-[current=true]:text-primary"
                  onClick={() => show(c)}
                >
                  <Tag className="size-3.5 shrink-0 opacity-75" aria-hidden="true" />
                  <span className="min-w-0 flex-1 truncate">{c.name}</span>
                  <span aria-hidden="true" className="shrink-0 font-mono text-[11px] font-semibold opacity-70">
                    {c.code}
                  </span>
                  {!c.is_active && (
                    <StatusPill tone="neutral" dot={false}>
                      Nonaktif
                    </StatusPill>
                  )}
                </button>
              </li>
            ))}
          </ul>
        </nav>
      </section>

      <div className="space-y-4">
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
        {selected && selected.fields.length > 0 && (
          <section className="rounded-[18px] border border-border bg-surface p-5 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <h2 className="text-[15px] font-bold text-ink">Field Dinamis · {selected.name}</h2>
                <span className="rounded-full bg-cobalt-tint px-2 py-0.5 font-mono text-[11px] font-semibold text-primary">
                  {selected.code}
                </span>
              </div>
              <StatusPill tone={selected.is_active ? 'success' : 'neutral'}>
                {selected.is_active ? 'Aktif' : 'Nonaktif'}
              </StatusPill>
            </div>
            <DataTable
              caption={`Definisi field dinamis ${selected.name}`}
              columns={fieldColumns}
              rows={selected.fields}
              rowKey={(f) => f.key}
            />
          </section>
        )}
        {open ? (
          <section className="rounded-[18px] border border-border bg-surface p-5">
            <CategoryForm
              key={open.seq}
              initial={selected}
              onSubmit={(input) => submit(open.seq, input)}
              onDelete={selected ? () => remove(open.seq, selected) : undefined}
              onCancel={close}
              focusHeading={open.saved}
            />
          </section>
        ) : (
          <section className="rounded-[18px] border border-border bg-surface p-6">
            <p className="text-[14px] font-semibold text-ink">Belum ada kategori terpilih</p>
            <p className="mt-1 text-[13px] text-ink-secondary">
              Pilih kategori untuk diubah, atau tambah yang baru.
            </p>
          </section>
        )}
      </div>
    </div>
  )
}
