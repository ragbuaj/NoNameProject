import { useCallback, useId, useMemo, useState, type FormEvent } from 'react'
import { Plus } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { FormDialog } from '@/components/Overlay'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { LoadStatus } from '@/components/load'
import { useLoad } from '@/components/useLoad'
import { ApiError, type FieldErrors } from '@/org/api'
import { inputClass } from '@/org/form'

import { configApi, configErrorMessage, configFieldMessage, kindLabels, type FailureCode, type FailureKind } from './api'

// What to add under a code of this kind (symptom → cause → action).
const childKind: Partial<Record<FailureKind, FailureKind>> = { SYMPTOM: 'CAUSE', CAUSE: 'ACTION' }

type Open = { mode: 'new'; kind: FailureKind; parent: FailureCode | null } | { mode: 'edit'; code: FailureCode }

/** Failure codes as a tree: symptom → cause → action. */
export function FailureCodesSection({ getToken, canManage }: { getToken: () => string; canManage: boolean }) {
  const fetcher = useCallback((signal: AbortSignal) => configApi.listFailureCodes(getToken(), signal), [getToken])
  const [state, reload] = useLoad(fetcher)
  const [open, setOpen] = useState<Open | null>(null)

  const children = useMemo(() => {
    const byParent = new Map<string | null, FailureCode[]>()
    if (state.kind === 'ok') {
      for (const c of state.data) byParent.set(c.parent_id, [...(byParent.get(c.parent_id) ?? []), c])
    }
    return byParent
  }, [state])

  const done = () => {
    setOpen(null)
    reload()
  }

  const node = (c: FailureCode) => (
    <li key={c.id} className="space-y-1">
      <div className="flex flex-wrap items-center gap-2 py-1">
        <span className="text-xs text-muted-foreground">{kindLabels[c.kind]}</span>
        <code className="text-xs">{c.code}</code>
        <span className="font-medium">{c.name}</span>
        {!c.is_active && <Badge variant="neutral">Nonaktif</Badge>}
        {canManage && (
          <span className="ml-auto flex gap-1">
            {childKind[c.kind] && (
              <Button
                size="xs"
                variant="outline"
                aria-label={`Tambah ${kindLabels[childKind[c.kind]!].toLowerCase()} untuk ${c.name}`}
                onClick={() => setOpen({ mode: 'new', kind: childKind[c.kind]!, parent: c })}
              >
                <Plus aria-hidden="true" />
                {kindLabels[childKind[c.kind]!]}
              </Button>
            )}
            <Button size="xs" variant="outline" aria-label={`Ubah ${c.name}`} onClick={() => setOpen({ mode: 'edit', code: c })}>
              Ubah
            </Button>
          </span>
        )}
      </div>
      {(children.get(c.id)?.length ?? 0) > 0 && <ul className="ml-4 border-l pl-3">{children.get(c.id)!.map(node)}</ul>}
    </li>
  )

  // One dialog for new and edit; the title says where the code goes.
  const dialogTitle = !open ? '' : open.mode === 'edit' ? `Ubah ${open.code.name}` : open.parent ? `${kindLabels[open.kind]} untuk ${open.parent.name}` : `${kindLabels[open.kind]} baru`

  const roots = children.get(null) ?? []
  return (
    <Card>
      <CardContent className="space-y-3 pt-6">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-lg font-semibold">Kode kerusakan</h2>
            <p className="text-sm text-muted-foreground">
              Gejala → penyebab → tindakan. Dipakai pada laporan kerusakan dan work order. Kode yang punya turunan atau sudah dipakai
              tidak bisa dihapus, cukup dinonaktifkan.
            </p>
          </div>
          {canManage && (
            <Button size="sm" onClick={() => setOpen({ mode: 'new', kind: 'SYMPTOM', parent: null })}>
              <Plus aria-hidden="true" />
              Tambah gejala
            </Button>
          )}
        </div>
        <LoadStatus state={state} onRetry={reload} />
        {state.kind === 'ok' && roots.length === 0 && <p className="text-sm text-muted-foreground">Belum ada kode kerusakan.</p>}
        {roots.length > 0 && <ul className="rounded-md border bg-background px-3 py-1">{roots.map(node)}</ul>}
        <FormDialog open={open !== null} title={dialogTitle} onClose={() => setOpen(null)}>
          {open && (
            <FailureCodeForm
              key={open.mode === 'edit' ? open.code.id : `${open.kind}-${open.parent?.id ?? 'root'}`}
              getToken={getToken}
              open={open}
              onDone={done}
              onCancel={() => setOpen(null)}
            />
          )}
        </FormDialog>
      </CardContent>
    </Card>
  )
}

