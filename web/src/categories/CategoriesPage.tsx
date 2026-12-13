import { useCallback, useEffect, useRef, useState } from 'react'
import { Pencil, Plus } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Separator } from '@/components/ui/separator'
import { formatStatusLabel, statusBadgeVariant } from '@/components/ui/status'
import { useToast } from '@/components/ui/toast'
import type { FieldType } from '@/fields/values'
import { useT } from '@/i18n'
import { ApiError } from '@/org/api'

import { categoryApi, categoryErrorMessage, type Category, type CategoryInput } from './api'
import { CategoryForm } from './CategoryForm'

type Load = { kind: 'loading' } | { kind: 'ok'; items: Category[] } | { kind: 'error'; error: unknown }

const fieldTypeLabelsId: Record<FieldType, string> = {
  text: 'Teks',
  number: 'Angka',
  date: 'Tanggal',
  choice: 'Pilihan',
  boolean: 'Ya/Tidak',
}

const fieldTypeLabelsEn: Record<FieldType, string> = {
  text: 'Text',
  number: 'Number',
  date: 'Date',
  choice: 'Choice',
  boolean: 'Yes/No',
}

/** Master data → Kategori aset. */
export function CategoriesPage({ token }: { token: string }) {
  const { locale, t, l } = useT()
  const fieldTypeLabels = locale === 'en' ? fieldTypeLabelsEn : fieldTypeLabelsId
  // Calls read the latest access token through getToken, which never changes
  // identity, so a token renewal does not refetch or reset the open form.
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [load, setLoad] = useState<Load>({ kind: 'loading' })
  const [attempt, setAttempt] = useState(0)
  // Selected category for the read-only detail view.
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [lastSaved, setLastSaved] = useState<Category | null>(null)
  // Modal dialog state for creating or editing a category.
  const [dialog, setDialog] = useState<{ seq: number; target: Category | 'new' } | null>(null)
  const [modalNotice, setModalNotice] = useState('')
  const { toast } = useToast()
  const seqRef = useRef(0)

  useEffect(() => {
    const ctrl = new AbortController()
    categoryApi
      .list(getToken(), ctrl.signal)
      .then((items) => {
        setLoad({ kind: 'ok', items })
        setLastSaved(null)
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setLoad({ kind: 'error', error: err })
      })
    return () => ctrl.abort()
  }, [getToken, attempt])

  const reload = () => setAttempt((n) => n + 1)

  const openDialog = (target: Category | 'new') => {
    setModalNotice('')
    setDialog({ seq: ++seqRef.current, target })
  }

  const closeDialog = () => {
    seqRef.current += 1
    setModalNotice('')
    setDialog(null)
  }

  const selectCategory = (id: string) => {
    seqRef.current += 1
    setSelectedId(id)
  }

  // A late answer must not take over a dialog opened or category picked after the request went.
  const finish = (seq: number, saved: Category | null, text: string) => {
    if (seqRef.current === seq) {
      setDialog(null)
      if (saved) {
        setSelectedId(saved.id)
        setLastSaved(saved)
      } else {
        setSelectedId(null)
        setLastSaved(null)
      }
    }
    toast({ title: text, variant: 'success' })
    reload()
  }

  const items = load.kind === 'ok' ? load.items : []
  const selected =
    (selectedId ? items.find((c) => c.id === selectedId) : undefined) ??
    (lastSaved && lastSaved.id === selectedId ? lastSaved : null)
  const editingTarget = dialog && dialog.target !== 'new' ? dialog.target : null

  // The form shows its own errors. A stale record is refetched so retrying Save
  // inside the open dialog uses the fresh version, and failures are surfaced via toast.
  const attemptWrite = async (
    seq: number,
    target: Category | null,
    failTitle: string,
    write: () => Promise<void>,
  ) => {
    try {
      await write()
    } catch (err) {
      toast({ title: failTitle, description: categoryErrorMessage(err, locale), variant: 'danger' })
      if (err instanceof ApiError && (err.code === 'version_conflict' || err.code === 'not_found')) {
        reload()
        if (target && err.code === 'version_conflict') {
          const fresh = await categoryApi.get(getToken(), target.id).catch(() => null)
          if (fresh && seqRef.current === seq) {
            setDialog({ seq: ++seqRef.current, target: fresh })
            setModalNotice(t('master.staleReloaded'))
            return
          }
        }
      }
      throw err
    }
  }
  const submit = (seq: number, target: Category | null, input: CategoryInput) =>
    attemptWrite(
      seq,
      target,
      target ? l('Gagal mengubah kategori', 'Failed to update category') : l('Gagal menambahkan kategori', 'Failed to add category'),
      async () => {
        const saved = target ? await categoryApi.update(getToken(), target, input) : await categoryApi.create(getToken(), input)
        finish(seq, saved, l(`Kategori "${saved.name}" disimpan.`, `Category "${saved.name}" saved.`))
      },
    )
  const remove = (seq: number, category: Category) =>
    attemptWrite(seq, category, l('Gagal menghapus kategori', 'Failed to delete category'), async () => {
      await categoryApi.delete(getToken(), category)
      finish(seq, null, l(`Kategori "${category.name}" dihapus.`, `Category "${category.name}" deleted.`))
    })

  return (
    <>
      <div className="grid gap-4 lg:grid-cols-[18rem_1fr]">
        <Card className="self-start">
          <CardHeader className="flex flex-row items-center justify-between gap-2">
            <CardTitle className="text-base">{t('categories.title')}</CardTitle>
            <Button size="sm" variant="outline" onClick={() => openDialog('new')}>
              <Plus aria-hidden="true" /> {t('categories.add')}
            </Button>
          </CardHeader>
          <CardContent className="space-y-3">
            {load.kind === 'loading' && (
              <p role="status" className="text-sm text-muted-foreground">
                {t('common.loading')}
              </p>
            )}
            {load.kind === 'error' && (
              <div className="space-y-2">
                <p role="alert" className="text-sm text-destructive">
                  {categoryErrorMessage(load.error, locale)}
                </p>
                <Button size="sm" variant="outline" onClick={reload}>
                  {t('common.retry')}
                </Button>
              </div>
            )}
            {load.kind === 'ok' && items.length === 0 && (
              <p className="text-sm text-muted-foreground">{t('categories.empty')}</p>
            )}
            <nav aria-label={t('categories.listAria')}>
              <ul className="space-y-1">
                {items.map((c) => {
                  const activeFields = c.fields.filter((f) => !f.archived).length
                  return (
                    <li key={c.id}>
                      <button
                        type="button"
                        aria-current={selected?.id === c.id ? 'true' : undefined}
                        className="flex w-full cursor-pointer flex-col gap-1 rounded-md border border-transparent px-2.5 py-2 text-left text-sm transition-colors hover:bg-muted aria-[current=true]:border-[var(--accent-border)] aria-[current=true]:bg-accent aria-[current=true]:font-medium"
                        onClick={() => {
                          selectCategory(c.id)
                        }}
                      >
                        <span className="flex w-full items-center justify-between gap-2">
                          <span className="truncate font-medium text-foreground">{c.name}</span>
                          {!c.is_active && (
                            <Badge variant={statusBadgeVariant('NONAKTIF')}>
                              {formatStatusLabel('NONAKTIF', locale)}
                            </Badge>
                          )}
                        </span>
                        <span aria-hidden="true" className="flex w-full items-center justify-between text-xs text-muted-foreground">
                          <span className="font-mono tabular-nums">{c.code}</span>
                          <span className="tabular-nums">
                            {l(`${activeFields} field`, `${activeFields} ${activeFields === 1 ? 'field' : 'fields'}`)}
                          </span>
                        </span>
                      </button>
                    </li>
                  )
                })}
              </ul>
            </nav>
          </CardContent>
        </Card>

        <div className="space-y-3">
          {selected ? (
            <Card>
              <CardContent className="space-y-4">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="space-y-1">
                    <p className="font-mono text-xs text-muted-foreground tabular-nums">{selected.code}</p>
                    <h2 className="text-lg font-semibold text-foreground">{selected.name}</h2>
                    <div className="pt-0.5">
                      <Badge variant={statusBadgeVariant(selected.is_active ? 'AKTIF' : 'NONAKTIF')} dot>
                        {formatStatusLabel(selected.is_active ? 'AKTIF' : 'NONAKTIF', locale)}
                      </Badge>
                    </div>
                  </div>
                  <Button size="sm" onClick={() => openDialog(selected)}>
                    <Pencil aria-hidden="true" /> {t('common.edit')}
                  </Button>
                </div>

                <Separator />

                <section aria-label={l('Detail field tambahan', 'Additional field details')} className="space-y-3">
                  <div className="flex items-center justify-between gap-2">
                    <h3 className="text-sm font-semibold text-foreground">{t('categories.fields')}</h3>
                    <Badge variant="neutral" className="font-mono tabular-nums">
                      {l(
                        `${selected.fields.filter((f) => !f.archived).length} aktif`,
                        `${selected.fields.filter((f) => !f.archived).length} active`,
                      )}
                    </Badge>
                  </div>
                  {selected.fields.length === 0 ? (
                    <p className="text-sm text-muted-foreground">{t('categories.fieldsEmpty')}</p>
                  ) : (
                    <ul className="divide-y divide-border rounded-lg border border-border bg-card">
                      {selected.fields.map((field) => (
                        <li key={field.key} className="flex flex-wrap items-start justify-between gap-2 px-3.5 py-2.5 text-sm">
                          <div className="space-y-0.5">
                            <p className="font-medium text-foreground">
                              {field.label}
                              {field.archived && (
                                <span className="ml-1.5 text-xs font-normal text-muted-foreground">
                                  {l('(diarsipkan)', '(archived)')}
                                </span>
                              )}
                            </p>
                            <p className="font-mono text-xs text-muted-foreground tabular-nums">{field.key}</p>
                            {field.type === 'choice' && field.options && field.options.length > 0 && (
                              <p className="text-xs text-muted-foreground">
                                {l(`Pilihan: ${field.options.join(', ')}`, `Options: ${field.options.join(', ')}`)}
                              </p>
                            )}
                          </div>
                          <div className="flex flex-wrap items-center gap-1.5">
                            <Badge variant="neutral">{fieldTypeLabels[field.type]}</Badge>
                            {field.required && <Badge variant="info">{l('Wajib', 'Required')}</Badge>}
                            {field.archived && (
                              <Badge variant={statusBadgeVariant('NONAKTIF')}>{l('Diarsipkan', 'Archived')}</Badge>
                            )}
                          </div>
                        </li>
                      ))}
                    </ul>
                  )}
                </section>
              </CardContent>
            </Card>
          ) : (
            <Card>
              <CardContent>
                <p className="text-sm text-muted-foreground">{t('categories.selectHint')}</p>
              </CardContent>
            </Card>
          )}
        </div>
      </div>

      <Dialog open={dialog !== null} onOpenChange={(isOpen) => { if (!isOpen) closeDialog() }}>
        <DialogContent className="sm:max-w-2xl max-h-[90dvh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>{dialog?.target === 'new' ? t('categories.new') : t('categories.edit')}</DialogTitle>
            <DialogDescription>
              {dialog?.target === 'new'
                ? l(
                    'Buat kategori aset baru beserta definisi field tambahannya.',
                    'Create a new asset category along with its custom field definitions.',
                  )
                : editingTarget
                  ? l(
                      `Ubah informasi dan field tambahan untuk kategori ${editingTarget.name}.`,
                      `Edit details and custom fields for category ${editingTarget.name}.`,
                    )
                  : ''}
            </DialogDescription>
          </DialogHeader>
          {dialog && (
            <div className="space-y-4">
              {modalNotice && (
                <p
                  role="status"
                  className="rounded-md border border-[var(--accent-border)] bg-accent px-3 py-2 text-xs font-medium text-[#153E70]"
                >
                  {modalNotice}
                </p>
              )}
              <CategoryForm
                key={dialog.seq}
                initial={editingTarget}
                hideHeading
                onSubmit={(input) => submit(dialog.seq, editingTarget, input)}
                onDelete={editingTarget ? () => remove(dialog.seq, editingTarget) : undefined}
                onCancel={closeDialog}
              />
            </div>
          )}
        </DialogContent>
      </Dialog>
    </>
  )
}
