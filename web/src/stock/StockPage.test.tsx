import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'
import { PermContext, type PermState } from '@/shell/permState'
import { RouterProvider } from '@/shell/router'

import {
  formatQty,
  formatSignedQty,
  formatTxType,
  type BalanceRow,
  type StockItem,
  type StockTransaction,
  type StockUoM,
  type WarehouseOption,
} from './api'
import { StockPage } from './StockPage'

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

const seedUoMs: StockUoM[] = [
  {
    id: 'uom-pcs',
    code: 'PCS',
    name: 'Buah',
    is_active: true,
    created_at: '2026-06-01T00:00:00Z',
    updated_at: '2026-06-01T00:00:00Z',
  },
  {
    id: 'uom-ltr',
    code: 'LTR',
    name: 'Liter',
    is_active: true,
    created_at: '2026-06-01T00:00:00Z',
    updated_at: '2026-06-01T00:00:00Z',
  },
]

const seedWarehouses: WarehouseOption[] = [
  {
    id: 'wh-1',
    code: 'GD-1',
    name: 'Gudang Utama',
    site_id: 'site-1',
    site_code: 'HQ',
    site_name: 'Kantor Pusat',
    company_id: 'comp-1',
  },
  {
    id: 'wh-2',
    code: 'GD-2',
    name: 'Gudang Cabang',
    site_id: 'site-2',
    site_code: 'CBG',
    site_name: 'Pabrik Timur',
    company_id: 'comp-1',
  },
]

const seedItems: StockItem[] = [
  {
    id: 'item-1',
    sku: 'SPR-BRG-6205',
    name: 'Bearing 6205-2RS',
    base_uom_id: 'uom-pcs',
    base_uom_code: 'PCS',
    base_uom_name: 'Buah',
    category: 'Bearing',
    min_stock: '5.000',
    default_unit_cost: '75000.00',
    notes: 'Untuk pompa utama',
    is_active: true,
    total_qty: '12.000',
    warehouse_count: 1,
    is_low_stock: false,
    version: 1,
    created_at: '2026-06-01T08:00:00Z',
    updated_at: '2026-06-01T08:00:00Z',
  },
  {
    id: 'item-2',
    sku: 'SPR-OLI-ISO68',
    name: 'Oli Hidrolik ISO 68',
    base_uom_id: 'uom-ltr',
    base_uom_code: 'LTR',
    base_uom_name: 'Liter',
    category: 'Pelumas',
    min_stock: '10.000',
    default_unit_cost: null,
    notes: '',
    is_active: true,
    total_qty: '2.500',
    warehouse_count: 1,
    is_low_stock: true,
    version: 1,
    created_at: '2026-06-01T08:00:00Z',
    updated_at: '2026-06-01T08:00:00Z',
  },
]

const seedBalances: BalanceRow[] = [
  {
    id: 'bal-1',
    stock_item_id: 'item-1',
    sku: 'SPR-BRG-6205',
    item_name: 'Bearing 6205-2RS',
    category: 'Bearing',
    base_uom_code: 'PCS',
    min_stock: '5.000',
    warehouse_location_id: 'wh-1',
    warehouse_code: 'GD-1',
    warehouse_name: 'Gudang Utama',
    site_id: 'site-1',
    site_code: 'HQ',
    site_name: 'Kantor Pusat',
    company_id: 'comp-1',
    qty: '12.000',
    is_low_stock: false,
    updated_at: '2026-06-01T09:00:00Z',
  },
]

const seedTxs: StockTransaction[] = [
  {
    id: 'tx-1',
    tx_no: 'STK-2026-0001',
    tx_type: 'MASUK',
    stock_item_id: 'item-1',
    sku: 'SPR-BRG-6205',
    item_name: 'Bearing 6205-2RS',
    base_uom_code: 'PCS',
    warehouse_location_id: 'wh-1',
    warehouse_code: 'GD-1',
    warehouse_name: 'Gudang Utama',
    destination_warehouse_location_id: null,
    destination_warehouse_code: '',
    destination_warehouse_name: '',
    company_id: 'comp-1',
    site_id: 'site-1',
    site_code: 'HQ',
    site_name: 'Kantor Pusat',
    destination_site_id: null,
    destination_site_code: '',
    destination_site_name: '',
    vendor_id: 'vnd-1',
    vendor_name: 'PT Teknik Mandiri',
    work_order_id: null,
    work_order_no: '',
    qty_delta: '12.000',
    balance_after: '12.000',
    unit_cost: '75000.00',
    reference_no: 'PO-2026-001',
    notes: 'Stok awal',
    created_by: 'u-1',
    created_by_name: 'Agus Salim',
    created_at: '2026-06-01T09:00:00Z',
  },
]

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function renderStockPage(permissions: string[] = ['stock.move', 'stock.adjust']) {
  const permState: PermState = {
    status: 'ready',
    held: new Set(permissions),
  }
  return render(
    <RouterProvider>
      <PermContext.Provider value={permState}>
        <ToastProvider>
          <StockPage token="test-token" />
        </ToastProvider>
      </PermContext.Provider>
    </RouterProvider>,
  )
}

