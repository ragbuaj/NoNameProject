import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { FieldRequirement, Label } from '@/components/ui/label'
import { Separator } from '@/components/ui/separator'
import { useT } from '@/i18n'

import { ApiError, errorMessage, fieldMessage, type CompanyInput, type FieldErrors } from './api'
import { validate } from './form'

interface FieldProps {
  label: string
  required?: boolean
  error?: string
  /** Replaces the default text of the error code. */
  errorText?: string
  hint?: string
  children: (props: { id: string; 'aria-invalid': boolean; 'aria-describedby'?: string }) => ReactNode
}

export function Field({ label, required = false, error, errorText, hint, children }: FieldProps) {
  const { locale } = useT()
  const id = useId()
  const msgId = `${id}-msg`
  const message = (error ? (errorText ?? fieldMessage(error, locale)) : undefined) ?? hint
  return (
    <div className="space-y-1.5">
      <Label htmlFor={id}>
        {label}
        <FieldRequirement required={required} />
      </Label>
      {children({ id, 'aria-invalid': Boolean(error), 'aria-describedby': message ? msgId : undefined })}
      {message && (
        <p
          id={msgId}
          role={error ? 'alert' : undefined}
          className={error ? 'text-xs font-medium text-destructive' : 'text-xs text-muted-foreground'}
        >
          {message}
        </p>
      )}
    </div>
  )
}

interface RecordFormProps<T extends CompanyInput> {
  title: string
  hideTitle?: boolean
  initial: T
  submitLabel: string
  onSubmit: (input: T) => Promise<void>
  onCancel?: () => void
  onDelete?: () => Promise<void>
  deleteLabel?: string
  /** Extra client-side field validation merged with code & name checks. */
  validateExtra?: (value: T) => FieldErrors
  /** Extra fields (the parent site picker). */
  extra?: (value: T, set: (v: T) => void, errors: FieldErrors) => ReactNode
}

/** Code + name + active, with server field errors shown next to the field. */
export function RecordForm<T extends CompanyInput>({
  title,
  hideTitle = false,
  initial,
  submitLabel,
  onSubmit,
  onCancel,
  onDelete,
  deleteLabel,
  validateExtra,
  extra,
}: RecordFormProps<T>) {
  const { locale, t, l } = useT()
  const resolvedDeleteLabel = deleteLabel ?? t('common.delete')
  const [value, setValue] = useState<T>(initial)
  const [errors, setErrors] = useState<FieldErrors>({})
  const [focusErrorTick, setFocusErrorTick] = useState(0)
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const headingId = useId()
  const activeId = useId()
  const formRef = useRef<HTMLFormElement>(null)

  // After a failed save, move the focus to the first field to fix, so
  // keyboard and screen reader users land on it.
  useEffect(() => {
    if (focusErrorTick === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [focusErrorTick])

  const clearError = (field: string) => {
    setErrors((prev) => {
      if (!prev[field]) return prev
      const next = { ...prev }
      delete next[field]
      return next
    })
  }

  const updateValue = (next: T) => {
    setValue(next)
    setErrors((prev) => {
      const keys = Object.keys(prev)
      if (keys.length === 0) return prev
      let changed = false
      const copy = { ...prev }
      for (const key of keys) {
        if ((value as Record<string, unknown>)[key] !== (next as Record<string, unknown>)[key]) {
          delete copy[key]
          changed = true
        }
      }
      return changed ? copy : prev
    })
  }

  const run = async (action: () => Promise<void>) => {
    setBusy(true)
    setMessage(null)
    try {
      await action()
    } catch (err) {
      if (err instanceof ApiError) {
        setErrors(err.fields)
        if (Object.keys(err.fields).length > 0) setFocusErrorTick((n) => n + 1)
      }
      setMessage(errorMessage(err, locale))
    } finally {
      setBusy(false)
    }
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const local: FieldErrors = { ...validate(value), ...validateExtra?.(value) }
    setErrors(local)
    if (Object.keys(local).length > 0) {
      setMessage(t('master.checkFields'))
      setFocusErrorTick((n) => n + 1)
      return
    }
    void run(() => onSubmit({ ...value, code: value.code.trim(), name: value.name.trim() }))
  }

  const remove = () => {
    if (!onDelete) return
    if (!window.confirm(t('master.confirmDelete', { action: resolvedDeleteLabel, name: initial.name }))) return
    void run(onDelete)
  }

  return (
    <form
      ref={formRef}
      onSubmit={submit}
      aria-label={hideTitle ? title : undefined}
      aria-labelledby={hideTitle ? undefined : headingId}
      className="space-y-4"
      noValidate
    >
      {!hideTitle && (
        <h3 id={headingId} className="text-sm font-semibold text-foreground">
          {title}
        </h3>
      )}
      <Field label={t('master.code')} required error={errors.code} hint={l('Contoh: JKT-01', 'Example: JKT-01')}>
        {(p) => (
          <Input
            {...p}
            aria-required="true"
            className="font-mono"
            value={value.code}
            maxLength={50}
            autoComplete="off"
            onChange={(e) => {
              setValue({ ...value, code: e.target.value })
              clearError('code')
            }}
          />
        )}
      </Field>
      <Field label={t('master.name')} required error={errors.name}>
        {(p) => (
          <Input
            {...p}
            aria-required="true"
            value={value.name}
            maxLength={200}
            autoComplete="off"
            onChange={(e) => {
              setValue({ ...value, name: e.target.value })
              clearError('name')
            }}
          />
        )}
      </Field>
      {extra?.(value, updateValue, errors)}
      <div className="flex items-center gap-2 pt-0.5">
        <Checkbox
          id={activeId}
          checked={value.is_active}
          onCheckedChange={(checked) => setValue({ ...value, is_active: checked === true })}
        />
        <Label htmlFor={activeId} className="cursor-pointer font-normal">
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
          {busy ? t('common.saving') : submitLabel}
        </Button>
        {onCancel && (
          <Button type="button" size="sm" variant="outline" disabled={busy} onClick={onCancel}>
            {t('common.cancel')}
          </Button>
        )}
        {onDelete && (
          <Button type="button" size="sm" variant="destructive" className="ml-auto" disabled={busy} onClick={remove}>
            {resolvedDeleteLabel}
          </Button>
        )}
      </div>
    </form>
  )
}
