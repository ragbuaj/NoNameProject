// Custom field definitions and the values of one record. The server is the
// authority (backend/internal/customfields); these checks only show most
// mistakes at once. Rules: docs/kategori-aset.md.

export type FieldType = 'text' | 'number' | 'date' | 'choice' | 'boolean'

export interface FieldDef {
  key: string
  label: string
  type: FieldType
  required: boolean
  options?: string[]
  archived?: boolean
}

/** What the inputs hold, by field key. Everything is text while editing. */
export type FormValues = Partial<Record<string, string>>

/** The custom_fields object as the API stores it. */
export type StoredValues = Partial<Record<string, string | number | boolean>>

const maxDigits = 15
const maxDecimals = 6

/** A number typed with a decimal comma or point; null when it is neither. */
function parseNumber(text: string): number | null {
  // "1.500" usually means one thousand five hundred here; refuse to guess.
  if (/^-?[1-9]\d{0,2}(\.\d{3})+$/.test(text)) return null
  const m = /^-?(\d+)(?:[.,](\d+))?$/.exec(text)
  if (!m) return null
  const [, whole, fraction = ''] = m
  if (fraction.length > maxDecimals || (whole + fraction).replace(/^0+/, '').length > maxDigits) return null
  return Number(text.replace(',', '.'))
}

export function toFormValues(defs: FieldDef[], stored: StoredValues = {}): FormValues {
  const out: FormValues = {}
  for (const def of defs) {
    const v = stored[def.key]
    if (v === undefined) continue
    out[def.key] =
      typeof v === 'number' ? v.toLocaleString('en-US', { useGrouping: false, maximumFractionDigits: maxDecimals }).replace('.', ',') : String(v)
  }
  return out
}

/**
 * The object to send. Empty inputs are left out. Archived fields are left
 * out too: the server keeps their stored value.
 */
export function toStoredValues(defs: FieldDef[], values: FormValues): StoredValues {
  const out: StoredValues = {}
  for (const def of defs) {
    const text = values[def.key]?.trim()
    if (def.archived || !text) continue
    if (def.type === 'number') out[def.key] = parseNumber(text) ?? text
    else if (def.type === 'boolean') out[def.key] = text === 'true'
    else out[def.key] = text
  }
  return out
}

/** Error codes by field key, the same codes the API uses. */
export function validateValues(defs: FieldDef[], values: FormValues, stored: StoredValues = {}): Partial<Record<string, string>> {
  const errors: Partial<Record<string, string>> = {}
  const before = toFormValues(defs, stored)
  for (const def of defs) {
    if (def.archived) continue
    const text = values[def.key]?.trim()
    if (!text) {
      if (def.required) errors[def.key] = 'required'
      continue
    }
    // A stored value stays valid while it is not changed.
    if (text === before[def.key]) continue
    if (def.type === 'number' && parseNumber(text) === null) errors[def.key] = 'invalid'
    else if (def.type === 'choice' && !def.options?.includes(text)) errors[def.key] = 'invalid'
    else if (def.type === 'text' && [...text].length > 500) errors[def.key] = 'too_long'
  }
  return errors
}
