import { useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react'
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

import { configApi, configErrorMessage, configFieldMessage, type FailureCode, type FailureKind } from './api'

// What to add under a code of this kind (symptom → cause → action).
const childKind: Partial<Record<FailureKind, FailureKind>> = { SYMPTOM: 'CAUSE', CAUSE: 'ACTION' }

const kindVariant: Record<FailureKind, 'danger' | 'warning' | 'success'> = {
  SYMPTOM: 'danger',
  CAUSE: 'warning',
  ACTION: 'success',
}

type Open =
  | { seq: number; mode: 'new'; kind: FailureKind; parent: FailureCode | null }
  | { seq: number; mode: 'edit'; code: FailureCode }

/** Failure codes as a tree: symptom → cause → action. */
export function FailureCodesSection({ getToken, canManage }: { getToken: () => string; canManage: boolean }) {
  const { locale, t, l } = useT()
  const fetcher = useCallback((signal: AbortSignal) => configApi.listFailureCodes(getToken(), signal), [getToken])
  const [state, reload] = useLoad(fetcher)
  const [open, setOpen] = useState<Open | null>(null)
  const seqRef = useRef(0)
  const kindLabel = (k: FailureKind) => t(`master.failure.kind.${k}`)

  const openForm = (next: { mode: 'new'; kind: FailureKind; parent: FailureCode | null } | { mode: 'edit'; code: FailureCode }) => {
    seqRef.current += 1
    setOpen({ ...next, seq: seqRef.current })
  }

  const closeForm = () => {
    seqRef.current += 1
    setOpen(null)
  }

  const children = useMemo(() => {
    const byParent = new Map<string | null, FailureCode[]>()
    if (state.kind === 'ok') {
      for (const c of state.data) byParent.set(c.parent_id, [...(byParent.get(c.parent_id) ?? []), c])
    }
    return byParent
  }, [state])

  const done = (seq: number) => {
    if (seqRef.current === seq) setOpen(null)
    reload()
  }

  const node = (c: FailureCode) => (
    <li key={c.id} className="space-y-1">
      <div className="flex flex-wrap items-center gap-2 rounded-md px-1.5 py-1.5 text-sm hover:bg-[#F9FAFB]">
        <Badge variant={kindVariant[c.kind]}>{kindLabel(c.kind)}</Badge>
        <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs text-muted-foreground">{c.code}</code>
        <span className="font-medium text-foreground">{c.name}</span>
        {!c.is_active && (
          <Badge variant={statusBadgeVariant('NONAKTIF')}>{formatStatusLabel('NONAKTIF', locale)}</Badge>
        )}
        {canManage && (
          <span className="ml-auto flex gap-1.5">
            {childKind[c.kind] && (
              <Button
                size="xs"
                variant="outline"
                aria-label={l(
                  `Tambah ${kindLabel(childKind[c.kind]!).toLowerCase()} untuk ${c.name}`,
                  `Add ${kindLabel(childKind[c.kind]!).toLowerCase()} for ${c.name}`,
                )}
                onClick={() => openForm({ mode: 'new', kind: childKind[c.kind]!, parent: c })}
              >
                <Plus aria-hidden="true" />
                {kindLabel(childKind[c.kind]!)}
              </Button>
            )}
            <Button
              size="xs"
              variant="outline"
              aria-label={l(`Ubah ${c.name}`, `Edit ${c.name}`)}
              onClick={() => openForm({ mode: 'edit', code: c })}
            >
              <Pencil className="size-3" aria-hidden="true" />
              {t('common.edit')}
            </Button>
          </span>
        )}
      </div>
      {open && formFor(open, c)}
      {(children.get(c.id)?.length ?? 0) > 0 && (
        <ul className="ml-4 space-y-0.5 border-l border-border pl-3">{children.get(c.id)!.map(node)}</ul>
      )}
    </li>
  )

  // The form opens right under the code it belongs to.
  const formFor = (o: Open, at: FailureCode | null) => {
    const anchor = o.mode === 'edit' ? o.code.id : (o.parent?.id ?? null)
    if ((at?.id ?? null) !== anchor) return null
    return (
      <FailureCodeForm
        key={o.seq}
        getToken={getToken}
        open={o}
        onDone={() => done(o.seq)}
        onCancel={closeForm}
      />
    )
  }

  const roots = children.get(null) ?? []
  return (
    <Card>
      <CardHeader className="border-b">
        <CardTitle>{l('Kode kerusakan', 'Failure codes')}</CardTitle>
        <CardDescription>
          {l(
            'Gejala → penyebab → tindakan. Dipakai pada laporan kerusakan dan work order. Kode yang punya turunan atau sudah dipakai tidak bisa dihapus, cukup dinonaktifkan.',
            'Symptom → cause → action. Used in breakdown reports and work orders. Codes with children or already in use cannot be deleted, only deactivated.',
          )}
        </CardDescription>
        {canManage && (
          <CardAction>
            <Button size="sm" onClick={() => openForm({ mode: 'new', kind: 'SYMPTOM', parent: null })}>
              <Plus aria-hidden="true" />
              {l('Tambah gejala', 'Add symptom')}
            </Button>
          </CardAction>
        )}
      </CardHeader>
      <CardContent className="space-y-4">
        <LoadStatus state={state} onRetry={reload} />
        {open && formFor(open, null)}
        {state.kind === 'ok' && roots.length === 0 && (
          <p className="rounded-lg border border-dashed border-border px-4 py-6 text-center text-sm text-muted-foreground">
            {l('Belum ada kode kerusakan.', 'No failure codes yet.')}
          </p>
        )}
        {roots.length > 0 && (
          <ul className="space-y-1 rounded-lg border border-border bg-background p-3">{roots.map(node)}</ul>
        )}
      </CardContent>
    </Card>
  )
}

const CODE_PATTERN = /^[A-Za-z0-9][A-Za-z0-9_-]*$/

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
  const { locale, t, l } = useT()
  const { toast } = useToast()
  const initial = open.mode === 'edit' ? open.code : null
  const kind = open.mode === 'edit' ? open.code.kind : open.kind
  const parentId = open.mode === 'edit' ? open.code.parent_id : (open.parent?.id ?? null)
  const [code, setCode] = useState(initial?.code ?? '')
  const [name, setName] = useState(initial?.name ?? '')
  const [active, setActive] = useState(initial?.is_active ?? true)
  const [errors, setErrors] = useState<FieldErrors>({})
  const [focusErrorTick, setFocusErrorTick] = useState(0)
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const formRef = useRef<HTMLFormElement>(null)
  const ids = { code: useId(), name: useId(), active: useId(), parent: useId() }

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
    if (!trimmedCode) local.code = 'required'
    else if (!CODE_PATTERN.test(trimmedCode)) local.code = 'invalid_format'
    const trimmedName = name.trim()
    if (!trimmedName) local.name = 'required'
    if (kind === 'CAUSE' && !parentId) local.parent_id = 'required'
    if (Object.keys(local).length > 0) {
      setErrors(local)
      setMessage(t('master.checkFields'))
      setFocusErrorTick((n) => n + 1)
      return
    }
    const body = { code: trimmedCode, name: trimmedName, is_active: active }
    const successTitle = !initial
      ? l('Kode kerusakan ditambahkan', 'Failure code added')
      : initial.is_active && !active
        ? l('Kode kerusakan dinonaktifkan', 'Failure code deactivated')
        : l('Kode kerusakan diperbarui', 'Failure code updated')
    void run(
      () =>
        open.mode === 'edit'
          ? configApi.updateFailureCode(getToken(), open.code, body)
          : configApi.createFailureCode(getToken(), { ...body, kind, parent_id: parentId }),
      {
        successTitle,
        successDesc: trimmedName || initial?.name || trimmedCode,
        errorTitle: initial
          ? l('Gagal memperbarui kode kerusakan', 'Failed to update failure code')
          : l('Gagal menambahkan kode kerusakan', 'Failed to add failure code'),
      },
    )
  }

  const remove = () => {
    if (!initial || !window.confirm(t('master.confirmDelete', { action: t('common.delete'), name: initial.name }))) return
    void run(() => configApi.deleteFailureCode(getToken(), initial), {
      successTitle: l('Kode kerusakan dihapus', 'Failure code deleted'),
      successDesc: initial.name,
      errorTitle: l('Gagal menghapus kode kerusakan', 'Failed to delete failure code'),
    })
  }

  const err = (f: string) => configFieldMessage(f, errors[f], locale)
  const kindText = t(`master.failure.kind.${kind}`)
  const label = initial ? l(`Ubah ${initial.name}`, `Edit ${initial.name}`) : l(`${kindText} baru`, `New ${kindText.toLowerCase()}`)

  return (
    <form
      ref={formRef}
      aria-label={label}
      onSubmit={submit}
      className="my-2 space-y-4 rounded-lg border border-border bg-muted/20 p-4"
      noValidate
    >
      <div className="grid gap-4 sm:grid-cols-[1fr_2fr]">
        <div className="space-y-1.5">
          <Label htmlFor={ids.code}>
            {t('master.code')}
            <FieldRequirement required />
          </Label>
          <Input
            id={ids.code}
            className="font-mono"
            value={code}
            aria-required="true"
            aria-invalid={err('code') ? true : undefined}
            aria-describedby={err('code') ? `${ids.code}-err` : undefined}
            onChange={(e) => {
              setCode(e.target.value)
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
      </div>
      {err('parent_id') && (
        <p id={`${ids.parent}-err`} role="alert" className="text-xs font-medium text-destructive">
          {err('parent_id')}
        </p>
      )}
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
