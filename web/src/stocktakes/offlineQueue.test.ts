import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import {
  clearQueue,
  countQueuedCounts,
  enqueueCount,
  listQueuedCounts,
  syncStocktakeQueue,
} from './offlineQueue'

beforeEach(async () => {
  await clearQueue()
})

afterEach(async () => {
  await clearQueue()
  vi.unstubAllGlobals()
})

describe('stocktake offlineQueue', () => {
  it('enqueues counts with unique idempotency keys and filters by stocktake_id', async () => {
    const first = await enqueueCount({
      stocktake_id: 'st-1',
      scanned_code: 'AST-0001',
      scan_method: 'QR',
    })
    const second = await enqueueCount({
      stocktake_id: 'st-1',
      scanned_code: 'AST-0002',
      scan_method: 'MANUAL',
      notes: 'Stiker pudar',
    })
    await enqueueCount({
      stocktake_id: 'st-2',
      scanned_code: 'AST-9999',
      scan_method: 'MANUAL',
    })

    expect(first.idempotency_key).toBeTruthy()
    expect(second.idempotency_key).toBeTruthy()
    expect(first.idempotency_key).not.toBe(second.idempotency_key)
    expect(first.sync_status).toBe('PENDING')

    const st1Items = await listQueuedCounts('st-1')
    expect(st1Items).toHaveLength(2)
    expect(await countQueuedCounts('st-1')).toBe(2)
    expect(await countQueuedCounts()).toBe(3)
  })

  it('syncs in batches, removes ACCEPTED and DUPLICATE items, and leaves queue empty', async () => {
    const a = await enqueueCount({
      stocktake_id: 'st-1',
      scanned_code: 'AST-0001',
      scan_method: 'QR',
    })
    const b = await enqueueCount({
      stocktake_id: 'st-1',
      scanned_code: 'AST-0002',
      scan_method: 'MANUAL',
    })

    const sentPayloads: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
        const body = JSON.parse(String(init?.body)) as {
          items: Array<{ idempotency_key: string; scanned_code: string }>
        }
        sentPayloads.push(body)
        return new Response(
          JSON.stringify({
            items: [
              {
                idempotency_key: a.idempotency_key,
                count_id: 'cnt-1',
                outcome: 'ACCEPTED',
                asset_id: 'ast-1',
                asset_code: 'AST-0001',
                asset_name: 'Pompa Utama',
                registered: true,
              },
              {
                idempotency_key: b.idempotency_key,
                count_id: 'cnt-2',
                outcome: 'DUPLICATE',
                asset_id: 'ast-2',
                asset_code: 'AST-0002',
                asset_name: 'Genset 100 kVA',
                registered: true,
              },
            ],
            accepted_count: 1,
            duplicate_count: 1,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }),
    )

    const res = await syncStocktakeQueue('tok-1', 'st-1', 50)
    expect(sentPayloads).toHaveLength(1)
    expect(res.accepted_count).toBe(1)
    expect(res.duplicate_count).toBe(1)
    expect(res.failed_count).toBe(0)
    expect(res.network_error).toBe(false)
    expect(res.remaining_count).toBe(0)
    expect(await listQueuedCounts('st-1')).toHaveLength(0)
  })

  it('keeps items PENDING on network failure and succeeds on retry with same idempotency_key', async () => {
    const queued = await enqueueCount({
      stocktake_id: 'st-1',
      scanned_code: 'UNREG-99',
      scan_method: 'MANUAL',
    })

    let attempt = 0
    const seenKeys: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
        attempt += 1
        const body = JSON.parse(String(init?.body)) as {
          items: Array<{ idempotency_key: string }>
        }
        seenKeys.push(body.items[0].idempotency_key)
        if (attempt === 1) {
          throw new TypeError('Failed to fetch')
        }
        return new Response(
          JSON.stringify({
            items: [
              {
                idempotency_key: queued.idempotency_key,
                count_id: 'cnt-unreg',
                outcome: 'ACCEPTED',
                asset_id: null,
                asset_code: 'UNREG-99',
                asset_name: '',
                registered: false,
              },
            ],
            accepted_count: 1,
            duplicate_count: 0,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }),
    )

    const firstTry = await syncStocktakeQueue('tok-1', 'st-1')
    expect(firstTry.network_error).toBe(true)
    expect(firstTry.remaining_count).toBe(1)
    const stillQueued = await listQueuedCounts('st-1')
    expect(stillQueued).toHaveLength(1)
    expect(stillQueued[0].sync_status).toBe('PENDING')
    expect(stillQueued[0].attempts).toBe(1)

    const secondTry = await syncStocktakeQueue('tok-1', 'st-1')
    expect(secondTry.network_error).toBe(false)
    expect(secondTry.accepted_count).toBe(1)
    expect(secondTry.remaining_count).toBe(0)
    expect(seenKeys).toEqual([queued.idempotency_key, queued.idempotency_key])
  })

  it('marks items FAILED on 4xx API errors without discarding them', async () => {
    await enqueueCount({
      stocktake_id: 'st-1',
      scanned_code: 'AST-ERR',
      scan_method: 'MANUAL',
    })

    vi.stubGlobal(
      'fetch',
      vi.fn(async () => {
        return new Response(JSON.stringify({ error: 'session_not_running' }), {
          status: 409,
          headers: { 'Content-Type': 'application/json' },
        })
      }),
    )

    const res = await syncStocktakeQueue('tok-1', 'st-1')
    expect(res.network_error).toBe(false)
    expect(res.failed_count).toBe(1)
    expect(res.remaining_count).toBe(1)

    const items = await listQueuedCounts('st-1')
    expect(items[0].sync_status).toBe('FAILED')
    expect(items[0].last_error).toBe('session_not_running')
  })
})
