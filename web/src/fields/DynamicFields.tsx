import { cn } from '@/lib/utils'
import { Field } from '@/org/RecordForm'
import { inputClass } from '@/org/form'

import type { FieldDef, FormValues } from './values'

// Large enough to tap, and 16px text so phones do not zoom in (spec 10.1).
const controlClass = `${inputClass} h-11 text-base md:h-[42px] md:text-[13px]`

const messages: Record<string, string> = {
  required: 'Wajib diisi.',
  invalid: 'Isian tidak valid.',
  too_long: 'Maksimal 500 karakter.',
  invalid_characters: 'Mengandung karakter yang tidak diizinkan.',
  archived: 'Field ini sudah diarsipkan dan tidak bisa diubah.',
  unknown: 'Field ini tidak ada di kategori.',
}

const numberMessage = 'Angka tanpa pemisah ribuan, maksimal 15 digit. Contoh: 1500 atau 149,5'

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
              label={def.required ? `${def.label} (wajib)` : def.label}
              error={code}
              errorText={def.type === 'number' && code === 'invalid' ? numberMessage : messages[code ?? '']}
            >
              {(p) => {
                const common = {
                  ...p,
                  className: cn(controlClass, def.type === 'number' && 'font-mono font-semibold'),
                  value,
                  disabled,
                  'aria-required': def.required,
                }
                if (def.type === 'choice' || def.type === 'boolean') {
                  const options =
                    def.type === 'boolean'
                      ? [
                          { value: 'true', label: 'Ya' },
                          { value: 'false', label: 'Tidak' },
                        ]
                      : (def.options ?? []).map((o) => ({ value: o, label: o }))
                  // A stored option that was removed since stays selectable.
                  if (value && !options.some((o) => o.value === value)) {
                    options.push({ value, label: `${value} (pilihan lama)` })
                  }
                  return (
                    <select {...common} onChange={(e) => set(e.target.value)}>
                      <option value="">— Pilih —</option>
                      {options.map((o) => (
                        <option key={o.value} value={o.value}>
                          {o.label}
                        </option>
                      ))}
                    </select>
                  )
                }
                return (
                  <input
                    {...common}
                    type={def.type === 'date' ? 'date' : 'text'}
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
