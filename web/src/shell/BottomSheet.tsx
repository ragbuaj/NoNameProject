import { useEffect, useId, useRef, type ReactNode } from 'react'
import { X } from 'lucide-react'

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
  const titleId = useId()
  const panel = useRef<HTMLDivElement>(null)
  const opener = useRef<Element | null>(null)

  useEffect(() => {
    if (!open) return
    opener.current = document.activeElement
    panel.current?.focus()
    return () => {
      if (opener.current instanceof HTMLElement) opener.current.focus()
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
      <div className="absolute inset-0 bg-ink/45" aria-hidden="true" onClick={onClose} />
      <div
        ref={panel}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="relative max-h-[85dvh] w-full overflow-y-auto rounded-t-[24px] bg-surface pb-[env(safe-area-inset-bottom)] text-ink outline-none"
      >
        <div className="sticky top-0 border-b border-border bg-surface px-4 pt-2.5 pb-2">
          <div aria-hidden="true" className="mx-auto mb-2.5 h-[5px] w-10 rounded-full bg-border" />
          <div className="flex items-center justify-between gap-2">
            <h2 id={titleId} className="text-[17px] font-bold text-ink">
              {title}
            </h2>
            <button
              type="button"
              aria-label="Tutup"
              onClick={onClose}
              className="flex size-11 items-center justify-center rounded-[12px] bg-canvas text-ink-secondary outline-none transition-colors hover:bg-soft-surface hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
              <X className="size-5" aria-hidden="true" />
            </button>
          </div>
        </div>
        <div className="p-4">{children}</div>
      </div>
    </div>
  )
}
