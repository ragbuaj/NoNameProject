import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { LocaleProvider } from '@/components/ui/language-toggle'
import { PermContext, type PermState } from '@/shell/permState'
import { RouterProvider } from '@/shell/router'

import { DashboardPage } from './DashboardPage'

let signedIn = true

vi.mock('react-oidc-context', () => ({
  useAuth: () => ({
    isLoading: false,
    isAuthenticated: signedIn,
    user: signedIn ? { access_token: 'test-token', profile: { sub: 'u1' } } : null,
  }),
}))

function renderDashboard(perms: PermState) {
  return render(
    <LocaleProvider>
      <RouterProvider>
        <PermContext.Provider value={perms}>
          <DashboardPage />
        </PermContext.Provider>
      </RouterProvider>
    </LocaleProvider>,
  )
}

function makeFullFetchMock() {
  const calls: string[] = []
  const fn = vi.fn(async (input: RequestInfo | URL) => {
    const url = typeof input === 'string' ? input : input.toString()
    calls.push(url)

    if (url === '/healthz' || url === '/readyz') {
      return new Response('{}', { status: 200 })
    }
    if (url.startsWith('/api/v1/assets')) {
      return new Response(
        JSON.stringify({
          total: 4,
          limit: 200,
          offset: 0,
          items: [
            { id: 'a1', asset_code: 'AST-1', name: 'Pompa 1', status: 'AKTIF' },
            { id: 'a2', asset_code: 'AST-2', name: 'Pompa 2', status: 'AKTIF' },
            { id: 'a3', asset_code: 'AST-3', name: 'Genset', status: 'DALAM_PERBAIKAN' },
            { id: 'a4', asset_code: 'AST-4', name: 'Kompresor', status: 'IDLE' },
          ],
        }),
        { status: 200 },
      )
    }
    if (url.startsWith('/api/v1/work-orders')) {
      return new Response(
        JSON.stringify({
          total: 5,
          items: [
            { id: 'w1', wo_no: 'WO-001', status: 'DRAFT', is_emergency: false },
            { id: 'w2', wo_no: 'WO-002', status: 'MENUNGGU_APPROVAL', is_emergency: false },
            { id: 'w3', wo_no: 'WO-003', status: 'DISETUJUI', is_emergency: false },
            { id: 'w4', wo_no: 'WO-004', status: 'DIKERJAKAN', is_emergency: true },
            { id: 'w5', wo_no: 'WO-005', status: 'SELESAI', is_emergency: false },
          ],
        }),
        { status: 200 },
      )
    }
    if (url.startsWith('/api/v1/approvals/inbox')) {
      return new Response(
        JSON.stringify({
          items: [
            {
              on_behalf_of_user_id: null,
              request: {
                id: 'apr-1',
                document_type: 'WORK_ORDER',
                document_id: 'w2',
                document_ref: 'WO-2026-0002',
                rule_name: 'Approval WO > 5 Juta',
                current_step_no: 1,
                total_steps: 2,
                status: 'PENDING',
                submitted_at: '2026-05-01T08:00:00Z',
              },
            },
            {
              on_behalf_of_user_id: null,
              request: {
                id: 'apr-2',
                document_type: 'TRANSFER',
                document_id: 'tr-1',
                document_ref: 'TRF-2026-0008',
                rule_name: 'Mutasi Antar Site',
                current_step_no: 1,
                total_steps: 1,
                status: 'PENDING',
                submitted_at: '2026-05-01T09:00:00Z',
              },
            },
          ],
        }),
        { status: 200 },
      )
    }
    if (url.startsWith('/api/v1/stock/items')) {
      return new Response(
        JSON.stringify({
          total: 2,
          summary: {
            total_items: 42,
            active_items: 40,
            low_stock_items: 3,
            warehouse_count: 2,
          },
          items: [
            {
              id: 's1',
              sku: 'BRG-6205',
              name: 'Bearing SKF 6205',
              base_uom_code: 'PCS',
              total_qty: '2.000',
              min_stock: '10.000',
              is_low_stock: true,
            },
            {
              id: 's2',
              sku: 'FLT-OLI-01',
              name: 'Filter Oli Hidrolik',
              base_uom_code: 'UNIT',
              total_qty: '1.000',
              min_stock: '5.000',
              is_low_stock: true,
            },
          ],
        }),
        { status: 200 },
      )
    }
    if (url.startsWith('/api/v1/stocktakes')) {
      return new Response(
        JSON.stringify({
          total: 2,
          summary: {
            total_draft: 0,
            total_running: 1,
            total_reconciling: 1,
            total_completed: 3,
          },
          items: [
            {
              id: 'st-1',
              session_no: 'OPN-2026-01',
              title: 'Opname Gudang Utama Q2',
              site_name: 'Pabrik Cikarang',
              status: 'BERJALAN',
              expected_count: 100,
              registered_count: 65,
            },
            {
              id: 'st-2',
              session_no: 'OPN-2026-02',
              title: 'Opname Workshop Listrik',
              site_name: 'Pabrik Surabaya',
              status: 'REKONSILIASI',
              expected_count: 40,
              registered_count: 38,
            },
          ],
        }),
        { status: 200 },
      )
    }
    if (url.startsWith('/api/v1/maintenance-schedules')) {
      return new Response(
        JSON.stringify({
          total: 6,
          summary: {
            total_active: 6,
            due_within_7_days: 2,
            overdue: 1,
            meter_based: 1,
          },
          items: [],
        }),
        { status: 200 },
      )
    }

    return new Response('{}', { status: 200 })
  })

  vi.stubGlobal('fetch', fn)
  return { fn, calls }
}

