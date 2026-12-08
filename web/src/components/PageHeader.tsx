import type { ReactNode } from 'react'

import { cn } from '@/lib/utils'
import { useIsMobile } from '@/shell/hooks'

export interface PageHeaderProps {
  title: string
  kicker?: string
  subtitle?: string
  actions?: ReactNode
  className?: string
}

/**
 * Soft Swiss Rounded page header.
 * On phones, MobileShell's top bar already displays `route.title`, so the h1
 * stays screen-reader-only while optional subtitle and actions remain visible.
 */
export function PageHeader({ title, kicker, subtitle, actions, className }: PageHeaderProps) {
  const mobile = useIsMobile()

  if (mobile) {
    return (
      <div className={cn('space-y-2', className)}>
        <h1 className="sr-only">{title}</h1>
        {(subtitle || actions) && (
          <div className="flex flex-wrap items-center justify-between gap-2">
            {subtitle && <p className="text-sm text-ink-secondary">{subtitle}</p>}
            {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
          </div>
        )}
      </div>
    )
  }

  return (
    <div className={cn('flex flex-wrap items-end justify-between gap-4', className)}>
      <div className="min-w-0 space-y-1">
        {kicker && <p className="text-xs font-semibold uppercase tracking-wide text-ink-muted">{kicker}</p>}
        <h1 className="text-[24px] font-bold leading-tight tracking-tight text-ink md:text-[26px]">{title}</h1>
        {subtitle && <p className="text-sm text-ink-secondary">{subtitle}</p>}
      </div>
      {actions && <div className="flex shrink-0 flex-wrap items-center gap-2">{actions}</div>}
    </div>
  )
}
