import { useCallback, useEffect, useRef, useState } from 'react'
import { Plus } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ApiError } from '@/org/api'

import { categoryApi, categoryErrorMessage, type Category, type CategoryInput } from './api'
import { CategoryForm } from './CategoryForm'

type Load = { kind: 'loading' } | { kind: 'ok'; items: Category[] } | { kind: 'error'; message: string }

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

  return (
    <div className="grid gap-4 lg:grid-cols-[18rem_1fr]">
      <Card className="self-start">
        <CardHeader className="flex flex-row items-center justify-between">
          <CardTitle className="text-base">Kategori</CardTitle>
          <Button ref={addRef} size="sm" variant="outline" onClick={() => show('new')}>
            <Plus /> Tambah
          </Button>
        </CardHeader>
        <CardContent className="space-y-3">
          {load.kind === 'loading' && (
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
          {load.kind === 'ok' && items.length === 0 && <p className="text-sm text-muted-foreground">Belum ada kategori.</p>}
          <nav aria-label="Daftar kategori">
            <ul className="space-y-1">
              {items.map((c) => (
                <li key={c.id}>
                  <button
                    type="button"
                    aria-current={selected?.id === c.id ? 'true' : undefined}
                    className="flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-muted aria-[current=true]:bg-accent aria-[current=true]:font-medium"
                    onClick={() => show(c)}
                  >
                    <span className="truncate">{c.name}</span>
                    {!c.is_active && <Badge variant="secondary">Nonaktif</Badge>}
                  </button>
                </li>
              ))}
            </ul>
          </nav>
        </CardContent>
      </Card>

      <div className="space-y-3">
        <p role="status" className="text-sm text-muted-foreground">
          {notice}
        </p>
        {open ? (
          <Card>
            <CardContent>
              <CategoryForm
                key={open.seq}
                initial={selected}
                onSubmit={(input) => submit(open.seq, input)}
                onDelete={selected ? () => remove(open.seq, selected) : undefined}
                onCancel={close}
                focusHeading={open.saved}
              />
            </CardContent>
          </Card>
        ) : (
          <p className="text-sm text-muted-foreground">Pilih kategori untuk diubah, atau tambah yang baru.</p>
        )}
      </div>
    </div>
  )
}
