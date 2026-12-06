import { useEffect, useRef, type ReactNode } from 'react'
import { Dialog } from 'radix-ui'
import { X } from 'lucide-react'

import { BottomSheet } from '@/shell/BottomSheet'
import { useIsMobile } from '@/shell/hooks'

import { InOverlay } from './overlayContext'

interface Props {
  open: boolean
  title: string
  onClose: () => void
  /**
   * modal: centered dialog (forms). drawer: panel on the right edge (filters).
   * Both become a bottom sheet on phones.
   */
  variant?: 'modal' | 'drawer'
  /** Pinned under the content, e.g. the Reset / Done buttons of the filter drawer. */
  footer?: ReactNode
  children: ReactNode
}

/**
 * On a phone the browser's Back button closes the overlay (ADR-0018). One
 * history entry is pushed while it is open. It is pushed after a tick so a
 * development double-mount does not leave two behind.
 */
function useBackToClose(active: boolean, onClose: () => void) {
  const close = useRef(onClose)
  useEffect(() => {
    close.current = onClose
  }, [onClose])
  useEffect(() => {
    if (!active) return
    let pushed = false
    let byBack = false
    const timer = setTimeout(() => {
      window.history.pushState({ ...(window.history.state as object | null), overlay: true }, '')
      pushed = true
    }, 0)
    const onPop = () => {
      byBack = true
      close.current()
    }
    window.addEventListener('popstate', onPop)
    return () => {
      clearTimeout(timer)
      window.removeEventListener('popstate', onPop)
      const state = window.history.state as { overlay?: boolean } | null
      if (pushed && !byBack && state?.overlay) window.history.back()
    }
  }, [active])
}

/** Modal / drawer on larger screens, bottom sheet on phones. Content mounts only while open. */
export function Overlay({ open, title, onClose, variant = 'modal', footer, children }: Props) {
  const mobile = useIsMobile()
  useBackToClose(open && mobile, onClose)

  if (mobile) {
    return (
      <BottomSheet open={open} title={title} onClose={onClose}>
        <InOverlay.Provider value>
          {children}
          {footer && <div className="mt-4 flex flex-wrap gap-2 border-t pt-3">{footer}</div>}
        </InOverlay.Provider>
      </BottomSheet>
    )
  }

  const place =
    variant === 'drawer'
      ? 'inset-y-0 right-0 w-full max-w-sm border-l data-[state=open]:slide-in-from-right data-[state=closed]:slide-out-to-right'
      : 'left-1/2 top-1/2 max-h-[90dvh] w-[calc(100%-2rem)] max-w-xl -translate-x-1/2 -translate-y-1/2 rounded-xl border data-[state=open]:zoom-in-95 data-[state=closed]:zoom-out-95'

  return (
    <Dialog.Root open={open} onOpenChange={(o) => !o && onClose()}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-50 bg-black/40 data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=closed]:animate-out data-[state=closed]:fade-out-0" />
        <Dialog.Content
          aria-describedby={undefined}
          className={`fixed z-50 flex flex-col bg-card shadow-lg outline-none data-[state=open]:animate-in data-[state=closed]:animate-out ${place}`}
        >
          <div className="flex items-center justify-between border-b px-4 py-2">
            <Dialog.Title className="font-semibold">{title}</Dialog.Title>
            <Dialog.Close
              aria-label="Tutup"
              className="flex size-9 items-center justify-center rounded-md outline-none hover:bg-muted focus-visible:ring-[3px] focus-visible:ring-ring/50"
            >
              <X className="size-5" aria-hidden="true" />
            </Dialog.Close>
          </div>
          <InOverlay.Provider value>
            <div className="min-h-0 flex-1 overflow-y-auto p-4">{children}</div>
            {footer && <div className="flex flex-wrap gap-2 border-t px-4 py-3">{footer}</div>}
          </InOverlay.Provider>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

/** A form in a dialog: for forms with few, plain fields (see docs/shell-web.md). */
export function FormDialog(props: Omit<Props, 'variant' | 'footer'>) {
  return <Overlay {...props} variant="modal" />
}
