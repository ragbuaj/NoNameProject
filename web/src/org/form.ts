import type { CompanyInput, FieldErrors } from './api'

export const inputClass =
  'h-9 w-full rounded-md border border-input bg-card px-3 text-sm shadow-xs outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-invalid:border-destructive'

/** Client-side check, same rules as the API, so most mistakes show at once. */
export function validate(input: CompanyInput): FieldErrors {
  const errs: FieldErrors = {}
  const code = input.code.trim()
  if (!code) errs.code = 'required'
  else if (!/^[A-Za-z0-9][A-Za-z0-9._-]{0,49}$/.test(code)) errs.code = 'invalid_format'
  const name = input.name.trim()
  if (!name) errs.name = 'required'
  else if ([...name].length > 200) errs.name = 'too_long'
  return errs
}
