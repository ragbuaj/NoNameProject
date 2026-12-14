import { expect, test, type Page } from '@playwright/test'

import { mockLogin, signIn } from './support.ts'

async function setupStocktakesApi(page: Page) {
  const sessions: Array<Record<string, unknown>> = [
    {
      id: 'st-1',
      session_no: 'SO-2026-001',
      title: 'Opname Gudang Utama',
      company_id: 'comp-1',
      site_id: 'site-1',
      site_code: 'HQ',
      site_name: 'Kantor Pusat',
      location_id: null,
      location_name: '',
      category_id: null,
      category_name: '',
      status: 'BERJALAN',
      period_start: '2026-06-01',
      period_end: '2026-06-15',
      notes: 'Audit rutin semester I',
      expected_count: 10,
      counted_count: 1,
      registered_count: 1,
      unregistered_count: 0,
      assignee_count: 1,
      current_approval_request_id: null,
      created_by: 'user-1',
      created_by_name: 'Agus Salim',
      started_at: '2026-06-01T08:00:00Z',
      reconciliation_started_at: null,
      completed_at: null,
      version: 2,
      created_at: '2026-06-01T07:00:00Z',
      updated_at: '2026-06-01T08:00:00Z',
      assignees: [
        {
          id: 'asg-1',
          user_id: 'user-1',
          display_name: 'Agus Salim',
          email: 'agus@example.test',
          created_at: '2026-06-01T07:00:00Z',
        },
      ],
    },
  ]

  const countsBySession = new Map<string, Array<Record<string, unknown>>>([
    [
      'st-1',
      [
        {
          id: 'cnt-1',
          stocktake_id: 'st-1',
          idempotency_key: 'seed-key-1',
          scanned_code: 'AST-0001',
          asset_id: 'ast-1',
          asset_code: 'AST-0001',
          asset_name: 'Pompa air utama',
          asset_status: 'AKTIF',
          asset_site_id: 'site-1',
          asset_location_id: 'loc-1',
          asset_location_name: 'Gudang 1',
          observed_location_id: 'loc-1',
          observed_location_name: 'Gudang 1',
          observed_condition_id: null,
          observed_condition_code: '',
          observed_condition_name: '',
          scan_method: 'QR',
          scanned_at: '2026-06-01T09:00:00Z',
          synced_at: '2026-06-01T09:00:02Z',
          counted_by: 'user-1',
          counted_by_name: 'Agus Salim',
          notes: '',
        },
      ],
    ],
  ])

  const seenIdempotencyKeys = new Map<string, string>()

  const reconciliationsBySession = new Map<string, Array<Record<string, unknown>>>([
    [
      'st-1',
      [
        {
          id: 'rec-matched',
          stocktake_id: 'st-1',
          asset_id: 'ast-1',
          asset_code: 'AST-0001',
          asset_name: 'Pompa air utama',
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
          created_at: '2026-06-02T10:00:00Z',
          updated_at: '2026-06-02T10:00:00Z',
        },
        {
          id: 'rec-moved',
          stocktake_id: 'st-1',
          asset_id: 'ast-2',
          asset_code: 'AST-0002',
          asset_name: 'Genset 100 kVA',
          asset_status: 'AKTIF',
          count_id: 'cnt-2',
          scanned_code: 'AST-0002',
          finding_type: 'PINDAH_LOKASI',
          expected_location_id: 'loc-1',
          expected_location_name: 'Gudang 1',
          observed_location_id: 'loc-2',
          observed_location_name: 'Ruang Panel',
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
          created_at: '2026-06-02T10:00:00Z',
          updated_at: '2026-06-02T10:00:00Z',
        },
        {
          id: 'rec-missing',
          stocktake_id: 'st-1',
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
          created_at: '2026-06-02T10:00:00Z',
          updated_at: '2026-06-02T10:00:00Z',
        },
        {
          id: 'rec-unreg',
          stocktake_id: 'st-1',
          asset_id: null,
          asset_code: '',
          asset_name: '',
          asset_status: '',
          count_id: 'cnt-3',
          scanned_code: 'UNREG-77',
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
          created_at: '2026-06-02T10:00:00Z',
          updated_at: '2026-06-02T10:00:00Z',
        },
        {
          id: 'rec-cond',
          stocktake_id: 'st-1',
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
          created_at: '2026-06-02T10:00:00Z',
          updated_at: '2026-06-02T10:00:00Z',
        },
      ],
    ],
  ])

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
          permissions: ['stocktake.manage', 'stocktake.count', 'asset.read', 'org.read'],
          tenant_wide: ['stocktake.manage', 'stocktake.count', 'org.read'],
        },
      })
    }

    if (url.pathname === '/api/v1/companies' && method === 'GET') {
      return route.fulfill({
        json: {
          items: [{ id: 'comp-1', code: 'PT-A', name: 'PT A', is_active: true, version: 1 }],
        },
      })
    }

    if (url.pathname === '/api/v1/sites' && method === 'GET') {
      return route.fulfill({
        json: {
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
        },
      })
    }

    if (url.pathname === '/api/v1/locations' && method === 'GET') {
      return route.fulfill({
        json: {
          items: [
            {
              id: 'loc-1',
              site_id: 'site-1',
              parent_location_id: null,
              type: 'GUDANG',
              warehouse_location_id: 'loc-1',
              code: 'GD-1',
              name: 'Gudang 1',
              is_active: true,
              version: 1,
            },
          ],
        },
      })
    }

    if (url.pathname === '/api/v1/stocktakes' && method === 'GET') {
      const statusParam = url.searchParams.get('status')
      const filtered = statusParam ? sessions.filter((s) => s.status === statusParam) : sessions
      return route.fulfill({
        json: {
          items: filtered,
          total: filtered.length,
          summary: {
            total_draft: sessions.filter((s) => s.status === 'DRAFT').length,
            total_running: sessions.filter((s) => s.status === 'BERJALAN').length,
            total_reconciling: sessions.filter((s) => s.status === 'REKONSILIASI').length,
            total_completed: sessions.filter((s) => s.status === 'SELESAI').length,
          },
        },
      })
    }

    if (url.pathname === '/api/v1/stocktakes' && method === 'POST') {
      const body = req.postDataJSON() as Record<string, unknown>
      const created = {
        ...structuredClone(sessions[0]),
        id: `st-${sessions.length + 1}`,
        session_no: `SO-2026-00${sessions.length + 1}`,
        title: body.title,
        status: 'DRAFT',
        period_start: body.period_start,
        period_end: body.period_end,
        notes: body.notes ?? '',
        counted_count: 0,
        registered_count: 0,
        unregistered_count: 0,
        started_at: null,
        version: 1,
        assignees: [],
      }
      sessions.unshift(created)
      countsBySession.set(String(created.id), [])
      return route.fulfill({ status: 201, json: created })
    }

    const detailMatch = /^\/api\/v1\/stocktakes\/([^/]+)$/.exec(url.pathname)
    if (detailMatch && method === 'GET') {
      const found = sessions.find((s) => s.id === detailMatch[1]) ?? sessions[0]
      return route.fulfill({ json: found })
    }

    const startMatch = /^\/api\/v1\/stocktakes\/([^/]+)\/start$/.exec(url.pathname)
    if (startMatch && method === 'POST') {
      const found = sessions.find((s) => s.id === startMatch[1])
      if (!found) return route.fulfill({ status: 404, json: { error: 'not_found' } })
      found.status = 'BERJALAN'
      found.version = Number(found.version) + 1
      found.started_at = '2026-06-02T08:00:00Z'
      return route.fulfill({ json: found })
    }

    const reconcileMatch = /^\/api\/v1\/stocktakes\/([^/]+)\/reconcile$/.exec(url.pathname)
    if (reconcileMatch && method === 'POST') {
      const found = sessions.find((s) => s.id === reconcileMatch[1])
      if (!found) return route.fulfill({ status: 404, json: { error: 'not_found' } })
      found.status = 'REKONSILIASI'
      found.version = Number(found.version) + 1
      found.reconciliation_started_at = '2026-06-02T10:00:00Z'
      return route.fulfill({ json: found })
    }

    const listRecMatch = /^\/api\/v1\/stocktakes\/([^/]+)\/reconciliations$/.exec(url.pathname)
    if (listRecMatch && method === 'GET') {
      const all = reconciliationsBySession.get(listRecMatch[1]) ?? []
      const ftParam = url.searchParams.get('finding_type')
      const filtered = ftParam ? all.filter((r) => r.finding_type === ftParam) : all
      const countBy = (ft: string) => all.filter((r) => r.finding_type === ft).length
      return route.fulfill({
        json: {
          items: filtered,
          total: filtered.length,
          summary: {
            total_matched: countBy('SESUAI'),
            total_moved: countBy('PINDAH_LOKASI'),
            total_missing: countBy('TIDAK_DITEMUKAN'),
            total_unregistered: countBy('TIDAK_TERDAFTAR'),
            total_condition_diff: countBy('KONDISI_BERBEDA'),
            total_actionable: all.filter(
              (r) => r.proposed_action !== 'NONE' && r.proposed_action !== 'IGNORE',
            ).length,
          },
        },
      })
    }

    const patchRecMatch = /^\/api\/v1\/stocktakes\/([^/]+)\/reconciliations\/([^/]+)$/.exec(
      url.pathname,
    )
    if (patchRecMatch && method === 'PATCH') {
      const [, sessionId, recId] = patchRecMatch
      const list = reconciliationsBySession.get(sessionId) ?? []
      const item = list.find((r) => r.id === recId)
      if (!item) return route.fulfill({ status: 404, json: { error: 'not_found' } })
      const body = req.postDataJSON() as Record<string, unknown>
      item.proposed_action = body.proposed_action
      item.resolution_notes = body.resolution_notes ?? ''
      item.proposed_payload = body.proposed_payload ?? {}
      item.updated_at = '2026-06-02T10:15:00Z'
      return route.fulfill({ json: item })
    }

    const submitApprovalMatch = /^\/api\/v1\/stocktakes\/([^/]+)\/submit-approval$/.exec(
      url.pathname,
    )
    if (submitApprovalMatch && method === 'POST') {
      const found = sessions.find((s) => s.id === submitApprovalMatch[1])
      if (!found) return route.fulfill({ status: 404, json: { error: 'not_found' } })
      found.status = 'MENUNGGU_APPROVAL'
      found.version = Number(found.version) + 1
      found.current_approval_request_id = 'apr-1'
      return route.fulfill({ json: found })
    }

    const countsMatch = /^\/api\/v1\/stocktakes\/([^/]+)\/counts$/.exec(url.pathname)
    if (countsMatch && method === 'GET') {
      const list = countsBySession.get(countsMatch[1]) ?? []
      return route.fulfill({ json: { items: list, total: list.length } })
    }

    const batchMatch = /^\/api\/v1\/stocktakes\/([^/]+)\/counts\/batch$/.exec(url.pathname)
    if (batchMatch && method === 'POST') {
      const sessionId = batchMatch[1]
      const body = req.postDataJSON() as {
        items: Array<{ idempotency_key: string; scanned_code: string; scan_method: string; scanned_at: string }>
      }
      let accepted = 0
      let duplicate = 0
      const results = body.items.map((item) => {
        const existingId = seenIdempotencyKeys.get(item.idempotency_key)
        const isRegistered = item.scanned_code.startsWith('AST-')
        if (existingId) {
          duplicate += 1
          return {
            idempotency_key: item.idempotency_key,
            count_id: existingId,
            outcome: 'DUPLICATE',
            asset_id: isRegistered ? 'ast-2' : null,
            asset_code: item.scanned_code,
            asset_name: isRegistered ? 'Genset 100 kVA' : '',
            registered: isRegistered,
          }
        }
        accepted += 1
        const newId = `cnt-${seenIdempotencyKeys.size + 10}`
        seenIdempotencyKeys.set(item.idempotency_key, newId)
        const list = countsBySession.get(sessionId) ?? []
        list.unshift({
          id: newId,
          stocktake_id: sessionId,
          idempotency_key: item.idempotency_key,
          scanned_code: item.scanned_code,
          asset_id: isRegistered ? 'ast-2' : null,
          asset_code: item.scanned_code,
          asset_name: isRegistered ? 'Genset 100 kVA' : '',
          asset_status: 'AKTIF',
          asset_site_id: 'site-1',
          asset_location_id: null,
          asset_location_name: '',
          observed_location_id: null,
          observed_location_name: '',
          observed_condition_id: null,
          observed_condition_code: '',
          observed_condition_name: '',
          scan_method: item.scan_method,
          scanned_at: item.scanned_at,
          synced_at: new Date().toISOString(),
          counted_by: 'user-1',
          counted_by_name: 'Agus Salim',
          notes: '',
        })
        countsBySession.set(sessionId, list)
        return {
          idempotency_key: item.idempotency_key,
          count_id: newId,
          outcome: 'ACCEPTED',
          asset_id: isRegistered ? 'ast-2' : null,
          asset_code: item.scanned_code,
          asset_name: isRegistered ? 'Genset 100 kVA' : '',
          registered: isRegistered,
        }
      })

      return route.fulfill({
        json: {
          items: results,
          accepted_count: accepted,
          duplicate_count: duplicate,
        },
      })
    }

    return route.fulfill({ json: { items: [], total: 0 } })
  })
}

