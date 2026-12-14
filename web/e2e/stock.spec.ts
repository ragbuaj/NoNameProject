import { expect, test, type Page } from '@playwright/test'

import { mockLogin, signIn } from './support.ts'

interface MockItem {
  id: string
  sku: string
  name: string
  base_uom_id: string
  base_uom_code: string
  base_uom_name: string
  category: string
  min_stock: string
  default_unit_cost: string | null
  notes: string
  is_active: boolean
  total_qty: string
  warehouse_count: number
  is_low_stock: boolean
  version: number
  created_at: string
  updated_at: string
}

interface MockBalance {
  id: string
  stock_item_id: string
  sku: string
  item_name: string
  category: string
  base_uom_code: string
  min_stock: string
  warehouse_location_id: string
  warehouse_code: string
  warehouse_name: string
  site_id: string
  site_code: string
  site_name: string
  company_id: string
  qty: string
  is_low_stock: boolean
  updated_at: string
}

interface MockTx {
  id: string
  tx_no: string
  tx_type: 'MASUK' | 'KELUAR' | 'TRANSFER' | 'PENYESUAIAN'
  stock_item_id: string
  sku: string
  item_name: string
  base_uom_code: string
  warehouse_location_id: string
  warehouse_code: string
  warehouse_name: string
  destination_warehouse_location_id: string | null
  destination_warehouse_code: string
  destination_warehouse_name: string
  company_id: string
  site_id: string
  site_code: string
  site_name: string
  destination_site_id: string | null
  destination_site_code: string
  destination_site_name: string
  vendor_id: string | null
  vendor_name: string
  work_order_id: string | null
  work_order_no: string
  qty_delta: string
  balance_after: string
  unit_cost: string | null
  reference_no: string
  notes: string
  created_by: string
  created_by_name: string
  created_at: string
}

