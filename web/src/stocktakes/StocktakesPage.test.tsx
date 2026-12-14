import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'
import { PermContext, type PermState } from '@/shell/permState'
import { RouterProvider } from '@/shell/router'

import type {
  CountItem,
  FindingType,
  ProposedAction,
  ReconciliationItem,
  ReconciliationSummary,
  StocktakeDetail,
} from './api'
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

const sampleReconciliations: ReconciliationItem[] = [
  {
    id: 'rec-matched',
    stocktake_id: 'st-2',
    asset_id: 'ast-1',
    asset_code: 'AST-0001',
    asset_name: 'Pompa Utama',
    asset_status: 'AKTIF',
    count_id: 'cnt-1',
    scanned_code: 'AST-0001',
    finding_type: 'SESUAI',
    expected_location_id: 'loc-1',
    expected_location_name: 'Gudang 1',
    observed_location_id: 'loc-1',
    observed_location_name: 'Gudang 1',
    expected_condition_id: 'cond-1',
    expected_condition_code: 'BAIK',
    expected_condition_name: 'Baik',
    observed_condition_id: 'cond-1',
    observed_condition_code: 'BAIK',
    observed_condition_name: 'Baik',
    proposed_action: 'NONE',
    proposed_payload: {},
    resolution_notes: '',
    applied_at: null,
    applied_result: null,
    created_at: '2026-06-03T10:00:00Z',
    updated_at: '2026-06-03T10:00:00Z',
  },
  {
    id: 'rec-moved',
    stocktake_id: 'st-2',
    asset_id: 'ast-2',
    asset_code: 'AST-0002',
    asset_name: 'Kompresor Cadangan',
    asset_status: 'AKTIF',
    count_id: 'cnt-2',
    scanned_code: 'AST-0002',
    finding_type: 'PINDAH_LOKASI',
    expected_location_id: 'loc-1',
    expected_location_name: 'Gudang 1',
    observed_location_id: 'loc-2',
    observed_location_name: 'Gudang 2',
    expected_condition_id: null,
    expected_condition_code: '',
    expected_condition_name: '',
    observed_condition_id: null,
    observed_condition_code: '',
    observed_condition_name: '',
    proposed_action: 'MOVE_LOCATION',
    proposed_payload: {},
    resolution_notes: '',
    applied_at: null,
    applied_result: null,
    created_at: '2026-06-03T10:00:00Z',
    updated_at: '2026-06-03T10:00:00Z',
  },
  {
    id: 'rec-missing',
    stocktake_id: 'st-2',
    asset_id: 'ast-3',
    asset_code: 'AST-0003',
    asset_name: 'Bor Listrik',
    asset_status: 'AKTIF',
    count_id: null,
    scanned_code: '',
    finding_type: 'TIDAK_DITEMUKAN',
    expected_location_id: 'loc-1',
    expected_location_name: 'Gudang 1',
    observed_location_id: null,
    observed_location_name: '',
    expected_condition_id: null,
    expected_condition_code: '',
    expected_condition_name: '',
    observed_condition_id: null,
    observed_condition_code: '',
    observed_condition_name: '',
    proposed_action: 'MARK_LOST',
    proposed_payload: {},
    resolution_notes: '',
    applied_at: null,
    applied_result: null,
    created_at: '2026-06-03T10:00:00Z',
    updated_at: '2026-06-03T10:00:00Z',
  },
  {
    id: 'rec-unreg',
    stocktake_id: 'st-2',
    asset_id: null,
    asset_code: '',
    asset_name: '',
    asset_status: '',
    count_id: 'cnt-3',
    scanned_code: 'UNREG-99',
    finding_type: 'TIDAK_TERDAFTAR',
    expected_location_id: null,
    expected_location_name: '',
    observed_location_id: 'loc-1',
    observed_location_name: 'Gudang 1',
    expected_condition_id: null,
    expected_condition_code: '',
    expected_condition_name: '',
    observed_condition_id: null,
    observed_condition_code: '',
    observed_condition_name: '',
    proposed_action: 'IGNORE',
    proposed_payload: {},
    resolution_notes: '',
    applied_at: null,
    applied_result: null,
    created_at: '2026-06-03T10:00:00Z',
    updated_at: '2026-06-03T10:00:00Z',
  },
  {
    id: 'rec-cond',
    stocktake_id: 'st-2',
    asset_id: 'ast-4',
    asset_code: 'AST-0004',
    asset_name: 'Panel Kontrol',
    asset_status: 'AKTIF',
    count_id: 'cnt-4',
    scanned_code: 'AST-0004',
    finding_type: 'KONDISI_BERBEDA',
    expected_location_id: 'loc-1',
    expected_location_name: 'Gudang 1',
    observed_location_id: 'loc-1',
    observed_location_name: 'Gudang 1',
    expected_condition_id: 'cond-1',
    expected_condition_code: 'BAIK',
    expected_condition_name: 'Baik',
    observed_condition_id: 'cond-2',
    observed_condition_code: 'RUSAK_RINGAN',
    observed_condition_name: 'Rusak Ringan',
    proposed_action: 'UPDATE_CONDITION',
    proposed_payload: {},
    resolution_notes: '',
    applied_at: null,
    applied_result: null,
    created_at: '2026-06-03T10:00:00Z',
    updated_at: '2026-06-03T10:00:00Z',
  },
]

