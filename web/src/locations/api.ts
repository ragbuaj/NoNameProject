// Client for the location tree API (/api/v1/locations).
import { call } from '@/org/api'

export const locationTypes = [
  { value: 'GEDUNG', label: 'Gedung' },
  { value: 'LANTAI', label: 'Lantai' },
  { value: 'RUANGAN', label: 'Ruangan' },
  { value: 'AREA', label: 'Area' },
  { value: 'GUDANG', label: 'Gudang' },
] as const

export type LocationType = (typeof locationTypes)[number]['value']

export interface Location {
  id: string
  site_id: string
  parent_location_id: string | null
  type: LocationType
  /** The warehouse this location is or sits in; null: cannot hold stock. */
  warehouse_location_id: string | null
  code: string
  name: string
  is_active: boolean
  version: number
}

export interface LocationInput {
  parent_location_id: string | null
  type: LocationType
  code: string
  name: string
  is_active: boolean
}

export const parentOfLocation = (l: Location) => l.parent_location_id

const q = encodeURIComponent

export const locationApi = {
  list: (t: string, siteId: string, signal?: AbortSignal) =>
    call<{ items: Location[] }>(t, 'GET', `/api/v1/locations?site_id=${q(siteId)}`, undefined, signal).then((r) => r.items),
  create: (t: string, siteId: string, input: LocationInput) =>
    call<Location>(t, 'POST', '/api/v1/locations', { ...input, site_id: siteId }),
  update: (t: string, l: Location, input: LocationInput) =>
    call<Location>(t, 'PUT', `/api/v1/locations/${q(l.id)}`, { ...input, version: l.version }),
  remove: (t: string, l: Location) => call<void>(t, 'DELETE', `/api/v1/locations/${q(l.id)}`),
}
