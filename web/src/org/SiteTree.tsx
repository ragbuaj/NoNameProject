import { useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { ChevronDown, ChevronRight } from 'lucide-react'

import { Badge } from '@/components/ui/badge'

import type { SiteNode } from './tree'

interface Props {
  roots: SiteNode[]
  selectedId: string | null
  onSelect: (id: string) => void
  label: string
}

/**
 * The site tree as a WAI-ARIA tree view: one tab stop, arrow keys move,
 * Right/Left open, close, or jump to the parent, Home/End jump to the ends,
 * Enter or Space selects.
 */
export function SiteTree({ roots, selectedId, onSelect, label }: Props) {
  // Everything starts expanded; admins mostly want the whole tree.
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set())
  const [focusId, setFocusId] = useState<string | null>(null)
  const refs = useRef(new Map<string, HTMLLIElement>())

  // Visible rows in order, with their parent, for keyboard movement.
  const visible = useMemo(() => {
    const out: { node: SiteNode; parent: string | null }[] = []
    const walk = (list: SiteNode[], parent: string | null) => {
      for (const n of list) {
        out.push({ node: n, parent })
        if (!collapsed.has(n.site.id)) walk(n.children, n.site.id)
      }
    }
    walk(roots, null)
    return out
  }, [roots, collapsed])

  const tabStop =
    (focusId && visible.some((v) => v.node.site.id === focusId) && focusId) ||
    (selectedId && visible.some((v) => v.node.site.id === selectedId) && selectedId) ||
    visible[0]?.node.site.id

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
    const id = node.site.id
    const hasChildren = node.children.length > 0
    const open = hasChildren && !collapsed.has(id)
    let handled = true
    switch (e.key) {
      case 'ArrowDown':
        focus(visible[i + 1]?.node.site.id)
        break
      case 'ArrowUp':
        focus(visible[i - 1]?.node.site.id)
        break
      case 'Home':
        focus(visible[0]?.node.site.id)
        break
      case 'End':
        focus(visible[visible.length - 1]?.node.site.id)
        break
      case 'ArrowRight':
        if (hasChildren && !open) toggle(id)
        else if (open) focus(node.children[0].site.id)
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

  const indexOf = new Map(visible.map((v, i) => [v.node.site.id, i]))

  const renderNodes = (list: SiteNode[]) =>
    list.map((n) => {
      const id = n.site.id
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
                aria-label={`${open ? 'Tutup' : 'Buka'} ${n.site.name}`}
                className="grid size-6 place-items-center rounded hover:bg-muted-foreground/10"
                onClick={() => {
                  // Closing a branch that holds the focus would drop it on
                  // <body>; keep it on the branch instead.
                  const li = refs.current.get(id)
                  if (open && li && li !== document.activeElement && li.contains(document.activeElement)) focus(id)
                  toggle(id)
                }}
              >
                {open ? <ChevronDown className="size-4" /> : <ChevronRight className="size-4" />}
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
              <span className="truncate">{n.site.name}</span>
              <span className="shrink-0 text-xs text-muted-foreground">{n.site.code}</span>
              {!n.site.is_active && (
                <Badge variant="secondary" className="shrink-0">
                  Nonaktif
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
