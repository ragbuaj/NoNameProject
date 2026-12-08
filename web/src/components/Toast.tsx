import { Check, X, XCircle } from 'lucide-react'

import { cn } from '@/lib/utils'

export type ToastVariant = 'success' | 'error'

export interface ToastProps {
  variant?: ToastVariant
  title: string
  description?: string
  actionLabel?: string
  onAction?: () => void
  onDismiss?: () => void
  dismissLabel?: string
  className?: string
}

/**
 * Feedback toast: dark #0E172A surface with optional action for success,
 * white surface with #EBBFB9 danger outline for error.
 */
export function Toast({
  variant = 'success',
  title,
  description,
  actionLabel,
  onAction,
  onDismiss,
  dismissLabel = 'Tutup',
  className,
}: ToastProps) {
  const isError = variant === 'error'
  return (
    <div
      role={isError ? 'alert' : 'status'}
      aria-live={isError ? 'assertive' : 'polite'}
      data-slot="toast"
      data-variant={variant}
      className={cn(
        'flex items-center gap-3 rounded-[14px] px-3.5 py-3',
        isError
          ? 'border border-danger-outline bg-surface text-ink'
          : 'bg-ink text-white shadow-[0_2px_6px_rgba(14,23,42,0.08)]',
        className,
      )}
    >
      <span
        aria-hidden="true"
        className={cn(
          'flex size-7 shrink-0 items-center justify-center rounded-[9px]',
          isError ? 'bg-tone-danger-bg text-tone-danger-fg' : 'bg-tone-success-fg text-white',
        )}
      >
        {isError ? <XCircle className="size-4" /> : <Check className="size-4" strokeWidth={2.6} />}
      </span>
      <div className="flex min-w-0 flex-1 flex-col">
        <span className="text-[13px] font-bold leading-snug">{title}</span>
        {description && (
          <span className={cn('text-xs font-medium', isError ? 'text-ink-secondary' : 'text-cobalt-tint-text')}>
            {description}
          </span>
        )}
      </div>
      {actionLabel && onAction && (
        <button
          type="button"
          onClick={onAction}
          className={cn(
            'shrink-0 rounded-md px-1.5 py-1 text-xs font-bold outline-none focus-visible:outline-2 focus-visible:outline-offset-2',
            isError
              ? 'text-destructive hover:underline focus-visible:outline-primary'
              : 'text-cobalt-tint-text hover:text-white hover:underline focus-visible:outline-white',
          )}
        >
          {actionLabel}
        </button>
      )}
      {onDismiss && (
        <button
          type="button"
          aria-label={dismissLabel}
          onClick={onDismiss}
          className={cn(
            'flex size-7 shrink-0 items-center justify-center rounded-md outline-none transition-colors focus-visible:outline-2 focus-visible:outline-offset-2',
            isError
              ? 'text-ink-secondary hover:bg-canvas hover:text-ink focus-visible:outline-primary'
              : 'text-cobalt-tint-text hover:bg-white/10 hover:text-white focus-visible:outline-white',
          )}
        >
          <X className="size-4" aria-hidden="true" />
        </button>
      )}
    </div>
  )
}
