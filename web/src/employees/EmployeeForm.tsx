import { useEffect, useId, useRef, useState, type FormEvent } from 'react'

import { Button } from '@/components/ui/button'
import { ApiError, type Company, type Department, type FieldErrors, type Site } from '@/org/api'
import { inputClass } from '@/org/form'
import { Field } from '@/org/RecordForm'

import { employeeApi, employeeErrorMessage, employeeFieldMessage, type Employee, type EmployeeInput } from './api'

export interface Reference {
  companies: Company[]
  sites: Site[]
  departments: Department[]
}

const optionLabel = (x: { name: string; is_active: boolean }) => (x.is_active ? x.name : `${x.name} (nonaktif)`)

function validate(companyId: string, v: EmployeeInput): FieldErrors {
  const errs: FieldErrors = {}
  if (!companyId) errs.company_id = 'required'
  if (!v.site_id) errs.site_id = 'required'
  if (!v.department_id) errs.department_id = 'required'
  if (!/^[A-Za-z0-9][A-Za-z0-9._/-]{0,49}$/.test(v.employee_no.trim())) errs.employee_no = 'invalid_format'
  if (!v.name.trim()) errs.name = 'required'
  return errs
}

/** Create (employee null) or edit one employee. */
export function EmployeeForm({
  getToken,
  reference,
  employee,
  defaultCompanyId,
  onSaved,
  onStale,
  onCancel,
  hideTitle = false,
}: {
  getToken: () => string
  reference: Reference
  employee: Employee | null
  defaultCompanyId: string
  onSaved: (e: Employee) => void
  onStale: (id: string) => void
  onCancel: () => void
  hideTitle?: boolean
}) {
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
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const headingId = useId()
  const formRef = useRef<HTMLFormElement>(null)

  useEffect(() => {
    if (Object.keys(errors).length === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [errors])

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const local = validate(companyId, value)
    setErrors(local)
    setMessage(null)
    if (Object.keys(local).length > 0) {
      setMessage('Periksa kembali isian yang ditandai.')
      return
    }
    if (
      employee?.is_active &&
      !value.is_active &&
      !window.confirm(`Nonaktifkan "${employee.name}"? Pegawai nonaktif tidak bisa dipilih untuk hal baru.`)
    ) {
      return
    }
    setBusy(true)
    try {
      onSaved(
        employee
          ? await employeeApi.update(getToken(), employee, value)
          : await employeeApi.create(getToken(), companyId, value),
      )
    } catch (err) {
      if (err instanceof ApiError) setErrors(err.fields)
      setMessage(employeeErrorMessage(err))
      if (employee && err instanceof ApiError && err.code === 'version_conflict') onStale(employee.id)
    } finally {
      setBusy(false)
    }
  }

  const text = (field: 'employee_no' | 'name' | 'position', label: string, max: number, mono = false) => (
    <Field label={label} error={errors[field]} errorText={employeeFieldMessage(field, errors[field])}>
      {(p) => (
        <input
          {...p}
          className={mono ? `${inputClass} font-mono` : inputClass}
          value={value[field]}
          maxLength={max}
          autoComplete="off"
          onChange={(e) => setValue({ ...value, [field]: e.target.value })}
        />
      )}
    </Field>
  )

  const pick = (
    field: 'site_id' | 'department_id',
    label: string,
    options: { id: string; company_id: string; name: string; is_active: boolean }[],
  ) => (
    <Field label={label} error={errors[field]}>
      {(p) => (
        <select
          {...p}
          className={inputClass}
          value={value[field]}
          disabled={!companyId}
          onChange={(e) => setValue({ ...value, [field]: e.target.value })}
        >
          <option value="">Pilih…</option>
          {value[field] && !options.some((o) => o.id === value[field]) && (
            <option value={value[field]}>Di luar cakupan Anda</option>
          )}
          {options
            .filter((o) => o.company_id === companyId)
            .map((o) => (
              <option key={o.id} value={o.id}>
                {optionLabel(o)}
              </option>
            ))}
        </select>
      )}
    </Field>
  )

  const title = employee ? 'Ubah pegawai' : 'Tambah pegawai'

  return (
    <form
      ref={formRef}
      onSubmit={(e) => void submit(e)}
      aria-label={hideTitle ? title : undefined}
      aria-labelledby={hideTitle ? undefined : headingId}
      className="space-y-3.5"
      noValidate
    >
      {!hideTitle && (
        <h2 id={headingId} className="text-[15px] font-bold text-ink">
          {title}
        </h2>
      )}
      <Field label="Perusahaan" error={errors.company_id} hint={employee ? 'Tidak bisa diganti.' : undefined}>
        {(p) => (
          <select
            {...p}
            className={inputClass}
            value={companyId}
            disabled={employee !== null}
            onChange={(e) => {
              setCompanyId(e.target.value)
              setValue({ ...value, site_id: '', department_id: '' })
            }}
          >
            <option value="">Pilih…</option>
            {reference.companies.map((c) => (
              <option key={c.id} value={c.id}>
                {optionLabel(c)}
              </option>
            ))}
          </select>
        )}
      </Field>
      {pick('site_id', 'Site', reference.sites)}
      {pick('department_id', 'Departemen', reference.departments)}
      {text('employee_no', 'Nomor induk', 50, true)}
      {text('name', 'Nama', 200)}
      {text('position', 'Jabatan', 100)}
      <label className="flex items-center gap-2.5 text-[13px] font-medium text-ink">
        <input
          type="checkbox"
          className="size-4 rounded border-border accent-primary outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
          checked={value.is_active}
          onChange={(e) => setValue({ ...value, is_active: e.target.checked })}
        />
        Aktif
      </label>
      {message && (
        <p role="alert" className="rounded-[11px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-[13px] font-medium text-tone-danger-fg">
          {message}
        </p>
      )}
      <div className="flex gap-2 pt-1">
        <Button type="submit" disabled={busy}>
          {busy ? 'Menyimpan…' : 'Simpan'}
        </Button>
        <Button type="button" variant="outline" disabled={busy} onClick={onCancel}>
          Tutup
        </Button>
      </div>
    </form>
  )
}
