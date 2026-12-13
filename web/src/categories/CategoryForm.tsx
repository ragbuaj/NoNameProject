import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Plus, Trash2 } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { FieldRequirement, Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { formatStatusLabel, statusBadgeVariant } from '@/components/ui/status'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { DynamicFields } from '@/fields/DynamicFields'
import type { FieldDef, FieldType, FormValues } from '@/fields/values'
import { useT } from '@/i18n'
import { ApiError, fieldMessage, type FieldErrors } from '@/org/api'

import { categoryErrorMessage, type Category, type CategoryInput } from './api'

function Field({
  label,
  required,
  error,
  errorText,
  hint,
  children,
}: {
  label: string
  required?: boolean
  error?: string
  errorText?: string
  hint?: string
  children: (props: { id: string; 'aria-invalid': boolean; 'aria-describedby'?: string; 'aria-required'?: boolean }) => ReactNode
}) {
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
      {children({
        id,
        'aria-invalid': Boolean(error),
        'aria-describedby': message ? msgId : undefined,
        'aria-required': required ? true : undefined,
      })}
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

const typeLabelsId: Record<FieldType, string> = {
  text: 'Teks',
  number: 'Angka',
  date: 'Tanggal',
  choice: 'Pilihan',
  boolean: 'Ya/Tidak',
}

const typeLabelsEn: Record<FieldType, string> = {
  text: 'Text',
  number: 'Number',
  date: 'Date',
  choice: 'Choice',
  boolean: 'Yes/No',
}

const fieldTextsId: Record<string, string> = {
  invalid_format: 'Huruf kecil, angka, dan garis bawah (maks. 40), diawali huruf.',
  duplicate: 'Sudah dipakai di kategori ini.',
  too_long: 'Terlalu panjang.',
  too_many: 'Terlalu banyak (maksimal 50 field, 100 pilihan).',
  immutable: 'Tipe field yang sudah disimpan tidak bisa diganti.',
  removed: 'Field yang sudah disimpan tidak bisa dihapus. Arsipkan saja.',
  required: 'Wajib diisi.',
  reserved: 'Kunci ini tidak boleh dipakai.',
  too_large: 'Definisi field terlalu besar.',
}

const fieldTextsEn: Record<string, string> = {
  invalid_format: 'Lowercase letters, numbers, and underscores (max 40), starting with a letter.',
  duplicate: 'Already used in this category.',
  too_long: 'Too long.',
  too_many: 'Too many (maximum 50 fields, 100 options).',
  immutable: 'The type of a saved field cannot be changed.',
  removed: 'Saved fields cannot be deleted. Archive them instead.',
  required: 'Required.',
  reserved: 'This key is reserved and cannot be used.',
  too_large: 'Field definitions are too large.',
}

const optionTextsId: Record<string, string> = {
  required: 'Isi minimal satu pilihan.',
  duplicate: 'Ada pilihan yang sama.',
  invalid: 'Tiap pilihan maks. 100 karakter, tanpa tab.',
  too_many: 'Maksimal 100 pilihan.',
}

const optionTextsEn: Record<string, string> = {
  required: 'Enter at least one option.',
  duplicate: 'Duplicate options found.',
  invalid: 'Each option can be at most 100 characters with no tabs.',
  too_many: 'Maximum 100 options.',
}

const reservedKeys = ['constructor', 'prototype']
const CODE_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._-]{0,49}$/
const KEY_PATTERN = /^[a-z][a-z0-9_]{0,39}$/

const headerTextsEn: Record<string, string> = {
  required: 'Required.',
  invalid_format: 'Letters, numbers, dots, hyphens, and underscores only (max 50), starting with a letter or number.',
  too_long: 'Maximum 200 characters.',
  invalid_characters: 'Contains disallowed characters.',
  taken: 'This code is already taken.',
}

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
  /** Hides the visible heading when rendered inside a Dialog with DialogTitle. */
  hideHeading?: boolean
}

