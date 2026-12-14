import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'
import { PermContext, type PermState } from '@/shell/permState'

import type { MaintenanceSchedule, MaintenanceScheduleCalendarEvent } from './api'
import { MaintenanceSchedulesPage } from './MaintenanceSchedulesPage'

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

const meterSchedule: MaintenanceSchedule = {
  id: 'pm-1',
  code: 'PM-GS-001',
  name: 'Servis 500 Jam Genset',
  description: 'Penggantian oli mesin dan filter solar setiap 500 jam.',
  target_type: 'ASSET',
  asset_id: 'ast-1',
  asset_code: 'GS-001',
  asset_name: 'Genset Cummins 250 kVA',
  category_id: null,
  site_id: 'site-1',
  site_name: 'Cabang Surabaya',
  department_id: 'dept-1',
  department_name: 'Ruang Genset',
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
  created_by: 'u-1',
  created_by_name: 'Budi',
  created_at: '2026-05-01T08:00:00Z',
  updated_at: '2026-05-01T08:00:00Z',
}

const fixedSchedule: MaintenanceSchedule = {
  ...meterSchedule,
  id: 'pm-2',
  code: 'PM-AC-002',
  name: 'Cuci Filter AC Bulanan',
  asset_id: 'ast-2',
  asset_code: 'AC-004',
  asset_name: 'AC Central Daikin 15 PK',
  site_name: 'Kantor Pusat',
  department_name: 'Utilitas',
  job_template_id: 'tpl-2',
  job_template_code: 'TPL-AC-01',
  job_template_name: 'Cuci Filter & Cek Freon',
  trigger_type: 'TIME_FIXED',
  interval_value: 30,
  interval_unit: 'DAY',
  anchor_date: '2026-06-01',
  next_due_date: '2026-07-01',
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
  is_overdue: true,
  is_due_soon: false,
}

const floatingSchedule: MaintenanceSchedule = {
  ...fixedSchedule,
  id: 'pm-3',
  code: 'PM-CAT-003',
  name: 'Kalibrasi Alat Ukur',
  target_type: 'CATEGORY',
  asset_id: null,
  asset_code: '',
  asset_name: '',
  category_id: 'cat-1',
  category_name: 'Alat Ukur',
  site_id: null,
  site_name: '',
  department_id: null,
  department_name: '',
  trigger_type: 'TIME_FLOATING',
  interval_value: 3,
  interval_unit: 'MONTH',
  anchor_date: '2026-06-15',
  next_due_date: '2026-09-15',
  is_overdue: false,
  is_due_soon: false,
}

const today = new Date()
const currentYear = today.getFullYear()
const currentMonth = today.getMonth()
const pad2 = (n: number) => String(n).padStart(2, '0')
const currentMonthMidIso = `${currentYear}-${pad2(currentMonth + 1)}-15`

const sampleCalendarEvents: MaintenanceScheduleCalendarEvent[] = [
  {
    schedule_id: 'pm-2',
    schedule_code: 'PM-AC-002',
    schedule_name: 'Cuci Filter AC Bulanan',
    target_type: 'ASSET',
    asset_id: 'ast-2',
    asset_code: 'AC-004',
    asset_name: 'AC Central Daikin 15 PK',
    site_name: 'Kantor Pusat',
    trigger_type: 'TIME_FIXED',
    job_template_code: 'TPL-AC-01',
    job_template_name: 'Cuci Filter & Cek Freon',
    priority: 'MEDIUM',
    date: currentMonthMidIso,
    is_overdue: true,
    is_due_soon: false,
    is_projected: false,
  },
]

interface RecordedCall {
  method: string
  url: string
  body: unknown
}

let calls: RecordedCall[]

function renderPage(permState?: PermState) {
  const perms: PermState = permState ?? {
    status: 'ready',
    held: new Set(['pm.manage', 'wo.read']),
  }
  return render(
    <PermContext.Provider value={perms}>
      <ToastProvider>
        <MaintenanceSchedulesPage token="tok-pm-test" />
      </ToastProvider>
    </PermContext.Provider>,
  )
}

