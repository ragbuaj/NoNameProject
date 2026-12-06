import type { ReactNode } from 'react'
import { ArrowDown, ArrowUp } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { inputClass } from '@/org/form'
import { useIsDesktop } from '@/shell/hooks'

export interface Column<T> {
  id: string
  header: string
  cell: (row: T) => ReactNode
  /** Server sort key. Set it to make the header a sort button. */
  sortKey?: string
  /** Card mode: this column is the card title (default: the first column that is not `actions`). */
  primary?: boolean
  /** Row actions: shown at the bottom of a card, without a label. Give it a header only screen readers need. */
  actions?: boolean
  /** Card mode: leave this column out of the card. */
  cardHidden?: boolean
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
  /** Called with the sort the user asked for (a header click toggles the direction). */
  onSort?: (next: SortState) => void
  skeletonRows?: number
}

/**
 * Generic list. From 1024px up it is a table; below that (tablet and phone)
 * the same columns become cards: the primary column is the title, the others
 * label-value pairs, the actions column sits at the bottom. Server-side sort
 * via headers (a select on cards), skeleton on the first load, aria-busy on
 * later loads. Filtering, paging and export stay with the page because they
 * differ per list; see FilterBar and Pager.
 */
export function DataTable<T>({ caption, columns, rows, rowKey, loading = false, sort, onSort, skeletonRows = 5 }: Props<T>) {
  const desktop = useIsDesktop()
  const firstLoad = loading && (!rows || rows.length === 0)
  const toggle = (key: string) => onSort?.({ key, order: sort?.key === key && sort.order === 'asc' ? 'desc' : 'asc' })

  if (!desktop) {
    const actions = columns.find((c) => c.actions)
    const title = columns.find((c) => c.primary) ?? columns.find((c) => !c.actions)
    const details = columns.filter((c) => c !== title && c !== actions && !c.cardHidden)
    const sortable = columns.filter((c) => c.sortKey)
    return (
      <div className="space-y-2">
        {onSort && sortable.length > 0 && (
          <div className="flex items-center gap-2">
            <label htmlFor="datatable-sort" className="text-sm font-medium">
              Urutkan
            </label>
            <select
              id="datatable-sort"
              className={inputClass}
              value={sort ? `${sort.key}:${sort.order}` : ''}
              onChange={(e) => {
                const [key, order] = e.target.value.split(':')
                onSort({ key, order: order === 'desc' ? 'desc' : 'asc' })
              }}
            >
              {!sort && <option value="">—</option>}
              {sortable.flatMap((c) => [
                <option key={`${c.sortKey}:asc`} value={`${c.sortKey}:asc`}>
                  {c.header} (A–Z)
                </option>,
                <option key={`${c.sortKey}:desc`} value={`${c.sortKey}:desc`}>
                  {c.header} (Z–A)
                </option>,
              ])}
            </select>
          </div>
        )}
        <ul className="space-y-2" aria-label={caption} aria-busy={loading}>
          {firstLoad
            ? Array.from({ length: 3 }, (_, i) => (
                <li key={i} data-testid="skeleton-card">
                  <Skeleton className="h-24 w-full" />
                </li>
              ))
            : rows?.map((row) => (
                <li key={rowKey(row)} className="rounded-lg border bg-card p-3 text-sm shadow-xs">
                  {title && <div className="font-medium">{title.cell(row)}</div>}
                  {details.length > 0 && (
                    <dl className="mt-2 grid grid-cols-[minmax(5rem,auto)_1fr] gap-x-3 gap-y-1">
                      {details.map((c) => (
                        <div key={c.id} className="contents">
                          <dt className="text-muted-foreground">{c.header}</dt>
                          <dd className="min-w-0 break-words">{c.cell(row)}</dd>
                        </div>
                      ))}
                    </dl>
                  )}
                  {actions && <div className="mt-3 flex flex-wrap gap-2 border-t pt-2">{actions.cell(row)}</div>}
                </li>
              ))}
        </ul>
      </div>
    )
  }

  return (
    <div className="overflow-x-auto rounded-md border bg-card">
      <table className="w-full text-sm" aria-busy={loading}>
        <caption className="sr-only">{caption}</caption>
        <thead className="border-b bg-muted text-left text-muted-foreground">
          <tr>
            {columns.map((c) => (
              <th
                key={c.id}
                scope="col"
                aria-sort={c.sortKey ? (sort?.key === c.sortKey ? (sort.order === 'asc' ? 'ascending' : 'descending') : 'none') : undefined}
                className="px-3 py-2 font-medium"
              >
                {c.sortKey && onSort ? (
                  <button type="button" className="inline-flex items-center gap-1" onClick={() => toggle(c.sortKey!)}>
                    {c.header}
                    {sort?.key === c.sortKey &&
                      (sort.order === 'asc' ? <ArrowUp className="size-3" aria-hidden="true" /> : <ArrowDown className="size-3" aria-hidden="true" />)}
                  </button>
                ) : c.actions ? (
                  <span className="sr-only">{c.header}</span>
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
                <tr key={rowKey(row)} className="border-b last:border-0 hover:bg-muted/50">
                  {columns.map((c) => (
                    <td key={c.id} className={c.actions ? 'px-3 py-2 text-right' : 'px-3 py-2'}>
                      {c.cell(row)}
                    </td>
                  ))}
                </tr>
              ))}
        </tbody>
      </table>
    </div>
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
