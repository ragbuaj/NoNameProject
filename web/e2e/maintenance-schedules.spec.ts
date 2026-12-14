import { expect, test, type Page } from '@playwright/test'

import { mockLogin, signIn } from './support.ts'

async function setupPmApi(page: Page) {
  const now = new Date()
  const y = now.getFullYear()
  const m = String(now.getMonth() + 1).padStart(2, '0')
  const midMonth = `${y}-${m}-15`

  const schedules: Array<Record<string, unknown>> = [
    {
      id: 'pm-1',
      code: 'PM-GS-001',
      name: 'Servis 500 Jam Genset',
      description: 'Penggantian oli dan filter solar genset utama.',
      target_type: 'ASSET',
      asset_id: 'a2',
      asset_code: 'AST-0002',
      asset_name: 'Genset 100 kVA',
      category_id: null,
      site_id: 's1',
      site_name: 'Pabrik A',
      department_id: 'd1',
      department_name: 'Produksi',
      job_template_id: 'tpl-1',
      job_template_code: 'TPL-GS-01',
      job_template_name: 'Servis 500 Jam Genset',
      trigger_type: 'METER',
      interval_value: null,
      interval_unit: null,
      lead_days: 7,
      anchor_date: null,
      next_due_date: null,
      last_completed_at: null,
      meter_id: 'mtr-1',
      meter_name: 'Jam Operasi',
      meter_unit: 'jam',
      meter_interval: '500.00',
      meter_lead: '50.00',
      last_meter_value: '2000.00',
      next_due_meter: '2500.00',
      current_meter_value: '2460.00',
      remaining_meter: '40.00',
      priority: 'HIGH',
      assigned_employee_id: null,
      vendor_id: null,
      is_active: true,
      is_overdue: false,
      is_due_soon: true,
      version: 1,
      created_by: 'user-1',
      created_by_name: 'Alice Teknisi',
      created_at: '2026-05-01T08:00:00Z',
      updated_at: '2026-05-01T08:00:00Z',
    },
    {
      id: 'pm-2',
      code: 'PM-PMP-002',
      name: 'Inspeksi Bulanan Pompa',
      description: 'Cek kebocoran seal dan tekanan discharge.',
      target_type: 'ASSET',
      asset_id: 'a1',
      asset_code: 'AST-0001',
      asset_name: 'Pompa air utama',
      category_id: null,
      site_id: 's1',
      site_name: 'Pabrik A',
      department_id: 'd1',
      department_name: 'Produksi',
      job_template_id: 'tpl-2',
      job_template_code: 'TPL-PMP-01',
      job_template_name: 'Inspeksi Pompa Bulanan',
      trigger_type: 'TIME_FIXED',
      interval_value: 30,
      interval_unit: 'DAY',
      lead_days: 7,
      anchor_date: midMonth,
      next_due_date: midMonth,
      last_completed_at: null,
      meter_id: null,
      meter_name: '',
      meter_unit: '',
      meter_interval: null,
      meter_lead: '0.00',
      last_meter_value: null,
      next_due_meter: null,
      current_meter_value: null,
      remaining_meter: null,
      priority: 'MEDIUM',
      assigned_employee_id: null,
      vendor_id: null,
      is_active: true,
      is_overdue: false,
      is_due_soon: true,
      version: 1,
      created_by: 'user-1',
      created_by_name: 'Alice Teknisi',
      created_at: '2026-05-01T08:00:00Z',
      updated_at: '2026-05-01T08:00:00Z',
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
          display_name: 'Alice Teknisi',
          email: 'alice@example.test',
        },
      })
    }

    if (url.pathname === '/api/v1/me/permissions') {
      return route.fulfill({
        json: {
          permissions: ['asset.read', 'wo.read', 'pm.manage'],
          tenant_wide: ['pm.manage'],
        },
      })
    }

    if (url.pathname === '/api/v1/maintenance-schedules' && method === 'GET') {
      return route.fulfill({
        json: {
          summary: {
            total_active: schedules.filter((s) => s.is_active).length,
            due_within_7_days: 2,
            overdue: 0,
            meter_based: schedules.filter((s) => s.trigger_type === 'METER').length,
          },
          items: schedules,
          total: schedules.length,
        },
      })
    }

    if (url.pathname === '/api/v1/maintenance-schedules' && method === 'POST') {
      const body = req.postDataJSON() as Record<string, unknown>
      const created = {
        ...schedules[1],
        id: `pm-${schedules.length + 1}`,
        code: body.code,
        name: body.name,
        trigger_type: body.trigger_type,
        interval_value: body.interval_value ?? 30,
        interval_unit: body.interval_unit ?? 'DAY',
        anchor_date: body.anchor_date ?? midMonth,
        next_due_date: body.anchor_date ?? midMonth,
      }
      schedules.unshift(created)
      return route.fulfill({ status: 201, json: created })
    }

    if (url.pathname === '/api/v1/maintenance-schedules/calendar' && method === 'GET') {
      const from = url.searchParams.get('from') ?? midMonth
      const to = url.searchParams.get('to') ?? midMonth
      const eventDate = from.slice(0, 7) + '-15'
      return route.fulfill({
        json: {
          from,
          to,
          items: [
            {
              schedule_id: 'pm-2',
              schedule_code: 'PM-PMP-002',
              schedule_name: 'Inspeksi Bulanan Pompa',
              target_type: 'ASSET',
              asset_id: 'a1',
              asset_code: 'AST-0001',
              asset_name: 'Pompa air utama',
              site_name: 'Pabrik A',
              trigger_type: 'TIME_FIXED',
              job_template_code: 'TPL-PMP-01',
              job_template_name: 'Inspeksi Pompa Bulanan',
              priority: 'MEDIUM',
              date: eventDate,
              is_overdue: false,
              is_due_soon: true,
              is_projected: false,
            },
          ],
        },
      })
    }

    if (url.pathname.startsWith('/api/v1/maintenance-schedules/') && method === 'GET') {
      const id = url.pathname.split('/').pop()
      const found = schedules.find((s) => s.id === id) ?? schedules[0]
      return route.fulfill({ json: found })
    }

    if (url.pathname === '/api/v1/assets' && method === 'GET') {
      return route.fulfill({
        json: {
          items: [
            { id: 'a1', asset_code: 'AST-0001', name: 'Pompa air utama' },
            { id: 'a2', asset_code: 'AST-0002', name: 'Genset 100 kVA' },
          ],
          total: 2,
        },
      })
    }

    if (url.pathname === '/api/v1/job-templates' && method === 'GET') {
      return route.fulfill({
        json: {
          items: [
            { id: 'tpl-1', code: 'TPL-GS-01', name: 'Servis 500 Jam Genset', is_active: true },
            { id: 'tpl-2', code: 'TPL-PMP-01', name: 'Inspeksi Pompa Bulanan', is_active: true },
          ],
          total: 2,
        },
      })
    }

    if (url.pathname === '/api/v1/asset-categories' && method === 'GET') {
      return route.fulfill({
        json: {
          items: [{ id: 'cat-1', code: 'PMP', name: 'Pompa', fields: [], is_active: true, version: 1 }],
        },
      })
    }

    return route.fulfill({ json: { items: [], total: 0 } })
  })
}

