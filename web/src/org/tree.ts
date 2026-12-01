import type { Site } from './api'

export interface SiteNode {
  site: Site
  depth: number
  children: SiteNode[]
}

const byCode = (a: SiteNode, b: SiteNode) => a.site.code.localeCompare(b.site.code)

/**
 * Builds the site tree from the flat list the API returns. A site whose
 * parent is missing from the list is shown as a root. The database refuses
 * cycles; if one ever arrived, its sites would be left out rather than hang
 * the page.
 */
export function buildTree(sites: readonly Site[]): SiteNode[] {
  const nodes = new Map<string, SiteNode>()
  for (const site of sites) nodes.set(site.id, { site, depth: 0, children: [] })

  const roots: SiteNode[] = []
  for (const node of nodes.values()) {
    const parent = node.site.parent_site_id ? nodes.get(node.site.parent_site_id) : undefined
    if (parent) parent.children.push(node)
    else roots.push(node)
  }

  // Depth and order set top-down; `seen` guards against a cycle in bad data.
  const seen = new Set<string>()
  const walk = (list: SiteNode[], depth: number) => {
    list.sort(byCode)
    for (const n of list) {
      if (seen.has(n.site.id)) continue
      seen.add(n.site.id)
      n.depth = depth
      walk(n.children, depth + 1)
    }
  }
  walk(roots, 0)
  return roots
}

/** The site and every site below it, from the flat list. */
export function subtreeIds(sites: readonly Site[], rootId: string): Set<string> {
  const children = new Map<string, string[]>()
  for (const s of sites) {
    if (!s.parent_site_id) continue
    const list = children.get(s.parent_site_id) ?? []
    list.push(s.id)
    children.set(s.parent_site_id, list)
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

/** Sites in tree order (parents before children), with their depth. */
export function flatten(nodes: readonly SiteNode[]): SiteNode[] {
  const out: SiteNode[] = []
  const visit = (list: readonly SiteNode[]) => {
    for (const n of list) {
      out.push(n)
      visit(n.children)
    }
  }
  visit(nodes)
  return out
}

/** "Kantor Pusat › Kanwil Jatim › Cabang Surabaya" for a site. */
export function pathLabel(sites: readonly Site[], id: string): string {
  const byId = new Map(sites.map((s) => [s.id, s]))
  const parts: string[] = []
  const seen = new Set<string>()
  let cur = byId.get(id)
  while (cur && !seen.has(cur.id)) {
    seen.add(cur.id)
    parts.unshift(cur.name)
    cur = cur.parent_site_id ? byId.get(cur.parent_site_id) : undefined
  }
  return parts.join(' › ')
}