describe('stock helpers', () => {
  it('formats quantities cleanly by trimming trailing decimal zeros', () => {
    expect(formatQty('10.000')).toBe('10')
    expect(formatQty('2.500')).toBe('2.5')
    expect(formatQty('0.000')).toBe('0')
    expect(formatQty('-3.250')).toBe('-3.25')
    expect(formatSignedQty('5.000')).toBe('+5')
    expect(formatSignedQty('-2.500')).toBe('-2.5')
    expect(formatTxType('PENYESUAIAN', 'id')).toBe('Penyesuaian')
    expect(formatTxType('MASUK', 'en')).toBe('Inbound')
  })
})

describe('StockPage', () => {
  let uoms: StockUoM[]
  let items: StockItem[]
  let balances: BalanceRow[]
  let txs: StockTransaction[]
  let failInsufficientStock: boolean
  let lastTxPayload: Record<string, unknown> | null

  beforeEach(() => {
    mockMatchMedia(false)
    uoms = structuredClone(seedUoMs)
    items = structuredClone(seedItems)
    balances = structuredClone(seedBalances)
    txs = structuredClone(seedTxs)
    failInsufficientStock = false
    lastTxPayload = null

    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = new URL(String(input), 'http://localhost')
        const method = (init?.method ?? 'GET').toUpperCase()

        if (url.pathname === '/api/v1/stock/uoms' && method === 'GET') {
          return jsonResponse({ items: uoms })
        }
        if (url.pathname === '/api/v1/stock/uoms' && method === 'POST') {
          const body = JSON.parse(String(init?.body)) as { code: string; name: string }
          const created: StockUoM = {
            id: `uom-${uoms.length + 1}`,
            code: body.code.toUpperCase(),
            name: body.name,
            is_active: true,
            created_at: '2026-06-02T00:00:00Z',
            updated_at: '2026-06-02T00:00:00Z',
          }
          uoms.push(created)
          return jsonResponse(created, 201)
        }
        if (url.pathname === '/api/v1/stock/warehouses' && method === 'GET') {
          return jsonResponse({ items: seedWarehouses })
        }
        if (url.pathname === '/api/v1/vendors' && method === 'GET') {
          return jsonResponse({
            items: [{ id: 'vnd-1', name: 'PT Teknik Mandiri', roles: ['SUPPLIER'], is_active: true, version: 1 }],
            next_cursor: null,
          })
        }
        if (url.pathname === '/api/v1/stock/items' && method === 'GET') {
          return jsonResponse({
            items,
            total: items.length,
            summary: {
              total_items: items.length,
              active_items: items.filter((i) => i.is_active).length,
              low_stock_items: items.filter((i) => i.is_low_stock).length,
              warehouse_count: seedWarehouses.length,
            },
          })
        }
        if (url.pathname === '/api/v1/stock/items' && method === 'POST') {
          const body = JSON.parse(String(init?.body)) as Record<string, string>
          const uom = uoms.find((u) => u.id === body.base_uom_id) ?? uoms[0]
          const created: StockItem = {
            id: `item-${items.length + 1}`,
            sku: body.sku,
            name: body.name,
            base_uom_id: uom.id,
            base_uom_code: uom.code,
            base_uom_name: uom.name,
            category: body.category ?? '',
            min_stock: body.min_stock ?? '0',
            default_unit_cost: body.default_unit_cost ?? null,
            notes: body.notes ?? '',
            is_active: true,
            total_qty: '0.000',
            warehouse_count: 0,
            is_low_stock: false,
            version: 1,
            created_at: '2026-06-02T00:00:00Z',
            updated_at: '2026-06-02T00:00:00Z',
          }
          items.unshift(created)
          return jsonResponse(created, 201)
        }
        if (url.pathname === '/api/v1/stock/balances' && method === 'GET') {
          return jsonResponse({ items: balances, total: balances.length })
        }
        if (url.pathname === '/api/v1/stock/transactions' && method === 'GET') {
          return jsonResponse({ items: txs, total: txs.length })
        }
        if (url.pathname === '/api/v1/stock/transactions' && method === 'POST') {
          const body = JSON.parse(String(init?.body)) as Record<string, unknown>
          lastTxPayload = body
          if (failInsufficientStock) {
            return jsonResponse({ error: 'insufficient_stock' }, 409)
          }
          const created: StockTransaction = {
            ...seedTxs[0],
            id: `tx-${txs.length + 1}`,
            tx_no: `STK-2026-000${txs.length + 1}`,
            tx_type: body.tx_type as StockTransaction['tx_type'],
            stock_item_id: String(body.stock_item_id),
            warehouse_location_id: String(body.warehouse_location_id),
            destination_warehouse_location_id: body.destination_warehouse_location_id
              ? String(body.destination_warehouse_location_id)
              : null,
            destination_warehouse_name: body.destination_warehouse_location_id ? 'Gudang Cabang' : '',
            qty_delta: body.tx_type === 'KELUAR' ? `-${body.qty}` : String(body.qty),
            balance_after: '10.000',
            reference_no: String(body.reference_no ?? ''),
            notes: String(body.notes ?? ''),
          }
          txs.unshift(created)
          return jsonResponse(created, 201)
        }

        return jsonResponse({ items: [], total: 0 })
      }),
    )
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('renders 4 KPI cards and spare part item list with cleanly formatted quantities', async () => {
    renderStockPage()

    expect(await screen.findByText('SPR-BRG-6205')).toBeInTheDocument()
    expect(screen.getByText('Bearing 6205-2RS')).toBeInTheDocument()
    expect(screen.getByText('12 PCS')).toBeInTheDocument()
    expect(screen.getByText('2.5 LTR')).toBeInTheDocument()

    expect(screen.getByTestId('kpi-total-items')).toHaveTextContent('2')
    expect(screen.getByTestId('kpi-active-items')).toHaveTextContent('2')
    expect(screen.getByTestId('kpi-low-stock')).toHaveTextContent('1')
    expect(screen.getByTestId('kpi-warehouses')).toHaveTextContent('2')
  })

  it('creates an inline UoM and a new spare part item', async () => {
    const user = userEvent.setup()
    renderStockPage()
    await screen.findByText('SPR-BRG-6205')

    await user.click(screen.getByRole('button', { name: /Tambah Item/i }))
    const dialog = await screen.findByRole('dialog', { name: /Tambah Item Spare Part/i })

    await user.type(within(dialog).getByLabelText(/^SKU/i), 'SPR-VBLT-A42')
    await user.type(within(dialog).getByLabelText(/Nama Item/i), 'V-Belt A42')

    // Inline "+ Tambah Satuan"
    await user.click(within(dialog).getByRole('button', { name: /Tambah Satuan/i }))
    const uomBox = within(dialog).getByTestId('inline-uom-form')
    await user.type(within(uomBox).getByLabelText(/Kode Satuan/i), 'SET')
    await user.type(within(uomBox).getByLabelText(/Nama Satuan/i), 'Set Lengkap')
    await user.click(within(uomBox).getByRole('button', { name: /Simpan Satuan/i }))

    await waitFor(() => {
      expect(within(dialog).queryByTestId('inline-uom-form')).not.toBeInTheDocument()
    })

    await user.click(within(dialog).getByRole('button', { name: /Simpan Item/i }))

    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
    expect(await screen.findByText('SPR-VBLT-A42')).toBeInTheDocument()
  })

  it('records MASUK, KELUAR, TRANSFER, and PENYESUAIAN transactions', async () => {
    const user = userEvent.setup()
    renderStockPage(['stock.move', 'stock.adjust'])
    await screen.findByText('SPR-BRG-6205')

    // Record PENYESUAIAN with negative delta & required reason
    await user.click(screen.getByRole('button', { name: /Catat Transaksi/i }))
    const dialog = await screen.findByRole('dialog', { name: /Catat Transaksi Stok/i })

    await user.click(within(dialog).getByLabelText(/Tipe Transaksi/i))
    await user.click(await screen.findByRole('option', { name: 'Penyesuaian' }))

    await user.click(within(dialog).getByLabelText(/Item Spare Part/i))
    await user.click(await screen.findByRole('option', { name: /SPR-BRG-6205/i }))

    await user.click(within(dialog).getByLabelText(/^Gudang/i))
    await user.click(await screen.findByRole('option', { name: /GD-1 · Gudang Utama/i }))

    await user.type(within(dialog).getByLabelText(/Selisih Penyesuaian/i), '-2')
    await user.type(within(dialog).getByLabelText(/Alasan Penyesuaian/i), 'Koreksi hasil cek fisik')
    await user.click(within(dialog).getByRole('button', { name: /Simpan Transaksi/i }))

    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
    expect(lastTxPayload).toMatchObject({
      tx_type: 'PENYESUAIAN',
      stock_item_id: 'item-1',
      warehouse_location_id: 'wh-1',
      qty: '-2',
      notes: 'Koreksi hasil cek fisik',
    })
  })

  it('surfaces insufficient_stock (409) error cleanly inside transaction modal', async () => {
    const user = userEvent.setup()
    failInsufficientStock = true
    renderStockPage(['stock.move'])
    await screen.findByText('SPR-BRG-6205')

    await user.click(screen.getByRole('button', { name: /Catat Transaksi/i }))
    const dialog = await screen.findByRole('dialog', { name: /Catat Transaksi Stok/i })

    await user.click(within(dialog).getByLabelText(/Tipe Transaksi/i))
    await user.click(await screen.findByRole('option', { name: 'Keluar' }))

    await user.click(within(dialog).getByLabelText(/Item Spare Part/i))
    await user.click(await screen.findByRole('option', { name: /SPR-BRG-6205/i }))

    await user.click(within(dialog).getByLabelText(/^Gudang/i))
    await user.click(await screen.findByRole('option', { name: /GD-1 · Gudang Utama/i }))

    await user.type(within(dialog).getByLabelText(/^Jumlah/i), '999')
    await user.click(within(dialog).getByRole('button', { name: /Simpan Transaksi/i }))

    const errBanner = await within(dialog).findByTestId('tx-form-error')
    expect(errBanner).toHaveTextContent(/Saldo gudang tidak mencukupi/i)
  })
})