async function setupStockApi(page: Page) {
  const uoms = [
    {
      id: 'uom-pcs',
      code: 'PCS',
      name: 'Buah',
      is_active: true,
      created_at: '2026-06-01T00:00:00Z',
      updated_at: '2026-06-01T00:00:00Z',
    },
  ]

  const warehouses = [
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
      name: 'Gudang Pabrik',
      site_id: 'site-2',
      site_code: 'PBK',
      site_name: 'Pabrik Timur',
      company_id: 'comp-1',
    },
  ]

  const items: MockItem[] = []
  const balances: MockBalance[] = []
  const txs: MockTx[] = []

  function recalcItem(itemId: string) {
    const item = items.find((i) => i.id === itemId)
    if (!item) return
    const itemBals = balances.filter((b) => b.stock_item_id === itemId)
    const total = itemBals.reduce((acc, b) => acc + Number(b.qty), 0)
    item.total_qty = total.toFixed(3)
    item.warehouse_count = itemBals.filter((b) => Number(b.qty) > 0).length
    item.is_low_stock = Number(item.min_stock) > 0 && total <= Number(item.min_stock)
    for (const b of itemBals) {
      b.is_low_stock = Number(item.min_stock) > 0 && Number(b.qty) <= Number(item.min_stock)
    }
  }

  function getOrCreateBalance(item: MockItem, whId: string): MockBalance {
    let bal = balances.find((b) => b.stock_item_id === item.id && b.warehouse_location_id === whId)
    if (!bal) {
      const wh = warehouses.find((w) => w.id === whId)!
      bal = {
        id: `bal-${balances.length + 1}`,
        stock_item_id: item.id,
        sku: item.sku,
        item_name: item.name,
        category: item.category,
        base_uom_code: item.base_uom_code,
        min_stock: item.min_stock,
        warehouse_location_id: wh.id,
        warehouse_code: wh.code,
        warehouse_name: wh.name,
        site_id: wh.site_id,
        site_code: wh.site_code,
        site_name: wh.site_name,
        company_id: wh.company_id,
        qty: '0.000',
        is_low_stock: false,
        updated_at: '2026-06-02T08:00:00Z',
      }
      balances.push(bal)
    }
    return bal
  }

  await page.route('**/healthz', (r) => r.fulfill({ json: {} }))
  await page.route('**/readyz', (r) => r.fulfill({ json: {} }))
  await page.route('**/api/v1/**', async (route) => {
    const req = route.request()
    const url = new URL(req.url())
    const method = req.method()

    if (url.pathname === '/api/v1/me') {
      return route.fulfill({
        json: {
          id: 'user-1',
          tenant_id: 'tenant-1',
          display_name: 'Alice Teknisi',
          email: 'alice@example.test',
        },
      })
    }

    if (url.pathname === '/api/v1/me/permissions') {
      return route.fulfill({
        json: {
          permissions: ['stock.move', 'stock.adjust', 'asset.read'],
          tenant_wide: ['stock.move', 'stock.adjust'],
        },
      })
    }

    if (url.pathname === '/api/v1/vendors' && method === 'GET') {
      return route.fulfill({
        json: {
          items: [
            { id: 'vnd-1', name: 'PT Suku Cadang Nusantara', roles: ['SUPPLIER'], is_active: true, version: 1 },
          ],
          next_cursor: null,
        },
      })
    }

    if (url.pathname === '/api/v1/stock/uoms' && method === 'GET') {
      return route.fulfill({ json: { items: uoms } })
    }

    if (url.pathname === '/api/v1/stock/warehouses' && method === 'GET') {
      return route.fulfill({ json: { items: warehouses } })
    }

    if (url.pathname === '/api/v1/stock/items' && method === 'GET') {
      return route.fulfill({
        json: {
          items,
          total: items.length,
          summary: {
            total_items: items.length,
            active_items: items.filter((i) => i.is_active).length,
            low_stock_items: items.filter((i) => i.is_low_stock).length,
            warehouse_count: warehouses.length,
          },
        },
      })
    }

    if (url.pathname === '/api/v1/stock/items' && method === 'POST') {
      const body = req.postDataJSON() as Record<string, string>
      const uom = uoms.find((u) => u.id === body.base_uom_id) ?? uoms[0]
      const created: MockItem = {
        id: `item-${items.length + 1}`,
        sku: body.sku,
        name: body.name,
        base_uom_id: uom.id,
        base_uom_code: uom.code,
        base_uom_name: uom.name,
        category: body.category ?? '',
        min_stock: Number(body.min_stock ?? '0').toFixed(3),
        default_unit_cost: body.default_unit_cost ?? null,
        notes: body.notes ?? '',
        is_active: true,
        total_qty: '0.000',
        warehouse_count: 0,
        is_low_stock: Number(body.min_stock ?? '0') > 0,
        version: 1,
        created_at: '2026-06-02T08:00:00Z',
        updated_at: '2026-06-02T08:00:00Z',
      }
      items.unshift(created)
      return route.fulfill({ status: 201, json: created })
    }

    if (url.pathname === '/api/v1/stock/balances' && method === 'GET') {
      return route.fulfill({ json: { items: balances, total: balances.length } })
    }

    if (url.pathname === '/api/v1/stock/transactions' && method === 'GET') {
      return route.fulfill({ json: { items: txs, total: txs.length } })
    }

    if (url.pathname === '/api/v1/stock/transactions' && method === 'POST') {
      const body = req.postDataJSON() as {
        tx_type: MockTx['tx_type']
        stock_item_id: string
        warehouse_location_id: string
        destination_warehouse_location_id?: string | null
        vendor_id?: string | null
        qty: string
        unit_cost?: string | null
        reference_no?: string
        notes?: string
      }

      const item = items.find((i) => i.id === body.stock_item_id)!
      const srcWh = warehouses.find((w) => w.id === body.warehouse_location_id)!
      const destWh = body.destination_warehouse_location_id
        ? warehouses.find((w) => w.id === body.destination_warehouse_location_id)!
        : null
      const qtyNum = Number(body.qty)
      const srcBal = getOrCreateBalance(item, srcWh.id)
      const currentQty = Number(srcBal.qty)

      let deltaNum = qtyNum
      if (body.tx_type === 'KELUAR' || body.tx_type === 'TRANSFER') {
        if (currentQty < qtyNum) {
          return route.fulfill({ status: 409, json: { error: 'insufficient_stock' } })
        }
        deltaNum = -qtyNum
      } else if (body.tx_type === 'PENYESUAIAN') {
        if (currentQty + qtyNum < 0) {
          return route.fulfill({ status: 409, json: { error: 'insufficient_stock' } })
        }
        deltaNum = qtyNum
      }

      const nextSrcQty = currentQty + deltaNum
      srcBal.qty = nextSrcQty.toFixed(3)

      if (body.tx_type === 'TRANSFER' && destWh) {
        const destBal = getOrCreateBalance(item, destWh.id)
        destBal.qty = (Number(destBal.qty) + qtyNum).toFixed(3)
      }

      recalcItem(item.id)

      const createdTx: MockTx = {
        id: `tx-${txs.length + 1}`,
        tx_no: `STK-2026-000${txs.length + 1}`,
        tx_type: body.tx_type,
        stock_item_id: item.id,
        sku: item.sku,
        item_name: item.name,
        base_uom_code: item.base_uom_code,
        warehouse_location_id: srcWh.id,
        warehouse_code: srcWh.code,
        warehouse_name: srcWh.name,
        destination_warehouse_location_id: destWh?.id ?? null,
        destination_warehouse_code: destWh?.code ?? '',
        destination_warehouse_name: destWh?.name ?? '',
        company_id: srcWh.company_id,
        site_id: srcWh.site_id,
        site_code: srcWh.site_code,
        site_name: srcWh.site_name,
        destination_site_id: destWh?.site_id ?? null,
        destination_site_code: destWh?.site_code ?? '',
        destination_site_name: destWh?.site_name ?? '',
        vendor_id: body.vendor_id ?? null,
        vendor_name: body.vendor_id ? 'PT Suku Cadang Nusantara' : '',
        work_order_id: null,
        work_order_no: '',
        qty_delta: deltaNum.toFixed(3),
        balance_after: nextSrcQty.toFixed(3),
        unit_cost: body.unit_cost ?? null,
        reference_no: body.reference_no ?? '',
        notes: body.notes ?? '',
        created_by: 'user-1',
        created_by_name: 'Alice Teknisi',
        created_at: '2026-06-02T09:00:00Z',
      }
      txs.unshift(createdTx)
      return route.fulfill({ status: 201, json: createdTx })
    }

    return route.fulfill({ json: { items: [], total: 0 } })
  })
}

