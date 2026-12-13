import { useCallback, useEffect, useId, useRef, useState, type FormEvent } from 'react'
import { Pencil, Plus } from 'lucide-react'

import { LoadStatus } from '@/components/load'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { FieldRequirement, Label } from '@/components/ui/label'
import { Separator } from '@/components/ui/separator'
import { formatStatusLabel, statusBadgeVariant } from '@/components/ui/status'
import { useToast } from '@/components/ui/toast'
import { useLoad } from '@/components/useLoad'
import { useT } from '@/i18n'
import { ApiError, type FieldErrors } from '@/org/api'

import { configApi, configErrorMessage, configFieldMessage, type Condition } from './api'

/** The asset condition list. The code is fixed once created; the rest can change. */
export function ConditionsSection({ getToken, canManage }: { getToken: () => string; canManage: boolean }) {
  const { locale, t, l } = useT()
  const fetcher = useCallback((signal: AbortSignal) => configApi.listConditions(getToken(), signal), [getToken])
  const [state, reload] = useLoad(fetcher)
  const [open, setOpen] = useState<{ seq: number; target: Condition | 'new' } | null>(null)
  const seqRef = useRef(0)

  const openForm = (target: Condition | 'new') => {
    seqRef.current += 1
    setOpen({ seq: seqRef.current, target })
  }

  const closeForm = () => {
    seqRef.current += 1
    setOpen(null)
  }

  const done = (seq: number) => {
    if (seqRef.current === seq) setOpen(null)
    reload()
  }

  return (
    <Card>
      <CardHeader className="border-b">
        <CardTitle>{l('Kondisi aset', 'Asset conditions')}</CardTitle>
        <CardDescription>
          {l(
            'Urut dari terbaik. Yang sudah dipakai aset tidak bisa dihapus, cukup dinonaktifkan.',
            'Ordered from best. Conditions already used by assets cannot be deleted, only deactivated.',
          )}
        </CardDescription>
        {canManage && (
          <CardAction>
            <Button size="sm" onClick={() => openForm('new')}>
              <Plus aria-hidden="true" />
              {l('Tambah kondisi', 'Add condition')}
            </Button>
          </CardAction>
        )}
      </CardHeader>
      <CardContent className="space-y-4">
        <LoadStatus state={state} onRetry={reload} />
        {state.kind === 'ok' && (
          <ul className="divide-y divide-[var(--border-subtle)] rounded-lg border border-border bg-background">
            {state.data.map((c) => (
              <li key={c.id} className="flex flex-wrap items-center gap-3 px-3.5 py-2.5 text-sm">
                <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-muted-foreground">{c.code}</code>
                <Badge variant={statusBadgeVariant(c.code)} dot>
                  {c.name}
                </Badge>
                <span className="font-mono text-xs text-muted-foreground tabular-nums">
                  {l(`tingkat ${c.severity}`, `level ${c.severity}`)}
                </span>
                {!c.is_active && (
                  <Badge variant={statusBadgeVariant('NONAKTIF')}>{formatStatusLabel('NONAKTIF', locale)}</Badge>
                )}
                {canManage && (
                  <Button
                    size="xs"
                    variant="outline"
                    className="ml-auto"
                    aria-label={l(`Ubah ${c.name}`, `Edit ${c.name}`)}
                    onClick={() => openForm(c)}
                  >
                    <Pencil className="size-3" aria-hidden="true" />
                    {t('common.edit')}
                  </Button>
                )}
              </li>
            ))}
          </ul>
        )}
        {open && (
          <ConditionForm
            key={open.seq}
            getToken={getToken}
            target={open.target}
            onDone={() => done(open.seq)}
            onCancel={closeForm}
          />
        )}
      </CardContent>
    </Card>
  )
}

