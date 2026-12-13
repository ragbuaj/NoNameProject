import * as React from 'react'
import { ArrowDown, ArrowUp, PlusCircle, X } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Separator } from '@/components/ui/separator'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCaption,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { useT } from '@/i18n'
import { cn } from '@/lib/utils'

export interface Column<T> {
  id: string
  header: string
  cell: (row: T) => React.ReactNode
  /** Server sort key. Set it to make the header a sort button. */
  sortKey?: string
  /** Right-align numeric or monospace columns. */
  align?: 'left' | 'right'
}

export interface SortState {
  key: string
  order: 'asc' | 'desc'
}

interface Props<T> {
  /** Accessible name of the table (read by screen readers only). */
  caption: string
  columns: readonly Column<T>[]
  /** undefined until the first load finished. */
  rows: readonly T[] | undefined
  rowKey: (row: T) => string
  loading?: boolean
  sort?: SortState
  onSort?: (key: string) => void
  /**
   * Phone layout (spec 10.1: list as cards, not a table). When given, the
   * table shows from 768px up and the cards below it. Without it the table
   * is used at every width (admin pages are desktop-first, ADR-0018).
   */
  renderCard?: (row: T) => React.ReactNode
  /** Shown above the cards only, e.g. a sort select. */
  cardsHeader?: React.ReactNode
  skeletonRows?: number
  /** Optional toolbar rendered above the table (e.g. search & faceted filters). */
  toolbar?: React.ReactNode
  /** Optional active filter chips bar rendered between toolbar and table. */
  activeFilters?: React.ReactNode
  /** Optional empty-state message rendered inside the table when `rows` is empty. */
  emptyText?: string
  /** Optional accessible label announced while loading. */
  loadingText?: string
}

/**
 * Generic list: server-side sort via headers, skeleton while the first load
 * runs, aria-busy on later loads, cards on phones, and optional faceted
 * filter toolbar slots.
 */
