import { useEffect, useId, useRef, useState, type FormEvent } from 'react'

import { Button } from '@/components/ui/button'
import { ApiError, type FieldErrors } from '@/org/api'
import { inputClass } from '@/org/form'
import { Field } from '@/org/RecordForm'

import { roleLabels, vendorErrorMessage, vendorFieldMessage, type Vendor, type VendorInput, type VendorRole } from './api'

const roles = Object.keys(roleLabels) as VendorRole[]

interface VendorFormProps {
  initial: Vendor | null
  onSubmit: (input: VendorInput) => Promise<void>
  onDelete?: () => Promise<void>
  onCancel: () => void
  hideTitle?: boolean
}

export function VendorForm({ initial, onSubmit, onDelete, onCancel, hideTitle = false }: VendorFormProps) {
  const [value, setValue] = useState<VendorInput>({
    name: initial?.name ?? '',
    roles: initial?.roles ?? [],
    tax_id: initial?.tax_id ?? '',
    contact: initial?.contact ?? { name: '', phone: '', email: '' },
    is_active: initial?.is_active ?? true,
  })
  const [errors, setErrors] = useState<FieldErrors>({})
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const headingId = useId()
  const rolesErrorId = useId()
  const formRef = useRef<HTMLFormElement>(null)

  useEffect(() => {
    if (Object.keys(errors).length === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [errors])

  const run = async (action: () => Promise<void>) => {
    setBusy(true)
    setErrors({})
    setMessage(null)
    try {
      await action()
    } catch (err) {
      if (err instanceof ApiError) setErrors(err.fields)
      setMessage(vendorErrorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const local: FieldErrors = {}
    if (!value.name.trim()) local.name = 'required'
    if (value.roles.length === 0) local.roles = 'required'
    if (Object.keys(local).length > 0) {
      setErrors(local)
      setMessage('Periksa kembali isian yang ditandai.')
      return
    }
    void run(() => onSubmit(value))
  }

  const remove = () => {
    if (!onDelete || !window.confirm(`Hapus vendor "${initial?.name}"? Tindakan ini tidak bisa dibatalkan.`)) return
    void run(onDelete)
  }

  const toggleRole = (role: VendorRole, on: boolean) =>
    setValue((v) => ({ ...v, roles: roles.filter((r) => (r === role ? on : v.roles.includes(r))) }))

  const contact = (key: keyof VendorInput['contact'], label: string, max: number, type = 'text') => (
    <Field label={label} error={errors[`contact_${key}`]} errorText={vendorFieldMessage(`contact_${key}`, errors[`contact_${key}`])}>
      {(p) => (
        <input
          {...p}
          type={type}
          className={inputClass}
          value={value.contact[key]}
          maxLength={max}
          autoComplete="off"
          onChange={(e) => setValue({ ...value, contact: { ...value.contact, [key]: e.target.value } })}
        />
      )}
    </Field>
  )

  const title = initial ? 'Ubah vendor' : 'Vendor baru'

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
        <h2 id={headingId} className="text-[15px] font-bold text-ink">
          {title}
        </h2>
      )}
      {/* Nothing typed during a save would be kept, so inputs are locked. */}
      <fieldset disabled={busy} className="space-y-4">
        <Field label="Nama" error={errors.name} errorText={vendorFieldMessage('name', errors.name)}>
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
        <fieldset className="space-y-2 rounded-[12px] border border-border bg-canvas/50 p-3.5" aria-describedby={errors.roles ? rolesErrorId : undefined}>
          <legend className="px-1 text-[13px] font-semibold text-ink">Peran</legend>
          <div className="space-y-2">
            {roles.map((role) => (
              <label key={role} className="flex items-center gap-2.5 text-[13px] font-medium text-ink">
                <input
                  type="checkbox"
                  className="size-4 rounded border-border accent-primary outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
                  aria-invalid={Boolean(errors.roles)}
                  aria-describedby={errors.roles ? rolesErrorId : undefined}
                  checked={value.roles.includes(role)}
                  onChange={(e) => toggleRole(role, e.target.checked)}
                />
                {roleLabels[role]}
              </label>
            ))}
          </div>
          {errors.roles && (
            <p id={rolesErrorId} className="text-xs font-medium text-destructive">
              {vendorFieldMessage('roles', errors.roles)}
            </p>
          )}
        </fieldset>
        <Field label="NPWP" error={errors.tax_id} errorText={vendorFieldMessage('tax_id', errors.tax_id)} hint="Boleh dikosongkan.">
          {(p) => (
            <input
              {...p}
              className={`${inputClass} font-mono`}
              value={value.tax_id}
              maxLength={40}
              autoComplete="off"
              onChange={(e) => setValue({ ...value, tax_id: e.target.value })}
            />
          )}
        </Field>
        <fieldset className="space-y-3 rounded-[12px] border border-border bg-canvas/50 p-3.5">
          <legend className="px-1 text-[13px] font-semibold text-ink">Kontak</legend>
          <p className="text-xs text-ink-muted">Cukup satu kontak kerja. Jangan isi data pribadi lain.</p>
          {contact('name', 'Nama kontak', 100)}
          {contact('phone', 'Telepon', 30, 'tel')}
          {contact('email', 'Email', 254, 'email')}
        </fieldset>
        <label className="flex items-center gap-2.5 text-[13px] font-medium text-ink">
          <input
            type="checkbox"
            className="size-4 rounded border-border accent-primary outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
            checked={value.is_active}
            onChange={(e) => setValue({ ...value, is_active: e.target.checked })}
          />
          Aktif
        </label>
      </fieldset>

      {message && (
        <p role="alert" className="rounded-[11px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-[13px] font-medium text-tone-danger-fg">
          {message}
        </p>
      )}
      <div className="flex flex-wrap items-center gap-2 pt-1">
        <Button type="submit" disabled={busy}>
          {busy ? 'Menyimpan…' : 'Simpan'}
        </Button>
        <Button type="button" variant="outline" disabled={busy} onClick={onCancel}>
          Batal
        </Button>
        {onDelete && (
          <Button type="button" variant="dangerOutline" className="ml-auto" disabled={busy} onClick={remove}>
            Hapus
          </Button>
        )}
      </div>
    </form>
  )
}
