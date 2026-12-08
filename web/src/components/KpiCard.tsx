import type { ComponentProps, ReactNode } from 'react'

import { cn } from '@/lib/utils'

import type { StatusTone } from './StatusPill'

const iconToneClasses: Record<StatusTone, string> = {
  success: 'bg-tone-success-bg text-tone-success-fg',
  warning: 'bg-tone-warning-bg text-tone-warning-fg',
  danger: 'bg-tone-danger-bg text-tone-danger-fg',
  info: 'bg-tone-info-bg text-tone-info-fg',
  neutral: 'bg-tone-neutral-bg text-tone-neutral-fg',
}

const trendToneClasses: Record<StatusTone, string> = {
  success: 'text-tone-success-fg',
  warning: 'text-tone-warning-fg',
  danger: 'text-tone-danger-fg',
  info: 'text-tone-info-fg',
  neutral: 'text-ink-secondary',
}

export interface KpiCardProps extends Omit<ComponentProps<'div'>, 'children'> {
  label: string
  value: ReactNode
  trend?: string
  trendTone?: StatusTone
  icon?: ReactNode
  iconTone?: StatusTone
}

/**
 * KPI summary card (border-first, 16px radius, 38x38 icon box at top-right,
 * 32px bold figure, optional trend subtext — no left accent stripe).
 */
export function KpiCard({
  label,
  value,
  trend,
  trendTone = 'neutral',
  icon,
  iconTone = 'info',
  className,
  ...props
}: KpiCardProps) {
  return (
    <div
      data-slot="kpi-card"
      className={cn(
        'flex flex-col gap-2.5 rounded-[16px] border border-border bg-surface px-5 py-[18px]',
        className,
      )}
      {...props}
    >
      <div className="flex items-start justify-between gap-3">
        <span className="text-[13px] font-semibold text-ink-secondary">{label}</span>
        {icon && (
          <div
            aria-hidden="true"
            className={cn('flex size-[38px] shrink-0 items-center justify-center rounded-[12px]', iconToneClasses[iconTone])}
          >
            {icon}
          </div>
        )}
      </div>
      <div className="text-[32px] font-bold leading-9 tracking-tight text-ink">{value}</div>
      {trend && <p className={cn('text-xs font-semibold', trendToneClasses[trendTone])}>{trend}</p>}
    </div>
  )
}
