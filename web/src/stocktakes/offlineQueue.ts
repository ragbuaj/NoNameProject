// Offline IndexedDB queue & localStorage session cache for mobile stock opname scanning (issue #31).

import { ApiError } from '@/org/api'

import {
  stocktakeApi,
  type BatchCountInputItem,
  type BatchCountResultItem,
  type ScanMethod,
  type Stocktake,
} from './api'

export const STOCKTAKE_QUEUE_DB = 'nonameproject-stocktake-queue'
export const STOCKTAKE_QUEUE_STORE = 'pending_counts'
export const STOCKTAKE_QUEUE_INDEX = 'by_stocktake'
export const CACHED_SESSIONS_KEY = 'stocktake_cached_sessions_v1'
export const CACHED_SITE_REFS_KEY = 'stocktake_cached_site_refs_v1'

export interface QueuedCount {
  idempotency_key: string
  stocktake_id: string
  scanned_code: string
  observed_location_id: string | null
  observed_condition_id: string | null
  scan_method: ScanMethod
  scanned_at: string
  notes: string
  sync_status: 'PENDING' | 'FAILED'
  last_error?: string
  attempts: number
}

export interface EnqueueCountInput {
  stocktake_id: string
  scanned_code: string
  observed_location_id?: string | null
  observed_condition_id?: string | null
  scan_method: ScanMethod
  scanned_at?: string
  notes?: string
  idempotency_key?: string
}

export interface SyncQueueResult {
  synced: BatchCountResultItem[]
  accepted_count: number
  duplicate_count: number
  failed_count: number
  remaining_count: number
  network_error: boolean
}

export interface CachedSiteRefData {
  locations: Array<{ id: string; code: string; name: string }>
  conditions: Array<{ id: string; code: string; name: string }>
  updated_at: string
}

// Graceful in-memory fallback when IndexedDB is unavailable (e.g. restricted environments / jsdom).
const memoryStore = new Map<string, QueuedCount>()

function hasIndexedDB(): boolean {
  return typeof indexedDB !== 'undefined' && indexedDB !== null
}

function generateIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  const bytes = new Uint8Array(16)
  if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
    crypto.getRandomValues(bytes)
  } else {
    for (let i = 0; i < bytes.length; i++) {
      bytes[i] = Math.floor(Math.random() * 256)
    }
  }
  bytes[6] = (bytes[6] & 0x0f) | 0x40
  bytes[8] = (bytes[8] & 0x3f) | 0x80
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}

function openQueueDb(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(STOCKTAKE_QUEUE_DB, 1)
    req.onupgradeneeded = () => {
      const db = req.result
      if (!db.objectStoreNames.contains(STOCKTAKE_QUEUE_STORE)) {
        const store = db.createObjectStore(STOCKTAKE_QUEUE_STORE, { keyPath: 'idempotency_key' })
        store.createIndex(STOCKTAKE_QUEUE_INDEX, 'stocktake_id', { unique: false })
      }
    }
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error ?? new Error('Failed to open stocktake queue DB'))
  })
}

async function withStore<T>(
  mode: IDBTransactionMode,
  fn: (store: IDBObjectStore) => Promise<T>,
): Promise<T> {
  const db = await openQueueDb()
  try {
    const tx = db.transaction(STOCKTAKE_QUEUE_STORE, mode)
    const store = tx.objectStore(STOCKTAKE_QUEUE_STORE)
    const result = await fn(store)
    await new Promise<void>((resolve, reject) => {
      tx.oncomplete = () => resolve()
      tx.onerror = () => reject(tx.error ?? new Error('IndexedDB transaction failed'))
      tx.onabort = () => reject(tx.error ?? new Error('IndexedDB transaction aborted'))
    })
    return result
  } finally {
    db.close()
  }
}

function idbRequest<T>(req: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error ?? new Error('IndexedDB request failed'))
  })
}

export async function enqueueCount(input: EnqueueCountInput): Promise<QueuedCount> {
  const item: QueuedCount = {
    idempotency_key: input.idempotency_key ?? generateIdempotencyKey(),
    stocktake_id: input.stocktake_id,
    scanned_code: input.scanned_code.trim(),
    observed_location_id: input.observed_location_id ?? null,
    observed_condition_id: input.observed_condition_id ?? null,
    scan_method: input.scan_method,
    scanned_at: input.scanned_at ?? new Date().toISOString(),
    notes: input.notes?.trim() ?? '',
    sync_status: 'PENDING',
    attempts: 0,
  }

  if (!hasIndexedDB()) {
    memoryStore.set(item.idempotency_key, item)
    return item
  }

  try {
    await withStore('readwrite', async (store) => {
      await idbRequest(store.put(item))
    })
  } catch {
    memoryStore.set(item.idempotency_key, item)
  }
  return item
}

