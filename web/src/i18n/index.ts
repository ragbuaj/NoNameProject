import { useCallback } from 'react'

import { useLocale, type Locale } from '@/components/ui/language-toggle'

import { approvals } from './approvals'
import { assets } from './assets'
import { common } from './common'
import { dashboard } from './dashboard'
import { disposals } from './disposals'
import { jobtemplates } from './jobtemplates'
import { master } from './master'
import { pm } from './pm'
import { shell } from './shell'
import { stock } from './stock'
import { stocktakes } from './stocktakes'
import { transfers } from './transfers'
import { workorders } from './workorders'
import { workrequests } from './workrequests'

export type { Locale }

export type TranslationVars = Record<string, string | number>

export const dictionaries: Record<Locale, Record<string, string>> = {
  id: {
    ...common.id,
    ...shell.id,
    ...dashboard.id,
    ...assets.id,
    ...master.id,
    ...approvals.id,
    ...jobtemplates.id,
    ...pm.id,
    ...stock.id,
    ...stocktakes.id,
    ...transfers.id,
    ...disposals.id,
    ...workorders.id,
    ...workrequests.id,
  },
  en: {
    ...common.en,
    ...shell.en,
    ...dashboard.en,
    ...assets.en,
    ...master.en,
    ...approvals.en,
    ...jobtemplates.en,
    ...pm.en,
    ...stock.en,
    ...stocktakes.en,
    ...transfers.en,
    ...disposals.en,
    ...workorders.en,
    ...workrequests.en,
  },
}

/**
 * Translates a dictionary key for the given locale with `{var}` interpolation.
 * Falls back to Indonesian (`id`) and finally to the raw key.
 */
export function translate(locale: Locale, key: string, vars?: TranslationVars): string {
  const template = dictionaries[locale]?.[key] ?? dictionaries.id[key] ?? key
  if (!vars) return template
  return template.replace(/\{(\w+)\}/g, (match, name: string) =>
    Object.prototype.hasOwnProperty.call(vars, name) ? String(vars[name]) : match
  )
}

/**
 * Selects between an inline Indonesian and English string for the given locale.
 */
export function pick(locale: Locale, idText: string, enText: string): string {
  return locale === 'en' ? enText : idText
}

function toLocaleTag(locale: Locale): string {
  return locale === 'en' ? 'en-US' : 'id-ID'
}

function parseDateValue(value: Date | string | number): Date | null {
  if (value instanceof Date) {
    return Number.isNaN(value.getTime()) ? null : value
  }
  if (typeof value === 'string') {
    const trimmed = value.trim()
    if (!trimmed) return null
    const isoDateOnly = /^(\d{4})-(\d{2})-(\d{2})$/.exec(trimmed)
    if (isoDateOnly) {
      const year = Number(isoDateOnly[1])
      const month = Number(isoDateOnly[2]) - 1
      const day = Number(isoDateOnly[3])
      const d = new Date(year, month, day)
      if (d.getFullYear() === year && d.getMonth() === month && d.getDate() === day) {
        return d
      }
      return null
    }
    const parsed = new Date(trimmed)
    return Number.isNaN(parsed.getTime()) ? null : parsed
  }
  const parsed = new Date(value)
  return Number.isNaN(parsed.getTime()) ? null : parsed
}

export function formatDateForLocale(
  locale: Locale,
  value: Date | string | number,
  options?: Intl.DateTimeFormatOptions
): string {
  const date = parseDateValue(value)
  if (!date) return ''
  return new Intl.DateTimeFormat(
    toLocaleTag(locale),
    options ?? { day: 'numeric', month: 'short', year: 'numeric' }
  ).format(date)
}

export function formatNumberForLocale(
  locale: Locale,
  value: number,
  options?: Intl.NumberFormatOptions
): string {
  return new Intl.NumberFormat(toLocaleTag(locale), options).format(value)
}

/**
 * Hook for translations, inline bilingual strings (`l`), and locale-aware formatting.
 */
export function useT() {
  const { locale, setLocale } = useLocale()

  const t = useCallback(
    (key: string, vars?: TranslationVars) => translate(locale, key, vars),
    [locale]
  )

  const l = useCallback(
    (idText: string, enText: string) => pick(locale, idText, enText),
    [locale]
  )

  const formatDate = useCallback(
    (value: Date | string | number, options?: Intl.DateTimeFormatOptions) =>
      formatDateForLocale(locale, value, options),
    [locale]
  )

  const formatNumber = useCallback(
    (value: number, options?: Intl.NumberFormatOptions) =>
      formatNumberForLocale(locale, value, options),
    [locale]
  )

  return {
    locale,
    setLocale,
    t,
    l,
    formatDate,
    formatNumber,
  }
}

/**
 * Lightweight hook returning the inline bilingual picker `l(idText, enText)`.
 */
export function useL() {
  const { locale } = useLocale()
  return useCallback(
    (idText: string, enText: string) => pick(locale, idText, enText),
    [locale]
  )
}
