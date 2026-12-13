import * as React from 'react'
import {
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  Info,
  X,
} from 'lucide-react'

import { useT } from '@/i18n'
import { cn } from '@/lib/utils'

export type ToastVariant = 'success' | 'warning' | 'danger' | 'info'

export interface ToastInput {
  title: string
  description?: string
  variant?: ToastVariant
  /** Auto-dismiss duration in ms. Pass 0 to keep open until manually dismissed. */
  durationMs?: number
}

export interface ToastItem extends Required<Pick<ToastInput, 'title' | 'variant'>> {
  id: string
  description?: string
}

interface ToastContextValue {
  toasts: readonly ToastItem[]
  toast: (input: ToastInput) => string
  dismiss: (id: string) => void
}

const ToastContext = React.createContext<ToastContextValue | null>(null)

const VARIANT_STYLES: Record<
  ToastVariant,
  { border: string; iconColor: string; Icon: React.ComponentType<{ className?: string }> }
> = {
  success: {
    border: 'border-[var(--status-success-border)]',
    iconColor: 'text-[var(--status-success-fg)]',
    Icon: CheckCircle2,
  },
  warning: {
    border: 'border-[var(--status-warning-border)]',
    iconColor: 'text-[var(--status-warning-fg)]',
    Icon: AlertTriangle,
  },
  danger: {
    border: 'border-[var(--status-danger-border)]',
    iconColor: 'text-[var(--status-danger-fg)]',
    Icon: AlertCircle,
  },
  info: {
    border: 'border-[var(--status-info-border)]',
    iconColor: 'text-[var(--status-info-fg)]',
    Icon: Info,
  },
}

let toastSeq = 0

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const { t } = useT()
  const [toasts, setToasts] = React.useState<ToastItem[]>([])
  const timersRef = React.useRef<Map<string, ReturnType<typeof setTimeout>>>(
    new Map()
  )

  const dismiss = React.useCallback((id: string) => {
    const timer = timersRef.current.get(id)
    if (timer) {
      clearTimeout(timer)
      timersRef.current.delete(id)
    }
    setToasts((prev) => prev.filter((item) => item.id !== id))
  }, [])

  const toast = React.useCallback(
    ({ title, description, variant = 'info', durationMs = 5000 }: ToastInput) => {
      toastSeq += 1
      const id = `toast-${toastSeq}`
      setToasts((prev) => [...prev, { id, title, description, variant }])

      if (durationMs > 0) {
        const timer = setTimeout(() => {
          timersRef.current.delete(id)
          setToasts((prev) => prev.filter((item) => item.id !== id))
        }, durationMs)
        timersRef.current.set(id, timer)
      }

      return id
    },
    []
  )

  React.useEffect(() => {
    const timers = timersRef.current
    return () => {
      for (const timer of timers.values()) {
        clearTimeout(timer)
      }
      timers.clear()
    }
  }, [])

  const value = React.useMemo(
    () => ({ toasts, toast, dismiss }),
    [toasts, toast, dismiss]
  )

  return (
    <ToastContext.Provider value={value}>
      {children}
      <div
        aria-live="polite"
        aria-atomic="false"
        className="pointer-events-none fixed right-5 bottom-[calc(4.75rem+env(safe-area-inset-bottom))] z-80 flex w-[360px] max-w-[calc(100vw-32px)] flex-col gap-2 md:bottom-5"
      >
        {toasts.map((item) => {
          const style = VARIANT_STYLES[item.variant]
          const Icon = style.Icon
          return (
            <div
              key={item.id}
              role={item.variant === 'danger' ? 'alert' : 'status'}
              className={cn(
                'pointer-events-auto flex items-start gap-2.5 rounded-lg border bg-card px-3.5 py-3 text-sm text-foreground shadow-[0_8px_24px_rgba(17,24,39,0.10),0_2px_6px_rgba(17,24,39,0.05)]',
                style.border
              )}
            >
              <Icon
                aria-hidden="true"
                className={cn('mt-0.5 size-[18px] shrink-0', style.iconColor)}
              />
              <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                <p className="font-semibold text-foreground">{item.title}</p>
                {item.description && (
                  <p className="text-xs text-muted-foreground">
                    {item.description}
                  </p>
                )}
              </div>
              <button
                type="button"
                aria-label={t('notifications.dismiss')}
                onClick={() => dismiss(item.id)}
                className="inline-flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-sm text-muted-foreground hover:bg-[#F1F4F8] hover:text-foreground"
              >
                <X className="size-3.5" aria-hidden="true" />
              </button>
            </div>
          )
        })}
      </div>
    </ToastContext.Provider>
  )
}

export function useToast(): ToastContextValue {
  const ctx = React.useContext(ToastContext)
  if (!ctx) {
    throw new Error('useToast must be used within a ToastProvider')
  }
  return ctx
}