test.describe('Stock opname — Desktop', () => {
  test('create session -> start session -> view counts in detail modal', async ({ page }) => {
    await mockLogin(page)
    await setupStocktakesApi(page)
    await signIn(page, '/opname')

    await expect(page.getByRole('heading', { name: 'Stock Opname' })).toBeVisible()
    await expect(page.getByText('SO-2026-001')).toBeVisible()
    await expect(page.getByTestId('kpi-running')).toHaveText('1')

    // Create a new DRAFT session
    await page.getByRole('button', { name: 'Buat Sesi Opname' }).click()
    const createDialog = page.getByRole('dialog', { name: 'Buat Sesi Stock Opname' })
    await expect(createDialog).toBeVisible()

    await createDialog.getByLabel(/Judul Sesi/i).fill('Opname Q3 Kantor Pusat')
    await createDialog.getByLabel(/^Site/i).click()
    await page.getByRole('option', { name: /HQ · Kantor Pusat/i }).click()

    await createDialog.getByLabel(/Tanggal Mulai/i).click()
    await page.getByRole('button', { name: 'Hari ini' }).first().click()
    await createDialog.getByLabel(/Tanggal Selesai/i).click()
    await page.getByRole('button', { name: 'Hari ini' }).last().click()

    await createDialog.getByRole('button', { name: 'Simpan Draf Sesi' }).click()

    // Detail modal opens automatically -> start the session
    const detailDialog = page.getByRole('dialog')
    await expect(detailDialog.getByTestId('stocktake-stepper')).toBeVisible()
    await detailDialog.getByRole('button', { name: 'Mulai Sesi' }).click()
    await expect(detailDialog.getByRole('link', { name: 'Buka Scanner QR' })).toBeVisible()
    await detailDialog.getByRole('button', { name: 'Tutup' }).first().click()

    // Open SO-2026-001 detail to inspect scanned counts
    await page.getByRole('button', { name: 'Detail SO-2026-001' }).click()
    const runningDialog = page.getByRole('dialog')
    await expect(runningDialog.getByTestId('detail-counts-list')).toContainText('AST-0001')
  })

  test('reconcile BERJALAN session -> inspect 5 findings -> edit proposal -> submit for approval', async ({
    page,
  }) => {
    await mockLogin(page)
    await setupStocktakesApi(page)
    await signIn(page, '/opname')

    await expect(page.getByText('SO-2026-001')).toBeVisible()
    await page.getByRole('button', { name: 'Detail SO-2026-001' }).click()

    const dialog = page.getByRole('dialog')
    await expect(dialog.getByRole('button', { name: 'Mulai Rekonsiliasi' })).toBeVisible()

    // Start reconciliation
    await dialog.getByRole('button', { name: 'Mulai Rekonsiliasi' }).click()

    // Verify ADR-0012 banner and all 5 finding summary pills
    await expect(dialog.getByTestId('reconciliation-adr-notice')).toContainText(
      /setelah approval disetujui/i,
    )
    await expect(dialog.getByTestId('finding-filter-SESUAI')).toContainText('Sesuai')
    await expect(dialog.getByTestId('finding-filter-PINDAH_LOKASI')).toContainText('Pindah Lokasi')
    await expect(dialog.getByTestId('finding-filter-TIDAK_DITEMUKAN')).toContainText(
      'Tidak Ditemukan',
    )
    await expect(dialog.getByTestId('finding-filter-TIDAK_TERDAFTAR')).toContainText(
      'Tidak Terdaftar',
    )
    await expect(dialog.getByTestId('finding-filter-KONDISI_BERBEDA')).toContainText(
      'Kondisi Berbeda',
    )

    // Update KONDISI_BERBEDA proposal to Buat laporan kerusakan
    const condRow = dialog.getByTestId('reconciliation-item-rec-cond')
    await condRow.getByRole('button', { name: 'Ubah Usulan' }).click()
    const editor = condRow.getByTestId('reconciliation-editor-rec-cond')
    await editor.getByLabel(/Usulan tindakan/i).click()
    await page.getByRole('option', { name: 'Buat laporan kerusakan' }).click()
    await editor.getByLabel(/Catatan Penyelesaian/i).fill('Segera jadwalkan perbaikan panel')
    await editor.getByRole('button', { name: 'Simpan Usulan' }).click()
    await expect(condRow).toContainText('Buat laporan kerusakan')

    // Submit for approval -> transitions to Menunggu Approval
    await dialog.getByRole('button', { name: 'Ajukan Approval' }).click()
    await expect(dialog).toContainText('Menunggu Approval')
    await expect(dialog.getByRole('link', { name: 'Lihat di Kotak Approval' })).toBeVisible()
  })
})

