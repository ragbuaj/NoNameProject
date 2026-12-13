import { useEffect, useId, useRef, useState, type FormEvent } from 'react'

import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { FieldRequirement, Label } from '@/components/ui/label'
import { Separator } from '@/components/ui/separator'
import { useT } from '@/i18n'
import { ApiError, type FieldErrors } from '@/org/api'
import { Field } from '@/org/RecordForm'

import { roleLabels, vendorErrorMessage, vendorFieldMessage, type Vendor, type VendorInput, type VendorRole } from './api'

const roles = Object.keys(roleLabels) as VendorRole[]

interface VendorFormProps {
  initial: Vendor | null
  hideTitle?: boolean
  onSubmit: (input: VendorInput) => Promise<void>
  onDelete?: () => Promise<void>
  onCancel: () => void
}

const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

export function VendorForm({ initial, hideTitle = false, onSubmit, onDelete, onCancel }: VendorFormProps) {
  const { locale, t, l } = useT()
  const [value, setValue] = useState<VendorInput>({
    name: initial?.name ?? '',
    roles: initial?.roles ?? [],
    tax_id: initial?.tax_id ?? '',
    contact: initial?.contact ?? { name: '', phone: '', email: '' },
    is_active: initial?.is_active ?? true,
  })
  const [errors, setErrors] = useState<FieldErrors>({})
  const [focusErrorTick, setFocusErrorTick] = useState(0)
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const headingId = useId()
  const rolesErrorId = useId()
  const baseId = useId()
  const activeId = useId()
  const formRef = useRef<HTMLFormElement>(null)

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

  const run = async (action: () => Promise<void>) => {
    setBusy(true)
    setErrors({})
    setMessage(null)
    try {
      await action()
    } catch (err) {
      if (err instanceof ApiError) {
        setErrors(err.fields)
        if (Object.keys(err.fields).length > 0) setFocusErrorTick((n) => n + 1)
      }
      setMessage(vendorErrorMessage(err, locale))
    } finally {
      setBusy(false)
    }
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const local: FieldErrors = {}
    if (!value.name.trim()) local.name = 'required'
    if (value.roles.length === 0) local.roles = 'required'
    const email = value.contact.email.trim()
    if (email && !EMAIL_PATTERN.test(email)) local.contact_email = 'invalid_format'
    if (Object.keys(local).length > 0) {
      setErrors(local)
      setMessage(t('master.checkFields'))
      setFocusErrorTick((n) => n + 1)
      return
    }
    void run(() => onSubmit(value))
  }

  const remove = () => {
    if (!onDelete || !window.confirm(t('master.confirmDelete', { action: l('Hapus vendor', 'Delete vendor'), name: initial?.name ?? '' }))) return
    void run(onDelete)
  }

  const toggleRole = (role: VendorRole, on: boolean) => {
    setValue((v) => ({ ...v, roles: roles.filter((r) => (r === role ? on : v.roles.includes(r))) }))
    clearField('roles')
  }

  const contact = (key: keyof VendorInput['contact'], label: string, max: number, type = 'text') => (
    <Field label={label} required={false} error={errors[`contact_${key}`]} errorText={vendorFieldMessage(`contact_${key}`, errors[`contact_${key}`], locale)}>
      {(p) => (
        <Input
          {...p}
          type={type}
          value={value.contact[key]}
          maxLength={max}
          autoComplete="off"
          onChange={(e) => {
            setValue({ ...value, contact: { ...value.contact, [key]: e.target.value } })
            clearField(`contact_${key}`)
          }}
        />
      )}
    </Field>
  )

  const title = initial ? l('Ubah vendor', 'Edit vendor') : l('Vendor baru', 'New vendor')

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
        <h2 id={headingId} className="text-base font-semibold text-foreground">
          {title}
        </h2>
      )}
      {/* Nothing typed during a save would be kept, so inputs are locked. */}
      <fieldset disabled={busy} className="space-y-4">
        <Field label={t('master.name')} required error={errors.name} errorText={vendorFieldMessage('name', errors.name, locale)}>
          {(p) => (
            <Input
              {...p}
              aria-required="true"
              value={value.name}
              maxLength={200}
              autoComplete="off"
              onChange={(e) => {
                setValue({ ...value, name: e.target.value })
                clearField('name')
              }}
            />
          )}
        </Field>
        <fieldset className="space-y-2" aria-required="true" aria-describedby={errors.roles ? rolesErrorId : undefined}>
          <legend className="flex items-center gap-1.5 text-sm font-medium text-foreground">
            {l('Peran', 'Roles')}
            <FieldRequirement required />
          </legend>
          <div className="space-y-2 pt-0.5">
            {roles.map((role) => {
              const roleId = `${baseId}-role-${role}`
              return (
                <div key={role} className="flex items-center gap-2">
                  <Checkbox
                    id={roleId}
                    aria-invalid={Boolean(errors.roles)}
                    aria-describedby={errors.roles ? rolesErrorId : undefined}
                    checked={value.roles.includes(role)}
                    onCheckedChange={(checked) => toggleRole(role, checked === true)}
                  />
                  <Label htmlFor={roleId} className="cursor-pointer font-normal">
                    {t(`master.vendor.role.${role}`)}
                  </Label>
                </div>
              )
            })}
          </div>
          {errors.roles && (
            <p id={rolesErrorId} role="alert" className="text-xs font-medium text-destructive">
              {vendorFieldMessage('roles', errors.roles, locale)}
            </p>
          )}
        </fieldset>
        <Field label={l('NPWP', 'Tax ID')} required={false} error={errors.tax_id} errorText={vendorFieldMessage('tax_id', errors.tax_id, locale)} hint={l('Boleh dikosongkan.', 'Optional.')}>
          {(p) => (
            <Input
              {...p}
              className="font-mono"
              value={value.tax_id}
              maxLength={40}
              autoComplete="off"
              onChange={(e) => {
                setValue({ ...value, tax_id: e.target.value })
                clearField('tax_id')
              }}
            />
          )}
        </Field>
        <Separator />
        <fieldset className="space-y-3">
          <legend className="text-sm font-medium text-foreground">{l('Kontak', 'Contact')}</legend>
          <p className="text-xs text-muted-foreground">{l('Cukup satu kontak kerja. Jangan isi data pribadi lain.', 'One work contact is enough. Do not enter other personal data.')}</p>
          {contact('name', l('Nama kontak', 'Contact name'), 100)}
          {contact('phone', l('Telepon', 'Phone'), 30, 'tel')}
          {contact('email', l('Email', 'Email'), 254, 'email')}
        </fieldset>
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
      </fieldset>

      {message && (
        <p role="alert" className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs font-medium text-destructive">
          {message}
        </p>
      )}
      <Separator />
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" size="sm" disabled={busy}>
          {busy ? t('common.saving') : t('common.save')}
        </Button>
        <Button type="button" size="sm" variant="outline" disabled={busy} onClick={onCancel}>
          {t('common.cancel')}
        </Button>
        {onDelete && (
          <Button type="button" size="sm" variant="destructive" className="ml-auto" disabled={busy} onClick={remove}>
            {t('common.delete')}
          </Button>
        )}
      </div>
    </form>
  )
}
