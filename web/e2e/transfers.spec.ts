import { expect, test, type Page } from '@playwright/test'

import { mockLogin, signIn } from './support.ts'

async function setupTransfersApi(page: Page) {
  const transfers: Array<Record<string, unknown>> = [
    {
      id: 'tr-1',
      transfer_no: 'MUT-2026-018',
      company_id: 'comp-1',
      from_site_id: 'site-1',
      from_site_code: 'HQ',
      from_site_name: 'Kantor Pusat',
      to_site_id: 'site-2',
      to_site_code: 'SBY',
      to_site_name: 'Cabang Surabaya',
      to_location_id: 'loc-2',
      to_location_name: 'Ruang Genset',
      to_department_id: 'dept-2',
      to_department_name: 'Fasilitas Cabang',
      to_custodian_employee_id: 'emp-2',
      to_custodian_name: 'Dedi Pratama',
      department_id: 'dept-1',
      department_name: 'Operasional',
      status: 'DISETUJUI',
      reason: 'Cadangan daya operasional Cabang Surabaya',
      shipping_ref: '',
      handover_notes: '',
      current_approval_request_id: null,
      requested_by: 'user-1',
      requested_by_name: 'Agus Salim',
      submitted_at: '2026-06-01T08:00:00Z',
      approved_at: '2026-06-01T10:00:00Z',
      shipped_at: null,
      shipped_by: null,
      shipped_by_name: '',
      received_at: null,
      received_by: null,
      received_by_name: '',
      line_count: 1,
      version: 2,
      created_at: '2026-06-01T08:00:00Z',
      updated_at: '2026-06-01T10:00:00Z',
      lines: [
        {
          id: 'ln-1',
          transfer_id: 'tr-1',
          asset_id: 'ast-1',
          asset_code: 'GS-004',
          asset_name: 'Genset Perkins 100 kVA',
          asset_status: 'AKTIF',
          component_count: 2,
          from_location_id: 'loc-1',
          from_location_name: 'Gudang Teknik',
          from_department_id: 'dept-1',
          from_department_name: 'Operasional',
          from_custodian_employee_id: 'emp-1',
          from_custodian_name: 'Agus Salim',
          shipped_condition_id: null,
          shipped_condition_name: '',
          received_condition_id: null,
          received_condition_name: '',
          notes: '',
          created_at: '2026-06-01T08:00:00Z',
        },
      ],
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
          permissions: ['asset.read', 'asset.manage', 'asset.transfer.request'],
          tenant_wide: ['asset.manage', 'asset.transfer.request'],
        },
      })
    }

    if (url.pathname === '/api/v1/transfers' && method === 'GET') {
      return route.fulfill({
        json: {
          summary: {
            total_draft: transfers.filter((t) => t.status === 'DRAFT').length,
            total_pending: transfers.filter((t) => t.status === 'DIAJUKAN').length,
            total_approved: transfers.filter((t) => t.status === 'DISETUJUI').length,
            total_in_transit: transfers.filter((t) => t.status === 'DALAM_PERJALANAN').length,
            total_received: transfers.filter((t) => t.status === 'DITERIMA').length,
          },
          items: transfers,
          total: transfers.length,
          limit: 25,
          offset: 0,
        },
      })
    }

    if (url.pathname === '/api/v1/transfers' && method === 'POST') {
      const body = req.postDataJSON() as Record<string, unknown>
      const created = {
        ...structuredClone(transfers[0]),
        id: `tr-${transfers.length + 1}`,
        transfer_no: `MUT-2026-0${19 + transfers.length}`,
        status: 'DRAFT',
        reason: body.reason,
        submitted_at: null,
        approved_at: null,
        version: 1,
      }
      transfers.unshift(created)
      return route.fulfill({ status: 201, json: created })
    }

    const detailMatch = /^\/api\/v1\/transfers\/([^/]+)$/.exec(url.pathname)
    if (detailMatch && method === 'GET') {
      const found = transfers.find((t) => t.id === detailMatch[1]) ?? transfers[0]
      return route.fulfill({ json: found })
    }

    const actionMatch = /^\/api\/v1\/transfers\/([^/]+)\/(submit|ship|receive|cancel)$/.exec(
      url.pathname,
    )
    if (actionMatch && method === 'POST') {
      const [, id, action] = actionMatch
      const found = transfers.find((t) => t.id === id)
      if (!found) return route.fulfill({ status: 404, json: { error: 'not_found' } })
      const body = req.postDataJSON() as Record<string, unknown>
      found.version = Number(found.version) + 1
      if (action === 'submit') {
        found.status = 'DIAJUKAN'
        found.submitted_at = '2026-06-05T08:00:00Z'
      } else if (action === 'ship') {
        found.status = 'DALAM_PERJALANAN'
        found.shipping_ref = (body.shipping_ref as string) || ''
        found.shipped_at = '2026-06-05T09:00:00Z'
        found.shipped_by_name = 'Agus Salim'
      } else if (action === 'receive') {
        found.status = 'DITERIMA'
        found.handover_notes = (body.handover_notes as string) || ''
        found.received_at = '2026-06-05T10:00:00Z'
        found.received_by_name = 'Dedi Pratama'
      } else if (action === 'cancel') {
        found.status = 'DIBATALKAN'
      }
      return route.fulfill({ json: found })
    }

    if (url.pathname === '/api/v1/companies' && method === 'GET') {
      return route.fulfill({
        json: {
          items: [{ id: 'comp-1', code: 'PT', name: 'PT Nusantara', is_active: true, version: 1 }],
        },
      })
    }

    if (url.pathname === '/api/v1/sites' && method === 'GET') {
      return route.fulfill({
        json: {
          items: [
            { id: 'site-1', company_id: 'comp-1', parent_site_id: null, code: 'HQ', name: 'Kantor Pusat', is_active: true, version: 1 },
            { id: 'site-2', company_id: 'comp-1', parent_site_id: 'site-1', code: 'SBY', name: 'Cabang Surabaya', is_active: true, version: 1 },
          ],
        },
      })
    }

    if (url.pathname === '/api/v1/departments' && method === 'GET') {
      return route.fulfill({
        json: {
          items: [{ id: 'dept-2', company_id: 'comp-1', code: 'FAS', name: 'Fasilitas Cabang', is_active: true, version: 1 }],
        },
      })
    }

    if (url.pathname === '/api/v1/employees' && method === 'GET') {
      return route.fulfill({
        json: {
          items: [{ id: 'emp-2', company_id: 'comp-1', site_id: 'site-2', department_id: 'dept-2', employee_no: 'EMP-02', name: 'Dedi Pratama', position: 'Kepala Cabang', is_active: true, user: null, version: 1 }],
          next_cursor: null,
        },
      })
    }

    if (url.pathname === '/api/v1/locations' && method === 'GET') {
      return route.fulfill({
        json: {
          items: [{ id: 'loc-2', site_id: 'site-2', parent_location_id: null, type: 'RUANGAN', warehouse_location_id: null, code: 'RG-01', name: 'Ruang Genset', is_active: true, version: 1 }],
        },
      })
    }

    if (url.pathname === '/api/v1/assets' && method === 'GET') {
      return route.fulfill({
        json: {
          items: [
            {
              id: 'ast-1',
              asset_code: 'GS-004',
              name: 'Genset Perkins 100 kVA',
              category: { id: 'cat-1', name: 'Genset' },
              company_id: 'comp-1',
              site: { id: 'site-1', name: 'Kantor Pusat' },
              location: { id: 'loc-1', name: 'Gudang Teknik' },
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

    if (url.pathname === '/api/v1/asset-conditions' && method === 'GET') {
      return route.fulfill({
        json: {
          items: [{ id: 'cond-1', code: 'BAIK', name: 'Baik', severity: 1, is_active: true, version: 1 }],
        },
      })
    }

    return route.fulfill({ json: { items: [], total: 0 } })
  })
}

test.describe('Asset transfers — Desktop', () => {
  test('list -> create transfer -> submit -> ship -> receive', async ({ page }) => {
    await mockLogin(page)
    await setupTransfersApi(page)
    await signIn(page, '/mutasi')

    await expect(page.getByRole('heading', { name: 'Mutasi Aset Antar Site' })).toBeVisible()
    await expect(page.getByText('MUT-2026-018')).toBeVisible()
    await expect(page.getByTestId('kpi-approved')).toHaveText('1')

    // Create a new transfer request
    await page.getByRole('button', { name: 'Buat Permintaan Mutasi' }).click()
    const createDialog = page.getByRole('dialog', { name: 'Buat Permintaan Mutasi Aset' })
    await expect(createDialog).toBeVisible()

    await createDialog.getByLabel(/Site Asal/i).click()
    await page.getByRole('option', { name: /Kantor Pusat/i }).click()

    await expect(createDialog.getByText('Genset Perkins 100 kVA')).toBeVisible()
    await createDialog.getByRole('checkbox').check()

    await createDialog.getByLabel(/Site Tujuan/i).click()
    await page.getByRole('option', { name: /Cabang Surabaya/i }).click()

    await createDialog.getByLabel(/Lokasi Tujuan/i).click()
    await page.getByRole('option', { name: /Ruang Genset/i }).click()

    await createDialog.getByLabel(/Alasan Mutasi/i).fill('Kebutuhan operasional cabang')
    await createDialog.getByRole('button', { name: 'Simpan Draf Mutasi' }).click()

    // After create, detail modal opens for the new draft -> submit for approval
    const detailDialog = page.getByRole('dialog')
    await expect(detailDialog.getByTestId('transfer-stepper')).toBeVisible()
    await detailDialog.getByRole('button', { name: 'Ajukan Approval' }).click()
    await expect(detailDialog.getByText('Diajukan').first()).toBeVisible()
    await detailDialog.getByRole('button', { name: 'Tutup' }).first().click()

    // Open the approved transfer -> Ship -> Receive
    await page.getByRole('button', { name: 'Detail MUT-2026-018' }).click()
    await expect(detailDialog.getByTestId('transfer-route-card')).toBeVisible()

    await detailDialog.getByRole('button', { name: 'Kirim Aset' }).click()
    await detailDialog.getByLabel(/No\. Surat Jalan/i).fill('SJ-2026-0411')
    await detailDialog.getByRole('button', { name: 'Konfirmasi Pengiriman' }).click()
    await expect(detailDialog.getByText('SJ-2026-0411')).toBeVisible()

    await detailDialog.getByRole('button', { name: 'Konfirmasi Diterima' }).click()
    await detailDialog
      .getByLabel(/Catatan Serah Terima/i)
      .fill('Diterima lengkap di Ruang Genset')
    await detailDialog.getByRole('button', { name: 'Konfirmasi Serah Terima' }).click()
    await expect(detailDialog.getByText('Diterima lengkap di Ruang Genset')).toBeVisible()
  })
})

test.describe('Asset transfers — Mobile 390x844', () => {
  test.use({
    viewport: { width: 390, height: 844 },
    isMobile: true,
    hasTouch: true,
    deviceScaleFactor: 2,
  })

  test('renders mobile cards and detail modal without horizontal overflow', async ({ page }) => {
    await mockLogin(page)
    await setupTransfersApi(page)
    await signIn(page, '/mutasi')

    await expect(page.getByTestId('transfers-mobile-list')).toBeVisible()
    await expect(page.getByRole('table')).toHaveCount(0)

    const listOverflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    )
    expect(listOverflow).toBeLessThanOrEqual(0)

    const detailBtn = page.getByRole('button', { name: 'Detail MUT-2026-018' })
    const box = await detailBtn.boundingBox()
    expect(box!.height).toBeGreaterThanOrEqual(44)

    await detailBtn.click()
    const detailDialog = page.getByRole('dialog')
    await expect(detailDialog).toBeVisible()
    await expect(detailDialog.getByTestId('transfer-stepper')).toBeVisible()

    const dialogOverflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    )
    expect(dialogOverflow).toBeLessThanOrEqual(0)
  })
})
