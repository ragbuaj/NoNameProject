import { Check } from 'lucide-react'

import { useT } from '@/i18n'
import { cn } from '@/lib/utils'

export interface StepperStep {
  id: string
  label: string
  description?: string
}

export interface StepperProps {
  steps: readonly StepperStep[]
  /** Zero-based index of the current active step. */
  currentStep: number
  /** Optional click handler to jump to a step. */
  onStepChange?: (index: number) => void
  /** When true, only completed steps and the current step are clickable. */
  restrictForward?: boolean
  className?: string
}

export function Stepper({
  steps,
  currentStep,
  onStepChange,
  restrictForward = false,
  className,
}: StepperProps) {
  const { t } = useT()
  return (
    <nav aria-label={t('stepper.ariaLabel')} className={cn('w-full', className)}>
      <ol className="m-0 flex w-full list-none flex-col items-stretch gap-2 p-0 sm:flex-row sm:items-center sm:gap-0">
        {steps.map((step, index) => {
          const isDone = index < currentStep
          const isActive = index === currentStep
          const isLast = index === steps.length - 1
          const canClick =
            Boolean(onStepChange) && (!restrictForward || index <= currentStep)

          return (
            <li
              key={step.id}
              className={cn(
                'flex min-w-0 items-center',
                isLast ? 'sm:flex-[0_1_auto]' : 'sm:flex-1'
              )}
            >
              <button
                type="button"
                disabled={!canClick}
                aria-current={isActive ? 'step' : undefined}
                onClick={() => {
                  if (canClick) onStepChange?.(index)
                }}
                className={cn(
                  'inline-flex items-center gap-2.5 rounded-md px-2 py-1.5 text-left transition-colors',
                  canClick
                    ? 'cursor-pointer hover:bg-[#F1F4F8]'
                    : 'cursor-default'
                )}
              >
                <span
                  className={cn(
                    'inline-flex size-7 shrink-0 items-center justify-center rounded-full border-[1.5px] font-mono text-xs font-semibold tabular-nums transition-colors',
                    isDone &&
                      'border-[var(--status-success-fg)] bg-[var(--status-success-fg)] text-white',
                    isActive &&
                      'border-primary bg-primary text-primary-foreground',
                    !isDone &&
                      !isActive &&
                      'border-[#B8C2CE] bg-card text-muted-foreground'
                  )}
                >
                  {isDone ? (
                    <Check className="size-3.5" aria-hidden="true" />
                  ) : (
                    index + 1
                  )}
                </span>

                <span className="flex min-w-0 flex-1 flex-col">
                  <span
                    className={cn(
                      'text-[13px] leading-snug break-words',
                      isActive && 'font-semibold text-foreground',
                      isDone && 'font-medium text-foreground',
                      !isActive && !isDone && 'font-medium text-muted-foreground'
                    )}
                  >
                    {step.label}
                  </span>
                  {step.description && (
                    <span className="hidden text-xs leading-snug break-words text-muted-foreground sm:block">
                      {step.description}
                    </span>
                  )}
                </span>
              </button>

              {!isLast && (
                <div
                  aria-hidden="true"
                  className={cn(
                    'mx-3 hidden h-px min-w-5 flex-1 sm:block',
                    isDone ? 'bg-primary' : 'bg-border'
                  )}
                />
              )}
            </li>
          )
        })}
      </ol>
    </nav>
  )
}