/** A category with its extra field definitions, and a preview of the inputs. */
export function CategoryForm({ initial, onSubmit, onDelete, onCancel, focusHeading, hideHeading = false }: CategoryFormProps) {
  const { locale, t, l } = useT()
  const typeLabels = locale === 'en' ? typeLabelsEn : typeLabelsId
  const fieldTexts = locale === 'en' ? fieldTextsEn : fieldTextsId
  const optionTexts = locale === 'en' ? optionTextsEn : optionTextsId
  const message = (code: string | undefined) => (code ? (fieldTexts[code] ?? (locale === 'en' ? (headerTextsEn[code] ?? 'Invalid value.') : fieldMessage(code))) : undefined)
  const headerMessage = (code: string | undefined) => (code ? (locale === 'en' ? (headerTextsEn[code] ?? 'Invalid value.') : fieldMessage(code)) : undefined)

  const [code, setCode] = useState(initial?.code ?? '')
  const [name, setName] = useState(initial?.name ?? '')
  const [active, setActive] = useState(initial?.is_active ?? true)
  const [rows, setRows] = useState<Row[]>(() =>
    (initial?.fields ?? []).map((def, id) => ({ id, def, options: (def.options ?? []).join('\n'), saved: true, keyTouched: true })),
  )
  const nextId = useRef(rows.length)
  const [preview, setPreview] = useState<FormValues>({})
  const [errors, setErrors] = useState<FieldErrors>({})
  const [focusTick, setFocusTick] = useState(0)
  const [alert, setAlert] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const headingId = useId()
  const activeId = useId()
  const formRef = useRef<HTMLFormElement>(null)
  const headingRef = useRef<HTMLHeadingElement>(null)
  const addRef = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    if (focusHeading) headingRef.current?.focus()
  }, [focusHeading])

  useEffect(() => {
    if (focusTick === 0) return
    formRef.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [focusTick])

  const clearError = (...keys: string[]) => {
    setErrors((prev) => {
      if (!keys.some((k) => prev[k])) return prev
      const next = { ...prev }
      for (const k of keys) delete next[k]
      if (Object.keys(next).length === 0) setAlert(null)
      return next
    })
  }

  const patch = (id: number, change: (row: Row) => Row) => setRows((all) => all.map((r) => (r.id === id ? change(r) : r)))
  const patchDef = (id: number, def: Partial<FieldDef>) => patch(id, (r) => ({ ...r, def: { ...r.def, ...def } }))
  // Errors are addressed by position, so they go stale once rows move.
  const removeRow = (id: number) => {
    setRows((all) => all.filter((r) => r.id !== id))
    setErrors({})
    setAlert(null)
    addRef.current?.focus()
  }
  const addRow = () =>
    setRows((all) => [
      ...all,
      { id: nextId.current++, def: { key: '', label: '', type: 'text', required: false }, options: '', saved: false, keyTouched: false },
    ])

  const run = async (action: () => Promise<void>) => {
    setBusy(true)
    setAlert(null)
    setErrors({})
    try {
      await action()
    } catch (err) {
      if (err instanceof ApiError) {
        setErrors(err.fields)
        if (Object.keys(err.fields).length > 0) setFocusTick((n) => n + 1)
      }
      setAlert(categoryErrorMessage(err, locale))
    } finally {
      setBusy(false)
    }
  }

  const validateForm = (): FieldErrors => {
    const local: FieldErrors = {}
    const trimmedCode = code.trim()
    if (!trimmedCode) local.code = 'required'
    else if (!CODE_PATTERN.test(trimmedCode)) local.code = 'invalid_format'

    const trimmedName = name.trim()
    if (!trimmedName) local.name = 'required'
    else if ([...trimmedName].length > 200) local.name = 'too_long'

    if (rows.length > 50) local.fields = 'too_many'

    const seenKeys = new Set<string>()
    for (let i = 0; i < rows.length; i++) {
      const def = toDef(rows[i])
      if (def.archived) {
        if (def.key) seenKeys.add(def.key)
        continue
      }
      if (!def.label) local[`fields.${i}.label`] = 'required'
      else if ([...def.label].length > 100) local[`fields.${i}.label`] = 'too_long'

      if (!def.key) local[`fields.${i}.key`] = 'required'
      else if (reservedKeys.includes(def.key)) local[`fields.${i}.key`] = 'reserved'
      else if (!KEY_PATTERN.test(def.key)) local[`fields.${i}.key`] = 'invalid_format'
      else if (seenKeys.has(def.key)) local[`fields.${i}.key`] = 'duplicate'
      else seenKeys.add(def.key)

      if (def.type === 'choice') {
        const opts = def.options ?? []
        if (opts.length === 0) local[`fields.${i}.options`] = 'required'
        else if (opts.length > 100) local[`fields.${i}.options`] = 'too_many'
        else if (opts.some((o) => [...o].length > 100 || o.includes('\t'))) local[`fields.${i}.options`] = 'invalid'
        else if (new Set(opts).size !== opts.length) local[`fields.${i}.options`] = 'duplicate'
      }
    }
    return local
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const local = validateForm()
    if (Object.keys(local).length > 0) {
      setErrors(local)
      setAlert(l('Periksa kembali isian yang ditandai.', 'Please review the highlighted fields.'))
      setFocusTick((n) => n + 1)
      return
    }
    void run(() => onSubmit({ code: code.trim(), name: name.trim(), is_active: active, fields: rows.map(toDef) }))
  }

  const remove = () => {
    if (
      !onDelete ||
      !window.confirm(
        l(
          `Hapus kategori "${initial?.name}"? Tindakan ini tidak bisa dibatalkan.`,
          `Delete category "${initial?.name}"? This action cannot be undone.`,
        ),
      )
    ) {
      return
    }
    void run(onDelete)
  }

  const formTitle = initial ? t('categories.edit') : t('categories.new')

  return (
    <form
      ref={formRef}
      onSubmit={submit}
      aria-labelledby={hideHeading ? undefined : headingId}
      aria-label={hideHeading ? formTitle : undefined}
      className="space-y-4"
      noValidate
    >
      <div className={hideHeading ? 'flex items-center justify-end' : 'flex flex-wrap items-center justify-between gap-2'}>
        {!hideHeading && (
          <h2 ref={headingRef} id={headingId} tabIndex={-1} className="text-base font-semibold text-foreground">
            {formTitle}
          </h2>
        )}
        <Badge variant={statusBadgeVariant(active ? 'AKTIF' : 'NONAKTIF')} dot>
          {formatStatusLabel(active ? 'AKTIF' : 'NONAKTIF', locale)}
        </Badge>
      </div>
      {/* Nothing typed during a save would be kept, so inputs are locked. */}
      <fieldset disabled={busy} className="space-y-4">
      <div className="grid gap-3 md:grid-cols-[12rem_1fr]">
        <Field label={t('assets.col.code')} required error={errors.code} errorText={headerMessage(errors.code)} hint={l('Contoh: KDR', 'Example: KDR')}>
          {(p) => (
            <Input
              {...p}
              className="bg-card font-mono uppercase"
              value={code}
              maxLength={50}
              autoComplete="off"
              onChange={(e) => {
                setCode(e.target.value)
                clearError('code')
              }}
            />
          )}
        </Field>
        <Field label={t('assets.col.name')} required error={errors.name} errorText={headerMessage(errors.name)}>
          {(p) => (
            <Input
              {...p}
              className="bg-card"
              value={name}
              maxLength={200}
              autoComplete="off"
              onChange={(e) => {
                setName(e.target.value)
                clearError('name')
              }}
            />
          )}
        </Field>
      </div>
      <div className="flex items-center gap-2.5">
        <Switch id={activeId} checked={active} onCheckedChange={setActive} />
        <Label htmlFor={activeId} className="cursor-pointer">
          {formatStatusLabel('AKTIF', locale)}
        </Label>
      </div>

      <Separator />

      <section aria-label={t('categories.fields')} className="space-y-3">
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-foreground">{t('categories.fields')}</h3>
          <Badge variant="neutral" className="font-mono tabular-nums">
            {rows.length} / 50
          </Badge>
        </div>
        {errors.fields && (
          <p role="alert" className="text-sm text-destructive">
            {message(errors.fields)}
          </p>
        )}
        {rows.length === 0 && (
          <p className="text-sm text-muted-foreground">
            {l('Belum ada. Contoh: No. Rangka, MAC Address.', 'None yet. Example: VIN, MAC Address.')}
          </p>
        )}
        {rows.map((row, i) => {
          const err = (property: string) => errors[`fields.${i}.${property}`]
          const archived = Boolean(row.def.archived)
          const title = row.def.label || `Field ${i + 1}`
          const reqId = `${headingId}-req-${row.id}`
          const archId = `${headingId}-arch-${row.id}`
          return (
            <fieldset key={row.id} className="space-y-3 rounded-lg border border-border bg-card p-3.5">
              <legend className="px-1 text-sm font-semibold text-foreground">
                {title}
                {archived && l(' (diarsipkan)', ' (archived)')}
              </legend>
              <div className="grid gap-3 md:grid-cols-3">
                <Field label={l('Label', 'Label')} required error={err('label')} errorText={message(err('label'))}>
                  {(p) => (
                    <Input
                      {...p}
                      className="bg-card"
                      value={row.def.label}
                      maxLength={100}
                      autoComplete="off"
                      disabled={archived}
                      onChange={(e) => {
                        patch(row.id, (r) => ({
                          ...r,
                          def: { ...r.def, label: e.target.value, key: r.keyTouched ? r.def.key : slug(e.target.value) },
                        }))
                        clearError(`fields.${i}.label`, ...(row.keyTouched ? [] : [`fields.${i}.key`]))
                      }}
                    />
                  )}
                </Field>
                <Field
                  label={l('Kunci', 'Key')}
                  required
                  error={err('key')}
                  errorText={message(err('key'))}
                  hint={row.saved ? l('Tidak bisa diganti.', 'Cannot be changed.') : undefined}
                >
                  {(p) => (
                    <Input
                      {...p}
                      className="bg-card font-mono"
                      value={row.def.key}
                      maxLength={40}
                      autoComplete="off"
                      readOnly={row.saved}
                      onChange={(e) => {
                        patch(row.id, (r) => ({ ...r, keyTouched: true, def: { ...r.def, key: e.target.value } }))
                        clearError(`fields.${i}.key`)
                      }}
                    />
                  )}
                </Field>
                <Field label={l('Tipe', 'Type')} required error={err('type')} errorText={message(err('type'))}>
                  {(p) => (
                    <Select
                      value={row.def.type}
                      disabled={row.saved}
                      onValueChange={(v) => {
                        patchDef(row.id, { type: v as FieldType })
                        clearError(`fields.${i}.type`, `fields.${i}.options`)
                        // A value typed for the old type means nothing now.
                        setPreview((prev) => ({ ...prev, [row.def.key]: undefined }))
                      }}
                    >
                      <SelectTrigger {...p} className="w-full bg-card">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {Object.entries(typeLabels).map(([value, label]) => (
                          <SelectItem key={value} value={value}>
                            {label}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  )}
                </Field>
              </div>
              {row.def.type === 'choice' && (
                <Field
                  label={l('Pilihan', 'Options')}
                  required
                  error={err('options')}
                  errorText={optionTexts[err('options') ?? '']}
                  hint={l('Satu pilihan per baris.', 'One option per line.')}
                >
                  {(p) => (
                    <Textarea
                      {...p}
                      className="h-24 bg-card"
                      value={row.options}
                      disabled={archived}
                      onChange={(e) => {
                        patch(row.id, (r) => ({ ...r, options: e.target.value }))
                        clearError(`fields.${i}.options`)
                      }}
                    />
                  )}
                </Field>
              )}
              <div className="flex flex-wrap items-center gap-4 text-sm">
                <div className="flex items-center gap-2">
                  <Switch
                    id={reqId}
                    size="sm"
                    checked={row.def.required}
                    disabled={archived}
                    onCheckedChange={(checked) => patchDef(row.id, { required: checked })}
                  />
                  <Label htmlFor={reqId} className="cursor-pointer font-normal">
                    {l('Wajib', 'Required')}
                  </Label>
                </div>
                {row.saved ? (
                  <div className="flex items-center gap-2">
                    <Switch
                      id={archId}
                      size="sm"
                      checked={row.def.archived ?? false}
                      onCheckedChange={(checked) => {
                        patchDef(row.id, { archived: checked })
                        clearError(`fields.${i}.label`, `fields.${i}.key`, `fields.${i}.options`)
                      }}
                    />
                    <Label htmlFor={archId} className="cursor-pointer font-normal">
                      {l('Arsipkan', 'Archive')}
                    </Label>
                  </div>
                ) : (
                  <Button type="button" size="sm" variant="outline" className="ml-auto" onClick={() => removeRow(row.id)}>
                    <Trash2 aria-hidden="true" /> {l('Buang field', 'Remove field')}
                  </Button>
                )}
              </div>
            </fieldset>
          )
        })}
        <Button ref={addRef} type="button" size="sm" variant="outline" onClick={addRow} disabled={rows.length >= 50}>
          <Plus aria-hidden="true" /> {l('Tambah field', 'Add field')}
        </Button>
      </section>

      {previewDefs(rows).some((d) => !d.archived) && (
        <section
          aria-label={l('Pratinjau isian', 'Field preview')}
          className="space-y-3 rounded-lg border border-border bg-muted/40 p-4"
          // Enter while trying the preview must not save the category.
          onKeyDown={(e) => {
            if (e.key === 'Enter') e.preventDefault()
          }}
        >
          <h3 className="text-sm font-semibold text-foreground">{l('Pratinjau isian di form aset', 'Preview on asset form')}</h3>
          <DynamicFields defs={previewDefs(rows)} values={preview} onChange={setPreview} />
        </section>
      )}

      </fieldset>

      {alert && (
        <p role="alert" className="text-sm text-destructive">
          {alert}
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={busy}>
          {busy ? t('common.saving') : t('common.save')}
        </Button>
        <Button type="button" variant="outline" disabled={busy} onClick={onCancel}>
          {t('common.cancel')}
        </Button>
        {onDelete && (
          <Button type="button" variant="destructive" className="ml-auto" disabled={busy} onClick={remove}>
            {t('common.delete')}
          </Button>
        )}
      </div>
    </form>
  )
}
