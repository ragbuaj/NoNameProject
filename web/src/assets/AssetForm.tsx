import { useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent, type ReactNode } from 'react'

import { LoadStatus } from '@/components/load'
import { TreeSelect } from '@/components/tree/TreeSelect'
import { Button } from '@/components/ui/button'
import { useLoad } from '@/components/useLoad'
import { categoryApi } from '@/categories/api'
import { employeeApi } from '@/employees/api'
import { DynamicFields } from '@/fields/DynamicFields'
import { toFormValues, toStoredValues, validateValues, type FormValues } from '@/fields/values'
import { locationApi, parentOfLocation } from '@/locations/api'
import { ApiError, orgApi, type FieldErrors } from '@/org/api'
import { inputClass } from '@/org/form'
import { Field } from '@/org/RecordForm'
import { configApi } from '@/tenantconfig/api'
import { vendorApi } from '@/vendors/api'

import { assetErrorMessage, assetFieldMessage, manualStatuses, statusLabels, type Asset, type AssetInput } from './api'

interface Props {
  token: string
  /** null: a new asset. */
  initial: Asset | null
  onSubmit: (input: AssetInput) => Promise<void>
  onCancel: () => void
  /** Hide the internal h2 header when rendered inside a full-page screen with PageHeader. */
  hideHeader?: boolean
}

interface Option {
  id: string
  label: string
}

const COST = /^[0-9]{1,16}(\.[0-9]{1,2})?$/

/** A select over `options`; `empty` is the text of "none" (omit when one must be picked). */
function Pick({
  label,
  value,
  options,
  onChange,
  empty,
  error,
  disabled,
  field,
}: {
  label: string
  value: string
  options: Option[]
  onChange: (v: string) => void
  empty?: string
  error?: string
  disabled?: boolean
  field: string
}) {
  return (
    <Field label={label} error={error} errorText={assetFieldMessage(field, error)}>
      {(p) => (
        <select {...p} className={inputClass} value={value} disabled={disabled} onChange={(e) => onChange(e.target.value)}>
          {empty !== undefined && <option value="">{empty}</option>}
          {value && !options.some((o) => o.id === value) && <option value={value}>(di luar daftar)</option>}
          {options.map((o) => (
            <option key={o.id} value={o.id}>
              {o.label}
            </option>
          ))}
        </select>
      )}
    </Field>
  )
}

function FormGroup({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="space-y-3 rounded-[14px] border border-border bg-canvas/40 p-4">
      <h3 className="text-xs font-bold uppercase tracking-[0.04em] text-ink-secondary">{title}</h3>
      <div className="grid gap-3 sm:grid-cols-2">{children}</div>
    </div>
  )
}

