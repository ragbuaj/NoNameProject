import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'
import { PermContext, type PermState } from '@/shell/permState'
import { RouterProvider } from '@/shell/router'

import type { CountItem, StocktakeDetail } from './api'
import { clearQueue } from './offlineQueue'
import { StocktakeScanPage } from './StocktakeScanPage'
import { StocktakesPage } from './StocktakesPage'

function mockMatchMedia(matches: boolean) {
  vi.stubGlobal(
    'matchMedia',
    vi.fn((query: string) => ({
      matches,
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  )
}

const draftSession: StocktakeDetail = {
  id: 'st-1',
  session_no: 'SO-2026-001',
  title: 'Opname Semester I — Kantor Pusat',
  company_id: 'comp-1',
  site_id: 'site-1',
  site_code: 'HQ',
  site_name: 'Kantor Pusat',
  location_id: null,
  location_name: '',
  category_id: null,
  category_name: '',
  status: 'DRAFT',
  period_start: '2026-06-01',
  period_end: '2026-06-10',
  notes: 'Prioritaskan ruang server',
  expected_count: 10,
  counted_count: 0,
  registered_count: 0,
  unregistered_count: 0,
  assignee_count: 1,
  current_approval_request_id: null,
  created_by: 'u-1',
  created_by_name: 'Agus Salim',
  started_at: null,
  reconciliation_started_at: null,
  completed_at: null,
  version: 1,
  created_at: '2026-06-01T08:00:00Z',
  updated_at: '2026-06-01T08:00:00Z',
  assignees: [
    {
      id: 'asg-1',
      user_id: 'u-2',
      display_name: 'Budi Petugas',
      email: 'budi@example.test',
      created_at: '2026-06-01T08:00:00Z',
    },
  ],
}

const runningSession: StocktakeDetail = {
  ...draftSession,
  id: 'st-2',
  session_no: 'SO-2026-002',
  title: 'Opname Gudang Utama',
  status: 'BERJALAN',
  expected_count: 5,
  counted_count: 2,
  registered_count: 1,
  unregistered_count: 1,
  started_at: '2026-06-02T09:00:00Z',
  version: 2,
}

const sampleCounts: CountItem[] = [
  {
    id: 'cnt-1',
    stocktake_id: 'st-2',
    idempotency_key: 'idem-1',
    scanned_code: 'AST-0001',
    asset_id: 'ast-1',
    asset_code: 'AST-0001',
    asset_name: 'Pompa Utama',
    asset_status: 'AKTIF',
    asset_site_id: 'site-1',
    asset_location_id: 'loc-1',
    asset_location_name: 'Gudang 1',
    observed_location_id: 'loc-1',
    observed_location_name: 'Gudang 1',
    observed_condition_id: 'cond-1',
    observed_condition_code: 'BAIK',
    observed_condition_name: 'Baik',
    scan_method: 'QR',
    scanned_at: '2026-06-02T10:00:00Z',
    synced_at: '2026-06-02T10:00:02Z',
    counted_by: 'u-2',
    counted_by_name: 'Budi Petugas',
    notes: '',
  },
]

interface RecordedCall {
  method: string
  url: string
  body: unknown
}

let calls: RecordedCall[]
let store: Map<string, StocktakeDetail>

function renderStocktakesPage(permList?: string[]) {
  const perms: PermState = {
    status: 'ready',
    held: new Set(permList ?? ['stocktake.manage', 'stocktake.count', 'org.read']),
  }
  return render(
    <RouterProvider>
      <PermContext.Provider value={perms}>
        <ToastProvider>
          <StocktakesPage token="tok-st-test" />
        </ToastProvider>
      </PermContext.Provider>
    </RouterProvider>,
  )
}

function renderScanPage() {
  const perms: PermState = {
    status: 'ready',
    held: new Set(['stocktake.count', 'asset.read']),
  }
  return render(
    <RouterProvider>
      <PermContext.Provider value={perms}>
        <ToastProvider>
          <StocktakeScanPage token="tok-st-test" />
        </ToastProvider>
      </PermContext.Provider>
    </RouterProvider>,
  )
}

beforeEach(async () => {
  await clearQueue()
  mockMatchMedia(false)
  window.localStorage.clear()
  window.history.replaceState({}, '', '/opname')
  calls = []
  store = new Map<string, StocktakeDetail>([
    [draftSession.id, structuredClone(draftSession)],
    [runningSession.id, structuredClone(runningSession)],
  ])

  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString()
      const method = (init?.method ?? 'GET').toUpperCase()
      const parsedBody =
        typeof init?.body === 'string' && init.body ? JSON.parse(init.body) : undefined
      calls.push({ method, url, body: parsedBody })

      const parsedUrl = new URL(url, 'http://localhost')
      const path = parsedUrl.pathname

      if (method === 'GET' && path === '/api/v1/stocktakes') {
        const statusParam = parsedUrl.searchParams.get('status')
        const allItems = Array.from(store.values())
        const items = statusParam ? allItems.filter((s) => s.status === statusParam) : allItems
        return new Response(
          JSON.stringify({
            items,
            total: items.length,
            summary: {
              total_draft: allItems.filter((i) => i.status === 'DRAFT').length,
              total_running: allItems.filter((i) => i.status === 'BERJALAN').length,
              total_reconciling: allItems.filter((i) => i.status === 'REKONSILIASI').length,
              total_completed: allItems.filter((i) => i.status === 'SELESAI').length,
            },
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }

      if (method === 'POST' && path === '/api/v1/stocktakes') {
        const body = parsedBody as {
          title: string
          site_id: string
          period_start: string
          period_end: string
          notes?: string
        }
        const created: StocktakeDetail = {
          ...structuredClone(draftSession),
          id: 'st-new',
          session_no: 'SO-2026-099',
          title: body.title,
          site_id: body.site_id,
          period_start: body.period_start,
          period_end: body.period_end,
          notes: body.notes ?? '',
          status: 'DRAFT',
          version: 1,
        }
        store.set(created.id, created)
        return new Response(JSON.stringify(created), {
          status: 201,
          headers: { 'Content-Type': 'application/json' },
        })
      }

      const detailMatch = /^\/api\/v1\/stocktakes\/([^/]+)$/.exec(path)
      if (method === 'GET' && detailMatch) {
        const found = store.get(detailMatch[1])
        if (!found) return new Response(JSON.stringify({ error: 'not_found' }), { status: 404 })
        return new Response(JSON.stringify(found), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }

      const startMatch = /^\/api\/v1\/stocktakes\/([^/]+)\/start$/.exec(path)
      if (method === 'POST' && startMatch) {
        const current = store.get(startMatch[1])
        if (!current) return new Response(JSON.stringify({ error: 'not_found' }), { status: 404 })
        const updated = structuredClone(current)
        updated.status = 'BERJALAN'
        updated.version += 1
        updated.started_at = '2026-06-03T08:00:00Z'
        store.set(updated.id, updated)
        return new Response(JSON.stringify(updated), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }

      const countsMatch = /^\/api\/v1\/stocktakes\/([^/]+)\/counts$/.exec(path)
      if (method === 'GET' && countsMatch) {
        return new Response(
          JSON.stringify({ items: sampleCounts, total: sampleCounts.length }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }

      const batchMatch = /^\/api\/v1\/stocktakes\/([^/]+)\/counts\/batch$/.exec(path)
      if (method === 'POST' && batchMatch) {
        const body = parsedBody as {
          items: Array<{ idempotency_key: string; scanned_code: string }>
        }
        return new Response(
          JSON.stringify({
            items: body.items.map((item, idx) => ({
              idempotency_key: item.idempotency_key,
              count_id: `cnt-sync-${idx}`,
              outcome: 'ACCEPTED',
              asset_id: item.scanned_code === 'AST-0001' ? 'ast-1' : null,
              asset_code: item.scanned_code,
              asset_name: item.scanned_code === 'AST-0001' ? 'Pompa Utama' : '',
              registered: item.scanned_code === 'AST-0001',
            })),
            accepted_count: body.items.length,
            duplicate_count: 0,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }

      if (method === 'GET' && path === '/api/v1/companies') {
        return new Response(
          JSON.stringify({
            items: [{ id: 'comp-1', code: 'PT-A', name: 'PT A', is_active: true, version: 1 }],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }

      if (method === 'GET' && path === '/api/v1/sites') {
        return new Response(
          JSON.stringify({
            items: [
              {
                id: 'site-1',
                company_id: 'comp-1',
                parent_site_id: null,
                code: 'HQ',
                name: 'Kantor Pusat',
                is_active: true,
                version: 1,
              },
            ],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }

      return new Response(JSON.stringify({ items: [], total: 0 }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    }),
  )
})

afterEach(async () => {
  await clearQueue()
  vi.unstubAllGlobals()
})

describe('StocktakesPage & StocktakeScanPage', () => {
  it('renders KPI cards, session list, and starts a DRAFT session from detail modal', async () => {
    const user = userEvent.setup()
    renderStocktakesPage()

    expect(await screen.findByText('SO-2026-001')).toBeInTheDocument()
    expect(screen.getByText('SO-2026-002')).toBeInTheDocument()
    expect(screen.getByTestId('kpi-draft')).toHaveTextContent('1')
    expect(screen.getByTestId('kpi-running')).toHaveTextContent('1')
    expect(screen.getByTestId('kpi-reconciling')).toHaveTextContent('0')
    expect(screen.getByTestId('kpi-completed')).toHaveTextContent('0')

    // Open detail modal for DRAFT session and start it
    await user.click(screen.getByRole('button', { name: 'Detail SO-2026-001' }))
    const dialog = await screen.findByRole('dialog')
    expect(await within(dialog).findByTestId('stocktake-stepper')).toBeInTheDocument()

    await user.click(within(dialog).getByRole('button', { name: /Mulai Sesi/i }))

    await waitFor(() => {
      const startCall = calls.find(
        (c) => c.method === 'POST' && c.url === '/api/v1/stocktakes/st-1/start',
      )
      expect(startCall).toBeDefined()
      expect(startCall?.body).toMatchObject({ version: 1 })
    })
    expect(await screen.findByText(/Sesi SO-2026-001 kini berjalan/i)).toBeInTheDocument()
  })

  it('validates and creates a new DRAFT session via StocktakeFormModal', async () => {
    const user = userEvent.setup()
    renderStocktakesPage()

    await screen.findByText('SO-2026-001')
    await user.click(screen.getByRole('button', { name: /Buat Sesi Opname/i }))

    const dialog = await screen.findByRole('dialog', { name: /Buat Sesi Stock Opname/i })
    await user.type(within(dialog).getByLabelText(/Judul Sesi/i), 'Opname Tahunan 2026')

    await user.click(within(dialog).getByLabelText(/^Site/i))
    await user.click(await screen.findByRole('option', { name: /HQ · Kantor Pusat/i }))

    // Pick start date = today, end date = today via DatePicker "Hari ini" button
    await user.click(within(dialog).getByLabelText(/Tanggal Mulai/i))
    await user.click(await screen.findByRole('button', { name: 'Hari ini' }))

    await user.click(within(dialog).getByLabelText(/Tanggal Selesai/i))
    await user.click(await screen.findByRole('button', { name: 'Hari ini' }))

    await user.click(within(dialog).getByRole('button', { name: /Simpan Draf Sesi/i }))

    await waitFor(() => {
      const postCall = calls.find((c) => c.method === 'POST' && c.url === '/api/v1/stocktakes')
      expect(postCall).toBeDefined()
      expect(postCall?.body).toMatchObject({
        title: 'Opname Tahunan 2026',
        site_id: 'site-1',
      })
    })
    expect(await screen.findByText(/Draf sesi SO-2026-099 berhasil disimpan/i)).toBeInTheDocument()
  })

  it('queues scans offline in StocktakeScanPage and auto-syncs on reconnect', async () => {
    const user = userEvent.setup()
    window.history.replaceState({}, '', '/scan')

    let onlineState = true
    vi.spyOn(window.navigator, 'onLine', 'get').mockImplementation(() => onlineState)

    renderScanPage()

    // Wait for running session to auto-select
    await waitFor(() => {
      expect(calls.some((c) => c.url.includes('/api/v1/stocktakes?status=BERJALAN'))).toBe(true)
    })

    // Go offline
    onlineState = false
    fireEvent(window, new Event('offline'))
    expect(await screen.findByTestId('scan-connectivity-pill')).toHaveTextContent(/Offline/i)

    // Submit a scan while offline
    await user.type(screen.getByLabelText(/Kode Aset \/ URL QR/i), 'AST-0001')
    await user.click(screen.getByRole('button', { name: /Catat Scan/i }))

    expect(await screen.findByText(/Tersimpan di antrean offline/i)).toBeInTheDocument()
    expect(screen.getByTestId('scan-queue-badge')).toHaveTextContent('1 antrean')
    expect(screen.getByTestId('scan-queue-list')).toHaveTextContent('AST-0001')

    // Reconnect -> auto-sync triggers POST /counts/batch
    onlineState = true
    fireEvent(window, new Event('online'))

    await waitFor(() => {
      expect(
        calls.some(
          (c) => c.method === 'POST' && c.url === '/api/v1/stocktakes/st-2/counts/batch',
        ),
      ).toBe(true)
    })

    await waitFor(() => {
      expect(screen.getByTestId('scan-queue-badge')).toHaveTextContent('0 antrean')
    })
    expect(screen.getByTestId('scan-recent-list')).toHaveTextContent('Pompa Utama')
  })
})
