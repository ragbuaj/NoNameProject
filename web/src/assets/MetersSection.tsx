import { useCallback, useEffect, useId, useRef, useState } from 'react'
import { Gauge, History, Plus, RotateCcw } from 'lucide-react'

import { FormModal } from '@/components/FormModal'
import { StatusPill } from '@/components/StatusPill'
import { Button } from '@/components/ui/button'
import { ApiError } from '@/org/api'
import { inputClass } from '@/org/form'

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
      <label htmlFor={id} className="text-xs font-semibold text-ink-secondary">
        {label}
      </label>
      {children({ id, 'aria-invalid': Boolean(error), 'aria-describedby': error ? errId : undefined })}
      {error && (
        <p id={errId} role="alert" className="text-xs font-medium text-destructive">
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
  const moreCtrlRef = useRef<AbortController | null>(null)

  // Remounted by the card whenever the meter's latest reading changes.
  useEffect(() => {
    const ctrl = new AbortController()
    meterApi
      .readings(token, assetId, meter.id, null, ctrl.signal)
      .then((p) => {
        setItems(p.items)
        setNext(p.next_cursor)
        setError(null)
        setLoading(false)
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setError(assetErrorMessage(err))
        setLoading(false)
      })
    return () => {
      ctrl.abort()
      moreCtrlRef.current?.abort()
    }
  }, [token, assetId, meter.id])

  const more = async (cursor: number) => {
    moreCtrlRef.current?.abort()
    const ctrl = new AbortController()
    moreCtrlRef.current = ctrl
    setLoading(true)
    try {
      const p = await meterApi.readings(token, assetId, meter.id, cursor, ctrl.signal)
      if (ctrl.signal.aborted) return
      setItems((cur) => [...cur, ...p.items])
      setNext(p.next_cursor)
      setError(null)
    } catch (err) {
      if (err instanceof DOMException && err.name === 'AbortError') return
      setError(assetErrorMessage(err))
    } finally {
      if (!ctrl.signal.aborted) setLoading(false)
    }
  }

  return (
    <div className="space-y-2 border-t border-border pt-3">
      {error && (
        <p role="alert" className="rounded-[10px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-xs font-medium text-destructive">
          {error}
        </p>
      )}
      <ol className="divide-y divide-border rounded-[12px] border border-border bg-surface" aria-label={`Riwayat pembacaan ${meter.name}`}>
        {items.map((r) => (
          <li key={r.id} className="flex flex-wrap items-start justify-between gap-2 px-3.5 py-2.5 text-sm">
            <div className="space-y-0.5">
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-mono font-semibold text-ink">
                  {formatMeterValue(r.value)} {meter.unit}
                </span>
                {r.kind === 'RESET' && <StatusPill tone="warning">Reset</StatusPill>}
              </div>
              {r.kind === 'RESET' ? (
                <span className="block text-xs font-medium text-ink-secondary">Reset: {r.reason}</span>
              ) : (
                r.seq > 1 &&
                r.delta !== '0.00' && (
                  <span className="block font-mono text-xs font-medium text-tone-success-fg">
                    +{formatMeterValue(r.delta)} {meter.unit}
                  </span>
                )
              )}
            </div>
            <span className="font-mono text-[11px] font-medium text-ink-muted">{when(r.read_at)}</span>
          </li>
        ))}
      </ol>
      {loading && <p className="text-xs font-medium text-ink-muted">Memuat…</p>}
      {next !== null && !loading && (
        <Button type="button" variant="outline" size="sm" onClick={() => void more(next)}>
          Muat lagi
        </Button>
      )}
    </div>
  )
}

type ModalMode = 'record' | 'reset' | null

function MeterCard({
  token,
  assetId,
  meter,
  canManage,
  onChanged,
}: {
  token: string
  assetId: string
  meter: Meter
  canManage: boolean
  onChanged: () => void
}) {
  const [modalMode, setModalMode] = useState<ModalMode>(null)
  const [historyOpen, setHistoryOpen] = useState(false)
  const [value, setValue] = useState('')
  const [reason, setReason] = useState('')
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState('')
  const formId = useId()

  const openModal = (m: 'record' | 'reset') => {
    setModalMode(m)
    setValue('')
    setReason('')
    setFields({})
    setError(null)
    setNotice('')
  }

  const closeModal = () => {
    if (busy) return
    setModalMode(null)
    setValue('')
    setReason('')
    setFields({})
    setError(null)
  }

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (busy || !modalMode) return
    const v = value.trim()
    const problems: Record<string, string> = {}
    if (!meterValuePattern.test(v)) problems.value = meterFieldMessage('value', 'invalid') ?? ''
    if (modalMode === 'reset' && reason.trim().length < 3) {
      problems.reason = meterFieldMessage('reason', reason.trim() ? 'too_short' : 'required') ?? ''
    }
    setFields(problems)
    setError(null)
    if (Object.keys(problems).length > 0) return
    setBusy(true)
    try {
      if (modalMode === 'reset') await meterApi.reset(token, assetId, meter.id, v, reason.trim())
      else await meterApi.record(token, assetId, meter.id, v)
      const wasReset = modalMode === 'reset'
      setModalMode(null)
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
  const isReset = modalMode === 'reset'
  return (
    <li className="space-y-3 rounded-[14px] border border-border bg-canvas/40 p-4 text-sm">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="space-y-1">
          <div className="flex items-center gap-2">
            <Gauge className="size-4 text-primary" aria-hidden="true" />
            <p className="font-bold text-ink">{meter.name}</p>
          </div>
          {latest ? (
            <div className="space-y-0.5">
              <p className="flex flex-wrap items-baseline gap-1.5">
                <span className="font-mono text-2xl font-semibold tracking-tight text-ink">{formatMeterValue(latest.value)}</span>
                <span className="text-[13px] font-semibold text-ink-secondary">{meter.unit}</span>
              </p>
              <p className="font-mono text-[11px] font-medium text-ink-muted">Dibaca {when(latest.read_at)}</p>
            </div>
          ) : (
            <p className="text-xs font-medium text-ink-muted">Belum ada pembacaan ({meter.unit}).</p>
          )}
        </div>
        <div className="flex shrink-0 flex-wrap gap-1.5">
          {canManage && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="min-h-11 md:min-h-9"
              aria-haspopup="dialog"
              onClick={() => openModal('record')}
            >
              <Plus aria-hidden="true" /> Catat
            </Button>
          )}
          {canManage && latest && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="min-h-11 md:min-h-9"
              aria-haspopup="dialog"
              onClick={() => openModal('reset')}
            >
              <RotateCcw aria-hidden="true" /> Reset
            </Button>
          )}
          {latest && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="min-h-11 md:min-h-9"
              aria-expanded={historyOpen}
              onClick={() => setHistoryOpen((v) => !v)}
            >
              <History aria-hidden="true" /> Riwayat
            </Button>
          )}
        </div>
      </div>

      {notice && (
        <p role="status" className="text-xs font-semibold text-tone-success-fg">
          {notice}
        </p>
      )}

      <FormModal
        open={modalMode !== null}
        title={isReset ? `Reset meter · ${meter.name}` : `Catat pembacaan · ${meter.name}`}
        description={
          isReset
            ? 'Reset dipakai kalau meternya diganti atau kembali ke nol. Pembacaan lama tetap tersimpan, dan pemakaian dihitung lagi dari nilai baru.'
            : `Masukkan angka pembacaan terbaru dalam satuan ${meter.unit}.`
        }
        onClose={closeModal}
        footer={
          <>
            <Button type="button" variant="outline" size="sm" disabled={busy} onClick={closeModal}>
              Batal
            </Button>
            <Button type="submit" form={formId} size="sm" disabled={busy}>
              {busy ? 'Menyimpan…' : isReset ? 'Reset meter' : 'Simpan pembacaan'}
            </Button>
          </>
        }
      >
        <form id={formId} onSubmit={(e) => void submit(e)} noValidate className="space-y-3">
          {error && (
            <p role="alert" className="rounded-[10px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-xs font-medium text-destructive">
              {error}
            </p>
          )}
          <Field label={isReset ? `Nilai baru (${meter.unit})` : `Pembacaan (${meter.unit})`} error={fields.value ?? fields.read_at}>
            {(p) => <input {...p} inputMode="decimal" autoComplete="off" className={inputClass} value={value} onChange={(e) => setValue(e.target.value)} />}
          </Field>
          {isReset && (
            <Field label="Alasan reset" error={fields.reason}>
              {(p) => <input {...p} autoComplete="off" maxLength={200} className={inputClass} value={reason} onChange={(e) => setReason(e.target.value)} />}
            </Field>
          )}
        </form>
      </FormModal>

      {historyOpen && <Readings key={latest?.id} token={token} assetId={assetId} meter={meter} />}
    </li>
  )
}