beforeEach(() => {
  signedIn = true
  window.localStorage.removeItem('nonameproject.locale')
})

afterEach(() => {
  vi.unstubAllGlobals()
  window.localStorage.removeItem('nonameproject.locale')
})

describe('DashboardPage', () => {
  it('renders KPI cards, asset status chart, WO breakdown, and action queues for authorized user', async () => {
    makeFullFetchMock()
    const perms: PermState = {
      status: 'ready',
      held: new Set([
        'asset.read',
        'wo.read',
        'stock.move',
        'stocktake.manage',
        'pm.manage',
      ]),
    }

    renderDashboard(perms)

    // KPI Cards
    const assetsKpi = screen.getByTestId('kpi-assets')
    expect(await within(assetsKpi).findByText('4')).toBeInTheDocument()
    expect(within(assetsKpi).getByText(/50% aktif/)).toBeInTheDocument()
    expect(within(assetsKpi).getByText(/1 dalam perbaikan/)).toBeInTheDocument()

    const woKpi = screen.getByTestId('kpi-wo')
    expect(within(woKpi).getByText('2')).toBeInTheDocument() // DISETUJUI + DIKERJAKAN
    expect(within(woKpi).getByText(/1 menunggu approval/)).toBeInTheDocument()
    expect(within(woKpi).getByText(/6 jadwal PM aktif/)).toBeInTheDocument()

    const approvalsKpi = screen.getByTestId('kpi-approvals')
    expect(within(approvalsKpi).getByText('2')).toBeInTheDocument()
    expect(approvalsKpi.className).toContain('--status-warning-bg')

    const stockKpi = screen.getByTestId('kpi-stock')
    expect(within(stockKpi).getByText('3')).toBeInTheDocument()
    expect(within(stockKpi).getByText(/1 sesi opname berjalan/)).toBeInTheDocument()

    // Asset Status Distribution Chart (zero raw underscores)
    const assetChart = screen.getByTestId('chart-asset-status')
    expect(within(assetChart).getByText('Aktif')).toBeInTheDocument()
    expect(within(assetChart).getByText('Dalam Perbaikan')).toBeInTheDocument()
    expect(within(assetChart).getByText('Idle')).toBeInTheDocument()
    expect(within(assetChart).queryByText('DALAM_PERBAIKAN')).not.toBeInTheDocument()

    // Work Order Breakdown Chart
    const woChart = screen.getByTestId('chart-wo-breakdown')
    expect(within(woChart).getByText('Draft')).toBeInTheDocument()
    expect(within(woChart).getByText('Menunggu approval')).toBeInTheDocument()
    expect(within(woChart).getByText('Disetujui')).toBeInTheDocument()
    expect(within(woChart).getByText('Dikerjakan')).toBeInTheDocument()
    expect(within(woChart).getByText('Selesai')).toBeInTheDocument()
    expect(within(woChart).getByText(/6 jadwal PM aktif/)).toBeInTheDocument()
    expect(within(woChart).getByText(/1 darurat/)).toBeInTheDocument()

    // Action Queue: Approvals
    const approvalsQueue = screen.getByTestId('queue-approvals')
    expect(within(approvalsQueue).getByText('WO-2026-0002')).toBeInTheDocument()
    expect(within(approvalsQueue).getByText('Work Order')).toBeInTheDocument()
    expect(within(approvalsQueue).getByText('TRF-2026-0008')).toBeInTheDocument()
    expect(within(approvalsQueue).getByText('Mutasi Aset')).toBeInTheDocument()

    // Action Queue: Low Stock
    const lowStockQueue = screen.getByTestId('queue-low-stock')
    expect(within(lowStockQueue).getByText('Bearing SKF 6205')).toBeInTheDocument()
    expect(within(lowStockQueue).getByText('BRG-6205')).toBeInTheDocument()
    expect(within(lowStockQueue).getByText('2 PCS')).toBeInTheDocument()
    expect(within(lowStockQueue).getByText('Min 10')).toBeInTheDocument()

    // Action Queue: Active Opname
    const opnameQueue = screen.getByTestId('queue-opname')
    expect(within(opnameQueue).getByText('Opname Gudang Utama Q2')).toBeInTheDocument()
    expect(within(opnameQueue).getByText('Berjalan')).toBeInTheDocument()
    expect(within(opnameQueue).getByText('65 / 100 aset (65%)')).toBeInTheDocument()
    expect(within(opnameQueue).getByRole('link', { name: /Buka scan QR/i })).toHaveAttribute(
      'href',
      '/scan',
    )

    // Service health card preserved
    expect(await within(screen.getByTestId('status-backend')).findByText('Aktif')).toBeInTheDocument()
  })

  it('strictly gates API calls by user permissions and never calls unauthorized endpoints', async () => {
    const { calls } = makeFullFetchMock()
    const perms: PermState = {
      status: 'ready',
      held: new Set(['asset.read']),
    }

    renderDashboard(perms)

    await waitFor(() => {
      expect(within(screen.getByTestId('kpi-assets')).getByText('4')).toBeInTheDocument()
    })

    // Allowed endpoints were called
    expect(calls.some((u) => u.startsWith('/api/v1/assets'))).toBe(true)
    expect(calls.some((u) => u.startsWith('/api/v1/approvals/inbox'))).toBe(true)

    // Unauthorized endpoints were NOT called
    expect(calls.some((u) => u.startsWith('/api/v1/work-orders'))).toBe(false)
    expect(calls.some((u) => u.startsWith('/api/v1/stock/items'))).toBe(false)
    expect(calls.some((u) => u.startsWith('/api/v1/stocktakes'))).toBe(false)
    expect(calls.some((u) => u.startsWith('/api/v1/maintenance-schedules'))).toBe(false)

    // Locked sections show clean fallback notice
    expect(
      within(screen.getByTestId('chart-wo-breakdown')).getByText(
        'Akses tidak tersedia untuk peran Anda.',
      ),
    ).toBeInTheDocument()
  })

  it('refreshes analytics data when clicking Segarkan', async () => {
    const { calls } = makeFullFetchMock()
    const perms: PermState = {
      status: 'ready',
      held: new Set(['asset.read']),
    }

    renderDashboard(perms)
    await waitFor(() => {
      expect(within(screen.getByTestId('kpi-assets')).getByText('4')).toBeInTheDocument()
    })

    const initialAssetCalls = calls.filter((u) => u.startsWith('/api/v1/assets')).length
    await userEvent.click(screen.getByRole('button', { name: /Segarkan/i }))

    await waitFor(() => {
      expect(calls.filter((u) => u.startsWith('/api/v1/assets')).length).toBeGreaterThan(
        initialAssetCalls,
      )
    })
  })

  it('renders clean signed-out home without calling analytics APIs', async () => {
    signedIn = false
    const { calls } = makeFullFetchMock()

    renderDashboard({ status: 'signed-out' })

    expect(screen.getByRole('heading', { name: 'Beranda Operasional' })).toBeInTheDocument()
    expect(
      screen.getByText('Masuk terlebih dahulu melalui tombol di kanan atas untuk membuka modul operasional.'),
    ).toBeInTheDocument()
    expect(screen.queryByTestId('kpi-assets')).not.toBeInTheDocument()

    await waitFor(() => {
      expect(within(screen.getByTestId('status-backend')).getByText('Aktif')).toBeInTheDocument()
    })
    expect(calls.some((u) => u.startsWith('/api/v1/'))).toBe(false)
  })
})