beforeEach(() => {
  mockMatchMedia(false)
  window.localStorage.removeItem('nonameproject.locale')
  calls = []

  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString()
      const method = (init?.method ?? 'GET').toUpperCase()
      const parsedBody =
        typeof init?.body === 'string' && init.body ? JSON.parse(init.body) : undefined
      calls.push({ method, url, body: parsedBody })

      const parsedUrl = new URL(url, 'http://localhost')
      const path = parsedUrl.pathname

      if (method === 'GET' && path === '/api/v1/maintenance-schedules') {
        return new Response(
          JSON.stringify({
            summary: {
              total_active: 3,
              due_within_7_days: 1,
              overdue: 1,
              meter_based: 1,
            },
            items: [meterSchedule, fixedSchedule, floatingSchedule],
            total: 3,
          }),
          { status: 200 },
        )
      }

      if (method === 'GET' && path === '/api/v1/maintenance-schedules/calendar') {
        return new Response(
          JSON.stringify({
            from: parsedUrl.searchParams.get('from') ?? '',
            to: parsedUrl.searchParams.get('to') ?? '',
            items: sampleCalendarEvents,
          }),
          { status: 200 },
        )
      }

      if (method === 'GET' && path === '/api/v1/maintenance-schedules/pm-2') {
        return new Response(JSON.stringify(fixedSchedule), { status: 200 })
      }

      if (method === 'POST' && path === '/api/v1/maintenance-schedules') {
        const created: MaintenanceSchedule = {
          ...fixedSchedule,
          id: 'pm-new',
          code: (parsedBody as { code: string }).code,
          name: (parsedBody as { name: string }).name,
        }
        return new Response(JSON.stringify(created), { status: 201 })
      }

      if (method === 'GET' && path === '/api/v1/assets') {
        return new Response(
          JSON.stringify({
            items: [
              {
                id: 'ast-1',
                asset_code: 'GS-001',
                name: 'Genset Cummins 250 kVA',
              },
              {
                id: 'ast-2',
                asset_code: 'AC-004',
                name: 'AC Central Daikin 15 PK',
              },
            ],
            total: 2,
          }),
          { status: 200 },
        )
      }

      if (method === 'GET' && path === '/api/v1/asset-categories') {
        return new Response(
          JSON.stringify({
            items: [
              { id: 'cat-1', code: 'AU', name: 'Alat Ukur', fields: [], is_active: true, version: 1 },
            ],
          }),
          { status: 200 },
        )
      }

      if (method === 'GET' && path === '/api/v1/job-templates') {
        return new Response(
          JSON.stringify({
            items: [
              {
                id: 'tpl-1',
                code: 'TPL-GS-01',
                name: 'Servis 500 Jam Genset',
                is_active: true,
              },
            ],
            total: 1,
          }),
          { status: 200 },
        )
      }

      if (method === 'GET' && path === '/api/v1/assets/ast-1/meters') {
        return new Response(
          JSON.stringify({
            items: [
              {
                id: 'mtr-1',
                name: 'Jam Operasi',
                unit: 'jam',
                created_at: '2026-01-01T00:00:00Z',
                latest: { value: '2460.00' },
              },
            ],
          }),
          { status: 200 },
        )
      }

      return new Response(JSON.stringify({ items: [], total: 0 }), { status: 200 })
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
  window.localStorage.removeItem('nonameproject.locale')
})

