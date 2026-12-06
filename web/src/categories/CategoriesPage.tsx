import { useCallback, useEffect, useRef, useState } from 'react'
import { ArrowLeft, Plus } from 'lucide-react'

import { DataTable, type Column } from '@/components/DataTable'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ApiError } from '@/org/api'

import { categoryApi, categoryErrorMessage, type Category, type CategoryInput } from './api'
import { CategoryForm } from './CategoryForm'

type Load = { kind: 'loading' } | { kind: 'ok'; items: Category[] } | { kind: 'error'; message: string }

interface Props {
  token: string
  /** The category in the edit page, from the address (/master/kategori/<id>). */
  categoryId?: string | null
  /** The new-category page (/master/kategori/baru). Without it and without categoryId: the list. */
  isNew?: boolean
  /** Goes to the list (null), an edit page (id) or the new page ('new'). */
  onOpen: (target: string | null) => void
}

/**
 * Master data → Kategori aset. A category has repeatable field definitions
 * and a live preview, so its form is a page of its own (list → /baru, /<id>),
 * not a dialog.
 */
export function CategoriesPage({ token, categoryId = null, isNew = false, onOpen }: Props) {
  // Calls read the latest access token through getToken, which never changes
  // identity, so a token renewal does not refetch or reset the open form.
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [load, setLoad] = useState<Load>({ kind: 'loading' })
  const [attempt, setAttempt] = useState(0)
  const [notice, setNotice] = useState('')
  // Bumped after each save so the form remounts with the saved values.
  const [formSeq, setFormSeq] = useState(0)
  const [saved, setSaved] = useState(false)
  // The category a save just returned, until the reloaded list has it.
  const [fresh, setFresh] = useState<Category | null>(null)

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
  const items = load.kind === 'ok' ? load.items : []
  const selected = categoryId ? (items.find((c) => c.id === categoryId) ?? (fresh?.id === categoryId ? fresh : null)) : null

  // The form shows its own errors. A list that turned out stale is refetched.
  const attemptWrite = async (write: () => Promise<void>) => {
    try {
      await write()
    } catch (err) {
      if (err instanceof ApiError && (err.code === 'version_conflict' || err.code === 'not_found')) reload()
      throw err
    }
  }
  const submit = (input: CategoryInput) =>
    attemptWrite(async () => {
      const result = selected ? await categoryApi.update(getToken(), selected, input) : await categoryApi.create(getToken(), input)
      setNotice(`Kategori "${result.name}" disimpan.`)
      setSaved(true)
      setFresh(result)
      setFormSeq((n) => n + 1)
      reload()
      if (!selected) onOpen(result.id)
    })
  const remove = (category: Category) =>
    attemptWrite(async () => {
      await categoryApi.delete(getToken(), category)
      setNotice(`Kategori "${category.name}" dihapus.`)
      reload()
      onOpen(null)
    })

  const back = () => {
    setSaved(false)
    onOpen(null)
  }

  if (isNew || categoryId) {
    return (
      <div className="space-y-4">
        <Button variant="outline" size="sm" onClick={back}>
          <ArrowLeft aria-hidden="true" /> Kembali ke daftar
        </Button>
        <p role="status" className="text-sm text-muted-foreground">
          {notice}
        </p>
        {categoryId && load.kind === 'loading' && (
          <p role="status" className="text-sm text-muted-foreground">
            Memuat…
          </p>
        )}
        {load.kind === 'error' && (
          <div className="space-y-2">
            <p role="alert" className="text-sm text-destructive">
              {load.message}
            </p>
            <Button size="sm" variant="outline" onClick={reload}>
              Coba lagi
            </Button>
          </div>
        )}
        {categoryId && load.kind === 'ok' && !selected && <p className="text-sm text-muted-foreground">Kategori tidak ditemukan.</p>}
        {(isNew || selected) && (
          <div className="max-w-4xl rounded-lg border bg-card p-4">
            <CategoryForm
              key={`${categoryId ?? 'new'}:${formSeq}`}
              initial={selected}
              onSubmit={submit}
              onDelete={selected ? () => remove(selected) : undefined}
              onCancel={back}
              focusHeading={saved}
            />
          </div>
        )}
      </div>
    )
  }

  const columns: Column<Category>[] = [
    { id: 'code', header: 'Kode', cell: (c) => c.code },
    {
      id: 'name',
      header: 'Nama',
      primary: true,
      cell: (c) => (
        <button type="button" className="text-left underline underline-offset-2" onClick={() => onOpen(c.id)}>
          {c.name}
        </button>
      ),
    },
    { id: 'fields', header: 'Field tambahan', cell: (c) => c.fields.length },
    { id: 'status', header: 'Status', cell: (c) => <Badge variant={c.is_active ? 'success' : 'neutral'}>{c.is_active ? 'Aktif' : 'Nonaktif'}</Badge> },
  ]

  return (
    <div className="space-y-3">
      <div className="flex justify-end">
        <Button onClick={() => onOpen('new')}>
          <Plus aria-hidden="true" /> Tambah kategori
        </Button>
      </div>
      <p role="status" className="text-sm text-muted-foreground">
        {notice}
      </p>
      {load.kind === 'error' && (
        <div className="space-y-2">
          <p role="alert" className="text-sm text-destructive">
            {load.message}
          </p>
          <Button size="sm" variant="outline" onClick={reload}>
            Coba lagi
          </Button>
        </div>
      )}
      <DataTable caption="Daftar kategori" columns={columns} rows={load.kind === 'ok' ? items : undefined} rowKey={(c) => c.id} loading={load.kind === 'loading'} />
      {load.kind === 'ok' && items.length === 0 && <p className="text-sm text-muted-foreground">Belum ada kategori.</p>}
    </div>
  )
}
