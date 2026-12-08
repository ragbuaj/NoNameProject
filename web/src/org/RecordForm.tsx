import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from 'react'

import { Button } from '@/components/ui/button'

import { ApiError, errorMessage, fieldMessage, type CompanyInput, type FieldErrors } from './api'
import { inputClass, validate } from './form'

interface FieldProps {
  label: string
  error?: string
  /** Replaces the default text of the error code. */
  errorText?: string
  hint?: string
  children: (props: { id: string; 'aria-invalid': boolean; 'aria-describedby'?: string }) => ReactNode
}

export function Field({ label, error, errorText, hint, children }: FieldProps) {
  const id = useId()
  const msgId = `${id}-msg`
  const message = (error ? (errorText ?? fieldMessage(error)) : undefined) ?? hint
  return (
    <div className="space-y-1.5">
      <label htmlFor={id} className="block text-[13px] font-semibold text-ink">
        {label}
      </label>
      {children({ id, 'aria-invalid': Boolean(error), 'aria-describedby': message ? msgId : undefined })}
      {message && (
        <p id={msgId} className={error ? 'text-xs font-medium text-destructive' : 'text-xs text-ink-muted'}>
          {message}
        </p>
      )}
    </div>
  )
}

interface RecordFormProps<T extends CompanyInput> {
  title: string
  /** Hide the inline heading when the surrounding modal already renders the title. */
  hideTitle?: boolean
  initial: T
  submitLabel: string
  onSubmit: (input: T) => Promise<void>
  onCancel?: () => void
  onDelete?: () => Promise<void>
  deleteLabel?: string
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
  deleteLabel = 'Hapus',
  extra,
}: RecordFormProps<T>) {
  const [value, setValue] = useState<T>(initial)
  const [errors, setErrors] = useState<FieldErrors>({})
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const headingId = useId()
  const formRef = useRef<HTMLFormElement>(null)

  // After a failed save, move the focus to the first field to fix, so
  // keyboard and screen reader users land on it.
  useEffect(() => {
    if (Object.keys(errors).length === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [errors])

  const run = async (action: () => Promise<void>) => {
    setBusy(true)
    setMessage(null)
    try {
      await action()
    } catch (err) {
      if (err instanceof ApiError) setErrors(err.fields)
      setMessage(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const local = validate(value)
    setErrors(local)
    if (Object.keys(local).length > 0) {
      setMessage('Periksa kembali isian yang ditandai.')
      return
    }
    void run(() => onSubmit({ ...value, code: value.code.trim(), name: value.name.trim() }))
  }

  const remove = () => {
    if (!onDelete) return
    if (!window.confirm(`${deleteLabel} "${initial.name}"? Tindakan ini tidak bisa dibatalkan.`)) return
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
        <h3 id={headingId} className="text-[15px] font-bold text-ink">
          {title}
        </h3>
      )}
      <div className="space-y-3.5">
        <Field label="Kode" error={errors.code} hint="Contoh: JKT-01">
          {(p) => (
            <input
              {...p}
              className={`${inputClass} font-mono`}
              value={value.code}
              maxLength={50}
              autoComplete="off"
              onChange={(e) => setValue({ ...value, code: e.target.value })}
            />
          )}
        </Field>
        <Field label="Nama" error={errors.name}>
          {(p) => (
            <input
              {...p}
              className={inputClass}
              value={value.name}
              maxLength={200}
              autoComplete="off"
              onChange={(e) => setValue({ ...value, name: e.target.value })}
            />
          )}
        </Field>
        {extra?.(value, setValue, errors)}
        <label className="flex items-center gap-2.5 text-[13px] font-medium text-ink">
          <input
            type="checkbox"
            className="size-4 rounded border-border accent-primary outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
            checked={value.is_active}
            onChange={(e) => setValue({ ...value, is_active: e.target.checked })}
          />
          Aktif
        </label>
      </div>
      {message && (
        <p role="alert" className="rounded-[11px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-[13px] font-medium text-tone-danger-fg">
          {message}
        </p>
      )}
      <div className="flex flex-wrap items-center gap-2 pt-1">
        <Button type="submit" disabled={busy}>
          {busy ? 'Menyimpan…' : submitLabel}
        </Button>
        {onCancel && (
          <Button type="button" variant="outline" disabled={busy} onClick={onCancel}>
            Batal
          </Button>
        )}
        {onDelete && (
          <Button type="button" variant="dangerOutline" className="ml-auto" disabled={busy} onClick={remove}>
            {deleteLabel}
          </Button>
        )}
      </div>
    </form>
  )
}
