import { expect, test } from '@playwright/test'

import { mockLogin, signIn } from './support.ts'

test.describe('Tool reservations & loans — Desktop', () => {
  test('Alat Dipinjam tab -> reserve tool on WO -> checkout -> return', async ({ page }) => {
    await mockLogin(page)

    const toolAsset = {
      id: 'tool-ast-1',
      asset_code: 'AU-007',
      name: 'Tang Ampere Fluke 376',
      category: { id: 'cat-tool', name: 'Alat Ukur' },
      company_id: 'co-1',
      site: { id: 's1', name: 'Pabrik A' },
      location: { id: 'loc-1', name: 'Gudang Alat' },
      department: { id: 'd1', name: 'Engineering' },
      status: 'AKTIF',
      is_tool: true,
      acquired_at: null,
      custom_fields: {},
      version: 1,
      component_count: 0,
      created_at: '2026-01-01T00:00:00Z',
      updated_at: '2026-01-01T00:00:00Z',
    }

    let woState = {
      id: 'wo-t1',
      wo_no: 'WO-2026-0201',
      work_request_id: null,
      asset_id: 'a1',
      asset_code: 'GS-001',
      asset_name: 'Genset Perkins 150 kVA',
      company_id: 'co-1',
      site_id: 's1',
      site_name: 'Pabrik A',
      department_id: 'd1',
      department_name: 'Engineering',
      title: 'Uji beban genset 250 jam',
      description: 'Pengukuran arus output tiap fasa.',
      wo_type: 'MAINTENANCE',
      priority: 'HIGH',
      is_emergency: false,
      emergency_reason: '',
      retroactive_approval_status: null,
      retroactive_submitted_at: null,
      retroactive_approved_at: null,
      status: 'DIKERJAKAN',
      executor_type: 'INTERNAL',
      assigned_employee_id: 'emp-1',
      assigned_employee_name: 'Hendra Wijaya',
      vendor_id: null,
      vendor_name: null,
      scheduled_start: '2026-06-20T00:00:00Z',
      scheduled_end: '2026-06-21T23:59:59Z',
      estimated_duration_minutes: 120,
      estimated_cost: '500000',
      approved_estimated_cost: '500000',
      current_approval_request_id: null,
      hold_reason: null,
      hold_timeout_hours: null,
      hold_due_at: null,
      hold_escalated_at: null,
      created_by: 'u-spv',
      created_by_name: 'Supervisor',
      version: 2,
      created_at: '2026-06-10T07:00:00Z',
      updated_at: '2026-06-10T08:00:00Z',
      allowed_transitions: ['DITUNDA', 'SELESAI'],
      tasks: [],
      parts: [],
      tools: [] as Array<Record<string, unknown>>,
      labor: [],
      photos: [],
      status_history: [],
    }

    const overdueLoan = {
      id: 'tl-overdue-1',
      work_order_id: 'wo-old',
      work_order_no: 'WO-2026-0152',
      work_order_title: 'Kalibrasi panel induk',
      work_order_status: 'DIKERJAKAN',
      site_id: 's1',
      site_name: 'Pabrik A',
      tool_name: 'Thermal Camera Flir E6',
      tool_asset_id: 'tool-ast-2',
      tool_asset_code: 'AU-009',
      tool_asset_name: 'Thermal Camera Flir E6',
      planned_qty: 1,
      status: 'DIPINJAM',
      reserved_from: '2026-05-01T01:00:00Z',
      reserved_until: '2026-05-02T10:00:00Z',
      borrower_employee_id: 'emp-1',
      borrower_name: 'Hendra Wijaya',
      notes: '',
      is_overdue: true,
    }

    await page.route('**/healthz', (r) => r.fulfill({ json: {} }))
    await page.route('**/readyz', (r) => r.fulfill({ json: {} }))
    await page.route('**/api/v1/**', async (route) => {
      const req = route.request()
      const url = new URL(req.url())
      const method = req.method()

      if (url.pathname === '/api/v1/me') {
        return route.fulfill({
          json: { id: 'user-1', tenant_id: 'tenant-1', display_name: 'Supervisor', email: 'spv@example.test' },
        })
      }
      if (url.pathname === '/api/v1/me/permissions') {
        return route.fulfill({
          json: { permissions: ['asset.read', 'wo.read', 'wo.create', 'wo.execute'], tenant_wide: [] },
        })
      }
      if (url.pathname === '/api/v1/assets' && method === 'GET') {
        return route.fulfill({ json: { items: [toolAsset], total: 1, limit: 100, offset: 0 } })
      }
      if (url.pathname === '/api/v1/employees' && method === 'GET') {
        return route.fulfill({
          json: {
            items: [
              {
                id: 'emp-1',
                company_id: 'co-1',
                site_id: 's1',
                department_id: 'd1',
                employee_no: 'EMP-001',
                name: 'Hendra Wijaya',
                position: 'Teknisi Senior',
                is_active: true,
                user: null,
                version: 1,
              },
            ],
            next_cursor: null,
          },
        })
      }
      if (url.pathname === '/api/v1/asset-conditions' && method === 'GET') {
        return route.fulfill({
          json: {
            items: [
              { id: 'cond-good', code: 'BAIK', name: 'Baik / Normal', severity: 10, is_active: true, version: 1 },
            ],
          },
        })
      }
      if (url.pathname === '/api/v1/work-orders/tools/loans' && method === 'GET') {
        return route.fulfill({
          json: {
            summary: { total_loaned: 1, total_overdue: 1, total_reserved: woState.tools.filter((t) => t.status === 'DIPESAN').length },
            items: [overdueLoan],
            total: 1,
          },
        })
      }
      if (url.pathname === '/api/v1/work-orders/tools/tool-ast-1/schedule' && method === 'GET') {
        return route.fulfill({ json: { tool_asset_id: 'tool-ast-1', items: [] } })
      }
      if (url.pathname === '/api/v1/work-orders' && method === 'GET') {
        return route.fulfill({ json: { items: [woState], total: 1 } })
      }
      if (url.pathname === `/api/v1/work-orders/${woState.id}` && method === 'GET') {
        return route.fulfill({ json: woState })
      }
      if (url.pathname === `/api/v1/work-orders/${woState.id}/tools/reserve` && method === 'POST') {
        const body = req.postDataJSON() as {
          tool_asset_id: string
          reserved_from: string
          reserved_until: string
          borrower_employee_id?: string | null
          notes?: string
        }
        const reserved = {
          id: 'tl-1',
          tool_name: 'Tang Ampere Fluke 376',
          tool_asset_id: body.tool_asset_id,
          tool_asset_code: 'AU-007',
          tool_asset_name: 'Tang Ampere Fluke 376',
          planned_qty: 1,
          status: 'DIPESAN',
          reserved_from: body.reserved_from,
          reserved_until: body.reserved_until,
          borrower_employee_id: body.borrower_employee_id ?? null,
          borrower_name: 'Hendra Wijaya',
          notes: body.notes ?? '',
        }
        woState = { ...woState, version: woState.version + 1, tools: [reserved] }
        return route.fulfill({ json: { tool: reserved, version: woState.version } })
      }
      if (url.pathname === `/api/v1/work-orders/${woState.id}/tools/tl-1/checkout` && method === 'POST') {
        const updated = { ...woState.tools[0], status: 'DIPINJAM' }
        woState = { ...woState, version: woState.version + 1, tools: [updated] }
        return route.fulfill({ json: { tool: updated, version: woState.version } })
      }
      if (url.pathname === `/api/v1/work-orders/${woState.id}/tools/tl-1/return` && method === 'POST') {
        const body = req.postDataJSON() as { return_condition_id?: string | null; return_notes?: string }
        const updated = {
          ...woState.tools[0],
          status: 'DIKEMBALIKAN',
          return_condition_id: body.return_condition_id ?? null,
          return_condition_name: body.return_condition_id ? 'Baik / Normal' : '',
          return_notes: body.return_notes ?? '',
        }
        woState = { ...woState, version: woState.version + 1, tools: [updated] }
        return route.fulfill({ json: { tool: updated, version: woState.version } })
      }

      return route.fulfill({ json: { items: [], total: 0 } })
    })

    // 1. Open /wo and inspect Alat Dipinjam tab
    await signIn(page, '/wo')
    await expect(page.getByRole('button', { name: 'WO-2026-0201' })).toBeVisible()

    await page.getByRole('tab', { name: 'Alat Dipinjam' }).click()
    await expect(page.getByText('Sedang Dipinjam')).toBeVisible()
    await expect(page.getByText('Terlambat Kembali')).toBeVisible()
    const loanTable = page.getByRole('table', { name: 'Daftar peminjaman dan reservasi alat' })
    await expect(loanTable.getByText('AU-009')).toBeVisible()
    await expect(loanTable.getByText('Terlambat', { exact: true })).toBeVisible()

    // 2. Switch back to Daftar Work Order -> open WO detail -> Part & Alat -> Reservasi Alat
    await page.getByRole('tab', { name: 'Daftar Work Order' }).click()
    await page.getByRole('button', { name: 'WO-2026-0201' }).click()

    const detailDialog = page.getByRole('dialog', { name: 'Detail Work Order' })
    await expect(detailDialog).toBeVisible()
    await detailDialog.getByRole('tab', { name: /Part & Alat/i }).click()
    await expect(detailDialog.getByText('Reservasi & Peminjaman Alat')).toBeVisible()

    await detailDialog.getByRole('button', { name: 'Reservasi Alat' }).click()
    const reserveDialog = page.getByRole('dialog', { name: 'Reservasi Alat Kerja' })
    await expect(reserveDialog).toBeVisible()

    await reserveDialog.getByRole('combobox', { name: /Aset Alat/i }).click()
    await page.getByRole('option', { name: /AU-007 · Tang Ampere Fluke 376/i }).click()
    await expect(reserveDialog.getByText('Bebas Bentrok')).toBeVisible()

    await reserveDialog.getByRole('button', { name: 'Simpan Reservasi' }).click()
    await expect(reserveDialog).toBeHidden()
    await expect(detailDialog.getByText('AU-007')).toBeVisible()
    await expect(detailDialog.getByText('Dipesan', { exact: true })).toBeVisible()

    // 3. Checkout reserved tool -> Dipinjam
    await detailDialog.getByRole('button', { name: 'Pinjamkan' }).click()
    await expect(detailDialog.getByText('Dipinjam', { exact: true })).toBeVisible()

    // 4. Return checked-out tool -> Dikembalikan
    await detailDialog.getByRole('button', { name: 'Kembalikan' }).click()
    const returnDialog = page.getByRole('dialog', { name: 'Kembalikan Alat Kerja' })
    await expect(returnDialog).toBeVisible()
    await returnDialog.getByRole('combobox', { name: /Kondisi saat kembali/i }).click()
    await page.getByRole('option', { name: /BAIK — Baik \/ Normal/i }).click()
    await returnDialog.getByLabel(/Catatan pengembalian/i).fill('Kondisi baik dan lengkap.')
    await returnDialog.getByRole('button', { name: 'Konfirmasi Pengembalian' }).click()

    await expect(returnDialog).toBeHidden()
    await expect(detailDialog.getByText('Dikembalikan', { exact: true })).toBeVisible()
  })
})

