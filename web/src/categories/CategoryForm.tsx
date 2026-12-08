import { useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react'
import { Plus } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { DynamicFields } from '@/fields/DynamicFields'
import type { FieldDef, FieldType, FormValues } from '@/fields/values'
import { ApiError, fieldMessage, type FieldErrors } from '@/org/api'
import { inputClass } from '@/org/form'
import { Field } from '@/org/RecordForm'

import { categoryErrorMessage, type Category, type CategoryInput } from './api'

const typeLabels: Record<FieldType, string> = {
  text: 'Teks',
  number: 'Angka',
  date: 'Tanggal',
  choice: 'Pilihan',
  boolean: 'Ya/Tidak',
}

const fieldTexts: Record<string, string> = {
  invalid_format: 'Huruf kecil, angka, dan garis bawah (maks. 40), diawali huruf.',
  duplicate: 'Sudah dipakai di kategori ini.',
  too_long: 'Terlalu panjang.',
  too_many: 'Terlalu banyak (maksimal 50 field, 100 pilihan).',
  immutable: 'Tipe field yang sudah disimpan tidak bisa diganti.',
  required: 'Wajib diisi.',
  reserved: 'Kunci ini tidak boleh dipakai.',
  too_large: 'Definisi field terlalu besar.',
}

const optionTexts: Record<string, string> = {
  required: 'Isi minimal satu pilihan.',
  duplicate: 'Ada pilihan yang sama.',
  invalid: 'Tiap pilihan maks. 100 karakter, tanpa tab.',
  too_many: 'Maksimal 100 pilihan.',
}

const message = (code: string | undefined) => (code ? (fieldTexts[code] ?? fieldMessage(code)) : undefined)

const reservedKeys = ['constructor', 'prototype']

/** The definitions the preview can render: one input per usable key. */
function previewDefs(rows: Row[]): FieldDef[] {
  const seen = new Set(['', ...reservedKeys])
  return rows.map(toDef).filter((d) => !seen.has(d.key) && seen.add(d.key))
}

/** One definition being edited. */
interface Row {
  id: number
  def: FieldDef
  /** Options as typed, one per line. */
  options: string
  /** Already saved: key and type are fixed, and it can only be archived. */
  saved: boolean
  keyTouched: boolean
}

function slug(label: string): string {
  return label
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^[^a-z]+/, '')
    .slice(0, 40)
    .replace(/_+$/, '')
}

function toDef(row: Row): FieldDef {
  const { key, label, type, required, archived } = row.def
  const def: FieldDef = { key: key.trim(), label: label.trim(), type, required }
  if (type === 'choice') {
    def.options = row.options
      .split('\n')
      .map((o) => o.trim())
      .filter(Boolean)
  }
  if (archived) def.archived = true
  return def
}

interface CategoryFormProps {
  initial: Category | null
  onSubmit: (input: CategoryInput) => Promise<void>
  onDelete?: () => Promise<void>
  onCancel: () => void
  /** Moves the focus to the heading, after a save remounted the form. */
  focusHeading?: boolean
}

