import { useCallback, useEffect, useId, useState } from 'react'
import { History, Plus, RotateCcw } from 'lucide-react'

import { FormDialog } from '@/components/Overlay'
import { Button } from '@/components/ui/button'
import { inputClass } from '@/org/form'
import { ApiError } from '@/org/api'

import {
  assetErrorMessage,
  formatMeterValue,
  meterApi,
  meterErrorTexts,
  meterFieldMessage,
  meterValuePattern,
  type Meter,
  type MeterReading,
} from './api'

const when = (iso: string) => new Date(iso).toLocaleString('id-ID', { dateStyle: 'medium', timeStyle: 'short' })

function meterMessage(err: unknown): string {
  if (err instanceof ApiError && meterErrorTexts[err.code]) return meterErrorTexts[err.code]
  return assetErrorMessage(err)
}

/** Field problems of a rejected form, in words; empty when the error is not about fields. */
function fieldProblems(err: unknown): Record<string, string> {
  const out: Record<string, string> = {}
  if (err instanceof ApiError && err.code === 'validation_failed') {
    for (const [field, code] of Object.entries(err.fields)) {
      const text = meterFieldMessage(field, code)
      if (text) out[field] = text
    }
  }
  return out
}

function Field({
  label,
  error,
  children,
}: {
  label: string
  error?: string
  children: (props: { id: string; 'aria-invalid': boolean; 'aria-describedby'?: string }) => React.ReactNode
}) {
  const id = useId()
  const errId = `${id}-err`
  return (
    <div className="space-y-1">
      <label htmlFor={id} className="text-sm font-medium">
        {label}
      </label>
      {children({ id, 'aria-invalid': Boolean(error), 'aria-describedby': error ? errId : undefined })}
      {error && (
        <p id={errId} role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
    </div>
  )
}

function Readings({ token, assetId, meter }: { token: string; assetId: string; meter: Meter }) {
  const [items, setItems] = useState<MeterReading[]>([])
  const [next, setNext] = useState<number | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)

  // Remounted by the card whenever the meter's latest reading changes.
  useEffect(() => {
    const ctrl = new AbortController()
    meterApi
      .readings(token, assetId, meter.id, null, ctrl.signal)
      .then((p) => {
        setItems(p.items)
        setNext(p.next_cursor)
        setLoading(false)
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setError(assetErrorMessage(err))
        setLoading(false)
      })
    return () => ctrl.abort()
  }, [token, assetId, meter.id])

  const more = async (cursor: number) => {
    setLoading(true)
    try {
      const p = await meterApi.readings(token, assetId, meter.id, cursor)
      setItems((cur) => [...cur, ...p.items])
      setNext(p.next_cursor)
      setError(null)
    } catch (err) {
      setError(assetErrorMessage(err))
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="space-y-2">
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      <ol className="divide-y rounded-md border bg-background" aria-label={`Riwayat pembacaan ${meter.name}`}>
        {items.map((r) => (
          <li key={r.id} className="px-3 py-2 text-sm">
            <span className="font-medium">
              {formatMeterValue(r.value)} {meter.unit}
            </span>
            {r.kind === 'RESET' ? (
              <span className="block text-muted-foreground">Reset: {r.reason}</span>
            ) : (
              r.seq > 1 &&
              r.delta !== '0.00' && (
                <span className="block text-muted-foreground">
                  +{formatMeterValue(r.delta)} {meter.unit}
                </span>
              )
            )}
            <span className="block text-xs text-muted-foreground">{when(r.read_at)}</span>
          </li>
        ))}
      </ol>
      {loading && <p className="text-sm text-muted-foreground">Memuat…</p>}
      {next !== null && !loading && (
        <Button type="button" variant="outline" size="sm" onClick={() => void more(next)}>
          Muat lagi
        </Button>
      )}
    </div>
  )
}

type Mode = 'idle' | 'record' | 'reset' | 'history'

function MeterCard({ token, assetId, meter, canManage, onChanged }: { token: string; assetId: string; meter: Meter; canManage: boolean; onChanged: () => void }) {
  const [mode, setMode] = useState<Mode>('idle')
  const [value, setValue] = useState('')
  const [reason, setReason] = useState('')
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState('')

  const open = (m: Mode) => {
    setMode(mode === m ? 'idle' : m)
    setValue('')
    setReason('')
    setFields({})
    setError(null)
    setNotice('')
  }

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    const v = value.trim()
    const problems: Record<string, string> = {}
    if (!meterValuePattern.test(v)) problems.value = meterFieldMessage('value', 'invalid') ?? ''
    if (mode === 'reset' && reason.trim().length < 3) problems.reason = meterFieldMessage('reason', reason.trim() ? 'too_short' : 'required') ?? ''
    setFields(problems)
    setError(null)
    if (Object.keys(problems).length > 0) return
    setBusy(true)
    try {
      if (mode === 'reset') await meterApi.reset(token, assetId, meter.id, v, reason.trim())
      else await meterApi.record(token, assetId, meter.id, v)
      const wasReset = mode === 'reset'
      setMode('idle')
      setValue('')
      setReason('')
      setNotice(wasReset ? 'Meter direset.' : 'Pembacaan dicatat.')
      onChanged()
    } catch (err) {
      const f = fieldProblems(err)
      setFields(f)
      setError(Object.keys(f).length > 0 ? null : meterMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const latest = meter.latest
  return (
    <li className="space-y-2 px-3 py-2 text-sm">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <p className="font-medium">{meter.name}</p>
          {latest ? (
            <p>
              <span className="text-base font-semibold">{formatMeterValue(latest.value)}</span> {meter.unit}
              <span className="block text-xs text-muted-foreground">Dibaca {when(latest.read_at)}</span>
            </p>
          ) : (
            <p className="text-muted-foreground">Belum ada pembacaan ({meter.unit}).</p>
          )}
        </div>
        <div className="flex shrink-0 gap-1">
          {canManage && (
            <Button type="button" variant="outline" size="sm" aria-haspopup="dialog" onClick={() => open('record')}>
              <Plus aria-hidden="true" /> Catat
            </Button>
          )}
          {canManage && latest && (
            <Button type="button" variant="ghost" size="sm" aria-haspopup="dialog" onClick={() => open('reset')}>
              <RotateCcw aria-hidden="true" /> Reset
            </Button>
          )}
          {latest && (
            <Button type="button" variant="ghost" size="sm" aria-expanded={mode === 'history'} onClick={() => open('history')}>
              <History aria-hidden="true" /> Riwayat
            </Button>
          )}
        </div>
      </div>
      <p role="status" className="text-muted-foreground">
        {notice}
      </p>
      {error && mode === 'idle' && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
      <FormDialog open={mode === 'record' || mode === 'reset'} title={mode === 'reset' ? `Reset meter ${meter.name}` : `Catat pembacaan ${meter.name}`} onClose={() => open(mode)}>
        <form onSubmit={(e) => void submit(e)} noValidate className="space-y-3">
          {mode === 'reset' && (
            <p className="text-muted-foreground">
              Reset dipakai kalau meternya diganti atau kembali ke nol. Pembacaan lama tetap tersimpan, dan pemakaian dihitung lagi dari nilai baru.
            </p>
          )}
          <Field label={mode === 'reset' ? `Nilai baru (${meter.unit})` : `Pembacaan (${meter.unit})`} error={fields.value ?? fields.read_at}>
            {(p) => <input {...p} inputMode="decimal" autoComplete="off" className={inputClass} value={value} onChange={(e) => setValue(e.target.value)} />}
          </Field>
          {mode === 'reset' && (
            <Field label="Alasan reset" error={fields.reason}>
              {(p) => <input {...p} autoComplete="off" maxLength={200} className={inputClass} value={reason} onChange={(e) => setReason(e.target.value)} />}
            </Field>
          )}
          {error && (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          )}
          <div className="flex gap-2">
            <Button type="submit" disabled={busy}>
              {busy ? 'Menyimpan…' : mode === 'reset' ? 'Reset meter' : 'Simpan pembacaan'}
            </Button>
            <Button type="button" variant="outline" onClick={() => open(mode)}>
              Batal
            </Button>
          </div>
        </form>
      </FormDialog>
      {mode === 'history' && <Readings key={latest?.id} token={token} assetId={assetId} meter={meter} />}
    </li>
  )
}

function AddMeter({ token, assetId, onDone, onCancel }: { token: string; assetId: string; onDone: () => void; onCancel: () => void }) {
  const [name, setName] = useState('')
  const [unit, setUnit] = useState('')
  const [initial, setInitial] = useState('')
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    const problems: Record<string, string> = {}
    if (!name.trim()) problems.name = 'Wajib diisi.'
    if (!unit.trim()) problems.unit = 'Wajib diisi.'
    if (initial.trim() && !meterValuePattern.test(initial.trim())) problems.initial_value = meterFieldMessage('initial_value', 'invalid') ?? ''
    setFields(problems)
    setError(null)
    if (Object.keys(problems).length > 0) return
    setBusy(true)
    try {
      await meterApi.create(token, assetId, { name: name.trim(), unit: unit.trim(), ...(initial.trim() ? { initial_value: initial.trim() } : {}) })
      onDone()
    } catch (err) {
      const f = fieldProblems(err)
      setFields(f)
      setError(Object.keys(f).length > 0 ? null : meterMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form onSubmit={(e) => void submit(e)} noValidate className="space-y-3">
      <Field label="Nama meter (mis. Jam operasi, Odometer)" error={fields.name}>
        {(p) => <input {...p} autoComplete="off" maxLength={60} className={inputClass} value={name} onChange={(e) => setName(e.target.value)} />}
      </Field>
      <Field label="Satuan (mis. jam, km)" error={fields.unit}>
        {(p) => <input {...p} autoComplete="off" maxLength={12} className={inputClass} value={unit} onChange={(e) => setUnit(e.target.value)} />}
      </Field>
      <Field label="Nilai awal (boleh kosong)" error={fields.initial_value}>
        {(p) => <input {...p} inputMode="decimal" autoComplete="off" className={inputClass} value={initial} onChange={(e) => setInitial(e.target.value)} />}
      </Field>
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      <div className="flex gap-2">
        <Button type="submit" disabled={busy}>
          {busy ? 'Menyimpan…' : 'Simpan meter'}
        </Button>
        <Button type="button" variant="outline" onClick={onCancel}>
          Batal
        </Button>
      </div>
    </form>
  )
}

interface Props {
  token: string
  assetId: string
  canManage: boolean
}

/** Meters of one asset (operating hours, km) with their latest reading and the readings log. */
export function MetersSection({ token, assetId, canManage }: Props) {
  const [items, setItems] = useState<Meter[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [reload, setReload] = useState(0)
  const [adding, setAdding] = useState(false)
  const headingId = useId()

  useEffect(() => {
    const ctrl = new AbortController()
    meterApi
      .list(token, assetId, ctrl.signal)
      .then((list) => {
        setItems(list)
        setError(null)
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setError(assetErrorMessage(err))
      })
    return () => ctrl.abort()
  }, [token, assetId, reload])

  const changed = useCallback(() => setReload((n) => n + 1), [])

  return (
    <section aria-labelledby={headingId} className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 id={headingId} className="font-medium">
          Meter
        </h3>
        {canManage && (
          <Button type="button" variant="outline" size="sm" aria-haspopup="dialog" onClick={() => setAdding(true)}>
            <Plus aria-hidden="true" /> Tambah meter
          </Button>
        )}
      </div>
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      <FormDialog open={adding && canManage} title="Tambah meter" onClose={() => setAdding(false)}>
        <AddMeter
          token={token}
          assetId={assetId}
          onCancel={() => setAdding(false)}
          onDone={() => {
            setAdding(false)
            changed()
          }}
        />
      </FormDialog>
      {items === null && !error && <p className="text-sm text-muted-foreground">Memuat…</p>}
      {items?.length === 0 && <p className="text-sm text-muted-foreground">Belum ada meter.</p>}
      {items && items.length > 0 && (
        <ul className="divide-y rounded-md border bg-background">
          {items.map((m) => (
            <MeterCard key={m.id} token={token} assetId={assetId} meter={m} canManage={canManage} onChanged={changed} />
          ))}
        </ul>
      )}
    </section>
  )
}