export function AssetForm({ token, initial, onSubmit, onCancel, hideHeader = false }: Props) {
  const editing = initial !== null
  const [name, setName] = useState(initial?.name ?? '')
  const [categoryId, setCategoryId] = useState(initial?.category.id ?? '')
  const [pickedCompany, setCompanyId] = useState(initial?.company_id ?? '')
  const [siteId, setSiteId] = useState(initial?.site.id ?? '')
  const [locationId, setLocationId] = useState(initial?.location.id ?? '')
  const [departmentId, setDepartmentId] = useState(initial?.department.id ?? '')
  const [custodianId, setCustodianId] = useState(initial?.custodian?.id ?? '')
  const [supplierId, setSupplierId] = useState(initial?.supplier?.id ?? '')
  const [serviceId, setServiceId] = useState(initial?.service_vendor?.id ?? '')
  const [conditionId, setConditionId] = useState(initial?.condition?.id ?? '')
  const [status, setStatus] = useState(initial?.status ?? 'AKTIF')
  const [isTool, setIsTool] = useState(initial?.is_tool ?? false)
  const [cost, setCost] = useState(initial?.acquisition_cost ?? '')
  const [acquiredAt, setAcquiredAt] = useState(initial?.acquired_at ?? '')
  // What was typed in the category fields; null until something is: then the
  // stored values of the asset show.
  const [customEdits, setCustomEdits] = useState<FormValues | null>(null)
  const [errors, setErrors] = useState<FieldErrors>({})
  const [message, setMessage] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const headingId = useId()
  const formRef = useRef<HTMLFormElement>(null)

  // Whether the caller may set the cost: an existing asset says so by showing
  // it. For a new one the server decides.
  const costVisible = !editing || initial.acquisition_cost !== undefined

  const [categories, reloadCategories] = useLoad(useCallback((s: AbortSignal) => categoryApi.list(token, s), [token]))
  const [companies, reloadCompanies] = useLoad(useCallback((s: AbortSignal) => orgApi.listCompanies(token, s), [token]))
  // A new asset starts in the only company there is.
  const companyId = pickedCompany || (companies.kind === 'ok' && companies.data.length === 1 ? companies.data[0].id : '')
  const [conditions] = useLoad(useCallback((s: AbortSignal) => configApi.listConditions(token, s), [token]))
  const [suppliers] = useLoad(
    useCallback((s: AbortSignal) => vendorApi.list(token, { role: 'SUPPLIER', active: 'true', query: '' }, null, s), [token]),
  )
  const [services] = useLoad(
    useCallback((s: AbortSignal) => vendorApi.list(token, { role: 'SERVICE', active: 'true', query: '' }, null, s), [token]),
  )
  const [sites] = useLoad(
    useCallback((s: AbortSignal) => (companyId ? orgApi.listSites(token, companyId, s) : Promise.resolve([])), [token, companyId]),
  )
  const [departments] = useLoad(
    useCallback((s: AbortSignal) => (companyId ? orgApi.listDepartments(token, companyId, s) : Promise.resolve([])), [token, companyId]),
  )
  const [employees] = useLoad(
    useCallback(
      (s: AbortSignal) =>
        companyId ? employeeApi.list(token, { companyId, active: 'true', query: '' }, null, s).then((p) => p.items) : Promise.resolve([]),
      [token, companyId],
    ),
  )
  const [locations] = useLoad(
    useCallback((s: AbortSignal) => (siteId ? locationApi.list(token, siteId, s) : Promise.resolve([])), [token, siteId]),
  )

  const category = categories.kind === 'ok' ? categories.data.find((c) => c.id === categoryId) : undefined
  const defs = useMemo(() => category?.fields ?? [], [category])
  const custom = customEdits ?? toFormValues(defs, initial?.custom_fields)
  const initialLocationId = initial?.location.id
  const selectableLocations = useMemo(
    () => (locations.kind === 'ok' ? locations.data.filter((l) => l.is_active || l.id === initialLocationId) : []),
    [locations, initialLocationId],
  )

  useEffect(() => {
    if (Object.keys(errors).length === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [errors])

  const changeCategory = (id: string) => {
    setCategoryId(id)
    setCustomEdits({})
  }
  const changeCompany = (id: string) => {
    setCompanyId(id)
    setSiteId('')
    setLocationId('')
    setDepartmentId('')
    setCustodianId('')
  }
  const changeSite = (id: string) => {
    setSiteId(id)
    setLocationId('')
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const local: FieldErrors = {}
    if (!name.trim()) local.name = 'required'
    if (!editing && !categoryId) local.category_id = 'required'
    if (!locationId) local.location_id = 'required'
    if (!departmentId) local.department_id = 'required'
    if (cost.trim() && !COST.test(cost.trim())) local.acquisition_cost = 'invalid_format'
    if (acquiredAt && !/^\d{4}-\d{2}-\d{2}$/.test(acquiredAt)) local.acquired_at = 'invalid_format'
    const customErrors = validateValues(defs, custom, initial?.custom_fields)
    const all = { ...customErrors, ...local }
    if (Object.keys(all).length > 0) {
      setErrors(all)
      setMessage('Periksa kembali isian yang ditandai.')
      return
    }
    const input: AssetInput = {
      name: name.trim(),
      location_id: locationId,
      department_id: departmentId,
      custodian_employee_id: custodianId || null,
      supplier_vendor_id: supplierId || null,
      service_vendor_id: serviceId || null,
      condition_id: conditionId || null,
      status,
      is_tool: isTool,
      acquired_at: acquiredAt || null,
      custom_fields: toStoredValues(defs, custom),
    }
    if (!editing) input.category_id = categoryId
    if (costVisible) input.acquisition_cost = cost.trim() || null
    setBusy(true)
    setErrors({})
    setMessage(null)
    onSubmit(input)
      .catch((err: unknown) => {
        if (err instanceof ApiError) setErrors(err.fields)
        setMessage(assetErrorMessage(err))
      })
      .finally(() => setBusy(false))
  }

  const loadError = [categories, companies].find((l) => l.kind === 'error')
  const statusOptions: string[] = manualStatuses.includes(status as (typeof manualStatuses)[number])
    ? [...manualStatuses]
    : [status, ...manualStatuses]
  const opts = <T extends { id: string }>(l: { kind: string; data?: T[] }, label: (t: T) => string): Option[] =>
    l.kind === 'ok' && l.data ? l.data.map((t) => ({ id: t.id, label: label(t) })) : []

  return (
    <form
      ref={formRef}
      onSubmit={submit}
      aria-labelledby={hideHeader ? undefined : headingId}
      aria-label={hideHeader ? (editing ? `Ubah aset ${initial.asset_code}` : 'Tambah aset') : undefined}
      className="space-y-5"
      noValidate
    >
      {!hideHeader && (
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border pb-3">
          <div>
            <h2 id={headingId} className="text-lg font-bold text-ink">
              {editing ? `Ubah aset ${initial.asset_code}` : 'Aset baru'}
            </h2>
            <p className="text-xs font-medium text-ink-muted">
              {editing ? 'Perbarui data aset. Perubahan dicatat di linimasa riwayat.' : 'Isi identitas, lokasi, dan detail perolehan aset.'}
            </p>
          </div>
        </div>
      )}

      {loadError && <LoadStatus state={loadError} onRetry={() => (categories.kind === 'error' ? reloadCategories() : reloadCompanies())} />}

      <fieldset disabled={busy} className="space-y-4">
        <FormGroup title="Identitas & Status">
          <div className="sm:col-span-2">
            <Field label="Nama" error={errors.name} errorText={assetFieldMessage('name', errors.name)}>
              {(p) => <input {...p} className={inputClass} value={name} maxLength={200} autoComplete="off" onChange={(e) => setName(e.target.value)} />}
            </Field>
          </div>
          {editing ? (
            <div className="space-y-1">
              <p className="text-sm font-medium text-ink">Kategori</p>
              <p className="flex min-h-[42px] items-center rounded-[11px] border border-border bg-soft-surface px-3 text-[13px] font-semibold text-ink-secondary">
                {initial.category.name}
              </p>
            </div>
          ) : (
            <Pick
              field="category_id"
              label="Kategori"
              value={categoryId}
              empty="Pilih kategori…"
              error={errors.category_id}
              options={opts(categories.kind === 'ok' ? { kind: 'ok', data: categories.data.filter((c) => c.is_active) } : categories, (c) => `${c.name} (${c.code})`)}
              onChange={changeCategory}
            />
          )}
          <Pick
            field="status"
            label="Status"
            value={status}
            error={errors.status}
            options={statusOptions.map((s) => ({ id: s, label: statusLabels[s] ?? s }))}
            onChange={setStatus}
          />
          <Pick
            field="condition_id"
            label="Kondisi"
            value={conditionId}
            empty="Belum dinilai"
            error={errors.condition_id}
            options={opts(conditions, (c) => c.name)}
            onChange={setConditionId}
          />
          <div className="flex items-end">
            <label className="flex min-h-[42px] w-full cursor-pointer items-center gap-2.5 rounded-[11px] border border-border bg-surface px-3 text-sm font-medium text-ink">
              <input type="checkbox" className="size-4 accent-primary" checked={isTool} onChange={(e) => setIsTool(e.target.checked)} />
              Alat kerja (bisa dipinjam)
            </label>
          </div>
        </FormGroup>

        <FormGroup title="Lokasi & Organisasi">
          <Pick
            field="company_id"
            label="Perusahaan"
            value={companyId}
            empty="Pilih perusahaan…"
            disabled={editing}
            options={opts(companies, (c) => `${c.name} (${c.code})`)}
            onChange={changeCompany}
          />
          <Pick
            field="site_id"
            label="Site"
            value={siteId}
            empty="Pilih site…"
            options={opts(sites, (s) => `${s.name} (${s.code})`)}
            onChange={changeSite}
          />
          <Field label="Lokasi" error={errors.location_id} errorText={assetFieldMessage('location_id', errors.location_id)}>
            {(p) => (
              <TreeSelect
                {...p}
                items={selectableLocations}
                parentOf={parentOfLocation}
                value={locationId || null}
                emptyLabel={siteId ? 'Pilih lokasi…' : 'Pilih site dulu'}
                onChange={(id) => setLocationId(id ?? '')}
              />
            )}
          </Field>
          <Pick
            field="department_id"
            label="Departemen"
            value={departmentId}
            empty="Pilih departemen…"
            error={errors.department_id}
            options={opts(departments, (d) => `${d.name} (${d.code})`)}
            onChange={setDepartmentId}
          />
        </FormGroup>

        <FormGroup title="Penanggung Jawab & Vendor">
          <Pick
            field="custodian_employee_id"
            label="Custodian"
            value={custodianId}
            empty="Tanpa custodian"
            error={errors.custodian_employee_id}
            options={opts(employees, (e) => `${e.name} (${e.employee_no})`)}
            onChange={setCustodianId}
          />
          <Pick
            field="supplier_vendor_id"
            label="Supplier"
            value={supplierId}
            empty="Tanpa supplier"
            error={errors.supplier_vendor_id}
            options={opts(suppliers.kind === 'ok' ? { kind: 'ok', data: suppliers.data.items } : suppliers, (v) => v.name)}
            onChange={setSupplierId}
          />
          <Pick
            field="service_vendor_id"
            label="Vendor servis"
            value={serviceId}
            empty="Tanpa vendor servis"
            error={errors.service_vendor_id}
            options={opts(services.kind === 'ok' ? { kind: 'ok', data: services.data.items } : services, (v) => v.name)}
            onChange={setServiceId}
          />
        </FormGroup>

        <FormGroup title="Perolehan">
          {costVisible && (
            <Field
              label="Nilai perolehan (Rp)"
              error={errors.acquisition_cost}
              errorText={assetFieldMessage('acquisition_cost', errors.acquisition_cost)}
              hint="Angka saja, boleh dua desimal. Boleh dikosongkan."
            >
              {(p) => (
                <input {...p} className={inputClass} inputMode="decimal" value={cost} maxLength={19} autoComplete="off" onChange={(e) => setCost(e.target.value)} />
              )}
            </Field>
          )}
          <Field label="Tanggal perolehan" error={errors.acquired_at} errorText={assetFieldMessage('acquired_at', errors.acquired_at)}>
            {(p) => <input {...p} type="date" className={inputClass} value={acquiredAt} onChange={(e) => setAcquiredAt(e.target.value)} />}
          </Field>
        </FormGroup>

        {defs.some((d) => !d.archived) && (
          <div className="space-y-3 rounded-[14px] border border-border bg-canvas/40 p-4">
            <h3 className="text-xs font-bold uppercase tracking-[0.04em] text-ink-secondary">Field kategori</h3>
            <DynamicFields defs={defs} values={custom} onChange={setCustomEdits} errors={errors} />
          </div>
        )}
      </fieldset>

      {message && (
        <p role="alert" className="rounded-[12px] border border-danger-outline bg-tone-danger-bg px-3.5 py-2.5 text-sm font-medium text-destructive">
          {message}
        </p>
      )}

      <div className="flex flex-wrap items-center gap-2.5 border-t border-border pt-4">
        <Button type="submit" disabled={busy}>
          {busy ? 'Menyimpan…' : 'Simpan'}
        </Button>
        <Button type="button" variant="outline" disabled={busy} onClick={onCancel}>
          Batal
        </Button>
      </div>
    </form>
  )
}
