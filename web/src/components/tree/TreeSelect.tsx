import { useMemo } from 'react'

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { useT } from '@/i18n'

import { buildTree, flatten, type ParentOf, type TreeItem } from './tree'

const EMPTY_VALUE = '__none__'

interface Props<T extends TreeItem> {
  items: readonly T[]
  parentOf: ParentOf<T>
  value: string | null
  onChange: (id: string | null) => void
  /** Text of the "nothing picked" option; omit when one must be picked. */
  emptyLabel?: string
  /** Alias for `emptyLabel`. */
  blankLabel?: string
  /** Left out of the list, e.g. a record and its descendants when moving it. */
  exclude?: ReadonlySet<string>
  id?: string
  name?: string
  disabled?: boolean
  required?: boolean
  'aria-label'?: string
  'aria-labelledby'?: string
  'aria-invalid'?: boolean | 'true' | 'false'
  'aria-describedby'?: string
  'aria-required'?: boolean | 'true' | 'false'
}

/**
 * Picks one record of a tree: a shadcn Select with the options indented in
 * tree order. A value that is not in `items` (outside the caller's scope)
 * stays selected.
 */
export function TreeSelect<T extends TreeItem>({
  items,
  parentOf,
  value,
  onChange,
  emptyLabel,
  blankLabel,
  exclude,
  id,
  name,
  disabled,
  required,
  'aria-label': ariaLabel,
  'aria-labelledby': ariaLabelledBy,
  'aria-invalid': ariaInvalid,
  'aria-describedby': ariaDescribedBy,
  'aria-required': ariaRequired,
}: Props<T>) {
  const { t } = useT()
  const ordered = useMemo(() => flatten(buildTree(items, parentOf)), [items, parentOf])
  const resolvedEmptyLabel = emptyLabel ?? blankLabel
  const selectValue = value === null || value === '' ? (resolvedEmptyLabel !== undefined ? EMPTY_VALUE : undefined) : value

  return (
    <Select
      value={selectValue}
      onValueChange={(next) => onChange(next === EMPTY_VALUE || next === '' ? null : next)}
      disabled={disabled}
      name={name}
      required={required}
    >
      <SelectTrigger
        id={id}
        aria-label={ariaLabel}
        aria-labelledby={ariaLabelledBy}
        aria-invalid={ariaInvalid}
        aria-describedby={ariaDescribedBy}
        aria-required={ariaRequired}
        className="w-full bg-card"
      >
        <SelectValue placeholder={resolvedEmptyLabel} />
      </SelectTrigger>
      <SelectContent>
        {resolvedEmptyLabel && <SelectItem value={EMPTY_VALUE}>{resolvedEmptyLabel}</SelectItem>}
        {value && !items.some((i) => i.id === value) && <SelectItem value={value}>{t('treeSelect.outOfScope')}</SelectItem>}
        {ordered
          .filter((n) => !exclude?.has(n.item.id))
          .map((n) => (
            <SelectItem key={n.item.id} value={n.item.id}>
              {`${'\u00A0\u00A0'.repeat(n.depth)}${n.item.name} (${n.item.code})${n.item.is_active ? '' : t('treeSelect.inactiveSuffix')}`}
            </SelectItem>
          ))}
      </SelectContent>
    </Select>
  )
}