export async function listQueuedCounts(stocktakeId?: string): Promise<QueuedCount[]> {
  if (!hasIndexedDB()) {
    const list = Array.from(memoryStore.values())
    const filtered = stocktakeId ? list.filter((i) => i.stocktake_id === stocktakeId) : list
    return filtered.sort((a, b) => a.scanned_at.localeCompare(b.scanned_at))
  }

  try {
    const items = await withStore('readonly', async (store) => {
      if (stocktakeId) {
        const idx = store.index(STOCKTAKE_QUEUE_INDEX)
        return idbRequest(idx.getAll(IDBKeyRange.only(stocktakeId)))
      }
      return idbRequest(store.getAll())
    })
    return (items as QueuedCount[]).sort((a, b) => a.scanned_at.localeCompare(b.scanned_at))
  } catch {
    const list = Array.from(memoryStore.values())
    const filtered = stocktakeId ? list.filter((i) => i.stocktake_id === stocktakeId) : list
    return filtered.sort((a, b) => a.scanned_at.localeCompare(b.scanned_at))
  }
}

export async function countQueuedCounts(stocktakeId?: string): Promise<number> {
  if (!hasIndexedDB()) {
    if (!stocktakeId) return memoryStore.size
    let count = 0
    for (const item of memoryStore.values()) {
      if (item.stocktake_id === stocktakeId) count += 1
    }
    return count
  }

  try {
    return await withStore('readonly', async (store) => {
      if (stocktakeId) {
        const idx = store.index(STOCKTAKE_QUEUE_INDEX)
        return idbRequest(idx.count(IDBKeyRange.only(stocktakeId)))
      }
      return idbRequest(store.count())
    })
  } catch {
    if (!stocktakeId) return memoryStore.size
    let count = 0
    for (const item of memoryStore.values()) {
      if (item.stocktake_id === stocktakeId) count += 1
    }
    return count
  }
}

export async function removeQueuedCounts(keys: string[]): Promise<void> {
  if (keys.length === 0) return

  for (const key of keys) {
    memoryStore.delete(key)
  }

  if (!hasIndexedDB()) return

  try {
    await withStore('readwrite', async (store) => {
      await Promise.all(keys.map((key) => idbRequest(store.delete(key))))
    })
  } catch {
    // Already removed from memory fallback above.
  }
}

export async function markQueuedCountsFailed(keys: string[], errorMsg: string): Promise<void> {
  if (keys.length === 0) return

  if (!hasIndexedDB()) {
    for (const key of keys) {
      const existing = memoryStore.get(key)
      if (existing) {
        memoryStore.set(key, {
          ...existing,
          sync_status: 'FAILED',
          last_error: errorMsg,
          attempts: existing.attempts + 1,
        })
      }
    }
    return
  }

  try {
    await withStore('readwrite', async (store) => {
      for (const key of keys) {
        const existing = (await idbRequest(store.get(key))) as QueuedCount | undefined
        if (existing) {
          await idbRequest(
            store.put({
              ...existing,
              sync_status: 'FAILED',
              last_error: errorMsg,
              attempts: existing.attempts + 1,
            }),
          )
        }
      }
    })
  } catch {
    for (const key of keys) {
      const existing = memoryStore.get(key)
      if (existing) {
        memoryStore.set(key, {
          ...existing,
          sync_status: 'FAILED',
          last_error: errorMsg,
          attempts: existing.attempts + 1,
        })
      }
    }
  }
}

async function incrementPendingAttempts(keys: string[], errorMsg: string): Promise<void> {
  if (keys.length === 0) return
  if (!hasIndexedDB()) {
    for (const key of keys) {
      const existing = memoryStore.get(key)
      if (existing) {
        memoryStore.set(key, {
          ...existing,
          sync_status: 'PENDING',
          last_error: errorMsg,
          attempts: existing.attempts + 1,
        })
      }
    }
    return
  }

  try {
    await withStore('readwrite', async (store) => {
      for (const key of keys) {
        const existing = (await idbRequest(store.get(key))) as QueuedCount | undefined
        if (existing) {
          await idbRequest(
            store.put({
              ...existing,
              sync_status: 'PENDING',
              last_error: errorMsg,
              attempts: existing.attempts + 1,
            }),
          )
        }
      }
    })
  } catch {
    // Ignore fallback errors.
  }
}

