import { expect, test } from '@playwright/test'

import { mockLogin, signIn } from './support.ts'

test('mobile WO execution flow at 390x844: /tugas -> checklist -> timer -> part -> outcome -> complete without horizontal overflow', async ({
  page,
}) => {
  await mockLogin(page)

  let woState = {
    id: 'wo-m1',
    wo_no: 'WO-2026-0101',
    work_request_id: null,
    asset_id: 'a1',
    asset_code: 'AST-0001',
    asset_name: 'Pompa air utama',
    company_id: 'co',
    site_id: 's1',
    site_name: 'Pabrik A',
    department_id: 'd1',
    department_name: 'Produksi',
    title: 'Perbaikan bearing pompa air utama',
    description: 'Cek dan ganti bearing pompa.',
    wo_type: 'REPAIR',
    priority: 'HIGH',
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
    estimated_cost: '300000',
    approved_estimated_cost: null,
    current_approval_request_id: null,
    hold_reason: null,
    hold_timeout_hours: null,
    hold_due_at: null,
    hold_escalated_at: null,
    failure_symptom_id: null as string | null,
    failure_cause_id: null as string | null,
    failure_action_id: null as string | null,
    post_work_condition_id: null as string | null,
    completion_notes: '',
    started_at: '2026-06-10T08:00:00Z',
    completed_at: null as string | null,
    created_by: 'u-spv',
    created_by_name: 'Supervisor',
    version: 2,
    created_at: '2026-06-10T07:00:00Z',
    updated_at: '2026-06-10T08:00:00Z',
    allowed_transitions: ['DITUNDA', 'SELESAI'],
    tasks: [
      { id: 't-1', seq: 1, title: 'Matikan panel & pasang LOTO', description: 'Wajib sebelum buka casing', is_completed: false },
    ],
    parts: [
      {
        id: 'p-1',
        part_name: 'Bearing SKF 6205',
        part_code: 'BRG-6205',
        asset_component_id: null,
        planned_qty: '1',
        actual_qty: '0',
        unit: 'pcs',
        unit_cost: '150000',
        component_action: null as string | null,
        component_event_recorded: false,
        notes: '',
      },
    ],
    tools: [],
    labor: [
      {
        id: 'l-1',
        employee_id: 'emp-1',
        employee_name: 'Alice Teknisi',
        role_label: 'Teknisi Mekanik',
        planned_minutes: 60,
        actual_minutes: 0,
        timer_started_at: null as string | null,
        hourly_rate: '100000',
        notes: '',
      },
    ],
    photos: [] as unknown[],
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
      return route.fulfill({
        json: {
          items: [
            { id: 'sym-1', kind: 'SYMPTOM', parent_id: null, code: 'SYM-VIB', name: 'Getaran Berlebih', is_active: true, version: 1 },
            { id: 'cau-1', kind: 'CAUSE', parent_id: 'sym-1', code: 'CAU-BRG', name: 'Bearing Aus', is_active: true, version: 1 },
            { id: 'act-1', kind: 'ACTION', parent_id: 'cau-1', code: 'ACT-RPL', name: 'Ganti Bearing', is_active: true, version: 1 },
          ],
        },
      })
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
      const statusParam = url.searchParams.get('status')
      const matches = woState.status !== 'SELESAI' && (!statusParam || woState.status === statusParam)
      const items = matches ? [woState] : []
      return route.fulfill({ json: { items, total: items.length } })
    }
    if (url.pathname === `/api/v1/work-orders/${woState.id}` && method === 'GET') {
      return route.fulfill({ json: woState })
    }
    if (url.pathname === `/api/v1/work-orders/${woState.id}/tasks/t-1` && method === 'PATCH') {
      const body = req.postDataJSON() as { is_completed: boolean }
      woState = {
        ...woState,
        version: woState.version + 1,
        tasks: woState.tasks.map((t) => (t.id === 't-1' ? { ...t, is_completed: body.is_completed } : t)),
      }
      return route.fulfill({ json: { task: woState.tasks[0], version: woState.version } })
    }
    if (url.pathname === `/api/v1/work-orders/${woState.id}/labor/timer` && method === 'POST') {
      const body = req.postDataJSON() as { action: 'START' | 'PAUSE' }
      const updatedLabor =
        body.action === 'START'
          ? { ...woState.labor[0], timer_started_at: new Date().toISOString() }
          : { ...woState.labor[0], actual_minutes: 20, timer_started_at: null }
      woState = { ...woState, version: woState.version + 1, labor: [updatedLabor] }
      return route.fulfill({ json: { labor: updatedLabor, version: woState.version } })
    }
    if (url.pathname === `/api/v1/work-orders/${woState.id}/parts/actual` && method === 'POST') {
      const body = req.postDataJSON() as { part_id?: string; actual_qty: string }
      const updatedPart = { ...woState.parts[0], actual_qty: body.actual_qty }
      woState = { ...woState, version: woState.version + 1, parts: [updatedPart] }
      return route.fulfill({ json: { part: updatedPart, version: woState.version } })
    }
    if (url.pathname === `/api/v1/work-orders/${woState.id}/execution` && method === 'PATCH') {
      const body = req.postDataJSON() as {
        failure_symptom_id: string | null
        failure_cause_id: string | null
        failure_action_id: string | null
        post_work_condition_id: string | null
        completion_notes: string
      }
      woState = {
        ...woState,
        version: woState.version + 1,
        failure_symptom_id: body.failure_symptom_id,
        failure_cause_id: body.failure_cause_id,
        failure_action_id: body.failure_action_id,
        post_work_condition_id: body.post_work_condition_id,
        completion_notes: body.completion_notes,
      }
      return route.fulfill({ json: woState })
    }
    if (url.pathname === `/api/v1/work-orders/${woState.id}/transition` && method === 'POST') {
      woState = { ...woState, version: woState.version + 1, status: 'SELESAI' }
      return route.fulfill({ json: woState })
    }

    return route.fulfill({ json: { items: [], total: 0 } })
  })

  // 1. Sign in and open /tugas
  await signIn(page, '/tugas')
  await expect(page.getByText('WO-2026-0101')).toBeVisible()

  // Verify zero horizontal overflow on /tugas
  const queueOverflow = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  )
  expect(queueOverflow).toBeLessThanOrEqual(0)

  // 2. Open execution workspace & verify ?execute= URL sync
  await page.getByRole('button', { name: 'Kerjakan WO' }).click()
  await expect(page).toHaveURL(/\/tugas\?execute=wo-m1/)
  await expect(page.getByRole('heading', { name: 'Perbaikan bearing pompa air utama' })).toBeVisible()

  // Selesaikan WO is disabled initially (checklist incomplete & condition missing)
  const completeBtn = page.getByRole('button', { name: 'Selesaikan WO' })
  await expect(completeBtn).toBeDisabled()

  // 3. Optimistic checklist toggle
  const checkBtn = page.getByRole('checkbox', { name: /Matikan panel & pasang LOTO/i })
  await checkBtn.click()
  await expect(checkBtn).toHaveAttribute('aria-checked', 'true')

  // 4. Start & pause timer
  await page.getByRole('tab', { name: /Jam Kerja/i }).click()
  await page.getByRole('button', { name: 'Mulai Timer' }).click()
  await expect(page.getByRole('button', { name: 'Jeda Timer' })).toBeVisible()
  await expect(completeBtn).toBeDisabled()
  await page.getByRole('button', { name: 'Jeda Timer' }).click()
  await expect(page.getByText(/Total aktual: 20 menit/i)).toBeVisible()

  // 5. Record actual part qty
  await page.getByRole('tab', { name: /Part/i }).click()
  const qtyInput = page.getByLabel(/Aktual \(Bearing SKF 6205\)/i)
  await qtyInput.fill('1')
  await page.getByRole('button', { name: 'Simpan' }).first().click()
  await expect(page.getByText('Part dicatat')).toBeVisible()

  // 6. Select cascading failure codes & post-work condition, then save
  await page.getByRole('tab', { name: /Hasil Kerja/i }).click()
  await page.getByLabel(/Gejala/i).click()
  await page.getByRole('option', { name: /SYM-VIB — Getaran Berlebih/i }).click()
  await page.getByLabel(/Penyebab/i).click()
  await page.getByRole('option', { name: /CAU-BRG — Bearing Aus/i }).click()
  await page.getByLabel(/Tindakan/i).click()
  await page.getByRole('option', { name: /ACT-RPL — Ganti Bearing/i }).click()
  await page.getByLabel(/Kondisi Aset Setelah Kerja/i).click()
  await page.getByRole('option', { name: /BAIK — Baik \/ Normal/i }).click()
  await page.getByLabel(/Catatan hasil kerja/i).fill('Pompa normal kembali.')
  await page.getByRole('button', { name: 'Simpan Hasil Kerja' }).click()
  await expect(page.getByText('Hasil kerja disimpan')).toBeVisible()

  // Verify zero horizontal overflow inside execution workspace
  const execOverflow = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  )
  expect(execOverflow).toBeLessThanOrEqual(0)

  // 7. Selesaikan WO is now enabled -> click and return to empty queue
  await expect(completeBtn).toBeEnabled()
  await completeBtn.click()
  await expect(page.getByText('Work Order selesai')).toBeVisible()
  await expect(page.getByText('Tidak ada tugas Work Order pada status ini.')).toBeVisible()
})
