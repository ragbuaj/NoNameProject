import { useCallback, useId, useState, type FormEvent } from 'react'
import { Plus } from 'lucide-react'

import { FormModal } from '@/components/FormModal'
import { LoadStatus } from '@/components/load'
import { StatusPill, type StatusTone } from '@/components/StatusPill'
import { Button } from '@/components/ui/button'
import { useLoad } from '@/components/useLoad'
import { ApiError, type FieldErrors } from '@/org/api'
import { inputClass } from '@/org/form'

import { configApi, configErrorMessage, configFieldMessage, type Condition } from './api'

function conditionTone(c: Condition): StatusTone {
  if (!c.is_active) return 'neutral'
  if (c.severity === 0) return 'success'
  if (c.severity === 1) return 'warning'
  return 'danger'
}

/** The asset condition list. The code is fixed once created; the rest can change. */
export function ConditionsSection({ getToken, canManage }: { getToken: () => string; canManage: boolean }) {
  const fetcher = useCallback((signal: AbortSignal) => configApi.listConditions(getToken(), signal), [getToken])
  const [state, reload] = useLoad(fetcher)
  const [open, setOpen] = useState<Condition | 'new' | null>(null)

  const done = () => {
    setOpen(null)
    reload()
  }

  return (
    <section className="rounded-[18px] border border-border bg-surface p-5 space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="space-y-1">
          <h2 className="text-[15px] font-bold text-ink">Kondisi aset</h2>
          <p className="text-xs text-ink-secondary">
            Urut dari terbaik. Yang sudah dipakai aset tidak bisa dihapus, cukup dinonaktifkan.
          </p>
        </div>
        {canManage && (
          <Button size="sm" variant="outline" onClick={() => setOpen('new')}>
            <Plus aria-hidden="true" />
            Tambah kondisi
          </Button>
        )}
      </div>
      <LoadStatus state={state} onRetry={reload} />
      {state.kind === 'ok' && (
        <ul className="divide-y divide-border rounded-[14px] border border-border bg-surface">
          {state.data.map((c) => (
            <li key={c.id} className="flex flex-wrap items-center gap-2.5 px-3.5 py-2.5">
              <StatusPill tone={conditionTone(c)}>{c.code}</StatusPill>
              <span className="text-[13px] font-semibold text-ink">{c.name}</span>
              <span className="font-mono text-[11px] font-medium text-ink-muted">tingkat {c.severity}</span>
              {!c.is_active && (
                <StatusPill tone="neutral" dot={false}>
                  Nonaktif
                </StatusPill>
              )}
              {canManage && (
                <Button
                  size="sm"
                  variant="ghost"
                  className="ml-auto"
                  aria-label={`Ubah ${c.name}`}
                  onClick={() => setOpen(c)}
                >
                  Ubah
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
      <FormModal
        open={open !== null}
        title={open === 'new' ? 'Kondisi baru' : open ? `Ubah ${open.name}` : ''}
        onClose={() => setOpen(null)}
      >
        {open && (
          <ConditionForm
            key={open === 'new' ? 'new' : open.id}
            getToken={getToken}
            target={open}
            onDone={done}
            onCancel={() => setOpen(null)}
          />
        )}
      </FormModal>
    </section>
  )
}

function ConditionForm({
  getToken,
  target,
  onDone,
  onCancel,
}: {
  getToken: () => string
  target: Condition | 'new'
  onDone: () => void
  onCancel: () => void
}) {
  const initial = target === 'new' ? null : target
  const [code, setCode] = useState(initial?.code ?? '')
  const [name, setName] = useState(initial?.name ?? '')
  const [severity, setSeverity] = useState(String(initial?.severity ?? 1))
  const [active, setActive] = useState(initial?.is_active ?? true)
  const [errors, setErrors] = useState<FieldErrors>({})
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const ids = { code: useId(), name: useId(), severity: useId(), active: useId() }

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
    const n = Number(severity)
    const body = { name, severity: n, is_active: active }
    void run(() => (initial ? configApi.updateCondition(getToken(), initial, body) : configApi.createCondition(getToken(), { ...body, code })))
  }

  const remove = () => {
    if (!initial || !window.confirm(`Hapus kondisi "${initial.name}"? Tindakan ini tidak bisa dibatalkan.`)) return
    void run(() => configApi.deleteCondition(getToken(), initial))
  }

  const err = (f: string) => configFieldMessage(f, errors[f])

  return (
    <form
      aria-label={initial ? `Ubah ${initial.name}` : 'Kondisi baru'}
      onSubmit={submit}
      className="space-y-3.5"
    >
      <div className="grid gap-3 sm:grid-cols-3">
        <div className="space-y-1.5">
          <label htmlFor={ids.code} className="block text-[13px] font-semibold text-ink">
            Kode
          </label>
          <input
            id={ids.code}
            className={`${inputClass} font-mono`}
            value={code}
            disabled={initial !== null}
            aria-invalid={err('code') ? true : undefined}
            aria-describedby={err('code') ? `${ids.code}-err` : undefined}
            onChange={(e) => setCode(e.target.value.toUpperCase())}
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
        <div className="space-y-1.5">
          <label htmlFor={ids.severity} className="block text-[13px] font-semibold text-ink">
            Tingkat keparahan (0 = terbaik)
          </label>
          <input
            id={ids.severity}
            type="number"
            min={0}
            max={100}
            className={`${inputClass} font-mono`}
            value={severity}
            aria-invalid={err('severity') ? true : undefined}
            aria-describedby={err('severity') ? `${ids.severity}-err` : undefined}
            onChange={(e) => setSeverity(e.target.value)}
          />
          {err('severity') && (
            <p id={`${ids.severity}-err`} className="text-xs font-medium text-destructive">
              {err('severity')}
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