test.describe('Stock opname QR scanner — Mobile 390x844', () => {
  test.use({
    viewport: { width: 390, height: 844 },
    isMobile: true,
    hasTouch: true,
    deviceScaleFactor: 2,
  })

  test('offline scan queues locally and syncs automatically on reconnect without overflow', async ({
    page,
    context,
  }) => {
    await mockLogin(page)
    await setupStocktakesApi(page)
    await signIn(page, '/scan')

    await expect(page.getByTestId('scan-status-bar')).toBeVisible()
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    )
    expect(overflow).toBeLessThanOrEqual(0)

    const submitBtn = page.getByRole('button', { name: 'Catat Scan' })
    const box = await submitBtn.boundingBox()
    expect(box!.height).toBeGreaterThanOrEqual(44)

    // Switch offline and record a scan
    await context.setOffline(true)
    await expect(page.getByTestId('scan-connectivity-pill')).toContainText('Offline')

    await page.getByLabel(/Kode Aset \/ URL QR/i).fill('AST-0002')
    await submitBtn.click()

    await expect(page.getByTestId('scan-queue-badge')).toContainText('1 antrean')
    await expect(page.getByTestId('scan-queue-list')).toContainText('AST-0002')

    // Reconnect and verify automatic batch sync clears queue
    await context.setOffline(false)
    await expect(page.getByTestId('scan-queue-badge')).toContainText('0 antrean')
    await expect(page.getByTestId('scan-recent-list')).toContainText('Genset 100 kVA')
  })
})
