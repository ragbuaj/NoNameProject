/** What the tree view and tree select show about one record. */
export interface TreeItem {
  id: string
  code: string
  name: string
  is_active: boolean
}

/** Reads the parent id of a record (`parent_site_id`, `parent_location_id`). */
export type ParentOf<T> = (item: T) => string | null

export interface TreeNode<T> {
  item: T
  depth: number
  children: TreeNode<T>[]
}

/**
 * Builds a tree from the flat list the API returns. A record whose parent is
 * missing from the list is shown as a root. The database refuses cycles; if
 * one ever arrived, its records would be left out rather than hang the page.
 */
export function buildTree<T extends TreeItem>(items: readonly T[], parentOf: ParentOf<T>): TreeNode<T>[] {
  const nodes = new Map<string, TreeNode<T>>()
  for (const item of items) nodes.set(item.id, { item, depth: 0, children: [] })

  const roots: TreeNode<T>[] = []
  for (const node of nodes.values()) {
    const parent = nodes.get(parentOf(node.item) ?? '')
    if (parent) parent.children.push(node)
    else roots.push(node)
  }

  // Depth and order set top-down; `seen` guards against a cycle in bad data.
  const seen = new Set<string>()
  const walk = (list: TreeNode<T>[], depth: number) => {
    list.sort((a, b) => a.item.code.localeCompare(b.item.code))
    for (const n of list) {
      if (seen.has(n.item.id)) continue
      seen.add(n.item.id)
      n.depth = depth
      walk(n.children, depth + 1)
    }
  }
  walk(roots, 0)
  return roots
}

/** The record and everything below it, from the flat list. */
export function subtreeIds<T extends TreeItem>(items: readonly T[], parentOf: ParentOf<T>, rootId: string): Set<string> {
  const children = new Map<string, string[]>()
  for (const item of items) {
    const parent = parentOf(item)
    if (!parent) continue
    const list = children.get(parent) ?? []
    list.push(item.id)
    children.set(parent, list)
  }
  const out = new Set<string>()
  const stack = [rootId]
  while (stack.length > 0) {
    const id = stack.pop()!
    if (out.has(id)) continue
    out.add(id)
    stack.push(...(children.get(id) ?? []))
  }
  return out
}

/** Nodes in tree order (parents before children), with their depth. */
export function flatten<T>(nodes: readonly TreeNode<T>[]): TreeNode<T>[] {
  const out: TreeNode<T>[] = []
  const visit = (list: readonly TreeNode<T>[]) => {
    for (const n of list) {
      out.push(n)
      visit(n.children)
    }
  }
  visit(nodes)
  return out
}

/** "Kantor Pusat › Kanwil Jatim › Cabang Surabaya" for a record. */
export function pathLabel<T extends TreeItem>(items: readonly T[], parentOf: ParentOf<T>, id: string): string {
  const byId = new Map(items.map((i) => [i.id, i]))
  const parts: string[] = []
  const seen = new Set<string>()
  let cur = byId.get(id)
  while (cur && !seen.has(cur.id)) {
    seen.add(cur.id)
    parts.unshift(cur.name)
    cur = byId.get(parentOf(cur) ?? '')
  }
  return parts.join(' › ')
}
