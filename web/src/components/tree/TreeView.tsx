import { useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { ChevronDown, ChevronRight } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { formatStatusLabel } from '@/components/ui/status'
import { useT } from '@/i18n'

import type { TreeItem, TreeNode } from './tree'

interface Props<T extends TreeItem> {
  roots: TreeNode<T>[]
  selectedId: string | null
  onSelect: (id: string) => void
  label: string
  /** Extra text or badges after the code (the location type). */
  meta?: (item: T) => ReactNode
}

/**
 * A tree of records as a WAI-ARIA tree view: one tab stop, arrow keys move,
 * Right/Left open, close, or jump to the parent, Home/End jump to the ends,
 * Enter or Space selects.
 */
export function TreeView<T extends TreeItem>({ roots, selectedId, onSelect, label, meta }: Props<T>) {
  const { locale, t } = useT()
  // Everything starts expanded; admins mostly want the whole tree.
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set())
  const [focusId, setFocusId] = useState<string | null>(null)
  const refs = useRef(new Map<string, HTMLLIElement>())

  // Visible rows in order, with their parent, for keyboard movement.
  const visible = useMemo(() => {
    const out: { node: TreeNode<T>; parent: string | null }[] = []
    const walk = (list: TreeNode<T>[], parent: string | null) => {
      for (const n of list) {
        out.push({ node: n, parent })
        if (!collapsed.has(n.item.id)) walk(n.children, n.item.id)
      }
    }
    walk(roots, null)
    return out
  }, [roots, collapsed])

  const tabStop =
    (focusId && visible.some((v) => v.node.item.id === focusId) && focusId) ||
    (selectedId && visible.some((v) => v.node.item.id === selectedId) && selectedId) ||
    visible[0]?.node.item.id

  const focus = (id: string | undefined) => {
    if (!id) return
    setFocusId(id)
    refs.current.get(id)?.focus()
  }

  const toggle = (id: string) =>
    setCollapsed((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })

  const onKeyDown = (e: KeyboardEvent<HTMLLIElement>, i: number) => {
    const { node, parent } = visible[i]
    const id = node.item.id
    const hasChildren = node.children.length > 0
    const open = hasChildren && !collapsed.has(id)
    let handled = true
    switch (e.key) {
      case 'ArrowDown':
        focus(visible[i + 1]?.node.item.id)
        break
      case 'ArrowUp':
        focus(visible[i - 1]?.node.item.id)
        break
      case 'Home':
        focus(visible[0]?.node.item.id)
        break
      case 'End':
        focus(visible[visible.length - 1]?.node.item.id)
        break
      case 'ArrowRight':
        if (hasChildren && !open) toggle(id)
        else if (open) focus(node.children[0].item.id)
        break
      case 'ArrowLeft':
        if (open) toggle(id)
        else if (parent) focus(parent)
        break
      case 'Enter':
      case ' ':
        onSelect(id)
        break
      default:
        handled = false
    }
    if (handled) {
      e.preventDefault()
      e.stopPropagation()
    }
  }

  const indexOf = new Map(visible.map((v, i) => [v.node.item.id, i]))

  const renderNodes = (list: TreeNode<T>[]) =>
    list.map((n) => {
      const id = n.item.id
      const hasChildren = n.children.length > 0
      const open = hasChildren && !collapsed.has(id)
      const selected = id === selectedId
      return (
        <li
          key={id}
          ref={(el) => {
            if (el) refs.current.set(id, el)
            else refs.current.delete(id)
          }}
          role="treeitem"
          aria-level={n.depth + 1}
          aria-selected={selected}
          aria-expanded={hasChildren ? open : undefined}
          tabIndex={id === tabStop ? 0 : -1}
          onKeyDown={(e) => onKeyDown(e, indexOf.get(id) ?? 0)}
          onFocus={(e) => {
            if (e.target === e.currentTarget) setFocusId(id)
          }}
          className="outline-none focus-visible:[&>div]:ring-[3px] focus-visible:[&>div]:ring-ring/50"
        >
          <div
            className={`flex items-center gap-1 rounded-md py-1 pr-2 text-sm ${selected ? 'bg-accent font-medium' : 'hover:bg-muted'}`}
            style={{ paddingLeft: `${n.depth * 1.25 + 0.25}rem` }}
          >
            {hasChildren ? (
              <button
                type="button"
                tabIndex={-1}
                aria-label={t(open ? 'tree.collapse' : 'tree.expand', { name: n.item.name })}
                className="grid size-6 place-items-center rounded hover:bg-muted-foreground/10"
                onClick={() => {
                  // Closing a branch that holds the focus would drop it on
                  // <body>; keep it on the branch instead.
                  const li = refs.current.get(id)
                  if (open && li && li !== document.activeElement && li.contains(document.activeElement)) focus(id)
                  toggle(id)
                }}
              >
                {open ? <ChevronDown className="size-4" aria-hidden="true" /> : <ChevronRight className="size-4" aria-hidden="true" />}
              </button>
            ) : (
              <span className="size-6" />
            )}
            <button
              type="button"
              tabIndex={-1}
              className="flex min-w-0 flex-1 items-center gap-2 text-left"
              onClick={() => {
                onSelect(id)
                focus(id)
              }}
            >
              <span className="truncate">{n.item.name}</span>
              <span className="shrink-0 text-xs text-muted-foreground">{n.item.code}</span>
              {meta?.(n.item)}
              {!n.item.is_active && (
                <Badge variant="secondary" className="shrink-0">
                  {formatStatusLabel('NONAKTIF', locale)}
                </Badge>
              )}
            </button>
          </div>
          {open && <ul role="group">{renderNodes(n.children)}</ul>}
        </li>
      )
    })

  return (
    <ul role="tree" aria-label={label} className="space-y-0.5">
      {renderNodes(roots)}
    </ul>
  )
}