function AddMeterModal({
  open,
  token,
  assetId,
  onClose,
  onDone,
}: {
  open: boolean
  token: string
  assetId: string
  onClose: () => void
  onDone: () => void
}) {
  const [name, setName] = useState('')
  const [unit, setUnit] = useState('')
  const [initial, setInitial] = useState('')
  const [fields, setFields] = useState<Record<string, string>>({})
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const formId = useId()

  const reset = () => {
    setName('')
    setUnit('')
    setInitial('')
    setFields({})
    setError(null)
  }

  const handleClose = () => {
    if (busy) return
    reset()
    onClose()
  }

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (busy) return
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
      reset()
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
    <FormModal
      open={open}
      title="Tambah meter"
      description="Tambahkan meter kumulatif seperti jam operasi atau odometer untuk aset ini."
      onClose={handleClose}
      footer={
        <>
          <Button type="button" variant="outline" size="sm" disabled={busy} onClick={handleClose}>
            Batal
          </Button>
          <Button type="submit" form={formId} size="sm" disabled={busy}>
            {busy ? 'Menyimpan…' : 'Simpan meter'}
          </Button>
        </>
      }
    >
      <form id={formId} onSubmit={(e) => void submit(e)} noValidate className="space-y-3">
        {error && (
          <p role="alert" className="rounded-[10px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-xs font-medium text-destructive">
            {error}
          </p>
        )}
        <Field label="Nama meter (mis. Jam operasi, Odometer)" error={fields.name}>
          {(p) => <input {...p} autoComplete="off" maxLength={60} className={inputClass} value={name} onChange={(e) => setName(e.target.value)} />}
        </Field>
        <Field label="Satuan (mis. jam, km)" error={fields.unit}>
          {(p) => <input {...p} autoComplete="off" maxLength={12} className={inputClass} value={unit} onChange={(e) => setUnit(e.target.value)} />}
        </Field>
        <Field label="Nilai awal (boleh kosong)" error={fields.initial_value}>
          {(p) => <input {...p} inputMode="decimal" autoComplete="off" className={inputClass} value={initial} onChange={(e) => setInitial(e.target.value)} />}
        </Field>
      </form>
    </FormModal>
  )
}

