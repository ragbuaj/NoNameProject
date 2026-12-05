import { describe, expect, it } from 'vitest'

import type { Site } from '@/org/api'
import { buildTree, flatten, pathLabel, subtreeIds } from './tree'

function site(id: string, parent: string | null, code = id): Site {
  return { id, company_id: 'c', parent_site_id: parent, code, name: id.toUpperCase(), is_active: true, version: 1 }
}

const parentOf = (s: Site) => s.parent_site_id

// kp › (jabar, jatim › sby › sda)
const sites = [site('sda', 'sby'), site('jatim', 'kp'), site('kp', null), site('sby', 'jatim'), site('jabar', 'kp')]

describe('buildTree', () => {
  it('nests children under parents, sorted by code, with depth', () => {
    const flat = flatten(buildTree(sites, parentOf)).map((n) => `${n.depth}:${n.item.id}`)
    expect(flat).toEqual(['0:kp', '1:jabar', '1:jatim', '2:sby', '3:sda'])
  })

  it('shows a site whose parent is missing as a root', () => {
    const roots = buildTree([site('a', 'gone'), site('b', null)], parentOf)
    expect(roots.map((n) => n.item.id)).toEqual(['a', 'b'])
  })

  it('does not loop on a cycle in bad data', () => {
    const flat = flatten(buildTree([site('x', 'y'), site('y', 'x'), site('r', null)], parentOf))
    expect(flat.map((n) => n.item.id)).toEqual(['r'])
  })
})

describe('subtreeIds', () => {
  it('returns the site and everything below it', () => {
    expect([...subtreeIds(sites, parentOf, 'jatim')].sort()).toEqual(['jatim', 'sby', 'sda'])
    expect([...subtreeIds(sites, parentOf, 'sda')]).toEqual(['sda'])
  })
})

describe('pathLabel', () => {
  it('joins the names from the root down', () => {
    expect(pathLabel(sites, parentOf, 'sda')).toBe('KP › JATIM › SBY › SDA')
  })
})