function computeSummary(items: ReconciliationItem[]): ReconciliationSummary {
  const count = (ft: FindingType) => items.filter((i) => i.finding_type === ft).length
  return {
    total_matched: count('SESUAI'),
    total_moved: count('PINDAH_LOKASI'),
    total_missing: count('TIDAK_DITEMUKAN'),
    total_unregistered: count('TIDAK_TERDAFTAR'),
    total_condition_diff: count('KONDISI_BERBEDA'),
    total_actionable: items.filter((i) => i.proposed_action !== 'NONE' && i.proposed_action !== 'IGNORE')
      .length,
  }
}

interface RecordedCall {
  method: string
  url: string
  body: unknown
}

let calls: RecordedCall[]
let store: Map<string, StocktakeDetail>
let reconciliations: ReconciliationItem[]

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
  reconciliations = structuredClone(sampleReconciliations)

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

      const reconcileMatch = /^\/api\/v1\/stocktakes\/([^/]+)\/reconcile$/.exec(path)
      if (method === 'POST' && reconcileMatch) {
        const current = store.get(reconcileMatch[1])
        if (!current) return new Response(JSON.stringify({ error: 'not_found' }), { status: 404 })
        const updated = structuredClone(current)
        updated.status = 'REKONSILIASI'
        updated.version += 1
        updated.reconciliation_started_at = '2026-06-03T10:00:00Z'
        store.set(updated.id, updated)
        return new Response(JSON.stringify(updated), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }

      const listRecMatch = /^\/api\/v1\/stocktakes\/([^/]+)\/reconciliations$/.exec(path)
      if (method === 'GET' && listRecMatch) {
        const ftParam = parsedUrl.searchParams.get('finding_type')
        const filtered = ftParam
          ? reconciliations.filter((r) => r.finding_type === ftParam)
          : reconciliations
        return new Response(
          JSON.stringify({
            items: filtered,
            total: filtered.length,
            summary: computeSummary(reconciliations),
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }

      const patchRecMatch = /^\/api\/v1\/stocktakes\/([^/]+)\/reconciliations\/([^/]+)$/.exec(path)
      if (method === 'PATCH' && patchRecMatch) {
        const recId = patchRecMatch[2]
        const body = parsedBody as {
          proposed_action: ProposedAction
          resolution_notes?: string
          proposed_payload?: Record<string, unknown>
        }
        const idx = reconciliations.findIndex((r) => r.id === recId)
        if (idx === -1) return new Response(JSON.stringify({ error: 'not_found' }), { status: 404 })
        const updated: ReconciliationItem = {
          ...reconciliations[idx],
          proposed_action: body.proposed_action,
          resolution_notes: body.resolution_notes ?? '',
          proposed_payload: body.proposed_payload ?? {},
          updated_at: '2026-06-03T10:15:00Z',
        }
        reconciliations[idx] = updated
        return new Response(JSON.stringify(updated), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }

      const submitApprovalMatch = /^\/api\/v1\/stocktakes\/([^/]+)\/submit-approval$/.exec(path)
      if (method === 'POST' && submitApprovalMatch) {
        const current = store.get(submitApprovalMatch[1])
        if (!current) return new Response(JSON.stringify({ error: 'not_found' }), { status: 404 })
        const updated = structuredClone(current)
        updated.status = 'MENUNGGU_APPROVAL'
        updated.version += 1
        updated.current_approval_request_id = 'apr-1'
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

  it('reconciles a BERJALAN session, updates a proposal, and submits for approval', async () => {
    const user = userEvent.setup()
    renderStocktakesPage()

    expect(await screen.findByText('SO-2026-002')).toBeInTheDocument()

    // Open detail modal for BERJALAN session
    await user.click(screen.getByRole('button', { name: 'Detail SO-2026-002' }))
    const dialog = await screen.findByRole('dialog')
    const reconcileBtn = await within(dialog).findByRole('button', { name: /Mulai Rekonsiliasi/i })

    // 1. Start reconciliation (BERJALAN -> REKONSILIASI)
    await user.click(reconcileBtn)

    await waitFor(() => {
      const recCall = calls.find(
        (c) => c.method === 'POST' && c.url === '/api/v1/stocktakes/st-2/reconcile',
      )
      expect(recCall).toBeDefined()
      expect(recCall?.body).toMatchObject({ version: 2 })
    })

    // ADR-0012 banner and all 5 finding summary pills appear
    expect(await within(dialog).findByTestId('reconciliation-adr-notice')).toHaveTextContent(
      /setelah approval disetujui/i,
    )
    expect(within(dialog).getByTestId('finding-filter-SESUAI')).toHaveTextContent('Sesuai')
    expect(within(dialog).getByTestId('finding-filter-PINDAH_LOKASI')).toHaveTextContent(
      'Pindah Lokasi',
    )
    expect(within(dialog).getByTestId('finding-filter-TIDAK_DITEMUKAN')).toHaveTextContent(
      'Tidak Ditemukan',
    )
    expect(within(dialog).getByTestId('finding-filter-TIDAK_TERDAFTAR')).toHaveTextContent(
      'Tidak Terdaftar',
    )
    expect(within(dialog).getByTestId('finding-filter-KONDISI_BERBEDA')).toHaveTextContent(
      'Kondisi Berbeda',
    )

    // 2. Edit proposal on KONDISI_BERBEDA -> CREATE_DAMAGE_REPORT
    const condRow = await within(dialog).findByTestId('reconciliation-item-rec-cond')
    await user.click(within(condRow).getByRole('button', { name: /Ubah Usulan/i }))

    const editor = await within(condRow).findByTestId('reconciliation-editor-rec-cond')
    await user.click(within(editor).getByLabelText(/Usulan tindakan/i))
    await user.click(await screen.findByRole('option', { name: 'Buat laporan kerusakan' }))

    await user.type(
      within(editor).getByLabelText(/Catatan Penyelesaian/i),
      'Perlu perbaikan teknisi',
    )
    await user.click(within(editor).getByRole('button', { name: /Simpan Usulan/i }))

    await waitFor(() => {
      const patchCall = calls.find(
        (c) => c.method === 'PATCH' && c.url === '/api/v1/stocktakes/st-2/reconciliations/rec-cond',
      )
      expect(patchCall).toBeDefined()
      expect(patchCall?.body).toMatchObject({
        proposed_action: 'CREATE_DAMAGE_REPORT',
        resolution_notes: 'Perlu perbaikan teknisi',
        proposed_payload: { urgency: 'MEDIUM' },
      })
    })
    expect(await screen.findByText(/Usulan rekonsiliasi disimpan/i)).toBeInTheDocument()

    // 3. Submit for approval (REKONSILIASI -> MENUNGGU_APPROVAL)
    await user.click(within(dialog).getByRole('button', { name: /Ajukan Approval/i }))

    await waitFor(() => {
      const submitCall = calls.find(
        (c) => c.method === 'POST' && c.url === '/api/v1/stocktakes/st-2/submit-approval',
      )
      expect(submitCall).toBeDefined()
      expect(submitCall?.body).toMatchObject({ version: 3 })
    })

    expect(
      await within(dialog).findByRole('link', { name: /Lihat di Kotak Approval/i }),
    ).toHaveAttribute('href', '/approval')
  })
})
