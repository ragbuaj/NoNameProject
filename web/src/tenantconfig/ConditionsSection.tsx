import { useCallback, useId, useState, type FormEvent } from 'react'
import { Plus } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { FormDialog } from '@/components/Overlay'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { LoadStatus } from '@/components/load'
import { useLoad } from '@/components/useLoad'
import { ApiError, type FieldErrors } from '@/org/api'
import { inputClass } from '@/org/form'

import { configApi, configErrorMessage, configFieldMessage, type Condition } from './api'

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
    <Card>
      <CardContent className="space-y-3 pt-6">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-lg font-semibold">Kondisi aset</h2>
            <p className="text-sm text-muted-foreground">
              Urut dari terbaik. Yang sudah dipakai aset tidak bisa dihapus, cukup dinonaktifkan.
            </p>
          </div>
          {canManage && (
            <Button size="sm" onClick={() => setOpen('new')}>
              <Plus aria-hidden="true" />
              Tambah kondisi
            </Button>
          )}
        </div>
        <LoadStatus state={state} onRetry={reload} />
        {state.kind === 'ok' && (
          <ul className="divide-y rounded-md border bg-background">
            {state.data.map((c) => (
              <li key={c.id} className="flex flex-wrap items-center gap-3 px-3 py-2">
                <code className="text-xs">{c.code}</code>
                <span className="font-medium">{c.name}</span>
                <span className="text-xs text-muted-foreground">tingkat {c.severity}</span>
                {!c.is_active && <Badge variant="neutral">Nonaktif</Badge>}
                {canManage && (
                  <Button size="sm" variant="outline" className="ml-auto" aria-label={`Ubah ${c.name}`} onClick={() => setOpen(c)}>
                    Ubah
                  </Button>
                )}
              </li>
            ))}
          </ul>
        )}
        <FormDialog open={open !== null} title={open === 'new' ? 'Kondisi baru' : open ? `Ubah ${open.name}` : ''} onClose={() => setOpen(null)}>
          {open && <ConditionForm key={open === 'new' ? 'new' : open.id} getToken={getToken} target={open} onDone={done} onCancel={() => setOpen(null)} />}
        </FormDialog>
      </CardContent>
    </Card>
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
    <form aria-label={initial ? `Ubah ${initial.name}` : 'Kondisi baru'} onSubmit={submit} className="space-y-3">
      <div className="grid gap-3 sm:grid-cols-3">
        <div className="space-y-1">
          <label htmlFor={ids.code} className="text-sm font-medium">
            Kode
          </label>
          <input
            id={ids.code}
            className={inputClass}
            value={code}
            disabled={initial !== null}
            aria-invalid={err('code') ? true : undefined}
            onChange={(e) => setCode(e.target.value.toUpperCase())}
          />
          {err('code') && <p className="text-xs text-destructive">{err('code')}</p>}
        </div>
        <div className="space-y-1">
          <label htmlFor={ids.name} className="text-sm font-medium">
            Nama
          </label>
          <input id={ids.name} className={inputClass} value={name} aria-invalid={err('name') ? true : undefined} onChange={(e) => setName(e.target.value)} />
          {err('name') && <p className="text-xs text-destructive">{err('name')}</p>}
        </div>
        <div className="space-y-1">
          <label htmlFor={ids.severity} className="text-sm font-medium">
            Tingkat keparahan (0 = terbaik)
          </label>
          <input
            id={ids.severity}
            type="number"
            min={0}
            max={100}
            className={inputClass}
            value={severity}
            aria-invalid={err('severity') ? true : undefined}
            onChange={(e) => setSeverity(e.target.value)}
          />
          {err('severity') && <p className="text-xs text-destructive">{err('severity')}</p>}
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
