import { expect, test, type Page } from '@playwright/test'

import { mockLogin, signIn } from './support.ts'

async function setupDisposalsApi(page: Page) {
  const disposals: Array<Record<string, unknown>> = [
    {
      id: 'dsp-1',
      disposal_no: 'DSP-2026-009',
      company_id: 'comp-1',
      site_id: 'site-1',
      site_code: 'SBY',
      site_name: 'Cabang Surabaya',
      department_id: 'dept-1',
      department_name: 'Operasional',
      asset_id: 'ast-1',
      asset_code: 'AC-002',
      asset_name: 'AC Split Daikin 2 PK',
      asset_status: 'AKTIF',
      category_id: 'cat-1',
      category_name: 'HVAC',
      location_name: 'Ruang Rapat 2',
      acquisition_cost: '12500000.00',
      component_count: 2,
      method: 'SCRAPPED',
      component_action: 'DISPOSE_WITH_PARENT',
      status: 'DIAJUKAN',
      reason: 'Kompresor rusak berat, tidak ekonomis diperbaiki',
      proceeds_amount: null,
      recipient_name: '',
      disposal_date: '2026-06-15',
      current_approval_request_id: 'apr-1',
      requested_by: 'user-1',
      requested_by_name: 'Agus Salim',
      submitted_at: '2026-06-01T08:00:00Z',
      approved_at: null,
      completed_at: null,
      version: 2,
      created_at: '2026-06-01T08:00:00Z',
      updated_at: '2026-06-01T08:00:00Z',
    },
  ]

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
          display_name: 'Agus Salim',
          email: 'agus@example.test',
        },
      })
    }

    if (url.pathname === '/api/v1/me/permissions') {
      return route.fulfill({
        json: {
          permissions: ['asset.read', 'asset.manage', 'asset.disposal.request', 'asset.cost.read'],
          tenant_wide: ['asset.manage', 'asset.disposal.request', 'asset.cost.read'],
        },
      })
    }

    if (url.pathname === '/api/v1/disposals' && method === 'GET') {
      return route.fulfill({
        json: {
          summary: {
            total_draft: disposals.filter((d) => d.status === 'DRAFT').length,
            total_pending: disposals.filter((d) => d.status === 'DIAJUKAN').length,
            total_approved: disposals.filter((d) => d.status === 'DISETUJUI').length,
            total_rejected: disposals.filter((d) => d.status === 'DITOLAK').length,
          },
          items: disposals,
          total: disposals.length,
          limit: 25,
          offset: 0,
        },
      })
    }

    if (url.pathname === '/api/v1/disposals' && method === 'POST') {
      const body = req.postDataJSON() as Record<string, unknown>
      const created = {
        ...structuredClone(disposals[0]),
        id: `dsp-${disposals.length + 1}`,
        disposal_no: `DSP-2026-0${10 + disposals.length}`,
        status: 'DRAFT',
        method: body.method,
        component_action: body.component_action ?? 'DISPOSE_WITH_PARENT',
        reason: body.reason,
        proceeds_amount: body.proceeds_amount ?? null,
        recipient_name: body.recipient_name ?? '',
        disposal_date: body.disposal_date ?? null,
        submitted_at: null,
        approved_at: null,
        completed_at: null,
        version: 1,
      }
      disposals.unshift(created)
      return route.fulfill({ status: 201, json: created })
    }

    const detailMatch = /^\/api\/v1\/disposals\/([^/]+)$/.exec(url.pathname)
    if (detailMatch && method === 'GET') {
      const found = disposals.find((d) => d.id === detailMatch[1]) ?? disposals[0]
      return route.fulfill({ json: found })
    }

    const actionMatch = /^\/api\/v1\/disposals\/([^/]+)\/(submit|cancel)$/.exec(url.pathname)
    if (actionMatch && method === 'POST') {
      const [, id, action] = actionMatch
      const found = disposals.find((d) => d.id === id)
      if (!found) return route.fulfill({ status: 404, json: { error: 'not_found' } })
      found.version = Number(found.version) + 1
      if (action === 'submit') {
        found.status = 'DIAJUKAN'
        found.submitted_at = '2026-06-05T08:00:00Z'
      } else if (action === 'cancel') {
        found.status = 'DIBATALKAN'
      }
      return route.fulfill({ json: found })
    }

    if (url.pathname === '/api/v1/assets' && method === 'GET') {
      return route.fulfill({
        json: {
          items: [
            {
              id: 'ast-1',
              asset_code: 'AC-002',
              name: 'AC Split Daikin 2 PK',
              category: { id: 'cat-1', name: 'HVAC' },
              company_id: 'comp-1',
              site: { id: 'site-1', name: 'Cabang Surabaya' },
              location: { id: 'loc-1', name: 'Ruang Rapat 2' },
              department: { id: 'dept-1', name: 'Operasional' },
              status: 'AKTIF',
              is_tool: false,
              acquired_at: null,
              custom_fields: {},
              version: 1,
              component_count: 2,
              created_at: '2026-01-01T00:00:00Z',
              updated_at: '2026-01-01T00:00:00Z',
            },
          ],
          total: 1,
          limit: 100,
          offset: 0,
        },
      })
    }

    return route.fulfill({ json: { items: [], total: 0 } })
  })
}

