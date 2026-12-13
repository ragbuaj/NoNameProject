import { useId, type ReactNode } from 'react'

import { DatePicker } from '@/components/ui/date-picker'
import { Input } from '@/components/ui/input'
import { FieldRequirement, Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { useT } from '@/i18n'
import { fieldMessage } from '@/org/api'

import type { FieldDef, FormValues } from './values'

function Field({
  label,
  required,
  error,
  errorText,
  children,
}: {
  label: string
  required?: boolean
  error?: string
  errorText?: string
  children: (props: { id: string; 'aria-invalid': boolean; 'aria-describedby'?: string }) => ReactNode
}) {
  const { locale } = useT()
  const id = useId()
  const msgId = `${id}-msg`
  const message = error ? (errorText ?? fieldMessage(error, locale)) : undefined
  return (
    <div className="space-y-1.5">
      <Label htmlFor={id}>
        {label}
        <FieldRequirement required={required} />
      </Label>
      {children({ id, 'aria-invalid': Boolean(error), 'aria-describedby': message ? msgId : undefined })}
      {message && (
        <p id={msgId} role="alert" className="text-xs font-medium text-destructive">
          {message}
        </p>
      )}
    </div>
  )
}

// Large enough to tap, and 16px text so phones do not zoom in (spec 10.1).
const EMPTY_CHOICE = 'empty'
const encodeChoice = (v: string) => `v:${v}`
const decodeChoice = (v: string) => (v === EMPTY_CHOICE ? '' : v.slice(2))
const inputSizeClass = 'h-11 bg-card text-base md:h-9 md:text-sm'

const messagesId: Record<string, string> = {
  required: 'Wajib diisi.',
  invalid: 'Isian tidak valid.',
  too_long: 'Maksimal 500 karakter.',
  invalid_characters: 'Mengandung karakter yang tidak diizinkan.',
  archived: 'Field ini sudah diarsipkan dan tidak bisa diubah.',
  unknown: 'Field ini tidak ada di kategori.',
}

const messagesEn: Record<string, string> = {
  required: 'Required.',
  invalid: 'Invalid value.',
  too_long: 'Maximum 500 characters.',
  invalid_characters: 'Contains disallowed characters.',
  archived: 'This field is archived and cannot be changed.',
  unknown: 'This field does not belong to the category.',
}

interface DynamicFieldsProps {
  defs: FieldDef[]
  values: FormValues
  onChange: (values: FormValues) => void
  /** Error code by field key, from validateValues or the API. */
  errors?: Partial<Record<string, string>>
  disabled?: boolean
}

/**
 * Inputs for the custom fields of a category, in the order of the
 * definitions. Archived fields are not shown. Controlled: pair it with
 * toFormValues, validateValues and toStoredValues.
 */
export function DynamicFields({ defs, values, onChange, errors = {}, disabled }: DynamicFieldsProps) {
  const { locale, t, l } = useT()
  const messages = locale === 'en' ? messagesEn : messagesId
  const numberMessage = l(
    'Angka tanpa pemisah ribuan, maksimal 15 digit. Contoh: 1500 atau 149,5',
    'Number without thousand separators, up to 15 digits. Example: 1500 or 149.5',
  )

  return (
    <div className="space-y-3">
      {defs
        .filter((def) => !def.archived)
        .map((def) => {
          const value = values[def.key] ?? ''
          const code = errors[def.key]
          const set = (v: string) => onChange({ ...values, [def.key]: v })
          return (
            <Field
              key={def.key}
              label={def.label}
              required={def.required}
              error={code}
              errorText={def.type === 'number' && code === 'invalid' ? numberMessage : messages[code ?? '']}
            >
              {(p) => {
                if (def.type === 'choice' || def.type === 'boolean') {
                  const options =
                    def.type === 'boolean'
                      ? [
                          { value: 'true', label: t('common.yes') },
                          { value: 'false', label: t('common.no') },
                        ]
                      : (def.options ?? []).map((o) => ({ value: o, label: o }))
                  // A stored option that was removed since stays selectable.
                  if (value && !options.some((o) => o.value === value)) {
                    options.push({
                      value,
                      label: l(`${value} (pilihan lama)`, `${value} (previous option)`),
                    })
                  }
                  return (
                    <Select
                      value={value ? encodeChoice(value) : EMPTY_CHOICE}
                      disabled={disabled}
                      onValueChange={(v) => set(decodeChoice(v))}
                    >
                      <SelectTrigger
                        {...p}
                        className="w-full bg-card text-base data-[size=default]:h-11 md:text-sm md:data-[size=default]:h-9"
                        aria-required={def.required || undefined}
                      >
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value={EMPTY_CHOICE}>{l('— Pilih —', '— Select —')}</SelectItem>
                        {options.map((o) => (
                          <SelectItem key={o.value} value={encodeChoice(o.value)}>
                            {o.label}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  )
                }
                if (def.type === 'date') {
                  return (
                    <DatePicker
                      id={p.id}
                      aria-invalid={p['aria-invalid']}
                      aria-describedby={p['aria-describedby']}
                      aria-required={def.required || undefined}
                      value={value}
                      onChange={set}
                      disabled={disabled}
                      clearable={!def.required}
                      className={inputSizeClass}
                    />
                  )
                }
                return (
                  <Input
                    {...p}
                    className={inputSizeClass}
                    value={value}
                    disabled={disabled}
                    aria-required={def.required || undefined}
                    type="text"
                    inputMode={def.type === 'number' ? 'decimal' : undefined}
                    maxLength={def.type === 'text' ? 500 : undefined}
                    autoComplete="off"
                    onChange={(e) => set(e.target.value)}
                  />
                )
              }}
            </Field>
          )
        })}
    </div>
  )
}
