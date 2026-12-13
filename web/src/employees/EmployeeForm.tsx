import { useEffect, useId, useRef, useState, type FormEvent } from 'react'

import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { useToast } from '@/components/ui/toast'
import { useT } from '@/i18n'
import { ApiError, type Company, type Department, type FieldErrors, type Site } from '@/org/api'
import { Field } from '@/org/RecordForm'

import { employeeApi, employeeErrorMessage, employeeFieldMessage, type Employee, type EmployeeInput } from './api'

const NONE = '__none__'

export interface Reference {
  companies: Company[]
  sites: Site[]
  departments: Department[]
}

function validate(companyId: string, v: EmployeeInput): FieldErrors {
  const errs: FieldErrors = {}
  if (!companyId) errs.company_id = 'required'
  if (!v.site_id) errs.site_id = 'required'
  if (!v.department_id) errs.department_id = 'required'
  const empNo = v.employee_no.trim()
  if (!empNo) errs.employee_no = 'required'
  else if (!/^[A-Za-z0-9][A-Za-z0-9._/-]{0,49}$/.test(empNo)) errs.employee_no = 'invalid_format'
  if (!v.name.trim()) errs.name = 'required'
  return errs
}

/** Create (employee null) or edit one employee. */
export function EmployeeForm({
  getToken,
  reference,
  employee,
  defaultCompanyId,
  hideTitle = false,
  onSaved,
  onStale,
  onCancel,
}: {
  getToken: () => string
  reference: Reference
  employee: Employee | null
  defaultCompanyId: string
  hideTitle?: boolean
  onSaved: (e: Employee) => void
  onStale: (id: string) => void
  onCancel: () => void
}) {
  const { locale, t, l } = useT()
  const { toast } = useToast()
  const optionLabel = (x: { name: string; is_active: boolean }) =>
    x.is_active ? x.name : `${x.name} (${l('nonaktif', 'inactive')})`
  const [companyId, setCompanyId] = useState(employee?.company_id ?? defaultCompanyId)
  const [value, setValue] = useState<EmployeeInput>({
    site_id: employee?.site_id ?? '',
    department_id: employee?.department_id ?? '',
    employee_no: employee?.employee_no ?? '',
    name: employee?.name ?? '',
    position: employee?.position ?? '',
    is_active: employee?.is_active ?? true,
  })
  const [errors, setErrors] = useState<FieldErrors>({})
  const [focusErrorTick, setFocusErrorTick] = useState(0)
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const headingId = useId()
  const activeId = useId()
  const formRef = useRef<HTMLFormElement>(null)

  useEffect(() => {
    if (focusErrorTick === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [focusErrorTick])

  const clearField = (...keys: string[]) => {
    setErrors((prev) => {
      let changed = false
      const next = { ...prev }
      for (const k of keys) {
        if (next[k]) {
          delete next[k]
          changed = true
        }
      }
      return changed ? next : prev
    })
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const local = validate(companyId, value)
    setErrors(local)
    setMessage(null)
    if (Object.keys(local).length > 0) {
      setMessage(t('master.checkFields'))
      setFocusErrorTick((n) => n + 1)
      return
    }
    if (
      employee?.is_active &&
      !value.is_active &&
      !window.confirm(
        l(
          `Nonaktifkan "${employee.name}"? Pegawai nonaktif tidak bisa dipilih untuk hal baru.`,
          `Deactivate "${employee.name}"? Inactive employees cannot be selected for new records.`,
        ),
      )
    ) {
      return
    }
    setBusy(true)
    try {
      const saved = employee
        ? await employeeApi.update(getToken(), employee, value)
        : await employeeApi.create(getToken(), companyId, value)
      const title = !employee
        ? l('Pegawai ditambahkan', 'Employee added')
        : employee.is_active && !value.is_active
          ? l('Pegawai dinonaktifkan', 'Employee deactivated')
          : l('Pegawai diperbarui', 'Employee updated')
      toast({ title, description: saved.name, variant: 'success' })
      onSaved(saved)
    } catch (err) {
      if (err instanceof ApiError) {
        setErrors(err.fields)
        if (Object.keys(err.fields).length > 0) setFocusErrorTick((n) => n + 1)
      }
      const msg = employeeErrorMessage(err, locale)
      setMessage(msg)
      toast({
        title: employee ? l('Gagal memperbarui pegawai', 'Failed to update employee') : l('Gagal menambahkan pegawai', 'Failed to add employee'),
        description: msg,
        variant: 'danger',
      })
      if (employee && err instanceof ApiError && err.code === 'version_conflict') onStale(employee.id)
    } finally {
      setBusy(false)
    }
  }

  const text = (field: 'employee_no' | 'name' | 'position', label: string, max: number, mono = false, required = false) => (
    <Field label={label} required={required} error={errors[field]} errorText={employeeFieldMessage(field, errors[field], locale)}>
      {(p) => (
        <Input
          {...p}
          aria-required={required || undefined}
          className={mono ? 'font-mono' : undefined}
          value={value[field]}
          maxLength={max}
          autoComplete="off"
          onChange={(e) => {
            setValue({ ...value, [field]: e.target.value })
            clearField(field)
          }}
        />
      )}
    </Field>
  )

  const pick = (
    field: 'site_id' | 'department_id',
    label: string,
    options: { id: string; company_id: string; name: string; is_active: boolean }[],
    required = false,
  ) => (
    <Field label={label} required={required} error={errors[field]}>
      {(p) => (
        <Select
          value={value[field] || NONE}
          disabled={!companyId}
          onValueChange={(v) => {
            setValue({ ...value, [field]: v === NONE ? '' : v })
            clearField(field)
          }}
        >
          <SelectTrigger {...p} aria-required={required || undefined} className="w-full">
            <SelectValue placeholder={t('master.select')} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={NONE}>{t('master.select')}</SelectItem>
            {value[field] && !options.some((o) => o.id === value[field]) && (
              <SelectItem value={value[field]}>{l('Di luar cakupan Anda', 'Outside your scope')}</SelectItem>
            )}
            {options
              .filter((o) => o.company_id === companyId)
              .map((o) => (
                <SelectItem key={o.id} value={o.id}>
                  {optionLabel(o)}
                </SelectItem>
              ))}
          </SelectContent>
        </Select>
      )}
    </Field>
  )

  const title = employee ? l('Ubah pegawai', 'Edit employee') : l('Tambah pegawai', 'Add employee')

  return (
    <form
      ref={formRef}
      onSubmit={(e) => void submit(e)}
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
      <Field label={t('master.company')} required error={errors.company_id} hint={employee ? l('Tidak bisa diganti.', 'Cannot be changed.') : undefined}>
        {(p) => (
          <Select
            value={companyId || NONE}
            disabled={employee !== null}
            onValueChange={(v) => {
              setCompanyId(v === NONE ? '' : v)
              setValue({ ...value, site_id: '', department_id: '' })
              clearField('company_id', 'site_id', 'department_id')
            }}
          >
            <SelectTrigger {...p} aria-required="true" className="w-full">
              <SelectValue placeholder={t('master.select')} />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={NONE}>{t('master.select')}</SelectItem>
              {reference.companies.map((c) => (
                <SelectItem key={c.id} value={c.id}>
                  {optionLabel(c)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
      </Field>
      {pick('site_id', t('master.site'), reference.sites, true)}
      {pick('department_id', t('master.department'), reference.departments, true)}
      {text('employee_no', l('Nomor induk', 'Employee ID'), 50, true, true)}
      {text('name', t('master.name'), 200, false, true)}
      {text('position', l('Jabatan', 'Position'), 100)}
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
      <div className="flex gap-2">
        <Button type="submit" size="sm" disabled={busy}>
          {busy ? t('common.saving') : t('common.save')}
        </Button>
        <Button type="button" size="sm" variant="outline" disabled={busy} onClick={onCancel}>
          {t('common.close')}
        </Button>
      </div>
    </form>
  )
}