const CODE_PATTERN = /^[A-Za-z0-9][A-Za-z0-9_-]*$/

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
  const { locale, t, l } = useT()
  const { toast } = useToast()
  const initial = target === 'new' ? null : target
  const [code, setCode] = useState(initial?.code ?? '')
  const [name, setName] = useState(initial?.name ?? '')
  const [severity, setSeverity] = useState(String(initial?.severity ?? 1))
  const [active, setActive] = useState(initial?.is_active ?? true)
  const [errors, setErrors] = useState<FieldErrors>({})
  const [focusErrorTick, setFocusErrorTick] = useState(0)
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const formRef = useRef<HTMLFormElement>(null)
  const ids = { code: useId(), name: useId(), severity: useId(), active: useId() }

  useEffect(() => {
    if (focusErrorTick === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [focusErrorTick])

  const clearField = (field: string) => {
    setErrors((prev) => {
      if (!prev[field]) return prev
      const next = { ...prev }
      delete next[field]
      return next
    })
  }

  const run = async (
    action: () => Promise<unknown>,
    labels: { successTitle: string; successDesc?: string; errorTitle: string },
  ) => {
    setBusy(true)
    setErrors({})
    setMessage(null)
    try {
      await action()
      toast({ title: labels.successTitle, description: labels.successDesc, variant: 'success' })
      onDone()
    } catch (err) {
      if (err instanceof ApiError) {
        setErrors(err.fields)
        if (Object.keys(err.fields).length > 0) setFocusErrorTick((n) => n + 1)
      }
      const msg = configErrorMessage(err, locale)
      setMessage(msg)
      toast({ title: labels.errorTitle, description: msg, variant: 'danger' })
      setBusy(false)
    }
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const local: FieldErrors = {}
    const trimmedCode = code.trim()
    if (!initial) {
      if (!trimmedCode) local.code = 'required'
      else if (!CODE_PATTERN.test(trimmedCode)) local.code = 'invalid_format'
    }
    const trimmedName = name.trim()
    if (!trimmedName) local.name = 'required'
    const trimmedSeverity = severity.trim()
    const n = Number(trimmedSeverity)
    if (!trimmedSeverity) local.severity = 'required'
    else if (!Number.isInteger(n) || n < 0 || n > 100) local.severity = 'out_of_range'
    if (Object.keys(local).length > 0) {
      setErrors(local)
      setMessage(t('master.checkFields'))
      setFocusErrorTick((n) => n + 1)
      return
    }
    const body = { name: trimmedName, severity: n, is_active: active }
    const successTitle = !initial
      ? l('Kondisi ditambahkan', 'Condition added')
      : initial.is_active && !active
        ? l('Kondisi dinonaktifkan', 'Condition deactivated')
        : l('Kondisi diperbarui', 'Condition updated')
    void run(
      () => (initial ? configApi.updateCondition(getToken(), initial, body) : configApi.createCondition(getToken(), { ...body, code: trimmedCode })),
      {
        successTitle,
        successDesc: trimmedName || initial?.name || trimmedCode,
        errorTitle: initial ? l('Gagal memperbarui kondisi', 'Failed to update condition') : l('Gagal menambahkan kondisi', 'Failed to add condition'),
      },
    )
  }

  const remove = () => {
    if (!initial || !window.confirm(t('master.confirmDelete', { action: l('Hapus kondisi', 'Delete condition'), name: initial.name }))) return
    void run(() => configApi.deleteCondition(getToken(), initial), {
      successTitle: l('Kondisi dihapus', 'Condition deleted'),
      successDesc: initial.name,
      errorTitle: l('Gagal menghapus kondisi', 'Failed to delete condition'),
    })
  }

  const err = (f: string) => configFieldMessage(f, errors[f], locale)

  return (
    <form
      ref={formRef}
      aria-label={initial ? l(`Ubah ${initial.name}`, `Edit ${initial.name}`) : l('Kondisi baru', 'New condition')}
      onSubmit={submit}
      className="space-y-4 rounded-lg border border-border bg-muted/20 p-4"
      noValidate
    >
      <div className="grid gap-4 sm:grid-cols-3">
        <div className="space-y-1.5">
          <Label htmlFor={ids.code}>
            {t('master.code')}
            {!initial && <FieldRequirement required />}
          </Label>
          <Input
            id={ids.code}
            className="font-mono"
            value={code}
            disabled={initial !== null}
            aria-required={!initial || undefined}
            aria-invalid={err('code') ? true : undefined}
            aria-describedby={err('code') ? `${ids.code}-err` : undefined}
            onChange={(e) => {
              setCode(e.target.value.toUpperCase())
              clearField('code')
            }}
          />
          {err('code') && (
            <p id={`${ids.code}-err`} role="alert" className="text-xs font-medium text-destructive">
              {err('code')}
            </p>
          )}
        </div>
        <div className="space-y-1.5">
          <Label htmlFor={ids.name}>
            {t('master.name')}
            <FieldRequirement required />
          </Label>
          <Input
            id={ids.name}
            value={name}
            aria-required="true"
            aria-invalid={err('name') ? true : undefined}
            aria-describedby={err('name') ? `${ids.name}-err` : undefined}
            onChange={(e) => {
              setName(e.target.value)
              clearField('name')
            }}
          />
          {err('name') && (
            <p id={`${ids.name}-err`} role="alert" className="text-xs font-medium text-destructive">
              {err('name')}
            </p>
          )}
        </div>
        <div className="space-y-1.5">
          <Label htmlFor={ids.severity}>
            {l('Tingkat keparahan (0 = terbaik)', 'Severity level (0 = best)')}
            <FieldRequirement required />
          </Label>
          <Input
            id={ids.severity}
            type="number"
            min={0}
            max={100}
            className="font-mono tabular-nums"
            value={severity}
            aria-required="true"
            aria-invalid={err('severity') ? true : undefined}
            aria-describedby={err('severity') ? `${ids.severity}-err` : undefined}
            onChange={(e) => {
              setSeverity(e.target.value)
              clearField('severity')
            }}
          />
          {err('severity') && (
            <p id={`${ids.severity}-err`} role="alert" className="text-xs font-medium text-destructive">
              {err('severity')}
            </p>
          )}
        </div>
      </div>
      <div className="flex items-center gap-2">
        <Checkbox
          id={ids.active}
          checked={active}
          onCheckedChange={(checked) => setActive(checked === true)}
        />
        <Label htmlFor={ids.active} className="cursor-pointer font-normal">
          {t('master.active')}
        </Label>
      </div>
      {message && (
        <p role="alert" className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs font-medium text-destructive">
          {message}
        </p>
      )}
      <Separator />
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" size="sm" disabled={busy}>
          {t('common.save')}
        </Button>
        <Button type="button" size="sm" variant="outline" disabled={busy} onClick={onCancel}>
          {t('common.cancel')}
        </Button>
        {initial && (
          <Button type="button" size="sm" variant="destructive" className="ml-auto" disabled={busy} onClick={remove}>
            {t('common.delete')}
          </Button>
        )}
      </div>
    </form>
  )
}
