import type { ComponentProps } from 'react'

import { cn } from '@/lib/utils'

export type StatusTone = 'success' | 'warning' | 'danger' | 'info' | 'neutral'

const toneClasses: Record<StatusTone, string> = {
  success: 'bg-tone-success-bg text-tone-success-fg',
  warning: 'bg-tone-warning-bg text-tone-warning-fg',
  danger: 'bg-tone-danger-bg text-tone-danger-fg',
  info: 'bg-tone-info-bg text-tone-info-fg',
  neutral: 'bg-tone-neutral-bg text-tone-neutral-fg',
}

export interface StatusPillProps extends ComponentProps<'span'> {
  tone?: StatusTone
  /** Show the 6px status dot before the label. Defaults to true. */
  dot?: boolean
}

/**
 * Compact status indicator from the Soft Swiss Rounded design system:
 * 6px dot + uppercase IBM Plex Mono label across five semantic tones.
 */
export function StatusPill({ tone = 'neutral', dot = true, className, children, ...props }: StatusPillProps) {
  return (
    <span
      data-slot="status-pill"
      data-tone={tone}
      className={cn(
        'inline-flex h-6 items-center gap-1.5 rounded-full px-2.5 font-mono text-[11px] font-semibold uppercase tracking-[0.02em] whitespace-nowrap',
        toneClasses[tone],
        className,
      )}
      {...props}
    >
      {dot && <span aria-hidden="true" className="size-1.5 shrink-0 rounded-full bg-current" />}
      {children}
    </span>
  )
}
