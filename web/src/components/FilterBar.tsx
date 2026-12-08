import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Search, SlidersHorizontal, X } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { BottomSheet } from '@/shell/BottomSheet'
import { useIsMobile } from '@/shell/hooks'

const FOCUSABLE =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

function isVisible(el: HTMLElement): boolean {
  const style = window.getComputedStyle(el)
  return style.display !== 'none' && style.visibility !== 'hidden'
}

export interface FilterChip {
  key: string
  label: string
  onRemove: () => void
}

export interface FilterBarProps {
  searchValue: string
  onSearchChange: (value: string) => void
  searchPlaceholder?: string
  searchAriaLabel?: string
  /** Number shown in the Filter button badge. Defaults to `chips.length`. */
  activeCount?: number
  chips?: readonly FilterChip[]
  onReset?: () => void
  /** Filter controls rendered inside the desktop slide-over drawer or mobile BottomSheet. */
  children?: ReactNode
  /** Optional slot on the right of the toolbar (e.g. add button or quick actions). */
  extra?: ReactNode
  filterLabel?: string
  drawerTitle?: string
  applyLabel?: string
  resetLabel?: string
  resetAllLabel?: string
  onApply?: () => void
  className?: string
}

interface DesktopFilterDrawerProps {
  open: boolean
  title: string
  onClose: () => void
  footer: ReactNode
  children?: ReactNode
}

function DesktopFilterDrawer({ open, title, onClose, footer, children }: DesktopFilterDrawerProps) {
  const titleId = useId()
  const panel = useRef<HTMLDivElement>(null)
  const opener = useRef<Element | null>(null)
  const onCloseRef = useRef(onClose)

  useEffect(() => {
    onCloseRef.current = onClose
  }, [onClose])

  useEffect(() => {
    if (!open) return
    opener.current = document.activeElement
    panel.current?.focus()
    const prevOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation()
        onCloseRef.current()
        return
      }
      if (e.key !== 'Tab' || !panel.current) return
      const items = [...panel.current.querySelectorAll<HTMLElement>(FOCUSABLE)].filter(isVisible)
      if (items.length === 0) {
        e.preventDefault()
        panel.current.focus()
        return
      }
      const first = items[0]
      const last = items[items.length - 1]
      const active = document.activeElement
      if (!panel.current.contains(active)) {
        e.preventDefault()
        ;(e.shiftKey ? last : first).focus()
      } else if (e.shiftKey && (active === first || active === panel.current)) {
        e.preventDefault()
        last.focus()
      } else if (!e.shiftKey && active === last) {
        e.preventDefault()
        first.focus()
      }
    }

    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('keydown', onKeyDown)
      document.body.style.overflow = prevOverflow
      if (opener.current instanceof HTMLElement) opener.current.focus()
    }
  }, [open])

  if (!open) return null

  return createPortal(
    <div className="fixed inset-0 z-50">
      <div
        data-slot="filter-drawer-backdrop"
        className="absolute inset-0 bg-ink/45"
        aria-hidden="true"
        onClick={onClose}
      />
      <div
        ref={panel}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        data-slot="filter-drawer"
        className="fixed inset-y-0 right-0 z-50 flex w-full max-w-sm flex-col border-l border-border bg-surface text-ink shadow-xl outline-none"
      >
        <div className="flex items-center justify-between gap-3 border-b border-border px-5 py-4">
          <h2 id={titleId} className="text-base font-bold leading-snug text-ink">
            {title}
          </h2>
          <button
            type="button"
            aria-label="Tutup"
            onClick={onClose}
            className="flex size-8 shrink-0 items-center justify-center rounded-[10px] bg-canvas text-ink-secondary outline-none transition-colors hover:bg-soft-surface hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
          >
            <X className="size-4" aria-hidden="true" />
          </button>
        </div>
        <div className="flex-1 overflow-y-auto px-5 py-4">{children}</div>
        <div className="flex items-center justify-end gap-2.5 border-t border-border px-5 py-3.5">{footer}</div>
      </div>
    </div>,
    document.body,
  )
}

/**
 * Soft Swiss Rounded search + filter toolbar with removable active filter chips.
 * Clicking Filter opens a right-hand slide-over drawer on desktop and a
 * BottomSheet on phones.
 */