test.describe('Spare part stock — Desktop', () => {
  test('create item -> MASUK -> Saldo per Gudang -> TRANSFER -> insufficient_stock rejection -> Riwayat Transaksi', async ({
    page,
  }) => {
    await mockLogin(page)
    await setupStockApi(page)
    await signIn(page, '/stok')

    await expect(page.getByRole('heading', { name: 'Stok spare part' })).toBeVisible()

    // 1. Create spare part item
    await page.getByRole('button', { name: 'Tambah Item' }).click()
    const itemDialog = page.getByRole('dialog', { name: 'Tambah Item Spare Part' })
    await itemDialog.getByLabel(/^SKU/i).fill('SPR-BRG-6205')
    await itemDialog.getByLabel(/Nama Item/i).fill('Bearing 6205-2RS')
    await itemDialog.getByLabel(/Kategori/i).fill('Bearing')
    await itemDialog.getByLabel(/Satuan Dasar/i).click()
    await page.getByRole('option', { name: /PCS · Buah/i }).click()
    await itemDialog.getByLabel(/Stok Minimum/i).fill('3')
    await itemDialog.getByRole('button', { name: 'Simpan Item' }).click()

    await expect(page.getByText('SPR-BRG-6205', { exact: true })).toBeVisible()
    await expect(page.getByTestId('kpi-total-items')).toHaveText('1')

    // 2. Record MASUK (+10 PCS to Gudang Utama)
    await page.getByRole('button', { name: 'Catat Transaksi' }).click()
    const txDialog = page.getByRole('dialog', { name: 'Catat Transaksi Stok' })
    await txDialog.getByLabel(/Item Spare Part/i).click()
    await page.getByRole('option', { name: /SPR-BRG-6205/i }).click()
    await txDialog.getByLabel(/^Gudang/i).click()
    await page.getByRole('option', { name: /GD-1 · Gudang Utama/i }).click()
    await txDialog.getByLabel(/^Jumlah/i).fill('10')
    await txDialog.getByLabel(/No\. Referensi/i).fill('PO-2026-101')
    await txDialog.getByRole('button', { name: 'Simpan Transaksi' }).click()

    await expect(page.getByText('10 PCS')).toBeVisible()

    // 3. Switch to Saldo per Gudang
    await page.getByRole('tab', { name: 'Saldo per Gudang' }).click()
    await expect(page.getByText('Gudang Utama')).toBeVisible()
    await expect(page.getByText('10 PCS')).toBeVisible()

    // 4. Record TRANSFER (4 PCS from Gudang Utama -> Gudang Pabrik)
    await page.getByRole('button', { name: 'Catat Transaksi' }).click()
    const transferDialog = page.getByRole('dialog', { name: 'Catat Transaksi Stok' })
    await transferDialog.getByLabel(/Tipe Transaksi/i).click()
    await page.getByRole('option', { name: 'Transfer' }).click()
    await transferDialog.getByLabel(/Item Spare Part/i).click()
    await page.getByRole('option', { name: /SPR-BRG-6205/i }).click()
    await transferDialog.getByLabel(/Gudang Asal/i).click()
    await page.getByRole('option', { name: /GD-1 · Gudang Utama/i }).click()
    await transferDialog.getByLabel(/Gudang Tujuan/i).click()
    await page.getByRole('option', { name: /GD-2 · Gudang Pabrik/i }).click()
    await transferDialog.getByLabel(/^Jumlah/i).fill('4')
    await transferDialog.getByRole('button', { name: 'Simpan Transaksi' }).click()
    await expect(transferDialog).toBeHidden()

    await expect(page.getByRole('cell', { name: /Gudang Pabrik/ })).toBeVisible()
    await expect(page.getByText('6 PCS')).toBeVisible()
    await expect(page.getByText('4 PCS')).toBeVisible()

    // 5. Attempt over-withdraw KELUAR -> verify insufficient_stock rejection
    await page.getByRole('button', { name: 'Catat Transaksi' }).click()
    const failDialog = page.getByRole('dialog', { name: 'Catat Transaksi Stok' })
    await failDialog.getByLabel(/Tipe Transaksi/i).click()
    await page.getByRole('option', { name: 'Keluar' }).click()
    await failDialog.getByLabel(/Item Spare Part/i).click()
    await page.getByRole('option', { name: /SPR-BRG-6205/i }).click()
    await failDialog.getByLabel(/^Gudang/i).click()
    await page.getByRole('option', { name: /GD-1 · Gudang Utama/i }).click()
    await failDialog.getByLabel(/^Jumlah/i).fill('50')
    await failDialog.getByRole('button', { name: 'Simpan Transaksi' }).click()

    await expect(failDialog.getByTestId('tx-form-error')).toContainText(
      /Saldo gudang tidak mencukupi/i,
    )
    await failDialog.getByRole('button', { name: 'Batal' }).click()

    // 6. Inspect Riwayat Transaksi
    await page.getByRole('tab', { name: 'Riwayat Transaksi' }).click()
    await expect(page.getByText('STK-2026-0001', { exact: true })).toBeVisible()
    await expect(page.getByText('STK-2026-0002', { exact: true })).toBeVisible()
    await expect(page.getByText('PO-2026-101')).toBeVisible()
  })
})
