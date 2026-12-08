import { expect, test } from '@playwright/test'

import { mockApi, mockLogin, signIn } from './support.ts'

const detailAsset = {
  id: 'a1',
  asset_code: 'AST-0001',
  name: 'Pompa air utama',
  category: { id: 'c1', name: 'Pompa' },
  company_id: 'co',
  site: { id: 's1', name: 'Pabrik A' },
  location: { id: 'l1', name: 'Gudang 1' },
  department: { id: 'd1', name: 'Produksi' },
  custodian: { id: 'e1', name: 'Budi Santoso' },
  condition: { id: 'cond-1', name: 'Baik' },
  status: 'AKTIF',
  is_tool: false,
  acquisition_cost: '25000000.00',
  acquired_at: '2026-01-15',
  custom_fields: { serial_number: 'SN-PMP-001', kapasitas: '50 L/min' },
  version: 2,
  component_count: 1,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
}

async function mockAssetDetailRoutes(page: import('@playwright/test').Page) {
  await page.route('**/api/v1/assets/a1', (r) => r.fulfill({ json: detailAsset }))
  await page.route('**/api/v1/assets/a1/events**', (r) =>
    r.fulfill({
      json: {
        items: [
          { id: 'ev-1', type: 'CREATED', actor_user_id: 'u1', occurred_at: '2026-01-15T08:00:00Z', data: { asset_code: 'AST-0001' } },
        ],
        next_cursor: null,
      },
    }),
  )
  await page.route('**/api/v1/assets/a1/meters**', (r) =>
    r.fulfill({
      json: {
        items: [
          {
            id: 'm1',
            name: 'Jam operasi',
            unit: 'jam',
            created_at: '2026-01-15T08:00:00Z',
            latest: { id: 'r1', seq: 1, kind: 'READING', value: '4812.50', delta: '0.00', read_at: '2026-02-01T08:00:00Z', recorded_at: '2026-02-01T08:00:01Z' },
          },
        ],
      },
    }),
  )
  await page.route('**/api/v1/assets/a1/attachments**', (r) =>
    r.fulfill({
      json: {
        items: [
          { id: 'att-1', kind: 'DOCUMENT', file_name: 'manual-pompa.pdf', content_type: 'application/pdf', size: 12000, status: 'READY', created_at: '2026-01-16T08:00:00Z' },
        ],
      },
    }),
  )
}

test('asset detail renders identity grid, cost with lock, and 5 WAI-ARIA tabs', async ({ page }) => {
  await mockLogin(page)
  await mockApi(page, { permissions: ['asset.read', 'asset.manage', 'asset.cost.read'] })
  await mockAssetDetailRoutes(page)

  await signIn(page, '/aset/a1')

  await expect(page.getByRole('heading', { name: 'Pompa air utama' })).toBeVisible()
  await expect(page.getByText('Rp 25.000.000')).toBeVisible()
  await expect(page.getByText('SN-PMP-001')).toBeVisible()

  const tablist = page.getByRole('tablist', { name: 'Bagian detail aset' })
  await expect(tablist.getByRole('tab')).toHaveCount(5)

  await tablist.getByRole('tab', { name: 'Meter' }).click()
  await expect(page.getByText('4.812,5')).toBeVisible()
  await page.getByRole('button', { name: /Tambah meter/ }).click()
  await expect(page.getByRole('dialog', { name: 'Tambah meter' })).toBeVisible()
  await page.getByRole('dialog', { name: 'Tambah meter' }).getByRole('button', { name: 'Batal' }).click()
  await expect(page.getByRole('dialog', { name: 'Tambah meter' })).toBeHidden()

  await tablist.getByRole('tab', { name: 'Lampiran' }).click()
  await expect(page.getByText('manual-pompa.pdf')).toBeVisible()

  await tablist.getByRole('tab', { name: 'Riwayat' }).click()
  await expect(page.getByText('Kode AST-0001')).toBeVisible()

  await page.getByRole('button', { name: 'Ubah' }).first().click()
  await expect(page).toHaveURL(/\/aset\/a1\/ubah$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Ubah aset AST-0001' })).toBeVisible()

  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow).toBeLessThanOrEqual(0)
})

test('desktop assets list uses FilterBar drawer and navigates to /aset/baru', async ({ page }) => {
  await mockLogin(page)
  await mockApi(page, { permissions: ['asset.read', 'asset.manage', 'asset.cost.read'] })

  await signIn(page, '/aset')

  await page.getByRole('button', { name: /^Filter/ }).click()
  const drawer = page.getByRole('dialog', { name: 'Filter Aset' })
  await expect(drawer).toBeVisible()
  await drawer.getByRole('button', { name: 'Terapkan' }).click()
  await expect(drawer).toBeHidden()

  await page.getByRole('button', { name: /Tambah aset/ }).click()
  await expect(page).toHaveURL(/\/aset\/baru$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Tambah aset' })).toBeVisible()
})

test.describe('mobile assets (390x844)', () => {
  test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true })

  test('opens FilterBar sheet, shows cards with 44px Detail CTA, and navigates to detail without horizontal overflow', async ({ page }) => {
    await mockLogin(page)
    await mockApi(page, { permissions: ['asset.read', 'asset.manage', 'asset.cost.read'] })
    await mockAssetDetailRoutes(page)

    await signIn(page, '/aset')

    const filterBtn = page.getByRole('button', { name: /^Filter/ })
    await expect(filterBtn).toBeVisible()
    await filterBtn.click()
    const sheet = page.getByRole('dialog', { name: 'Filter Aset' })
    await expect(sheet).toBeVisible()
    await sheet.getByRole('button', { name: 'Terapkan' }).click()
    await expect(sheet).toBeHidden()

    const detailBtn = page.getByRole('button', { name: /Pompa air utama/ })
    await expect(detailBtn).toBeVisible()
    const box = await detailBtn.boundingBox()
    expect(box!.height).toBeGreaterThanOrEqual(44)

    await detailBtn.click()
    await expect(page).toHaveURL(/\/aset\/a1$/)
    await expect(page.getByRole('heading', { name: 'Pompa air utama' })).toBeVisible()

    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    expect(overflow).toBeLessThanOrEqual(0)
  })
})