describe('MaintenanceSchedulesPage', () => {
  it('renders KPI cards and list rows for fixed, floating, and meter schedules with progress bar', async () => {
    renderPage()

    expect(await screen.findByText('PM-GS-001')).toBeInTheDocument()
    expect(screen.getByTestId('kpi-total-active')).toHaveTextContent('3')
    expect(screen.getByTestId('kpi-due-soon')).toHaveTextContent('1')
    expect(screen.getByTestId('kpi-meter-based')).toHaveTextContent('1')
    expect(screen.getByTestId('kpi-overdue')).toHaveTextContent('1')

    // Meter progress bar and formatted text
    const progressBar = screen.getByRole('progressbar', { name: 'Progres meter' })
    expect(progressBar).toHaveAttribute('aria-valuenow', '92')
    expect(screen.getByText(/2\.460 \/ 2\.500 jam/)).toBeInTheDocument()

    // Fixed & Floating trigger rows
    expect(screen.getByText('PM-AC-002')).toBeInTheDocument()
    expect(screen.getByText('Waktu · Tetap')).toBeInTheDocument()
    expect(screen.getByText('PM-CAT-003')).toBeInTheDocument()
    expect(screen.getByText('Waktu · Mengambang')).toBeInTheDocument()
    expect(screen.getByText('Per Kategori')).toBeInTheDocument()
  })

  it('creates a new PM schedule through the modal form', async () => {
    const user = userEvent.setup()
    renderPage()

    await screen.findByText('PM-GS-001')
    await user.click(screen.getByRole('button', { name: /Buat Jadwal PM/i }))

    const dialog = await screen.findByRole('dialog', { name: 'Buat Jadwal PM' })
    await user.type(within(dialog).getByLabelText(/Kode jadwal/i), 'PM-TEST-99')
    await user.type(within(dialog).getByLabelText(/Nama jadwal/i), 'Inspeksi Panel Rutin')

    // Select Asset
    await user.click(within(dialog).getByLabelText(/^Aset/i))
    await user.click(await screen.findByRole('option', { name: /GS-001/i }))

    // Select Job Template
    await user.click(within(dialog).getByLabelText(/Template pekerjaan/i))
    await user.click(await screen.findByRole('option', { name: /TPL-GS-01/i }))

    await user.click(within(dialog).getByRole('button', { name: 'Simpan Jadwal PM' }))

    await waitFor(() => {
      expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/api/v1/maintenance-schedules'))).toBe(true)
    })
    const postCall = calls.find((c) => c.method === 'POST' && c.url.endsWith('/api/v1/maintenance-schedules'))
    expect(postCall?.body).toMatchObject({
      code: 'PM-TEST-99',
      name: 'Inspeksi Panel Rutin',
      target_type: 'ASSET',
      asset_id: 'ast-1',
      job_template_id: 'tpl-1',
      trigger_type: 'TIME_FIXED',
      interval_value: 30,
      interval_unit: 'DAY',
    })
  })

  it('switches to Calendar tab, navigates months, and opens detail modal on event click', async () => {
    const user = userEvent.setup()
    renderPage()

    await screen.findByText('PM-GS-001')
    await user.click(screen.getByRole('tab', { name: /Kalender PM/i }))

    expect(await screen.findByTestId('pm-calendar-grid')).toBeInTheDocument()
    const eventChip = await screen.findByRole('button', { name: /PM-AC-002/i })
    expect(eventChip).toBeInTheDocument()

    // Navigate to next month and verify calendar endpoint is called with updated range
    const initialCalendarCalls = calls.filter((c) =>
      c.url.includes('/api/v1/maintenance-schedules/calendar'),
    ).length
    await user.click(screen.getByRole('button', { name: 'Bulan berikutnya' }))
    await waitFor(() => {
      const nextCount = calls.filter((c) =>
        c.url.includes('/api/v1/maintenance-schedules/calendar'),
      ).length
      expect(nextCount).toBeGreaterThan(initialCalendarCalls)
    })

    // Return to today and open event detail
    await user.click(screen.getByRole('button', { name: 'Hari Ini' }))
    await user.click(await screen.findByRole('button', { name: /PM-AC-002/i }))

    expect(await screen.findByRole('dialog', { name: 'Detail Jadwal PM' })).toBeInTheDocument()
  })
})
