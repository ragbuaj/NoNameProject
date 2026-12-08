import type { ReactNode } from 'react'
import { ArrowDown, ArrowUp, ArrowUpDown, ChevronLeft, ChevronRight } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'

export interface Column<T> {
  id: string
  header: string
  cell: (row: T) => ReactNode
  /** Server sort key. Set it to make the header a sort button. */
  sortKey?: string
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
  renderCard?: (row: T) => ReactNode
  /** Shown above the cards only, e.g. a sort select. */
  cardsHeader?: ReactNode
  skeletonRows?: number
}

/**
 * Generic list: server-side sort via headers, skeleton while the first load
 * runs, aria-busy on later loads, cards on phones. Filtering, paging and
 * export stay with the page because they differ per list (they are server
 * queries); see Pager for the paging buttons.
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
}: Props<T>) {
  const firstLoad = loading && (!rows || rows.length === 0)
  return (
    <>
      <div className={cn('overflow-x-auto rounded-[14px] border border-border bg-surface', renderCard && 'hidden md:block')}>
        <table className="w-full text-[13px]" aria-busy={loading}>
          <caption className="sr-only">{caption}</caption>
          <thead className="border-b border-border bg-canvas text-left text-[11px] font-bold uppercase tracking-[0.04em] text-ink-secondary">
            <tr>
              {columns.map((c) => {
                const isSorted = Boolean(c.sortKey && sort?.key === c.sortKey)
                return (
                  <th
                    key={c.id}
                    scope="col"
                    aria-sort={c.sortKey ? (isSorted ? (sort?.order === 'asc' ? 'ascending' : 'descending') : 'none') : undefined}
                    className="h-[42px] px-4 font-bold first:rounded-tl-[13px] last:rounded-tr-[13px]"
                  >
                    {c.sortKey && onSort ? (
                      <button
                        type="button"
                        className={cn(
                          'inline-flex items-center gap-1 rounded-md outline-none transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary',
                          isSorted ? 'text-primary' : 'text-ink-secondary hover:text-ink',
                        )}
                        onClick={() => onSort(c.sortKey!)}
                      >
                        {c.header}
                        {isSorted ? (
                          sort?.order === 'asc' ? (
                            <ArrowUp className="size-3.5" aria-hidden="true" />
                          ) : (
                            <ArrowDown className="size-3.5" aria-hidden="true" />
                          )
                        ) : (
                          <ArrowUpDown className="size-3 text-ink-muted" aria-hidden="true" />
                        )}
                      </button>
                    ) : (
                      c.header
                    )}
                  </th>
                )
              })}
            </tr>
          </thead>
          <tbody>
            {firstLoad
              ? Array.from({ length: skeletonRows }, (_, i) => (
                  <tr key={i} className="h-[54px] border-t border-border first:border-t-0" data-testid="skeleton-row">
                    {columns.map((c) => (
                      <td key={c.id} className="px-4 py-2.5">
                        <Skeleton className="h-3 w-full max-w-40" />
                      </td>
                    ))}
                  </tr>
                ))
              : rows?.map((row) => (
                  <tr
                    key={rowKey(row)}
                    className="h-[54px] border-t border-border first:border-t-0 transition-colors hover:bg-canvas/70"
                  >
                    {columns.map((c) => (
                      <td key={c.id} className="px-4 py-2.5">
                        {c.cell(row)}
                      </td>
                    ))}
                  </tr>
                ))}
          </tbody>
        </table>
      </div>

      {renderCard && (
        <div className="space-y-3 md:hidden">
          {cardsHeader}
          <ul className="space-y-3" aria-busy={loading}>
            {firstLoad
              ? Array.from({ length: 3 }, (_, i) => (
                  <li key={i} className="flex flex-col gap-2.5 rounded-[16px] border border-border bg-surface p-3.5">
                    <Skeleton className="h-3 w-24" />
                    <Skeleton className="h-4 w-48" />
                    <Skeleton className="h-3 w-36" />
                  </li>
                ))
              : rows?.map((row) => <li key={rowKey(row)}>{renderCard(row)}</li>)}
          </ul>
        </div>
      )}
    </>
  )
}

/** Previous / next buttons for an offset-paged list. */
export function Pager({ offset, pageSize, total, onChange }: { offset: number; pageSize: number; total: number; onChange: (offset: number) => void }) {
  if (total <= pageSize) return null
  return (
    <div className="flex items-center gap-2.5">
      <Button variant="outline" size="sm" disabled={offset === 0} onClick={() => onChange(Math.max(0, offset - pageSize))}>
        <ChevronLeft className="size-4" aria-hidden="true" />
        Sebelumnya
      </Button>
      <Button variant="outline" size="sm" disabled={offset + pageSize >= total} onClick={() => onChange(offset + pageSize)}>
        Berikutnya
        <ChevronRight className="size-4" aria-hidden="true" />
      </Button>
    </div>
  )
}
