import * as React from 'react'
import { Calendar, ChevronLeft, ChevronRight, X } from 'lucide-react'

import { Button } from '@/components/ui/button'
import type { Locale } from '@/components/ui/language-toggle'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Separator } from '@/components/ui/separator'
import { useT } from '@/i18n'
import { cn } from '@/lib/utils'

const MONTHS_BY_LOCALE: Record<Locale, readonly string[]> = {
  id: [
    'Januari',
    'Februari',
    'Maret',
    'April',
    'Mei',
    'Juni',
    'Juli',
    'Agustus',
    'September',
    'Oktober',
    'November',
    'Desember',
  ],
  en: [
    'January',
    'February',
    'March',
    'April',
    'May',
    'June',
    'July',
    'August',
    'September',
    'October',
    'November',
    'December',
  ],
}

const DAYS_SHORT_BY_LOCALE: Record<Locale, readonly string[]> = {
  id: ['Sen', 'Sel', 'Rab', 'Kam', 'Jum', 'Sab', 'Min'],
  en: ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'],
}

function parseIsoDate(iso?: string): Date | null {
  if (!iso) return null
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(iso.trim())
  if (!match) return null
  const year = Number(match[1])
  const month = Number(match[2]) - 1
  const day = Number(match[3])
  const d = new Date(year, month, day)
  if (d.getFullYear() !== year || d.getMonth() !== month || d.getDate() !== day) {
    return null
  }
  return d
}

function toIsoDate(date: Date): string {
  const y = String(date.getFullYear()).padStart(4, '0')
  const m = String(date.getMonth() + 1).padStart(2, '0')
  const d = String(date.getDate()).padStart(2, '0')
  return `${y}-${m}-${d}`
}

export function formatLocalizedDate(iso?: string, locale: Locale = 'id'): string {
  const date = parseIsoDate(iso)
  if (!date) return ''
  const month = MONTHS_BY_LOCALE[locale][date.getMonth()]
  return `${date.getDate()} ${month} ${date.getFullYear()}`
}

export function formatIndonesianDate(iso?: string): string {
  return formatLocalizedDate(iso, 'id')
}

interface CalendarCell {
  iso: string
  day: number
  outside: boolean
}

function buildMonthGrid(year: number, month: number): CalendarCell[] {
  const firstOfMonth = new Date(year, month, 1)
  const startOffset = (firstOfMonth.getDay() + 6) % 7
  const daysInMonth = new Date(year, month + 1, 0).getDate()
  const daysInPrevMonth = new Date(year, month, 0).getDate()

  const cells: CalendarCell[] = []
  for (let i = startOffset - 1; i >= 0; i--) {
    const d = new Date(year, month - 1, daysInPrevMonth - i)
    cells.push({ iso: toIsoDate(d), day: d.getDate(), outside: true })
  }
  for (let day = 1; day <= daysInMonth; day++) {
    const d = new Date(year, month, day)
    cells.push({ iso: toIsoDate(d), day, outside: false })
  }
  const trailing = (7 - (cells.length % 7)) % 7
  for (let day = 1; day <= trailing; day++) {
    const d = new Date(year, month + 1, day)
    cells.push({ iso: toIsoDate(d), day, outside: true })
  }
  return cells
}

export interface DatePickerProps {
  /** Selected date in ISO `YYYY-MM-DD` format. */
  value?: string
  onChange: (value: string) => void
  placeholder?: string
  disabled?: boolean
  id?: string
  ariaLabel?: string
  'aria-invalid'?: boolean
  'aria-describedby'?: string
  'aria-required'?: boolean
  className?: string
  /** Inclusive lower bound in `YYYY-MM-DD` format. */
  minDate?: string
  /** Inclusive upper bound in `YYYY-MM-DD` format. */
  maxDate?: string
  clearable?: boolean
}