test.describe('Asset disposals — Desktop', () => {
  test('list -> create disposal -> submit', async ({ page }) => {
    await mockLogin(page)
    await setupDisposalsApi(page)
    await signIn(page, '/disposal')

    await expect(page.getByRole('heading', { name: 'Penghapusan Aset (Disposal)' })).toBeVisible()
    await expect(page.getByTestId('disposal-danger-banner')).toBeVisible()
    await expect(page.getByText('DSP-2026-009')).toBeVisible()
    await expect(page.getByTestId('kpi-pending')).toHaveText('1')
    await expect(page.getByText('Rp 12.500.000')).toBeVisible()

    // Create a new disposal request
    await page.getByRole('button', { name: 'Ajukan Penghapusan' }).click()
    const createDialog = page.getByRole('dialog', { name: 'Ajukan Penghapusan Aset' })
    await expect(createDialog).toBeVisible()

    await createDialog.getByLabel(/Aset Target/i).click()
    await page.getByRole('option', { name: /AC Split Daikin 2 PK/i }).click()

    // Component action selector appears for asset with components
    await expect(createDialog.getByLabel(/Penanganan Komponen/i)).toBeVisible()
    await createDialog.getByLabel(/Penanganan Komponen/i).click()
    await page.getByRole('option', { name: /Lepas komponen menjadi Idle/i }).click()

    await createDialog.getByLabel(/Metode Penghapusan/i).click()
    await page.getByRole('option', { name: 'Dijual' }).click()

    await createDialog.getByLabel(/Nilai Penjualan/i).fill('2000000')
    await createDialog.getByLabel(/Pembeli/i).fill('CV Lelang Mandiri')
    await createDialog.getByLabel(/Alasan Penghapusan/i).fill('Unit rusak berat, dijual lelang')
    await createDialog.getByRole('button', { name: 'Simpan Draf Penghapusan' }).click()

    // After create, detail modal opens for the new draft -> submit for approval
    const detailDialog = page.getByRole('dialog')
    await expect(detailDialog.getByTestId('disposal-stepper')).toBeVisible()
    await detailDialog.getByRole('button', { name: 'Ajukan Approval' }).click()
    await expect(detailDialog.getByText('Menunggu Approval').first()).toBeVisible()
  })
})

test.describe('Asset disposals — Mobile 390x844', () => {
  test.use({
    viewport: { width: 390, height: 844 },
    isMobile: true,
    hasTouch: true,
    deviceScaleFactor: 2,
  })

  test('renders mobile cards and detail stepper without horizontal overflow', async ({ page }) => {
    await mockLogin(page)
    await setupDisposalsApi(page)
    await signIn(page, '/disposal')

    await expect(page.getByTestId('disposals-mobile-list')).toBeVisible()
    await expect(page.getByRole('table')).toHaveCount(0)

    const listOverflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    )
    expect(listOverflow).toBeLessThanOrEqual(0)

    const detailBtn = page.getByRole('button', { name: 'Detail DSP-2026-009' })
    const box = await detailBtn.boundingBox()
    expect(box!.height).toBeGreaterThanOrEqual(44)

    await detailBtn.click()
    const detailDialog = page.getByRole('dialog')
    await expect(detailDialog).toBeVisible()
    await expect(detailDialog.getByTestId('disposal-stepper')).toBeVisible()

    const dialogOverflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    )
    expect(dialogOverflow).toBeLessThanOrEqual(0)
  })
})
