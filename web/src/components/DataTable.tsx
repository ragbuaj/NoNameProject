import type { ReactNode } from 'react'
import { ArrowDown, ArrowUp } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'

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
      <div className={`overflow-x-auto rounded-md border bg-background ${renderCard ? 'hidden md:block' : ''}`}>
        <table className="w-full text-sm" aria-busy={loading}>
          <caption className="sr-only">{caption}</caption>
          <thead className="border-b text-left text-muted-foreground">
            <tr>
              {columns.map((c) => (
                <th
                  key={c.id}
                  scope="col"
                  aria-sort={c.sortKey ? (sort?.key === c.sortKey ? (sort.order === 'asc' ? 'ascending' : 'descending') : 'none') : undefined}
                  className="px-3 py-2 font-medium"
                >
                  {c.sortKey && onSort ? (
                    <button type="button" className="inline-flex items-center gap-1" onClick={() => onSort(c.sortKey!)}>
                      {c.header}
                      {sort?.key === c.sortKey &&
                        (sort.order === 'asc' ? <ArrowUp className="size-3" aria-hidden="true" /> : <ArrowDown className="size-3" aria-hidden="true" />)}
                    </button>
                  ) : (
                    c.header
                  )}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {firstLoad
              ? Array.from({ length: skeletonRows }, (_, i) => (
                  <tr key={i} className="border-b last:border-0" data-testid="skeleton-row">
                    {columns.map((c) => (
                      <td key={c.id} className="px-3 py-2">
                        <Skeleton className="h-4 w-full max-w-40" />
                      </td>
                    ))}
                  </tr>
                ))
              : rows?.map((row) => (
                  <tr key={rowKey(row)} className="border-b last:border-0">
                    {columns.map((c) => (
                      <td key={c.id} className="px-3 py-2">
                        {c.cell(row)}
                      </td>
                    ))}
                  </tr>
                ))}
          </tbody>
        </table>
      </div>

      {renderCard && (
        <div className="space-y-2 md:hidden">
          {cardsHeader}
          <ul className="space-y-2" aria-busy={loading}>
            {firstLoad
              ? Array.from({ length: 3 }, (_, i) => (
                  <li key={i}>
                    <Skeleton className="h-20 w-full" />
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
    <div className="flex gap-2">
      <Button variant="outline" size="sm" disabled={offset === 0} onClick={() => onChange(Math.max(0, offset - pageSize))}>
        Sebelumnya
      </Button>
      <Button variant="outline" size="sm" disabled={offset + pageSize >= total} onClick={() => onChange(offset + pageSize)}>
        Berikutnya
      </Button>
    </div>
  )
}