interface Props {
  token: string
  assetId: string
  canManage: boolean
}

/** Meters of an asset, with recording, reset and history. */
export function MetersSection({ token, assetId, canManage }: Props) {
  const [items, setItems] = useState<Meter[]>([])
  const [error, setError] = useState<string | null>(null)
  const [adding, setAdding] = useState(false)
  const [reload, setReload] = useState(0)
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

  const refresh = useCallback(() => setReload((n) => n + 1), [])

  return (
    <section aria-labelledby={headingId} className="space-y-4 rounded-[18px] border border-border bg-surface p-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2 id={headingId} className="text-[15px] font-bold text-ink">
            Meter Operasi
          </h2>
          <p className="text-xs font-medium text-ink-muted">Pembacaan kumulatif &amp; riwayat reset meter</p>
        </div>
        {canManage && (
          <Button type="button" variant="outline" size="sm" className="min-h-11 md:min-h-9" aria-haspopup="dialog" onClick={() => setAdding(true)}>
            <Plus aria-hidden="true" /> Tambah meter
          </Button>
        )}
      </div>

      <AddMeterModal
        open={adding}
        token={token}
        assetId={assetId}
        onClose={() => setAdding(false)}
        onDone={() => {
          setAdding(false)
          refresh()
        }}
      />

      {error && (
        <p role="alert" className="rounded-[11px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-sm font-medium text-destructive">
          {error}
        </p>
      )}

      {items.length === 0 ? (
        <div className="rounded-[14px] border border-dashed border-border bg-canvas/50 px-4 py-6 text-center">
          <p className="text-sm font-medium text-ink-muted">Belum ada meter.</p>
        </div>
      ) : (
        <ul className="space-y-3">
          {items.map((m) => (
            <MeterCard key={m.id} token={token} assetId={assetId} meter={m} canManage={canManage} onChanged={refresh} />
          ))}
        </ul>
      )}
    </section>
  )
}