export function DataTable<T>({
  caption,
  columns,
  rows,
  rowKey,
  loading = false,
  sort,
  onSort,
  renderCard,
  cardsHeader,
  skeletonRows = 5,
  toolbar,
  activeFilters,
  emptyText,
  loadingText,
}: Props<T>) {
  const { t } = useT()
  const firstLoad = loading && (!rows || rows.length === 0)
  const resolvedLoadingText = loadingText ?? t('table.loading')
  return (
    <>
      {toolbar && (
        <div
          data-slot="data-table-toolbar"
          className="mb-3 flex flex-wrap items-center justify-between gap-2"
        >
          {toolbar}
        </div>
      )}

      {activeFilters && (
        <div
          data-slot="data-table-active-filters"
          className="mb-3 flex flex-wrap items-center justify-between gap-2"
        >
          {activeFilters}
        </div>
      )}

      <div
        className={cn(
          'w-full overflow-x-auto rounded-lg border border-border bg-card shadow-[0_1px_2px_rgba(17,24,39,0.05)]',
          renderCard && 'hidden md:block'
        )}
      >
        <Table className="border-collapse text-left text-[13px] tabular-nums" aria-busy={loading}>
          <TableCaption className="sr-only mt-0">
            {caption}
            {loading ? ` — ${resolvedLoadingText}` : ''}
          </TableCaption>
          <TableHeader className="border-b border-border bg-[#F9FAFB] text-xs font-semibold text-muted-foreground">
            <TableRow className="border-b-0 hover:bg-transparent">
              {columns.map((c) => (
                <TableHead
                  key={c.id}
                  scope="col"
                  aria-sort={
                    c.sortKey
                      ? sort?.key === c.sortKey
                        ? sort.order === 'asc'
                          ? 'ascending'
                          : 'descending'
                        : 'none'
                      : undefined
                  }
                  className={cn(
                    'h-auto px-3.5 py-2.5 font-semibold whitespace-nowrap text-muted-foreground',
                    c.align === 'right' && 'text-right'
                  )}
                >
                  {c.sortKey && onSort ? (
                    <button
                      type="button"
                      className="inline-flex cursor-pointer items-center gap-1 transition-colors hover:text-foreground"
                      onClick={() => onSort(c.sortKey!)}
                    >
                      {c.header}
                      {sort?.key === c.sortKey &&
                        (sort.order === 'asc' ? (
                          <ArrowUp className="size-3.5 text-primary" aria-hidden="true" />
                        ) : (
                          <ArrowDown className="size-3.5 text-primary" aria-hidden="true" />
                        ))}
                    </button>
                  ) : (
                    c.header
                  )}
                </TableHead>
              ))}
            </TableRow>
          </TableHeader>
          <TableBody>
            {firstLoad
              ? Array.from({ length: skeletonRows }, (_, i) => (
                  <TableRow
                    key={i}
                    className="border-b border-[var(--border-subtle)] last:border-0 hover:bg-transparent"
                    data-testid="skeleton-row"
                  >
                    {columns.map((c) => (
                      <TableCell key={c.id} className="px-3.5 py-2.5">
                        <Skeleton className="h-4 w-full max-w-40" />
                      </TableCell>
                    ))}
                  </TableRow>
                ))
              : rows && rows.length === 0 && emptyText !== undefined ? (
                  <TableRow className="hover:bg-transparent">
                    <TableCell
                      colSpan={columns.length}
                      className="px-3.5 py-8 text-center text-xs whitespace-normal text-muted-foreground"
                    >
                      {emptyText || t('table.empty')}
                    </TableCell>
                  </TableRow>
                )
              : rows?.map((row) => (
                  <TableRow
                    key={rowKey(row)}
                    className="border-b border-[var(--border-subtle)] transition-colors last:border-0 hover:bg-[#F9FAFB]"
                  >
                    {columns.map((c) => (
                      <TableCell
                        key={c.id}
                        className={cn(
                          'px-3.5 py-2.5 align-middle whitespace-normal text-foreground',
                          c.align === 'right' && 'text-right font-mono whitespace-nowrap tabular-nums'
                        )}
                      >
                        {c.cell(row)}
                      </TableCell>
                    ))}
                  </TableRow>
                ))}
          </TableBody>
        </Table>
      </div>

      {renderCard && (
        <div className="space-y-2 md:hidden">
          {cardsHeader}
          {!firstLoad && rows && rows.length === 0 && emptyText !== undefined ? (
            <div className="rounded-lg border border-border bg-card px-4 py-8 text-center text-xs text-muted-foreground">
              {emptyText || t('table.empty')}
            </div>
          ) : (
            <ul className="space-y-2" aria-busy={loading}>
              {firstLoad
                ? Array.from({ length: 3 }, (_, i) => (
                    <li key={i}>
                      <Skeleton className="h-20 w-full" />
                    </li>
                  ))
                : rows?.map((row) => <li key={rowKey(row)}>{renderCard(row)}</li>)}
            </ul>
          )}
        </div>
      )}
    </>
  )
}

export interface FacetedFilterOption {
  value: string
  label: string
  count?: number
}

export interface FacetedFilterProps {
  title: string
  options: readonly FacetedFilterOption[]
  selected: readonly string[]
  onChange: (next: string[]) => void
  align?: 'start' | 'end'
  className?: string
}

/**
 * Shadcn-style faceted multi-select filter popover button for DataTable toolbars.
 */
