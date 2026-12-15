import { useCallback, useEffect, useId, useRef, useState } from 'react'
import { History, Plus, RotateCcw } from 'lucide-react'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { FieldRequirement, Label } from '@/components/ui/label'
import { useToast } from '@/components/ui/toast'
import { useT, type Locale } from '@/i18n'
import { ApiError } from '@/org/api'

import {
  assetErrorMessage,
  formatMeterValue,
  meterApi,
  meterErrorText,
  meterFieldMessage,
  meterValuePattern,
  type Meter,
  type MeterReading,
} from './api'

const when = (iso: string, locale: Locale) =>
  new Date(iso).toLocaleString(locale === 'en' ? 'en-US' : 'id-ID', { dateStyle: 'medium', timeStyle: 'short' })

function meterMessage(err: unknown, locale: Locale): string {
  if (err instanceof ApiError) {
    const specific = meterErrorText(err.code, locale)
    if (specific) return specific
  }
  return assetErrorMessage(err, locale)
}

/** Field problems of a rejected form, in words; empty when the error is not about fields. */
function fieldProblems(err: unknown, locale: Locale): Record<string, string> {
  const out: Record<string, string> = {}
  if (err instanceof ApiError && err.code === 'validation_failed') {
    for (const [field, code] of Object.entries(err.fields)) {
      const text = meterFieldMessage(field, code, locale)
      if (text) out[field] = text
    }
  }
  return out
}