export function DatePicker({
  value,
  onChange,
  placeholder,
  disabled = false,
  id,
  ariaLabel,
  'aria-invalid': ariaInvalid,
  'aria-describedby': ariaDescribedBy,
  'aria-required': ariaRequired,
  className,
  minDate,
  maxDate,
  clearable = false,
}: DatePickerProps) {
  const { locale, t } = useT()
  const months = MONTHS_BY_LOCALE[locale]
  const daysShort = DAYS_SHORT_BY_LOCALE[locale]
  const resolvedPlaceholder = placeholder ?? t('datePicker.placeholder')

  const [open, setOpen] = React.useState(false)
  const [todayIso] = React.useState(() => toIsoDate(new Date()))
  const [view, setView] = React.useState(() => {
    const anchor = parseIsoDate(value) ?? new Date()
    return { year: anchor.getFullYear(), month: anchor.getMonth() }
  })

  const handleOpenChange = (nextOpen: boolean) => {
    if (nextOpen) {
      const anchor = parseIsoDate(value) ?? new Date()
      setView({ year: anchor.getFullYear(), month: anchor.getMonth() })
    }
    setOpen(nextOpen)
  }

  const cells = React.useMemo(
    () => buildMonthGrid(view.year, view.month),
    [view.year, view.month]
  )

  const goPrevMonth = () => {
    setView((prev) =>
      prev.month === 0
        ? { year: prev.year - 1, month: 11 }
        : { year: prev.year, month: prev.month - 1 }
    )
  }

  const goNextMonth = () => {
    setView((prev) =>
      prev.month === 11
        ? { year: prev.year + 1, month: 0 }
        : { year: prev.year, month: prev.month + 1 }
    )
  }

  const isDisabledDay = (iso: string) => {
    if (minDate && iso < minDate) return true
    if (maxDate && iso > maxDate) return true
    return false
  }

  const handleSelect = (iso: string) => {
    if (isDisabledDay(iso)) return
    onChange(iso)
    setOpen(false)
  }

  const formatted = formatLocalizedDate(value, locale)

  return (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <PopoverTrigger asChild>
        <Button
          id={id}
          type="button"
          variant="outline"
          disabled={disabled}
          aria-label={ariaLabel}
          aria-invalid={ariaInvalid}
          aria-describedby={ariaDescribedBy}
          aria-required={ariaRequired}
          className={cn(
            'w-full justify-between px-3 font-normal aria-invalid:border-destructive aria-invalid:ring-destructive/20',
            !formatted && 'text-muted-foreground',
            open && 'border-primary ring-[3px] ring-accent',
            className
          )}
        >
          <span className="inline-flex min-w-0 items-center gap-2">
            <Calendar className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
            <span className="truncate">{formatted || resolvedPlaceholder}</span>
          </span>
          {clearable && value && !disabled && (
            <span
              role="button"
              tabIndex={0}
              aria-label={t('datePicker.clearDate')}
              onClick={(e) => {
                e.stopPropagation()
                onChange('')
              }}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault()
                  e.stopPropagation()
                  onChange('')
                }
              }}
              className="inline-flex size-5 items-center justify-center rounded-sm text-muted-foreground hover:bg-[#F1F4F8] hover:text-foreground"
            >
              <X className="size-3.5" aria-hidden="true" />
            </span>
          )}
        </Button>
      </PopoverTrigger>

      <PopoverContent
        align="start"
        aria-label={t('datePicker.placeholder')}
        className="w-[288px] max-w-[calc(100vw-24px)] p-3"
      >
        <div className="mb-3 flex items-center justify-between gap-2">
          <Button
            type="button"
            variant="outline"
            size="icon-xs"
            onClick={goPrevMonth}
            aria-label={t('datePicker.prevMonth')}
            className="size-7"
          >
            <ChevronLeft className="size-4" aria-hidden="true" />
          </Button>
          <span className="text-[13px] font-semibold text-foreground">
            {months[view.month]} {view.year}
          </span>
          <Button
            type="button"
            variant="outline"
            size="icon-xs"
            onClick={goNextMonth}
            aria-label={t('datePicker.nextMonth')}
            className="size-7"
          >
            <ChevronRight className="size-4" aria-hidden="true" />
          </Button>
        </div>

        <div className="grid grid-cols-7 gap-0.5">
          {daysShort.map((dow) => (
            <div
              key={dow}
              className="py-1 text-center text-[11px] font-semibold text-muted-foreground"
            >
              {dow}
            </div>
          ))}
          {cells.map((cell) => {
            const isSelected = value === cell.iso
            const isToday = cell.iso === todayIso
            const dayDisabled = isDisabledDay(cell.iso)
            return (
              <button
                key={cell.iso}
                type="button"
                disabled={dayDisabled}
                aria-label={formatLocalizedDate(cell.iso, locale)}
                aria-pressed={isSelected}
                onClick={() => handleSelect(cell.iso)}
                className={cn(
                  'inline-flex h-8 cursor-pointer items-center justify-center rounded-md border border-transparent font-mono text-xs tabular-nums transition-colors hover:bg-[#F1F4F8] disabled:cursor-not-allowed disabled:opacity-35',
                  cell.outside && 'text-muted-foreground opacity-55',
                  isToday && !isSelected && 'border-[var(--accent-border)] font-bold text-primary',
                  isSelected && 'bg-primary font-semibold text-primary-foreground hover:bg-[#153E70]'
                )}
              >
                {cell.day}
              </button>
            )
          })}
        </div>

        <Separator className="my-2.5" />

        <div className="flex items-center justify-between text-xs">
          <button
            type="button"
            disabled={isDisabledDay(todayIso)}
            onClick={() => handleSelect(todayIso)}
            className="cursor-pointer font-medium text-primary hover:text-[#153E70] hover:underline disabled:cursor-not-allowed disabled:opacity-40"
          >
            {t('datePicker.today')}
          </button>
          {clearable && value ? (
            <button
              type="button"
              onClick={() => {
                onChange('')
                setOpen(false)
              }}
              className="cursor-pointer text-muted-foreground hover:text-foreground"
            >
              {t('datePicker.clear')}
            </button>
          ) : (
            <span className="font-mono text-[11px] text-muted-foreground tabular-nums">
              {formatted || t('datePicker.notSelected')}
            </span>
          )}
        </div>
      </PopoverContent>
    </Popover>
  )
}
