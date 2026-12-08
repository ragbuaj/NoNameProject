import { useId, useState, type ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

import { BottomSheet } from './BottomSheet'

export interface MobileFilterOption {
  value: string
  label: string
}

export interface MobileFilterGroup {
  id: string
  label: string
  options: readonly MobileFilterOption[]
  /** Defaults to true (multi-select chips). Set false for single-select. */
  multiple?: boolean
}

export interface MobileFilterToggle {
  id: string
  label: string
  description?: string
}

export interface MobileFilterValue {
  chips: Record<string, string[]>
  toggles: Record<string, boolean>
}

export interface MobileFilterSheetProps {
  open: boolean
  title?: string
  onClose: () => void
  groups: readonly MobileFilterGroup[]
  toggles?: readonly MobileFilterToggle[]
  /** Current applied filter values. Draft edits stay local until Terapkan is clicked. */
  value: MobileFilterValue
  onApply: (next: MobileFilterValue) => void
  onReset?: () => void
  /** Optional custom section above the chip groups (e.g. Location TreeSelect in Phase U2). */
  extra?: ReactNode
  applyLabel?: string
  resetLabel?: string
}

function emptyValue(groups: readonly MobileFilterGroup[], toggles: readonly MobileFilterToggle[]): MobileFilterValue {
  const chips: Record<string, string[]> = {}
  for (const g of groups) chips[g.id] = []
  const toggleMap: Record<string, boolean> = {}
  for (const t of toggles) toggleMap[t.id] = false
  return { chips, toggles: toggleMap }
}

/**
 * Reusable mobile filter bottom sheet: multi-select chips, optional boolean
 * switches, custom top slot, and sticky Reset / Terapkan actions at the bottom.
 */
export function MobileFilterSheet({
  open,
  title = 'Filter',
  onClose,
  groups,
  toggles = [],
  value,
  onApply,
  onReset,
  extra,
  applyLabel = 'Terapkan',
  resetLabel = 'Reset',
}: MobileFilterSheetProps) {
  const idPrefix = useId()
  const [draft, setDraft] = useState<MobileFilterValue>(value)
  const [prevOpen, setPrevOpen] = useState(open)

  // Sync draft only when transitioning from closed to open so parent re-renders
  // while the sheet is open never discard in-progress edits.
  if (open !== prevOpen) {
    setPrevOpen(open)
    if (open) setDraft(value)
  }

  const toggleChip = (group: MobileFilterGroup, optionValue: string) => {
    setDraft((prev) => {
      const current = prev.chips[group.id] ?? []
      const exists = current.includes(optionValue)
      const multiple = group.multiple !== false
      const nextList = exists
        ? current.filter((v) => v !== optionValue)
        : multiple
          ? [...current, optionValue]
          : [optionValue]
      return {
        ...prev,
        chips: { ...prev.chips, [group.id]: nextList },
      }
    })
  }

  const toggleSwitch = (id: string) => {
    setDraft((prev) => ({
      ...prev,
      toggles: { ...prev.toggles, [id]: !prev.toggles[id] },
    }))
  }

  const handleReset = () => {
    const cleared = emptyValue(groups, toggles)
    setDraft(cleared)
    onReset?.()
  }

  const handleApply = () => {
    onApply(draft)
    onClose()
  }

  const footer = (
    <div className="flex items-center gap-2.5">
      <Button type="button" variant="outline" className="min-h-12 flex-1 rounded-[12px] text-[15px] font-bold" onClick={handleReset}>
        {resetLabel}
      </Button>
      <Button type="button" variant="default" className="min-h-12 flex-[2] rounded-[12px] text-[15px] font-bold" onClick={handleApply}>
        {applyLabel}
      </Button>
    </div>
  )

  return (
    <BottomSheet open={open} title={title} onClose={onClose} footer={footer}>
      <div className="space-y-5">
        {extra}

        {groups.map((group) => {
          const selected = draft.chips[group.id] ?? []
          return (
            <fieldset key={group.id} className="space-y-2">
              <legend className="text-[13px] font-semibold text-ink-secondary">{group.label}</legend>
              <div className="flex flex-wrap gap-2">
                {group.options.map((opt) => {
                  const active = selected.includes(opt.value)
                  return (
                    <button
                      key={opt.value}
                      type="button"
                      aria-pressed={active}
                      onClick={() => toggleChip(group, opt.value)}
                      className={cn(
                        'inline-flex min-h-11 items-center rounded-full border px-3.5 text-sm font-semibold outline-none transition-colors focus-visible:ring-[3px] focus-visible:ring-ring/50',
                        active
                          ? 'border-primary bg-cobalt-tint text-primary'
                          : 'border-border bg-surface text-ink hover:bg-canvas',
                      )}
                    >
                      {opt.label}
                    </button>
                  )
                })}
              </div>
            </fieldset>
          )
        })}

        {toggles.length > 0 && (
          <div className="space-y-2">
            {toggles.map((t) => {
              const checked = Boolean(draft.toggles[t.id])
              const labelId = `${idPrefix}-toggle-${t.id}-label`
              const descId = t.description ? `${idPrefix}-toggle-${t.id}-desc` : undefined
              return (
                <button
                  key={t.id}
                  type="button"
                  role="switch"
                  aria-checked={checked}
                  aria-labelledby={labelId}
                  aria-describedby={descId}
                  onClick={() => toggleSwitch(t.id)}
                  className="flex min-h-12 w-full items-center justify-between gap-3 rounded-[12px] px-1 py-1.5 text-left outline-none transition-colors hover:bg-canvas focus-visible:ring-[3px] focus-visible:ring-ring/50"
                >
                  <span className="min-w-0">
                    <span id={labelId} className="block text-sm font-semibold text-ink">
                      {t.label}
                    </span>
                    {t.description && (
                      <span id={descId} className="block text-xs font-medium text-ink-muted">
                        {t.description}
                      </span>
                    )}
                  </span>
                  <span
                    aria-hidden="true"
                    className={cn(
                      'relative inline-flex h-7 w-12 shrink-0 items-center rounded-full transition-colors',
                      checked ? 'bg-primary' : 'bg-soft-surface',
                    )}
                  >
                    <span
                      className={cn(
                        'inline-block size-[22px] rounded-full bg-surface transition-transform',
                        checked ? 'translate-x-[23px]' : 'translate-x-[3px]',
                      )}
                    />
                  </span>
                </button>
              )
            })}
          </div>
        )}
      </div>
    </BottomSheet>
  )
}