test.describe('Maintenance schedules — Desktop', () => {
  test('list -> create PM schedule -> Calendar tab month navigation -> open detail', async ({
    page,
  }) => {
    await mockLogin(page)
    await setupPmApi(page)
    await signIn(page, '/jadwal-pm')

    await expect(
      page.getByRole('heading', { name: 'Jadwal Perawatan Terjadwal (PM)' }),
    ).toBeVisible()
    await expect(page.getByText('PM-GS-001')).toBeVisible()
    await expect(page.getByText('2.460 / 2.500 jam (sisa 40 jam)')).toBeVisible()

    // Create a new PM schedule
    await page.getByRole('button', { name: 'Buat Jadwal PM' }).click()
    const dialog = page.getByRole('dialog', { name: 'Buat Jadwal PM' })
    await expect(dialog).toBeVisible()

    await dialog.getByLabel(/Kode jadwal/i).fill('PM-E2E-003')
    await dialog.getByLabel(/Nama jadwal/i).fill('Cek Bearing Pompa')

    await dialog.getByLabel(/^Aset/i).click()
    await page.getByRole('option', { name: /AST-0001/i }).click()

    await dialog.getByLabel(/Template pekerjaan/i).click()
    await page.getByRole('option', { name: /TPL-PMP-01/i }).click()

    await dialog.getByRole('button', { name: 'Simpan Jadwal PM' }).click()
    await expect(dialog).toBeHidden()
    await expect(page.getByText('PM-E2E-003', { exact: true })).toBeVisible()
    await expect(page.getByText('Jadwal PM-E2E-003 berhasil disimpan.')).toBeVisible()

    // Switch to Calendar tab & navigate month
    await page.getByRole('tab', { name: /Kalender PM/i }).click()
    await expect(page.getByTestId('pm-calendar-grid')).toBeVisible()
    await expect(page.getByRole('button', { name: /PM-PMP-002/i })).toBeVisible()

    const nextCal = page.waitForResponse((r) =>
      r.url().includes('/api/v1/maintenance-schedules/calendar'),
    )
    await page.getByRole('button', { name: 'Bulan berikutnya' }).click()
    await nextCal

    // Click event chip to open Detail modal
    await page.getByRole('button', { name: /PM-PMP-002/i }).click()
    const detailDialog = page.getByRole('dialog', { name: 'Detail Jadwal PM' })
    await expect(detailDialog).toBeVisible()
    await expect(
      detailDialog.getByRole('heading', { name: 'Inspeksi Bulanan Pompa' }),
    ).toBeVisible()
  })
})

test.describe('Maintenance schedules — Mobile 390x844', () => {
  test.use({
    viewport: { width: 390, height: 844 },
    isMobile: true,
    hasTouch: true,
    deviceScaleFactor: 2,
  })

  test('renders mobile cards and agenda calendar without horizontal overflow', async ({ page }) => {
    await mockLogin(page)
    await setupPmApi(page)
    await signIn(page, '/jadwal-pm')

    await expect(page.getByTestId('pm-mobile-list')).toBeVisible()
    await expect(page.getByRole('table')).toHaveCount(0)

    const listOverflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    )
    expect(listOverflow).toBeLessThanOrEqual(0)

    // Switch to Calendar tab -> renders agenda list (not desktop grid) without overflow
    await page.getByRole('tab', { name: /Kalender PM/i }).click()
    await expect(page.getByTestId('pm-calendar-agenda')).toBeVisible()
    await expect(page.getByTestId('pm-calendar-grid')).toHaveCount(0)

    const agendaBtn = page.getByTestId('pm-calendar-agenda').getByRole('button').first()
    const box = await agendaBtn.boundingBox()
    expect(box!.height).toBeGreaterThanOrEqual(44)

    const calendarOverflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    )
    expect(calendarOverflow).toBeLessThanOrEqual(0)

    await agendaBtn.click()
    await expect(page.getByRole('dialog', { name: 'Detail Jadwal PM' })).toBeVisible()
  })
})