test.describe('Tool reservations & loans — Mobile (390x844)', () => {
  test.use({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true })

  test('checkout and return reserved tool inside WorkOrderExecuteView without horizontal overflow', async ({
    page,
  }) => {
    await mockLogin(page)

    let woState = {
      id: 'wo-m-tool',
      wo_no: 'WO-2026-0301',
      work_request_id: null,
      asset_id: 'a1',
      asset_code: 'AST-0001',
      asset_name: 'Pompa air utama',
      company_id: 'co-1',
      site_id: 's1',
      site_name: 'Pabrik A',
      department_id: 'd1',
      department_name: 'Produksi',
      title: 'Cek arus motor pompa air utama',
      description: 'Ukur arus dengan tang ampere.',
      wo_type: 'INSPECTION',
      priority: 'MEDIUM',
      is_emergency: false,
      emergency_reason: '',
      retroactive_approval_status: null,
      retroactive_submitted_at: null,
      retroactive_approved_at: null,
      status: 'DIKERJAKAN',
      executor_type: 'INTERNAL',
      assigned_employee_id: 'emp-1',
      assigned_employee_name: 'Alice Teknisi',
      vendor_id: null,
      vendor_name: null,
      scheduled_start: null,
      scheduled_end: null,
      estimated_duration_minutes: 60,
      estimated_cost: '100000',
      approved_estimated_cost: null,
      current_approval_request_id: null,
      hold_reason: null,
      hold_timeout_hours: null,
      hold_due_at: null,
      hold_escalated_at: null,
      failure_symptom_id: null,
      failure_cause_id: null,
      failure_action_id: null,
      post_work_condition_id: null,
      completion_notes: '',
      started_at: '2026-06-10T08:00:00Z',
      completed_at: null,
      created_by: 'u-spv',
      created_by_name: 'Supervisor',
      version: 2,
      created_at: '2026-06-10T07:00:00Z',
      updated_at: '2026-06-10T08:00:00Z',
      allowed_transitions: ['DITUNDA', 'SELESAI'],
      tasks: [{ id: 't-1', seq: 1, title: 'Ukur arus tiap fasa', description: '', is_completed: false }],
      parts: [],
      tools: [
        {
          id: 'tl-m1',
          tool_name: 'Tang Ampere Fluke 376',
          tool_asset_id: 'tool-ast-1',
          tool_asset_code: 'AU-007',
          tool_asset_name: 'Tang Ampere Fluke 376',
          planned_qty: 1,
          status: 'DIPESAN',
          reserved_from: '2026-06-10T01:00:00Z',
          reserved_until: '2026-06-10T10:00:00Z',
          borrower_employee_id: 'emp-1',
          borrower_name: 'Alice Teknisi',
          notes: '',
        },
      ],
      labor: [],
      photos: [],
      status_history: [],
    }

    await page.route('**/healthz', (r) => r.fulfill({ json: {} }))
    await page.route('**/readyz', (r) => r.fulfill({ json: {} }))
    await page.route('**/api/v1/**', async (route) => {
      const req = route.request()
      const url = new URL(req.url())
      const method = req.method()

      if (url.pathname === '/api/v1/me') {
        return route.fulfill({
          json: { id: 'user-1', tenant_id: 'tenant-1', display_name: 'Alice Teknisi', email: 'alice@example.test', employee_id: 'emp-1' },
        })
      }
      if (url.pathname === '/api/v1/me/permissions') {
        return route.fulfill({
          json: { permissions: ['asset.read', 'wo.read', 'wo.execute'], tenant_wide: [] },
        })
      }
      if (url.pathname === '/api/v1/failure-codes') {
        return route.fulfill({ json: { items: [] } })
      }
      if (url.pathname === '/api/v1/asset-conditions') {
        return route.fulfill({
          json: {
            items: [
              { id: 'cond-good', code: 'BAIK', name: 'Baik / Normal', severity: 10, is_active: true, version: 1 },
            ],
          },
        })
      }
      if (url.pathname === '/api/v1/work-orders' && method === 'GET') {
        return route.fulfill({ json: { items: [woState], total: 1 } })
      }
      if (url.pathname === `/api/v1/work-orders/${woState.id}` && method === 'GET') {
        return route.fulfill({ json: woState })
      }
      if (url.pathname === `/api/v1/work-orders/${woState.id}/tools/tl-m1/checkout` && method === 'POST') {
        const updated = { ...woState.tools[0], status: 'DIPINJAM' }
        woState = { ...woState, version: woState.version + 1, tools: [updated] }
        return route.fulfill({ json: { tool: updated, version: woState.version } })
      }
      if (url.pathname === `/api/v1/work-orders/${woState.id}/tools/tl-m1/return` && method === 'POST') {
        const updated = { ...woState.tools[0], status: 'DIKEMBALIKAN' }
        woState = { ...woState, version: woState.version + 1, tools: [updated] }
        return route.fulfill({ json: { tool: updated, version: woState.version } })
      }

      return route.fulfill({ json: { items: [], total: 0 } })
    })

    await signIn(page, '/tugas')
    await expect(page.getByText('WO-2026-0301')).toBeVisible()
    await page.getByRole('button', { name: 'Kerjakan WO' }).click()

    // Tools & Loans card is visible with reserved tool
    await expect(page.getByText('Alat & Peminjaman')).toBeVisible()
    await expect(page.getByText('AU-007')).toBeVisible()

    // Checkout tool
    const checkoutBtn = page.getByRole('button', { name: 'Pinjamkan' })
    await expect(checkoutBtn).toBeVisible()
    await checkoutBtn.click()
    await expect(page.getByText('Alat dipinjamkan')).toBeVisible()
    await expect(page.getByText('Dipinjam', { exact: true })).toBeVisible()

    // Return tool
    await page.getByRole('button', { name: 'Kembalikan' }).click()
    const returnDialog = page.getByRole('dialog', { name: 'Kembalikan Alat Kerja' })
    await expect(returnDialog).toBeVisible()
    await returnDialog.getByRole('button', { name: 'Konfirmasi Pengembalian' }).click()
    await expect(returnDialog).toBeHidden()
    await expect(page.getByText('Dikembalikan', { exact: true })).toBeVisible()

    // Zero horizontal overflow at 390x844
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    )
    expect(overflow).toBeLessThanOrEqual(0)
  })
})
