import { useId, useState, type ReactNode } from 'react'
import { ListFilter, Search, X } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { inputClass } from '@/org/form'

import { Overlay } from './Overlay'

export interface FilterChip {
  id: string
  /** Shown on the chip, e.g. "Status: Aktif". */
  label: string
  onRemove: () => void
}

interface Props {
  /** Label of the search box (read by screen readers; the box shows a placeholder). */
  searchLabel: string
  search: string
  onSearch: (value: string) => void
  /** One chip per active filter. Their number is the badge on the button. */
  chips: readonly FilterChip[]
  onReset: () => void
  /** The filter fields; they sit in the side panel (bottom sheet on phones). */
  children: ReactNode
  /** Buttons on the right of the bar (add, export, ...). */
  actions?: ReactNode
  panelTitle?: string
}

/**
 * The one filter pattern of every list (docs/shell-web.md): only the search
 * box is always visible. All other filters live in a panel that opens from a
 * button with a count of the active filters; active filters also show as
 * chips under the bar so they are never hidden.
 */
export function FilterBar({ searchLabel, search, onSearch, chips, onReset, children, actions, panelTitle = 'Filter' }: Props) {
  const [open, setOpen] = useState(false)
  const searchId = useId()
  const count = chips.length
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-48 flex-1 sm:max-w-sm">
          <label htmlFor={searchId} className="sr-only">
            {searchLabel}
          </label>
          <Search className="pointer-events-none absolute left-3.5 top-1/2 size-4 -translate-y-1/2 text-search-foreground/80" aria-hidden="true" />
          <input
            id={searchId}
            type="search"
            className={`${inputClass} w-full rounded-full border-transparent bg-search pl-10 pr-4 text-search-foreground placeholder:text-search-foreground/70`}
            placeholder={searchLabel}
            value={search}
            maxLength={100}
            autoComplete="off"
            onChange={(e) => onSearch(e.target.value)}
          />
        </div>
        <Button type="button" variant="outline" aria-haspopup="dialog" onClick={() => setOpen(true)}>
          <ListFilter aria-hidden="true" /> Filter
          {count > 0 && (
            <span
              className="ml-1 inline-flex min-w-5 items-center justify-center rounded-full bg-primary px-1.5 text-xs font-semibold text-primary-foreground"
              aria-label={`${count} filter aktif`}
            >
              {count}
            </span>
          )}
        </Button>
        {count > 0 && (
          <Button type="button" variant="ghost" onClick={onReset}>
            Reset filter
          </Button>
        )}
        {actions && <div className="ml-auto flex flex-wrap gap-2">{actions}</div>}
      </div>

      {count > 0 && (
        <ul className="flex flex-wrap gap-1.5" aria-label="Filter aktif">
          {chips.map((c) => (
            <li key={c.id}>
              <button
                type="button"
                aria-label={`Hapus filter ${c.label}`}
                onClick={c.onRemove}
                className="inline-flex items-center gap-1 rounded-full border border-secondary-foreground/20 bg-secondary px-2.5 py-0.5 text-xs font-medium text-secondary-foreground hover:bg-secondary/70"
              >
                {c.label}
                <X className="size-3" aria-hidden="true" />
              </button>
            </li>
          ))}
        </ul>
      )}

      <Overlay
        open={open}
        title={panelTitle}
        variant="drawer"
        onClose={() => setOpen(false)}
        footer={
          <>
            <Button type="button" variant="outline" disabled={count === 0} onClick={onReset}>
              Reset
            </Button>
            <Button type="button" className="ml-auto" onClick={() => setOpen(false)}>
              Selesai
            </Button>
          </>
        }
      >
        <div className="space-y-4">{children}</div>
      </Overlay>
    </div>
  )
}

/** A labelled control inside the filter panel. */
export function FilterField({ label, children }: { label: string; children: (id: string) => ReactNode }) {
  const id = useId()
  return (
    <div className="space-y-1">
      <label htmlFor={id} className="text-sm font-medium">
        {label}
      </label>
      {children(id)}
    </div>
  )
}
