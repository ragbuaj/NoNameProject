import { useEffect, useId, useRef, type ReactNode } from 'react'
import { X } from 'lucide-react'

import { useT } from '@/i18n'

interface Props {
  open: boolean
  title: string
  onClose: () => void
  children: ReactNode
}

const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

/**
 * Phone replacement for a modal (ADR-0018): slides up from the bottom, closes
 * with Escape, a tap on the dim area or the close button. Focus moves in on
 * open, stays inside while open, and returns to the opener on close. The
 * caller keeps `open` in the address so the back button closes it.
 */
export function BottomSheet({ open, title, onClose, children }: Props) {
  const { t } = useT()
  const titleId = useId()
  const panel = useRef<HTMLDivElement>(null)
  const opener = useRef<Element | null>(null)

  useEffect(() => {
    if (!open) return
    const openedPath = window.location.pathname
    const prevOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    opener.current = document.activeElement
    panel.current?.focus()
    return () => {
      document.body.style.overflow = prevOverflow
      if (
        window.location.pathname === openedPath &&
        opener.current instanceof HTMLElement &&
        opener.current.isConnected
      ) {
        opener.current.focus()
      }
    }
  }, [open])

  if (!open) return null

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.stopPropagation()
      onClose()
      return
    }
    if (e.key !== 'Tab' || !panel.current) return
    const items = [...panel.current.querySelectorAll<HTMLElement>(FOCUSABLE)]
    if (items.length === 0) {
      e.preventDefault()
      return
    }
    const first = items[0]
    const last = items[items.length - 1]
    if (e.shiftKey && (document.activeElement === first || document.activeElement === panel.current)) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault()
      first.focus()
    }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-end" onKeyDown={onKeyDown}>
      <div className="absolute inset-0 bg-[#111827]/42" aria-hidden="true" onClick={onClose} />
      <div
        ref={panel}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="relative flex max-h-[82dvh] w-full flex-col overflow-hidden rounded-t-2xl border-t border-border bg-card pb-[env(safe-area-inset-bottom)] shadow-[0_-6px_24px_rgba(17,24,39,0.14)] outline-none"
      >
        <div aria-hidden="true" className="mx-auto mt-2.5 mb-1 h-1 w-9 shrink-0 rounded-full bg-[#B8C2CE]" />
        <div className="flex shrink-0 items-center justify-between gap-2 border-b border-[var(--border-subtle)] bg-card px-4 py-2">
          <h2 id={titleId} className="truncate text-base font-semibold text-foreground">
            {title}
          </h2>
          <button
            type="button"
            aria-label={t('common.close')}
            onClick={onClose}
            className="flex size-11 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-colors outline-none hover:bg-secondary hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50"
          >
            <X className="size-5" aria-hidden="true" />
          </button>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden p-3">{children}</div>
      </div>
    </div>
  )
}