export function FacetedFilter({
  title,
  options,
  selected,
  onChange,
  align = 'start',
  className,
}: FacetedFilterProps) {
  const { t } = useT()
  const [open, setOpen] = React.useState(false)

  const toggleValue = (val: string) => {
    if (selected.includes(val)) {
      onChange(selected.filter((v) => v !== val))
    } else {
      onChange([...selected, val])
    }
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="outline"
          size="sm"
          className={cn(
            'min-h-[34px] border-dashed border-[#B8C2CE] px-2.5 text-[13px] font-medium hover:border-[#5C667A]',
            (open || selected.length > 0) &&
              'border-solid border-[var(--accent-border)]',
            className
          )}
        >
          <PlusCircle className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
          <span>{title}</span>
          {selected.length > 0 && (
            <>
              <Separator orientation="vertical" className="mx-0.5 h-3.5" />
              <span
                aria-label={t('table.selectedCount', { count: selected.length })}
                className="inline-flex items-center rounded-sm bg-accent px-1.5 py-0.5 font-mono text-[11px] font-semibold text-[#153E70] tabular-nums"
              >
                {selected.length}
              </span>
            </>
          )}
        </Button>
      </PopoverTrigger>

      <PopoverContent
        align={align}
        aria-label={t('table.filterAria', { title })}
        className="w-[236px] p-2"
      >
        <div className="px-2 pt-1 pb-1.5 text-xs font-semibold text-muted-foreground">
          {title}
        </div>
        <div className="flex max-h-56 flex-col gap-0.5 overflow-y-auto">
          {options.map((opt) => {
            const checked = selected.includes(opt.value)
            return (
              <label
                key={opt.value}
                className="flex cursor-pointer items-center justify-between gap-2 rounded-sm px-2 py-1.5 text-[13px] text-foreground hover:bg-[#F1F4F8]"
              >
                <span className="inline-flex items-center gap-2">
                  <Checkbox
                    checked={checked}
                    onCheckedChange={() => toggleValue(opt.value)}
                  />
                  <span>{opt.label}</span>
                </span>
                {opt.count !== undefined && (
                  <span className="font-mono text-xs text-muted-foreground tabular-nums">
                    {opt.count}
                  </span>
                )}
              </label>
            )
          })}
        </div>
        {selected.length > 0 && (
          <>
            <Separator className="my-1.5" />
            <Button
              type="button"
              variant="ghost"
              size="xs"
              onClick={() => onChange([])}
              className="w-full justify-center text-xs font-medium"
            >
              {t('table.clearFilter')}
            </Button>
          </>
        )}
      </PopoverContent>
    </Popover>
  )
}

export interface ActiveFilterChipProps {
  label: string
  value: string
  onRemove: () => void
}

/** Pill chip showing an active filter value with a remove button. */
export function ActiveFilterChip({ label, value, onRemove }: ActiveFilterChipProps) {
  const { t } = useT()
  return (
    <span className="inline-flex items-center gap-1.5 rounded-full border border-[var(--accent-border)] bg-accent py-0.5 pr-1.5 pl-2.5 text-xs font-medium text-[#153E70]">
      <span>
        {label}: <strong className="font-semibold">{value}</strong>
      </span>
      <button
        type="button"
        aria-label={t('table.removeFilter', { label, value })}
        onClick={onRemove}
        className="inline-flex size-4 cursor-pointer items-center justify-center rounded-full text-[#153E70] hover:bg-[var(--accent-border)] hover:text-foreground"
      >
        <X className="size-3" aria-hidden="true" />
      </button>
    </span>
  )
}

/** Previous / next buttons for an offset-paged list. */
export function Pager({
  offset,
  pageSize,
  total,
  onChange,
}: {
  offset: number
  pageSize: number
  total: number
  onChange: (offset: number) => void
}) {
  const { t } = useT()
  if (total <= pageSize) return null
  return (
    <div className="flex gap-2">
      <Button
        variant="outline"
        size="sm"
        disabled={offset === 0}
        onClick={() => onChange(Math.max(0, offset - pageSize))}
      >
        {t('table.previous')}
      </Button>
      <Button
        variant="outline"
        size="sm"
        disabled={offset + pageSize >= total}
        onClick={() => onChange(offset + pageSize)}
      >
        {t('table.next')}
      </Button>
    </div>
  )
}
