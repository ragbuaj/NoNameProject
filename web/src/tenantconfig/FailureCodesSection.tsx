import { useCallback, useId, useMemo, useState, type FormEvent } from 'react'
import { Plus } from 'lucide-react'

import { FormModal } from '@/components/FormModal'
import { LoadStatus } from '@/components/load'
import { StatusPill, type StatusTone } from '@/components/StatusPill'
import { Button } from '@/components/ui/button'
import { useLoad } from '@/components/useLoad'
import { ApiError, type FieldErrors } from '@/org/api'
import { inputClass } from '@/org/form'

import { configApi, configErrorMessage, configFieldMessage, kindLabels, type FailureCode, type FailureKind } from './api'

// What to add under a code of this kind (symptom → cause → action).
const childKind: Partial<Record<FailureKind, FailureKind>> = { SYMPTOM: 'CAUSE', CAUSE: 'ACTION' }

const kindTone: Record<FailureKind, StatusTone> = {
  SYMPTOM: 'warning',
  CAUSE: 'danger',
  ACTION: 'info',
}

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

  const modalTitle = open
    ? open.mode === 'edit'
      ? `Ubah ${open.code.name}`
      : `${kindLabels[open.kind]} baru`
    : ''

  const node = (c: FailureCode) => (
    <li key={c.id} className="space-y-1.5">
      <div className="flex flex-wrap items-center gap-2.5 rounded-[10px] px-2.5 py-2 transition-colors hover:bg-canvas/70">
        <code className="min-w-[4.5rem] font-mono text-xs font-semibold text-primary">{c.code}</code>
        <StatusPill tone={kindTone[c.kind]}>{kindLabels[c.kind]}</StatusPill>
        <span className="text-[13px] font-semibold text-ink">{c.name}</span>
        {!c.is_active && (
          <StatusPill tone="neutral" dot={false}>
            Nonaktif
          </StatusPill>
        )}
        {canManage && (
          <span className="ml-auto flex flex-wrap gap-1.5">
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
            <Button size="xs" variant="ghost" aria-label={`Ubah ${c.name}`} onClick={() => setOpen({ mode: 'edit', code: c })}>
              Ubah
            </Button>
          </span>
        )}
      </div>
      {(children.get(c.id)?.length ?? 0) > 0 && (
        <ul className="ml-5 space-y-1 border-l border-border pl-3.5">{children.get(c.id)!.map(node)}</ul>
      )}
    </li>
  )

  const roots = children.get(null) ?? []
  return (
    <section className="rounded-[18px] border border-border bg-surface p-5 space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-[15px] font-bold text-ink">Kode kerusakan</h2>
            <div className="flex items-center gap-1.5">
              <StatusPill tone="warning">GEJALA</StatusPill>
              <span aria-hidden="true" className="text-xs text-ink-muted">
                →
              </span>
              <StatusPill tone="danger">PENYEBAB</StatusPill>
              <span aria-hidden="true" className="text-xs text-ink-muted">
                →
              </span>
              <StatusPill tone="info">TINDAKAN</StatusPill>
            </div>
          </div>
          <p className="text-xs text-ink-secondary">
            Gejala → penyebab → tindakan. Dipakai pada laporan kerusakan dan work order. Kode yang punya turunan atau sudah dipakai tidak bisa
            dihapus, cukup dinonaktifkan.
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
      {state.kind === 'ok' && roots.length === 0 && (
        <p className="text-[13px] text-ink-secondary">Belum ada kode kerusakan.</p>
      )}
      {roots.length > 0 && (
        <div className="overflow-hidden rounded-[14px] border border-border bg-surface">
          <div className="flex items-center gap-2.5 border-b border-border bg-canvas px-4 py-2.5 text-[11px] font-bold uppercase tracking-[0.04em] text-ink-secondary">
            <span className="min-w-[4.5rem]">Kode</span>
            <span className="min-w-[6.5rem]">Lapis</span>
            <span>Deskripsi</span>
          </div>
          <ul className="space-y-1 p-2">{roots.map(node)}</ul>
        </div>
      )}
      <FormModal open={open !== null} title={modalTitle} onClose={() => setOpen(null)}>
        {open && (
          <FailureCodeForm
            key={open.mode === 'edit' ? open.code.id : `${open.kind}-${open.parent?.id ?? 'root'}`}
            getToken={getToken}
            open={open}
            onDone={done}
            onCancel={() => setOpen(null)}
          />
        )}
      </FormModal>
    </section>
  )
}

function FailureCodeForm({
  getToken,
  open,
  onDone,
  onCancel,
}: {
  getToken: () => string
  open: Open
  onDone: () => void
  onCancel: () => void
}) {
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
    if (busy) return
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
    <form aria-label={label} onSubmit={submit} className="space-y-3.5">
      <div className="grid gap-3 sm:grid-cols-[1fr_2fr]">
        <div className="space-y-1.5">
          <label htmlFor={ids.code} className="block text-[13px] font-semibold text-ink">
            Kode
          </label>
          <input
            id={ids.code}
            className={`${inputClass} font-mono`}
            value={code}
            aria-invalid={err('code') ? true : undefined}
            aria-describedby={err('code') ? `${ids.code}-err` : undefined}
            onChange={(e) => setCode(e.target.value)}
          />
          {err('code') && (
            <p id={`${ids.code}-err`} className="text-xs font-medium text-destructive">
              {err('code')}
            </p>
          )}
        </div>
        <div className="space-y-1.5">
          <label htmlFor={ids.name} className="block text-[13px] font-semibold text-ink">
            Nama
          </label>
          <input
            id={ids.name}
            className={inputClass}
            value={name}
            aria-invalid={err('name') ? true : undefined}
            aria-describedby={err('name') ? `${ids.name}-err` : undefined}
            onChange={(e) => setName(e.target.value)}
          />
          {err('name') && (
            <p id={`${ids.name}-err`} className="text-xs font-medium text-destructive">
              {err('name')}
            </p>
          )}
        </div>
      </div>
      <label htmlFor={ids.active} className="flex items-center gap-2.5 text-[13px] font-medium text-ink">
        <input
          id={ids.active}
          type="checkbox"
          className="size-4 rounded border-border accent-primary outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
          checked={active}
          onChange={(e) => setActive(e.target.checked)}
        />
        Aktif
      </label>
      {message && (
        <p role="alert" className="rounded-[11px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-[13px] font-medium text-tone-danger-fg">
          {message}
        </p>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" size="sm" disabled={busy}>
          Simpan
        </Button>
        <Button type="button" size="sm" variant="outline" disabled={busy} onClick={onCancel}>
          Batal
        </Button>
        {initial && (
          <Button type="button" size="sm" variant="dangerOutline" className="ml-auto" disabled={busy} onClick={remove}>
            Hapus
          </Button>
        )}
      </div>
    </form>
  )
}