/** A category with its extra field definitions, and a preview of the inputs. */
export function CategoryForm({ initial, onSubmit, onDelete, onCancel, focusHeading }: CategoryFormProps) {
  const [code, setCode] = useState(initial?.code ?? '')
  const [name, setName] = useState(initial?.name ?? '')
  const [active, setActive] = useState(initial?.is_active ?? true)
  const [rows, setRows] = useState<Row[]>(() =>
    (initial?.fields ?? []).map((def, id) => ({ id, def, options: (def.options ?? []).join('\n'), saved: true, keyTouched: true })),
  )
  const nextId = useRef(rows.length)
  const [preview, setPreview] = useState<FormValues>({})
  const [errors, setErrors] = useState<FieldErrors>({})
  const [alert, setAlert] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const headingId = useId()
  const formRef = useRef<HTMLFormElement>(null)
  const headingRef = useRef<HTMLHeadingElement>(null)
  const addRef = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    if (focusHeading) headingRef.current?.focus()
  }, [focusHeading])

  useEffect(() => {
    if (Object.keys(errors).length === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [errors])

  const patch = (id: number, change: (row: Row) => Row) => setRows((all) => all.map((r) => (r.id === id ? change(r) : r)))
  const patchDef = (id: number, def: Partial<FieldDef>) => patch(id, (r) => ({ ...r, def: { ...r.def, ...def } }))
  // Errors are addressed by position, so they go stale once rows move.
  const removeRow = (id: number) => {
    setRows((all) => all.filter((r) => r.id !== id))
    setErrors({})
    addRef.current?.focus()
  }
  const addRow = () =>
    setRows((all) => [
      ...all,
      { id: nextId.current++, def: { key: '', label: '', type: 'text', required: false }, options: '', saved: false, keyTouched: false },
    ])

  const activePreviewDefs = useMemo(() => previewDefs(rows), [rows])
  const hasActivePreview = activePreviewDefs.some((d) => !d.archived)

  const run = async (action: () => Promise<void>) => {
    setBusy(true)
    setAlert(null)
    setErrors({})
    try {
      await action()
    } catch (err) {
      if (err instanceof ApiError) setErrors(err.fields)
      setAlert(categoryErrorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    void run(() => onSubmit({ code: code.trim(), name: name.trim(), is_active: active, fields: rows.map(toDef) }))
  }

  const remove = () => {
    if (!onDelete || !window.confirm(`Hapus kategori "${initial?.name}"? Tindakan ini tidak bisa dibatalkan.`)) return
    void run(onDelete)
  }

  return (
    <form ref={formRef} onSubmit={submit} aria-labelledby={headingId} className="space-y-4" noValidate>
      <h2 ref={headingRef} id={headingId} tabIndex={-1} className="text-[15px] font-bold text-ink outline-none">
        {initial ? 'Ubah kategori' : 'Kategori baru'}
      </h2>
      {/* Nothing typed during a save would be kept, so inputs are locked. */}
      <fieldset disabled={busy} className="space-y-4">
        <div className="grid gap-3.5 md:grid-cols-[12rem_1fr]">
          <Field label="Kode" error={errors.code} errorText={fieldMessage(errors.code)} hint="Contoh: KDR">
            {(p) => (
              <input
                {...p}
                className={`${inputClass} font-mono`}
                value={code}
                maxLength={50}
                autoComplete="off"
                onChange={(e) => setCode(e.target.value)}
              />
            )}
          </Field>
          <Field label="Nama" error={errors.name}>
            {(p) => <input {...p} className={inputClass} value={name} maxLength={200} autoComplete="off" onChange={(e) => setName(e.target.value)} />}
          </Field>
        </div>
        <label className="flex items-center gap-2.5 text-[13px] font-medium text-ink">
          <input
            type="checkbox"
            className="size-4 rounded border-border accent-primary outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
            checked={active}
            onChange={(e) => setActive(e.target.checked)}
          />
          Aktif
        </label>

        <section aria-label="Field tambahan" className="space-y-3 border-t border-border pt-4">
          <div className="flex items-center justify-between gap-2">
            <h3 className="text-[14px] font-bold text-ink">Field tambahan</h3>
            <Button ref={addRef} type="button" size="sm" variant="outline" onClick={addRow} disabled={rows.length >= 50}>
              <Plus aria-hidden="true" /> Tambah field
            </Button>
          </div>
          {errors.fields && <p className="text-xs font-medium text-destructive">{message(errors.fields)}</p>}
          {rows.length === 0 && <p className="text-[13px] text-ink-secondary">Belum ada. Contoh: No. Rangka, MAC Address.</p>}
          {rows.map((row, i) => {
            const err = (property: string) => errors[`fields.${i}.${property}`]
            const title = row.def.label || `Field ${i + 1}`
            return (
              <fieldset key={row.id} className="space-y-3 rounded-[14px] border border-border bg-canvas/50 p-4">
                <legend className="px-1 text-[13px] font-bold text-ink">
                  {title}
                  {row.def.archived && ' (diarsipkan)'}
                </legend>
                <div className="grid gap-3 md:grid-cols-3">
                  <Field label="Label" error={err('label')} errorText={message(err('label'))}>
                    {(p) => (
                      <input
                        {...p}
                        className={inputClass}
                        value={row.def.label}
                        maxLength={100}
                        autoComplete="off"
                        onChange={(e) =>
                          patch(row.id, (r) => ({
                            ...r,
                            def: { ...r.def, label: e.target.value, key: r.keyTouched ? r.def.key : slug(e.target.value) },
                          }))
                        }
                      />
                    )}
                  </Field>
                  <Field label="Kunci" error={err('key')} errorText={message(err('key'))} hint={row.saved ? 'Tidak bisa diganti.' : undefined}>
                    {(p) => (
                      <input
                        {...p}
                        className={`${inputClass} font-mono`}
                        value={row.def.key}
                        maxLength={40}
                        autoComplete="off"
                        readOnly={row.saved}
                        onChange={(e) => patch(row.id, (r) => ({ ...r, keyTouched: true, def: { ...r.def, key: e.target.value } }))}
                      />
                    )}
                  </Field>
                  <Field label="Tipe" error={err('type')} errorText={message(err('type'))}>
                    {(p) => (
                      <select
                        {...p}
                        className={inputClass}
                        value={row.def.type}
                        disabled={row.saved}
                        onChange={(e) => {
                          patchDef(row.id, { type: e.target.value as FieldType })
                          // A value typed for the old type means nothing now.
                          setPreview((v) => ({ ...v, [row.def.key]: undefined }))
                        }}
                      >
                        {Object.entries(typeLabels).map(([value, label]) => (
                          <option key={value} value={value}>
                            {label}
                          </option>
                        ))}
                      </select>
                    )}
                  </Field>
                </div>
                {row.def.type === 'choice' && (
                  <Field label="Pilihan" error={err('options')} errorText={optionTexts[err('options') ?? '']} hint="Satu pilihan per baris.">
                    {(p) => (
                      <textarea
                        {...p}
                        className={`${inputClass} h-24 py-2`}
                        value={row.options}
                        onChange={(e) => patch(row.id, (r) => ({ ...r, options: e.target.value }))}
                      />
                    )}
                  </Field>
                )}
                <div className="flex flex-wrap items-center gap-4 text-[13px] font-medium text-ink">
                  <label className="flex items-center gap-2">
                    <input
                      type="checkbox"
                      className="size-4 rounded border-border accent-primary outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
                      checked={row.def.required}
                      onChange={(e) => patchDef(row.id, { required: e.target.checked })}
                    />
                    Wajib
                  </label>
                  {row.saved ? (
                    <label className="flex items-center gap-2">
                      <input
                        type="checkbox"
                        className="size-4 rounded border-border accent-primary outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
                        checked={row.def.archived ?? false}
                        onChange={(e) => patchDef(row.id, { archived: e.target.checked })}
                      />
                      Arsipkan
                    </label>
                  ) : (
                    <Button type="button" size="sm" variant="outline" className="ml-auto" onClick={() => removeRow(row.id)}>
                      Buang field
                    </Button>
                  )}
                </div>
              </fieldset>
            )
          })}
        </section>

        {hasActivePreview && (
          <section
            aria-label="Pratinjau isian"
            className="space-y-3 rounded-[14px] border border-border bg-canvas p-4"
            // Enter while trying the preview must not save the category.
            onKeyDown={(e) => {
              if (e.key === 'Enter') e.preventDefault()
            }}
          >
            <h3 className="text-[13px] font-bold text-ink">Pratinjau isian di form aset</h3>
            <DynamicFields defs={activePreviewDefs} values={preview} onChange={setPreview} />
          </section>
        )}
      </fieldset>

      {alert && (
        <p role="alert" className="rounded-[11px] border border-danger-outline bg-tone-danger-bg px-3 py-2 text-[13px] font-medium text-tone-danger-fg">
          {alert}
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
