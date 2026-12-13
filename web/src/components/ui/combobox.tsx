import * as React from 'react'
import { Check, ChevronDown, Search } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { useT } from '@/i18n'
import { cn } from '@/lib/utils'

export interface ComboboxOption {
  value: string
  label: string
  description?: string
  disabled?: boolean
}

export interface ComboboxProps {
  options: readonly ComboboxOption[]
  value?: string
  onChange: (value: string) => void
  placeholder?: string
  searchPlaceholder?: string
  emptyText?: string
  disabled?: boolean
  id?: string
  ariaLabel?: string
  className?: string
}

export function Combobox({
  options,
  value,
  onChange,
  placeholder,
  searchPlaceholder,
  emptyText,
  disabled = false,
  id,
  ariaLabel,
  className,
}: ComboboxProps) {
  const { t } = useT()
  const resolvedPlaceholder = placeholder ?? t('combobox.placeholder')
  const resolvedSearchPlaceholder = searchPlaceholder ?? t('combobox.searchPlaceholder')
  const resolvedEmptyText = emptyText ?? t('combobox.empty')

  const searchInputRef = React.useRef<HTMLInputElement>(null)
  const listboxId = React.useId()

  const [open, setOpen] = React.useState(false)
  const [query, setQuery] = React.useState('')
  const [activeIndex, setActiveIndex] = React.useState(0)

  const selectedOption = React.useMemo(
    () => options.find((opt) => opt.value === value),
    [options, value]
  )

  const filtered = React.useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return options
    return options.filter(
      (opt) =>
        opt.label.toLowerCase().includes(q) ||
        (opt.description && opt.description.toLowerCase().includes(q)) ||
        opt.value.toLowerCase().includes(q)
    )
  }, [options, query])

  const safeActiveIndex =
    filtered.length === 0
      ? -1
      : Math.min(Math.max(activeIndex, 0), filtered.length - 1)
  const activeOptionId =
    safeActiveIndex >= 0 ? `${listboxId}-opt-${safeActiveIndex}` : undefined

  const handleOpenChange = (nextOpen: boolean) => {
    setQuery('')
    if (nextOpen) {
      const idx = options.findIndex((opt) => opt.value === value && !opt.disabled)
      setActiveIndex(idx >= 0 ? idx : 0)
    }
    setOpen(nextOpen)
  }

  const selectOption = (opt: ComboboxOption) => {
    if (opt.disabled) return
    onChange(opt.value)
    setQuery('')
    setOpen(false)
  }

  const moveActive = (delta: 1 | -1) => {
    if (filtered.length === 0) return
    let next = safeActiveIndex
    for (let step = 0; step < filtered.length; step++) {
      next = (next + delta + filtered.length) % filtered.length
      if (!filtered[next]?.disabled) {
        setActiveIndex(next)
        return
      }
    }
  }

  const handleSearchKeyDown = (event: React.KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'ArrowDown') {
      event.preventDefault()
      moveActive(1)
    } else if (event.key === 'ArrowUp') {
      event.preventDefault()
      moveActive(-1)
    } else if (event.key === 'Enter') {
      event.preventDefault()
      const current = filtered[safeActiveIndex]
      if (current && !current.disabled) {
        selectOption(current)
      }
    }
  }

  return (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <PopoverTrigger asChild>
        <Button
          id={id}
          type="button"
          role="combobox"
          variant="outline"
          disabled={disabled}
          aria-label={ariaLabel}
          aria-expanded={open}
          aria-controls={listboxId}
          className={cn(
            'w-full justify-between px-3 font-normal',
            !selectedOption && 'text-muted-foreground',
            open && 'border-primary ring-[3px] ring-accent',
            className
          )}
        >
          <span className="truncate">
            {selectedOption ? selectedOption.label : resolvedPlaceholder}
          </span>
          <ChevronDown
            className={cn(
              'size-4 shrink-0 text-muted-foreground transition-transform',
              open && 'rotate-180'
            )}
            aria-hidden="true"
          />
        </Button>
      </PopoverTrigger>

      <PopoverContent
        align="start"
        onOpenAutoFocus={(e) => {
          e.preventDefault()
          searchInputRef.current?.focus()
        }}
        className="w-(--radix-popover-trigger-width) min-w-[220px] max-w-[calc(100vw-24px)] p-1.5"
      >
        <div className="relative mb-1.5 flex items-center">
          <Search
            className="pointer-events-none absolute left-2.5 size-3.5 text-muted-foreground"
            aria-hidden="true"
          />
          <Input
            ref={searchInputRef}
            type="text"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value)
              setActiveIndex(0)
            }}
            onKeyDown={handleSearchKeyDown}
            placeholder={resolvedSearchPlaceholder}
            aria-label={resolvedSearchPlaceholder}
            aria-controls={listboxId}
            aria-activedescendant={activeOptionId}
            className="h-8 bg-card pl-8 text-[13px]"
          />
        </div>

        <div id={listboxId} role="listbox" className="max-h-52 overflow-y-auto">
          {filtered.length === 0 ? (
            <div className="px-2.5 py-4 text-center text-xs text-muted-foreground">
              {resolvedEmptyText}
            </div>
          ) : (
            filtered.map((opt, idx) => {
              const isSelected = opt.value === value
              const isActive = idx === safeActiveIndex
              return (
                <button
                  key={opt.value}
                  id={`${listboxId}-opt-${idx}`}
                  type="button"
                  role="option"
                  aria-selected={isSelected}
                  disabled={opt.disabled}
                  onMouseEnter={() => setActiveIndex(idx)}
                  onClick={() => selectOption(opt)}
                  className={cn(
                    'flex w-full cursor-pointer items-center justify-between gap-2 rounded-sm px-2.5 py-1.5 text-left text-[13px] text-foreground transition-colors disabled:cursor-not-allowed disabled:opacity-45',
                    isActive && !isSelected && 'bg-[#F1F4F8]',
                    isSelected && 'bg-accent font-medium text-[#153E70]'
                  )}
                >
                  <span className="flex min-w-0 flex-col">
                    <span className="truncate">{opt.label}</span>
                    {opt.description && (
                      <span className="truncate text-xs text-muted-foreground">
                        {opt.description}
                      </span>
                    )}
                  </span>
                  <Check
                    aria-hidden="true"
                    className={cn(
                      'size-4 shrink-0 text-primary',
                      isSelected ? 'opacity-100' : 'opacity-0'
                    )}
                  />
                </button>
              )
            })
          )}
        </div>
      </PopoverContent>
    </Popover>
  )
}
