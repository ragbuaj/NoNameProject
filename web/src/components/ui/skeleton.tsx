import type { ComponentProps } from 'react'

import { cn } from '@/lib/utils'

/** A grey pulsing block shown in place of content that is still loading. */
export function Skeleton({ className, ...props }: ComponentProps<'div'>) {
  return <div aria-hidden="true" data-slot="skeleton" className={cn('animate-pulse rounded-[6px] bg-soft-surface', className)} {...props} />
}