function FailureCodeForm({ getToken, open, onDone, onCancel }: { getToken: () => string; open: Open; onDone: () => void; onCancel: () => void }) {
  const initial = open.mode === 'edit' ? open.code : null
  const kind = open.mode === 'edit' ? open.code.kind : open.kind
  const [code, setCode] = useState(initial?.code ?? '')
  const [name, setName] = useState(initial?.name ?? '')
  const [active, setActive] = useState(initial?.is_active ?? true)
  const [errors, setErrors] = useState<FieldErrors>({})
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const ids = { code: useId(), name: useId(), active: useId() }

  const run = async (action: () => Promise<unknown>) => {
    setBusy(true)
    setErrors({})
    setMessage(null)
    try {
      await action()
      onDone()
    } catch (err) {
      if (err instanceof ApiError) setErrors(err.fields)
      setMessage(configErrorMessage(err))
      setBusy(false)
    }
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const body = { code, name, is_active: active }
    void run(() =>
      open.mode === 'edit'
        ? configApi.updateFailureCode(getToken(), open.code, body)
        : configApi.createFailureCode(getToken(), { ...body, kind, parent_id: open.parent?.id ?? null }),
    )
  }

  const remove = () => {
    if (!initial || !window.confirm(`Hapus "${initial.name}"? Tindakan ini tidak bisa dibatalkan.`)) return
    void run(() => configApi.deleteFailureCode(getToken(), initial))
  }

  const err = (f: string) => configFieldMessage(f, errors[f])
  const label = initial ? `Ubah ${initial.name}` : `${kindLabels[kind]} baru`

  return (
    <form aria-label={label} onSubmit={submit} className="space-y-3">
      <div className="grid gap-3 sm:grid-cols-[1fr_2fr]">
        <div className="space-y-1">
          <label htmlFor={ids.code} className="text-sm font-medium">
            Kode
          </label>
          <input id={ids.code} className={inputClass} value={code} aria-invalid={err('code') ? true : undefined} onChange={(e) => setCode(e.target.value)} />
          {err('code') && <p className="text-xs text-destructive">{err('code')}</p>}
        </div>
        <div className="space-y-1">
          <label htmlFor={ids.name} className="text-sm font-medium">
            Nama
          </label>
          <input id={ids.name} className={inputClass} value={name} aria-invalid={err('name') ? true : undefined} onChange={(e) => setName(e.target.value)} />
          {err('name') && <p className="text-xs text-destructive">{err('name')}</p>}
        </div>
      </div>
      <label htmlFor={ids.active} className="flex items-center gap-2 text-sm">
        <input id={ids.active} type="checkbox" checked={active} onChange={(e) => setActive(e.target.checked)} />
        Aktif
      </label>
      {message && (
        <p role="alert" className="text-sm text-destructive">
          {message}
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" size="sm" disabled={busy}>
          Simpan
        </Button>
        <Button type="button" size="sm" variant="outline" onClick={onCancel}>
          Batal
        </Button>
        {initial && (
          <Button type="button" size="sm" variant="destructive" className="ml-auto" disabled={busy} onClick={remove}>
            Hapus
          </Button>
        )}
      </div>
    </form>
  )
}
