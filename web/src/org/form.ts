import type { CompanyInput, FieldErrors } from './api'

export const inputClass =
  'h-[42px] w-full rounded-[11px] border border-border bg-surface px-3 text-[13px] font-medium text-ink outline-none transition-colors placeholder:text-ink-muted focus-visible:border-primary focus-visible:ring-[3px] focus-visible:ring-cobalt-tint aria-invalid:border-destructive aria-invalid:ring-tone-danger-bg disabled:bg-soft-surface disabled:text-ink-muted'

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
