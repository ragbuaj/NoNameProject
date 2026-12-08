import { useMemo, type SelectHTMLAttributes } from 'react'

import { cn } from '@/lib/utils'
import { inputClass } from '@/org/form'

import { buildTree, flatten, type ParentOf, type TreeItem } from './tree'

type Props<T extends TreeItem> = Omit<SelectHTMLAttributes<HTMLSelectElement>, 'value' | 'onChange' | 'className'> & {
  items: readonly T[]
  parentOf: ParentOf<T>
  value: string | null
  onChange: (id: string | null) => void
  /** Text of the "nothing picked" option; omit when one must be picked. */
  emptyLabel?: string
  /** Left out of the list, e.g. a record and its descendants when moving it. */
  exclude?: ReadonlySet<string>
}

/**
 * Picks one record of a tree: a native select with the options indented in
 * tree order, so keyboard, screen readers, and mobile pickers work as usual.
 * A value that is not in `items` (outside the caller's scope) stays selected.
 */
export function TreeSelect<T extends TreeItem>({ items, parentOf, value, onChange, emptyLabel, exclude, ...rest }: Props<T>) {
  const ordered = useMemo(() => flatten(buildTree(items, parentOf)), [items, parentOf])
  return (
    <select
      {...rest}
      className={cn(inputClass, value && 'border-primary/60 font-semibold text-ink')}
      value={value ?? ''}
      onChange={(e) => onChange(e.target.value || null)}
    >
      {emptyLabel && <option value="">{emptyLabel}</option>}
      {value && !items.some((i) => i.id === value) && <option value={value}>Induk di luar cakupan Anda</option>}
      {ordered
        .filter((n) => !exclude?.has(n.item.id))
        .map((n) => (
          <option key={n.item.id} value={n.item.id}>
            {`${'  '.repeat(n.depth)}${n.item.name} (${n.item.code})${n.item.is_active ? '' : ' · nonaktif'}`}
          </option>
        ))}
    </select>
  )
}