export async function clearQueue(stocktakeId?: string): Promise<void> {
  if (!stocktakeId) {
    memoryStore.clear()
    if (!hasIndexedDB()) return
    try {
      await withStore('readwrite', async (store) => {
        await idbRequest(store.clear())
      })
    } catch {
      // Ignore fallback errors.
    }
    return
  }

  const items = await listQueuedCounts(stocktakeId)
  await removeQueuedCounts(items.map((i) => i.idempotency_key))
}

export async function syncStocktakeQueue(
  token: string,
  stocktakeId: string,
  batchSize = 50,
  options?: { includeFailed?: boolean },
): Promise<SyncQueueResult> {
  const allQueued = await listQueuedCounts(stocktakeId)
  const candidates = options?.includeFailed
    ? allQueued
    : allQueued.filter((item) => item.sync_status === 'PENDING')

  const synced: BatchCountResultItem[] = []
  let acceptedCount = 0
  let duplicateCount = 0
  let failedCount = 0
  let networkError = false

  const safeBatchSize = Math.max(1, Math.min(50, batchSize))

  for (let i = 0; i < candidates.length; i += safeBatchSize) {
    const chunk = candidates.slice(i, i + safeBatchSize)
    const payload: BatchCountInputItem[] = chunk.map((item) => ({
      idempotency_key: item.idempotency_key,
      scanned_code: item.scanned_code,
      observed_location_id: item.observed_location_id,
      observed_condition_id: item.observed_condition_id,
      scan_method: item.scan_method,
      scanned_at: item.scanned_at,
      notes: item.notes || undefined,
    }))

    try {
      const res = await stocktakeApi.recordCountsBatch(token, stocktakeId, payload)
      const processedKeys = res.items
        .filter((r) => r.outcome === 'ACCEPTED' || r.outcome === 'DUPLICATE')
        .map((r) => r.idempotency_key)
      await removeQueuedCounts(processedKeys)
      synced.push(...res.items)
      acceptedCount += res.accepted_count
      duplicateCount += res.duplicate_count
    } catch (err) {
      const keys = chunk.map((item) => item.idempotency_key)
      if (err instanceof ApiError && err.status >= 400 && err.status < 500) {
        await markQueuedCountsFailed(keys, err.code || `HTTP ${err.status}`)
        failedCount += keys.length
      } else {
        networkError = true
        await incrementPendingAttempts(
          keys,
          err instanceof Error ? err.message : 'Network error',
        )
        break
      }
    }
  }

  const remainingCount = await countQueuedCounts(stocktakeId)
  return {
    synced,
    accepted_count: acceptedCount,
    duplicate_count: duplicateCount,
    failed_count: failedCount,
    remaining_count: remainingCount,
    network_error: networkError,
  }
}

export function cacheRunningSessions(sessions: Stocktake[]): void {
  try {
    window.localStorage.setItem(CACHED_SESSIONS_KEY, JSON.stringify(sessions))
  } catch {
    // Ignore storage quota or restricted-mode errors.
  }
}

export function loadCachedRunningSessions(): Stocktake[] {
  try {
    const raw = window.localStorage.getItem(CACHED_SESSIONS_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    return Array.isArray(parsed) ? (parsed as Stocktake[]) : []
  } catch {
    return []
  }
}

export function cacheSiteReferenceData(siteId: string, data: CachedSiteRefData): void {
  try {
    const raw = window.localStorage.getItem(CACHED_SITE_REFS_KEY)
    const map: Record<string, CachedSiteRefData> = raw ? (JSON.parse(raw) as Record<string, CachedSiteRefData>) : {}
    map[siteId] = data
    window.localStorage.setItem(CACHED_SITE_REFS_KEY, JSON.stringify(map))
  } catch {
    // Ignore storage errors.
  }
}

export function loadCachedSiteReferenceData(siteId: string): CachedSiteRefData | null {
  try {
    const raw = window.localStorage.getItem(CACHED_SITE_REFS_KEY)
    if (!raw) return null
    const map = JSON.parse(raw) as Record<string, CachedSiteRefData>
    return map[siteId] ?? null
  } catch {
    return null
  }
}