export function FilterBar({
  searchValue,
  onSearchChange,
  searchPlaceholder = 'Cari…',
  searchAriaLabel = 'Cari',
  activeCount,
  chips = [],
  onReset,
  children,
  extra,
  filterLabel = 'Filter',
  drawerTitle = 'Filter',
  applyLabel = 'Terapkan',
  resetLabel = 'Reset',
  resetAllLabel = 'Reset semua',
  onApply,
  className,
}: FilterBarProps) {
  const mobile = useIsMobile()
  const [open, setOpen] = useState(false)

  const badgeCount = activeCount ?? chips.length

  const closePanel = () => setOpen(false)
  const handleApply = () => {
    onApply?.()
    setOpen(false)
  }

  const desktopFooter = (
    <>
      {onReset && (
        <Button type="button" variant="outline" onClick={onReset}>
          {resetLabel}
        </Button>
      )}
      <Button type="button" onClick={handleApply}>
        {applyLabel}
      </Button>
    </>
  )

  const mobileFooter = (
    <div className="flex items-center gap-2.5">
      {onReset && (
        <Button type="button" variant="outline" className="min-h-12 flex-1 rounded-[12px] text-[15px] font-bold" onClick={onReset}>
          {resetLabel}
        </Button>
      )}
      <Button type="button" className="min-h-12 flex-[2] rounded-[12px] text-[15px] font-bold" onClick={handleApply}>
        {applyLabel}
      </Button>
    </div>
  )

  return (
    <div className={cn('space-y-2.5', className)}>
      <div className="flex flex-wrap items-center gap-2.5">
        <div className="relative min-w-[200px] flex-1">
          <Search className="pointer-events-none absolute left-3.5 top-1/2 size-4 -translate-y-1/2 text-ink-muted" aria-hidden="true" />
          <input
            type="search"
            value={searchValue}
            onChange={(e) => onSearchChange(e.target.value)}
            placeholder={searchPlaceholder}
            aria-label={searchAriaLabel}
            className="h-[42px] w-full rounded-[11px] border border-border bg-surface pl-10 pr-3 text-sm font-medium text-ink placeholder:text-ink-muted outline-none transition-colors focus:border-primary"
          />
        </div>

        <Button
          type="button"
          variant={badgeCount > 0 ? 'soft' : 'outline'}
          onClick={() => setOpen(true)}
          aria-expanded={open}
          aria-haspopup="dialog"
          className={cn(badgeCount > 0 && 'border border-primary/25')}
        >
          <SlidersHorizontal className="size-4" aria-hidden="true" />
          <span>{filterLabel}</span>
          {badgeCount > 0 && (
            <>
              {' '}
              <span
                data-slot="filter-badge"
                className="inline-flex h-5 min-w-5 items-center justify-center rounded-full bg-primary px-1.5 font-mono text-[11px] font-bold text-primary-foreground"
              >
                {badgeCount}
              </span>
            </>
          )}
        </Button>

        {extra && <div className="flex shrink-0 flex-wrap items-center gap-2">{extra}</div>}
      </div>

      {chips.length > 0 && (
        <div className="flex flex-wrap items-center gap-2" aria-label="Filter aktif">
          {chips.map((chip) => (
            <span
              key={chip.key}
              className="inline-flex items-center gap-1.5 rounded-full border border-primary/25 bg-cobalt-tint py-1 pl-3 pr-1.5 text-xs font-semibold text-primary"
            >
              <span>{chip.label}</span>
              <button
                type="button"
                onClick={chip.onRemove}
                aria-label={`Hapus filter ${chip.label}`}
                className="flex size-5 items-center justify-center rounded-full text-primary outline-none transition-colors hover:bg-primary/15 focus-visible:ring-2 focus-visible:ring-primary"
              >
                <X className="size-3" aria-hidden="true" />
              </button>
            </span>
          ))}
          {onReset && (
            <button
              type="button"
              onClick={onReset}
              className="inline-flex items-center rounded-full px-2.5 py-1 text-xs font-semibold text-ink-secondary outline-none transition-colors hover:bg-soft-surface hover:text-ink focus-visible:ring-2 focus-visible:ring-primary"
            >
              {resetAllLabel}
            </button>
          )}
        </div>
      )}

      {mobile ? (
        <BottomSheet open={open} title={drawerTitle} onClose={closePanel} footer={mobileFooter}>
          {children}
        </BottomSheet>
      ) : (
        <DesktopFilterDrawer open={open} title={drawerTitle} onClose={closePanel} footer={desktopFooter}>
          {children}
        </DesktopFilterDrawer>
      )}
    </div>
  )
}