function Field({
  label,
  required,
  error,
  children,
}: {
  label: string
  required?: boolean
  error?: string
  children: (props: { id: string; 'aria-invalid': boolean; 'aria-describedby'?: string; 'aria-required'?: boolean }) => React.ReactNode
}) {
  const id = useId()
  const errId = `${id}-err`
  return (
    <div className="space-y-1">
      <Label htmlFor={id}>
        {label}
        <FieldRequirement required={required} />
      </Label>
      {children({
        id,
        'aria-invalid': Boolean(error),
        'aria-describedby': error ? errId : undefined,
        'aria-required': required ? true : undefined,
      })}
      {error && (
        <p id={errId} role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
    </div>
  )
}

function Readings({ getToken, assetId, meter }: { getToken: () => string; assetId: string; meter: Meter }) {
  const { locale, t, l } = useT()
  const [items, setItems] = useState<MeterReading[]>([])
  const [next, setNext] = useState<number | null>(null)
  const [error, setError] = useState<unknown>(null)
  const [loading, setLoading] = useState(true)
  const genRef = useRef(0)
  const moreCtrlRef = useRef<AbortController | null>(null)

  // Remounted by the card whenever the meter's latest reading changes.
  useEffect(() => {
    const gen = ++genRef.current
    moreCtrlRef.current?.abort()
    const ctrl = new AbortController()
    meterApi
      .readings(getToken(), assetId, meter.id, null, ctrl.signal)
      .then((p) => {
        if (genRef.current !== gen) return
        setItems(p.items)
        setNext(p.next_cursor)
        setError(null)
        setLoading(false)
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        if (genRef.current !== gen) return
        setError(err)
        setLoading(false)
      })
    return () => {
      ctrl.abort()
      moreCtrlRef.current?.abort()
    }
  }, [getToken, assetId, meter.id])

  const more = async (cursor: number) => {
    const gen = genRef.current
    moreCtrlRef.current?.abort()
    const ctrl = new AbortController()
    moreCtrlRef.current = ctrl
    setLoading(true)
    try {
      const p = await meterApi.readings(getToken(), assetId, meter.id, cursor, ctrl.signal)
      if (genRef.current !== gen) return
      setItems((cur) => [...cur, ...p.items])
      setNext(p.next_cursor)
      setError(null)
    } catch (err) {
      if (err instanceof DOMException && err.name === 'AbortError') return
      if (genRef.current !== gen) return
      setError(err)
    } finally {
      if (genRef.current === gen) setLoading(false)
    }
  }

  return (
    <div className="space-y-2">
      {error !== null && (
        <p role="alert" className="text-sm text-destructive">
          {assetErrorMessage(error, locale)}
        </p>
      )}
      <ol
        className="divide-y divide-border rounded-lg border border-border bg-card"
        aria-label={l(`Riwayat pembacaan ${meter.name}`, `Reading history for ${meter.name}`)}
      >
        {items.map((r) => (
          <li key={r.id} className="px-3.5 py-2.5 text-sm">
            <span className="font-mono font-semibold tabular-nums">
              {formatMeterValue(r.value, locale)} {meter.unit}
            </span>
            {r.kind === 'RESET' ? (
              <span className="block text-muted-foreground">Reset: {r.reason}</span>
            ) : (
              r.seq > 1 &&
              r.delta !== '0.00' && (
                <span className="block font-mono text-xs text-muted-foreground tabular-nums">
                  +{formatMeterValue(r.delta, locale)} {meter.unit}
                </span>
              )
            )}
            <span className="block font-mono text-xs text-muted-foreground tabular-nums">{when(r.read_at, locale)}</span>
          </li>
        ))}
      </ol>
      {loading && <p className="text-sm text-muted-foreground">{t('common.loading')}</p>}
      {next !== null && !loading && (
        <Button type="button" variant="outline" size="sm" onClick={() => void more(next)}>
          {l('Muat lagi', 'Load more')}
        </Button>
      )}
    </div>
  )
}

type DialogMode = 'record' | 'reset' | null

function MeterCard({ getToken, assetId, meter, canManage, onChanged }: { getToken: () => string; assetId: string; meter: Meter; canManage: boolean; onChanged: () => void }) {
  const { locale, t, l } = useT()
  const [dialogMode, setDialogMode] = useState<DialogMode>(null)
  const [showHistory, setShowHistory] = useState(false)
  const [value, setValue] = useState('')
  const [reason, setReason] = useState('')
  const [fields, setFields] = useState<Record<string, string>>({})
  const [focusTick, setFocusTick] = useState(0)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const formRef = useRef<HTMLFormElement>(null)
  const { toast } = useToast()

  useEffect(() => {
    if (focusTick === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [focusTick])

  const clearField = (...keys: string[]) => {
    setFields((prev) => {
      if (!keys.some((k) => prev[k])) return prev
      const next = { ...prev }
      for (const k of keys) delete next[k]
      return next
    })
  }

  const openDialog = (m: 'record' | 'reset') => {
    setDialogMode(m)
    setValue('')
    setReason('')
    setFields({})
    setError(null)
  }

  const closeDialog = () => {
    setDialogMode(null)
    setValue('')
    setReason('')
    setFields({})
    setError(null)
  }

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!dialogMode) return
    const v = value.trim()
    const problems: Record<string, string> = {}
    if (!v) problems.value = meterFieldMessage('value', 'required', locale) ?? ''
    else if (!meterValuePattern.test(v)) problems.value = meterFieldMessage('value', 'invalid', locale) ?? ''
    if (dialogMode === 'reset' && reason.trim().length < 3) {
      problems.reason = meterFieldMessage('reason', reason.trim() ? 'too_short' : 'required', locale) ?? ''
    }
    setFields(problems)
    setError(null)
    if (Object.keys(problems).length > 0) {
      setFocusTick((n) => n + 1)
      return
    }
    setBusy(true)
    try {
      const wasReset = dialogMode === 'reset'
      if (wasReset) await meterApi.reset(getToken(), assetId, meter.id, v, reason.trim())
      else await meterApi.record(getToken(), assetId, meter.id, v)
      closeDialog()
      toast({
        title: wasReset ? l('Meter direset.', 'Meter reset.') : l('Pembacaan dicatat.', 'Reading recorded.'),
        description: `${meter.name}: ${formatMeterValue(v, locale)} ${meter.unit}`,
        variant: 'success',
      })
      onChanged()
    } catch (err) {
      const f = fieldProblems(err, locale)
      const hasFields = Object.keys(f).length > 0
      const msg = hasFields ? Object.values(f)[0] : meterMessage(err, locale)
      setFields(f)
      if (hasFields) setFocusTick((n) => n + 1)
      setError(hasFields ? null : meterMessage(err, locale))
      toast({
        title: dialogMode === 'reset' ? l('Gagal mereset meter', 'Failed to reset meter') : l('Gagal mencatat pembacaan', 'Failed to record reading'),
        description: msg,
        variant: 'danger',
      })
    } finally {
      setBusy(false)
    }
  }

  const latest = meter.latest
  return (
    <li className="space-y-2.5 px-3.5 py-3 text-sm">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <p className="font-medium text-foreground">{meter.name}</p>
          {latest ? (
            <p>
              <span className="font-mono text-base font-semibold tabular-nums">{formatMeterValue(latest.value, locale)}</span>{' '}
              <span className="text-muted-foreground">{meter.unit}</span>
              <span className="block font-mono text-xs text-muted-foreground tabular-nums">
                {l(`Dibaca ${when(latest.read_at, locale)}`, `Read ${when(latest.read_at, locale)}`)}
              </span>
            </p>
          ) : (
            <p className="text-muted-foreground">
              {l(`Belum ada pembacaan (${meter.unit}).`, `No readings yet (${meter.unit}).`)}
            </p>
          )}
        </div>
        <div className="flex shrink-0 gap-1">
          {canManage && (
            <Button type="button" variant="outline" size="sm" onClick={() => openDialog('record')}>
              <Plus aria-hidden="true" /> {l('Catat', 'Record')}
            </Button>
          )}
          {canManage && latest && (
            <Button type="button" variant="ghost" size="sm" onClick={() => openDialog('reset')}>
              <RotateCcw aria-hidden="true" /> {t('common.reset')}
            </Button>
          )}
          {latest && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              aria-expanded={showHistory}
              onClick={() => setShowHistory((v) => !v)}
            >
              <History aria-hidden="true" /> {t('assets.tab.history')}
            </Button>
          )}
        </div>
      </div>
      {showHistory && <Readings key={latest?.id} getToken={getToken} assetId={assetId} meter={meter} />}

      <Dialog open={dialogMode !== null} onOpenChange={(isOpen) => { if (!isOpen && !busy) closeDialog() }}>
        <DialogContent className="sm:max-w-2xl max-h-[90dvh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>
              {dialogMode === 'reset'
                ? l(`Reset meter — ${meter.name}`, `Reset meter — ${meter.name}`)
                : l(`Catat pembacaan — ${meter.name}`, `Record reading — ${meter.name}`)}
            </DialogTitle>
            <DialogDescription>
              {dialogMode === 'reset'
                ? l(
                    'Reset dipakai kalau meternya diganti atau kembali ke nol. Pembacaan lama tetap tersimpan, dan pemakaian dihitung lagi dari nilai baru.',
                    'Use reset when a meter is replaced or rolls over to zero. Past readings are kept, and usage resumes from the new value.',
                  )
                : l(
                    `Masukkan nilai pembacaan terbaru dalam satuan ${meter.unit}.`,
                    `Enter the latest reading value in ${meter.unit}.`,
                  )}
            </DialogDescription>
          </DialogHeader>
          <form ref={formRef} onSubmit={(e) => void submit(e)} noValidate className="space-y-3">
            <Field
              label={
                dialogMode === 'reset'
                  ? l(`Nilai baru (${meter.unit})`, `New value (${meter.unit})`)
                  : l(`Pembacaan (${meter.unit})`, `Reading (${meter.unit})`)
              }
              required
              error={fields.value ?? fields.read_at}
            >
              {(p) => (
                <Input
                  {...p}
                  inputMode="decimal"
                  autoComplete="off"
                  className="bg-card font-mono tabular-nums"
                  value={value}
                  onChange={(e) => {
                    setValue(e.target.value)
                    clearField('value', 'read_at')
                    if (error) setError(null)
                  }}
                />
              )}
            </Field>
            {dialogMode === 'reset' && (
              <Field label={l('Alasan reset', 'Reset reason')} required error={fields.reason}>
                {(p) => (
                  <Input
                    {...p}
                    autoComplete="off"
                    maxLength={200}
                    className="bg-card"
                    value={reason}
                    onChange={(e) => {
                      setReason(e.target.value)
                      clearField('reason')
                      if (error) setError(null)
                    }}
                  />
                )}
              </Field>
            )}
            {error && (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            )}
            <div className="flex justify-end gap-2 pt-1">
              <Button type="button" variant="outline" size="sm" disabled={busy} onClick={closeDialog}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" size="sm" disabled={busy}>
                {busy
                  ? t('common.saving')
                  : dialogMode === 'reset'
                    ? l('Reset meter', 'Reset meter')
                    : l('Simpan pembacaan', 'Save reading')}
              </Button>
            </div>
          </form>
        </DialogContent>
      </Dialog>
    </li>
  )
}

function AddMeter({
  getToken,
  assetId,
  onDone,
  onCancel,
}: {
  getToken: () => string
  assetId: string
  onDone: () => void
  onCancel: () => void
}) {
  const { locale, t, l } = useT()
  const [name, setName] = useState('')
  const [unit, setUnit] = useState('')
  const [initial, setInitial] = useState('')
  const [fields, setFields] = useState<Record<string, string>>({})
  const [focusTick, setFocusTick] = useState(0)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const formRef = useRef<HTMLFormElement>(null)
  const { toast } = useToast()

  useEffect(() => {
    if (focusTick === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [focusTick])

  const clearField = (...keys: string[]) => {
    setFields((prev) => {
      if (!keys.some((k) => prev[k])) return prev
      const next = { ...prev }
      for (const k of keys) delete next[k]
      return next
    })
  }

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    const problems: Record<string, string> = {}
    if (!name.trim()) problems.name = l('Wajib diisi.', 'Required.')
    if (!unit.trim()) problems.unit = l('Wajib diisi.', 'Required.')
    if (initial.trim() && !meterValuePattern.test(initial.trim())) {
      problems.initial_value = meterFieldMessage('initial_value', 'invalid', locale) ?? ''
    }
    setFields(problems)
    setError(null)
    if (Object.keys(problems).length > 0) {
      setFocusTick((n) => n + 1)
      return
    }
    setBusy(true)
    try {
      await meterApi.create(getToken(), assetId, { name: name.trim(), unit: unit.trim(), ...(initial.trim() ? { initial_value: initial.trim() } : {}) })
      toast({
        title: l('Meter berhasil ditambahkan', 'Meter added'),
        description: `${name.trim()} (${unit.trim()})`,
        variant: 'success',
      })
      onDone()
    } catch (err) {
      const f = fieldProblems(err, locale)
      const hasFields = Object.keys(f).length > 0
      const msg = hasFields ? Object.values(f)[0] : meterMessage(err, locale)
      setFields(f)
      if (hasFields) setFocusTick((n) => n + 1)
      setError(hasFields ? null : meterMessage(err, locale))
      toast({
        title: l('Gagal menambahkan meter', 'Failed to add meter'),
        description: msg,
        variant: 'danger',
      })
    } finally {
      setBusy(false)
    }
  }

  return (
    <form ref={formRef} onSubmit={(e) => void submit(e)} noValidate className="space-y-3">
      <Field label={l('Nama meter (mis. Jam operasi, Odometer)', 'Meter name (e.g. Operating hours, Odometer)')} required error={fields.name}>
        {(p) => (
          <Input
            {...p}
            autoComplete="off"
            maxLength={60}
            className="bg-card"
            value={name}
            onChange={(e) => {
              setName(e.target.value)
              clearField('name')
              if (error) setError(null)
            }}
          />
        )}
      </Field>
      <Field label={l('Satuan (mis. jam, km)', 'Unit (e.g. hrs, km)')} required error={fields.unit}>
        {(p) => (
          <Input
            {...p}
            autoComplete="off"
            maxLength={12}
            className="bg-card"
            value={unit}
            onChange={(e) => {
              setUnit(e.target.value)
              clearField('unit')
              if (error) setError(null)
            }}
          />
        )}
      </Field>
      <Field label={l('Nilai awal', 'Initial value')} error={fields.initial_value}>
        {(p) => (
          <Input
            {...p}
            inputMode="decimal"
            autoComplete="off"
            className="bg-card font-mono tabular-nums"
            value={initial}
            onChange={(e) => {
              setInitial(e.target.value)
              clearField('initial_value')
              if (error) setError(null)
            }}
          />
        )}
      </Field>
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      <div className="flex justify-end gap-2 pt-1">
        <Button type="button" variant="outline" size="sm" disabled={busy} onClick={onCancel}>
          {t('common.cancel')}
        </Button>
        <Button type="submit" size="sm" disabled={busy}>
          {busy ? t('common.saving') : l('Simpan meter', 'Save meter')}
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
  const { locale, t, l } = useT()
  const tokenRef = useRef(token)
  useEffect(() => {
    tokenRef.current = token
  }, [token])
  const getToken = useCallback(() => tokenRef.current, [])

  const [items, setItems] = useState<Meter[] | null>(null)
  const [error, setError] = useState<unknown>(null)
  const [reload, setReload] = useState(0)
  const [adding, setAdding] = useState(false)
  const headingId = useId()

  useEffect(() => {
    const ctrl = new AbortController()
    meterApi
      .list(getToken(), assetId, ctrl.signal)
      .then((list) => {
        setItems(list)
        setError(null)
      })
      .catch((err: unknown) => {
        if (err instanceof DOMException && err.name === 'AbortError') return
        setError(err)
      })
    return () => ctrl.abort()
  }, [getToken, assetId, reload])

  const changed = useCallback(() => setReload((n) => n + 1), [])

  return (
    <section aria-labelledby={headingId} className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 id={headingId} className="font-medium">
          {t('assets.tab.meters')}
        </h3>
        {canManage && (
          <Button type="button" variant="outline" size="sm" onClick={() => setAdding(true)}>
            <Plus aria-hidden="true" /> {l('Tambah meter', 'Add meter')}
          </Button>
        )}
      </div>
      {error !== null && (
        <p role="alert" className="text-sm text-destructive">
          {assetErrorMessage(error, locale)}
        </p>
      )}
      {items === null && error === null && <p className="text-sm text-muted-foreground">{t('common.loading')}</p>}
      {items?.length === 0 && <p className="text-sm text-muted-foreground">{l('Belum ada meter.', 'No meters yet.')}</p>}
      {items && items.length > 0 && (
        <ul className="divide-y divide-border rounded-lg border border-border bg-card">
          {items.map((m) => (
            <MeterCard key={m.id} getToken={getToken} assetId={assetId} meter={m} canManage={canManage} onChanged={changed} />
          ))}
        </ul>
      )}

      <Dialog open={adding && canManage} onOpenChange={setAdding}>
        <DialogContent className="sm:max-w-2xl max-h-[90dvh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>{l('Tambah meter', 'Add meter')}</DialogTitle>
            <DialogDescription>
              {l('Tambahkan meter baru untuk mencatat pemakaian aset ini.', 'Add a new meter to track usage for this asset.')}
            </DialogDescription>
          </DialogHeader>
          {adding && canManage && (
            <AddMeter
              getToken={getToken}
              assetId={assetId}
              onCancel={() => setAdding(false)}
              onDone={() => {
                setAdding(false)
                changed()
              }}
            />
          )}
        </DialogContent>
      </Dialog>
    </section>
  )
}
