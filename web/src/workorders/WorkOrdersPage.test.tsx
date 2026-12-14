import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'
import { ApiError } from '@/org/api'
import { PermContext, type PermState } from '@/shell/permState'

import {
  formatRetroactiveStatus,
  formatWOStatus,
  workOrderErrorMessage,
  type WorkOrderDetail,
} from './api'
import { WorkOrdersPage } from './WorkOrdersPage'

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

function renderPage(
  permState: PermState = {
    status: 'ready',
    held: new Set(['wo.read', 'wo.create', 'wo.execute']),
  },
) {
  return render(
    <PermContext.Provider value={permState}>
      <ToastProvider>
        <WorkOrdersPage token="tok-test" />
      </ToastProvider>
    </PermContext.Provider>,
  )
}

const sampleAsset = {
  id: 'ast-1',
  asset_code: 'GS-001',
  name: 'Genset Perkins 150 kVA',
  category: { id: 'cat-1', name: 'Genset' },
  company_id: 'co-1',
  site: { id: 'site-1', name: 'Cabang Surabaya' },
  location: { id: 'loc-1', name: 'Ruang Genset' },
  department: { id: 'dep-1', name: 'Engineering' },
  status: 'AKTIF',
  is_tool: false,
  acquired_at: null,
  custom_fields: {},
  version: 1,
  component_count: 0,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
}

const draftWo: WorkOrderDetail = {
  id: 'wo-1',
  wo_no: 'WO-2026-0001',
  work_request_id: null,
  asset_id: 'ast-1',
  asset_code: 'GS-001',
  asset_name: 'Genset Perkins 150 kVA',
  company_id: 'co-1',
  site_id: 'site-1',
  site_name: 'Cabang Surabaya',
  department_id: 'dep-1',
  department_name: 'Engineering',
  title: 'Servis berkala 250 jam genset',
  description: 'Ganti filter oli dan cek tekanan bahan bakar.',
  wo_type: 'MAINTENANCE',
  priority: 'HIGH',
  is_emergency: false,
  emergency_reason: '',
  retroactive_approval_status: null,
  retroactive_submitted_at: null,
  retroactive_approved_at: null,
  status: 'DRAFT',
  executor_type: 'INTERNAL',
  assigned_employee_id: 'emp-1',
  assigned_employee_name: 'Hendra Wijaya',
  vendor_id: null,
  vendor_name: null,
  scheduled_start: '2026-06-01T00:00:00Z',
  scheduled_end: '2026-06-02T23:59:59Z',
  estimated_duration_minutes: 120,
  estimated_cost: '1500000',
  approved_estimated_cost: null,
  current_approval_request_id: null,
  hold_reason: null,
  hold_timeout_hours: null,
  hold_due_at: null,
  hold_escalated_at: null,
  created_by: 'u-spv',
  created_by_name: 'Siti Rahma',
  version: 1,
  created_at: '2026-05-10T08:00:00Z',
  updated_at: '2026-05-10T08:00:00Z',
  allowed_transitions: ['MENUNGGU_APPROVAL'],
  tasks: [
    {
      id: 't-1',
      seq: 1,
      title: 'Matikan breaker utama dan pasang tag LOTO',
      description: 'Pastikan panel aman sebelum bekerja.',
      is_completed: false,
    },
  ],
  parts: [
    {
      id: 'p-1',
      part_name: 'Filter Oli Perkins',
      part_code: 'FLT-001',
      asset_component_id: null,
      planned_qty: '2',
      unit: 'pcs',
      unit_cost: '250000',
      notes: '',
    },
  ],
  tools: [
    {
      id: 'tl-1',
      tool_name: 'Tang Ampere Fluke 376',
      tool_asset_id: null,
      planned_qty: 1,
      notes: 'Uji arus beban',
    },
  ],
  labor: [
    {
      id: 'lb-1',
      employee_id: 'emp-1',
      employee_name: 'Hendra Wijaya',
      role_label: 'Teknisi Senior',
      planned_minutes: 120,
      hourly_rate: '150000',
      notes: '',
    },
  ],
  status_history: [
    {
      id: 'sh-1',
      from_status: null,
      to_status: 'DRAFT',
      actor_user_id: 'u-spv',
      actor_name: 'Siti Rahma',
      reason: 'Work Order dibuat',
      created_at: '2026-05-10T08:00:00Z',
    },
  ],
}

const inProgressWo: WorkOrderDetail = {
  ...draftWo,
  id: 'wo-2',
  wo_no: 'WO-2026-0002',
  title: 'Perbaikan kebocoran seal pompa',
  wo_type: 'REPAIR',
  priority: 'CRITICAL',
  is_emergency: true,
  emergency_reason: 'Kebocoran pompa utama berisiko menghentikan sistem pendingin.',
  retroactive_approval_status: 'REQUIRED',
  retroactive_submitted_at: null,
  retroactive_approved_at: null,
  status: 'DIKERJAKAN',
  current_approval_request_id: 'apr-1',
  allowed_transitions: ['DITUNDA', 'SELESAI'],
  version: 4,
}

const approvedWo: WorkOrderDetail = {
  ...draftWo,
  id: 'wo-3',
  wo_no: 'WO-2026-0003',
  title: 'Kalibrasi sensor tekanan chiller',
  wo_type: 'CALIBRATION',
  priority: 'MEDIUM',
  status: 'DISETUJUI',
  approved_estimated_cost: '1500000',
  current_approval_request_id: 'apr-2',
  allowed_transitions: ['DIJADWALKAN'],
  version: 2,
}

const escalatedHoldWo: WorkOrderDetail = {
  ...draftWo,
  id: 'wo-4',
  wo_no: 'WO-2026-0004',
  title: 'Penggantian bearing motor conveyor',
  status: 'DITUNDA',
  hold_reason: 'Menunggu bearing dari gudang pusat',
  hold_timeout_hours: 24,
  hold_due_at: '2026-05-11T08:00:00Z',
  hold_escalated_at: '2026-05-11T09:00:00Z',
  allowed_transitions: ['DIKERJAKAN'],
  version: 5,
}

interface RecordedCall {
  method: string
  url: string
  body: unknown
}

let calls: RecordedCall[]
let handlers: Record<string, (body: unknown, url: string) => { status: number; body?: unknown }>

beforeEach(() => {
  mockMatchMedia(false)
  window.localStorage.removeItem('nonameproject.locale')
  window.history.replaceState({}, '', '/wo')
  calls = []
  handlers = {
    'GET /api/v1/work-orders': () => ({
      status: 200,
      body: { items: [draftWo, inProgressWo, approvedWo], total: 3 },
    }),
    'GET /api/v1/work-orders/wo-1': () => ({ status: 200, body: draftWo }),
    'GET /api/v1/work-orders/wo-2': () => ({ status: 200, body: inProgressWo }),
    'GET /api/v1/work-orders/wo-3': () => ({ status: 200, body: approvedWo }),
    'GET /api/v1/work-orders/wo-4': () => ({ status: 200, body: escalatedHoldWo }),
    'GET /api/v1/assets': () => ({
      status: 200,
      body: { items: [sampleAsset], total: 1, limit: 25, offset: 0 },
    }),
    'GET /api/v1/employees': () => ({
      status: 200,
      body: {
        items: [
          {
            id: 'emp-1',
            company_id: 'co-1',
            site_id: 'site-1',
            department_id: 'dep-1',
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
    }),
    'GET /api/v1/vendors': () => ({
      status: 200,
      body: {
        items: [
          {
            id: 'vnd-1',
            name: 'PT Teknik Nusantara',
            roles: ['SERVICE'],
            is_active: true,
            version: 1,
          },
        ],
        next_cursor: null,
      },
    }),
    'GET /api/v1/job-templates': () => ({
      status: 200,
      body: { items: [], total: 0 },
    }),
  }

  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
      const url = input.toString()
      const method = (init.method ?? 'GET').toUpperCase()
      let parsedBody: unknown = undefined
      if (typeof init.body === 'string') {
        try {
          parsedBody = JSON.parse(init.body)
        } catch {
          parsedBody = init.body
        }
      }
      calls.push({ method, url, body: parsedBody })

      const pathOnly = url.split('?')[0]
      const key = `${method} ${pathOnly}`
      const handler = handlers[key]
      if (!handler) {
        return new Response(JSON.stringify({ error: 'not_found' }), { status: 404 })
      }
      const res = handler(parsedBody, url)
      return new Response(res.body !== undefined ? JSON.stringify(res.body) : null, {
        status: res.status,
        headers: { 'Content-Type': 'application/json' },
      })
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
  window.localStorage.removeItem('nonameproject.locale')
})

describe('WorkOrdersPage', () => {
  it('renders work order list with clean status labels and supports search filtering', async () => {
    renderPage()

    const table = await screen.findByRole('table')
    expect(await within(table).findByText('WO-2026-0001')).toBeInTheDocument()
    expect(within(table).getByText('Servis berkala 250 jam genset')).toBeInTheDocument()
    expect(within(table).getByText('WO-2026-0002')).toBeInTheDocument()
    expect(within(table).getByText('Darurat')).toBeInTheDocument()
    expect(formatWOStatus('MENUNGGU_APPROVAL', 'id')).toBe('Menunggu approval')
    expect(formatWOStatus('MENUNGGU_APPROVAL', 'en')).toBe('Pending approval')
    expect(formatWOStatus('MENUNGGU_APPROVAL', 'id')).not.toContain('_')

    const search = screen.getByRole('searchbox', { name: 'Cari Work Order' })
    await userEvent.type(search, 'Genset')

    await waitFor(() => {
      expect(calls.some((c) => c.method === 'GET' && c.url.includes('search=Genset'))).toBe(true)
    })
  })

  it('validates and creates a new Work Order through the 2-step form modal', async () => {
    handlers['POST /api/v1/work-orders'] = (body) => {
      const input = body as { title: string; asset_id: string }
      return {
        status: 201,
        body: {
          ...draftWo,
          id: 'wo-new',
          wo_no: 'WO-2026-0099',
          title: input.title,
          asset_id: input.asset_id,
        },
      }
    }

    renderPage()
    const table = await screen.findByRole('table')
    await within(table).findByText('WO-2026-0001')

    await userEvent.click(screen.getByRole('button', { name: /Buat Work Order/i }))
    const dialog = await screen.findByRole('dialog', { name: /Buat Work Order/i })

    // Try advancing without required fields
    await userEvent.click(within(dialog).getByRole('button', { name: /Lanjut ke Rencana/i }))
    expect(await within(dialog).findByText('Pilih aset tujuan.')).toBeInTheDocument()
    expect(within(dialog).getByText('Judul pekerjaan wajib diisi.')).toBeInTheDocument()

    // Select asset and fill title
    await userEvent.click(await within(dialog).findByRole('button', { name: /Genset Perkins 150 kVA/i }))
    await userEvent.type(within(dialog).getByLabelText(/Judul pekerjaan/i), 'Pengecekan panel ATS')

    // Go to step 2
    await userEvent.click(within(dialog).getByRole('button', { name: /Lanjut ke Rencana/i }))
    await userEvent.click(within(dialog).getByRole('button', { name: /Tambah tugas/i }))
    await userEvent.type(within(dialog).getByPlaceholderText('Langkah pekerjaan…'), 'Cek tegangan panel')

    // Submit form
    await userEvent.click(within(dialog).getByRole('button', { name: /^Buat Work Order$/i }))

    await waitFor(() => {
      const postCall = calls.find((c) => c.method === 'POST' && c.url === '/api/v1/work-orders')
      expect(postCall).toBeDefined()
      expect(postCall?.body).toMatchObject({
        asset_id: 'ast-1',
        title: 'Pengecekan panel ATS',
        tasks: [{ seq: 1, title: 'Cek tegangan panel', description: '' }],
      })
      const firstTask = (postCall!.body as { tasks: Array<Record<string, unknown>> }).tasks[0]
      expect(firstTask).not.toHaveProperty('is_completed')
    })
    expect(calls.some((c) => c.method === 'GET' && c.url.includes('/api/v1/vendors') && c.url.includes('role=SERVICE'))).toBe(true)
    expect(await screen.findByText('Work Order dibuat')).toBeInTheDocument()
  })

  it('displays 7-stage stepper, tabs, and submits a DRAFT Work Order for approval', async () => {
    handlers['POST /api/v1/work-orders/wo-1/submit'] = () => ({
      status: 200,
      body: {
        ...draftWo,
        status: 'MENUNGGU_APPROVAL',
        current_approval_request_id: 'apr-99',
        allowed_transitions: [],
        version: 2,
      },
    })

    renderPage()
    const table = await screen.findByRole('table')
    await userEvent.click(await within(table).findByRole('button', { name: 'WO-2026-0001' }))
    const dialog = await screen.findByRole('dialog', { name: /Detail Work Order/i })

    // Stepper is rendered
    const stepper = await within(dialog).findByLabelText('Tahapan status Work Order')
    expect(within(stepper).getByText('Draft')).toBeInTheDocument()
    expect(within(stepper).getByText('Menunggu approval')).toBeInTheDocument()
    expect(within(stepper).getByText('Ditutup')).toBeInTheDocument()

    // Switch across tabs
    await userEvent.click(within(dialog).getByRole('tab', { name: /Checklist Tugas/i }))
    expect(within(dialog).getByText('Matikan breaker utama dan pasang tag LOTO')).toBeInTheDocument()

    await userEvent.click(within(dialog).getByRole('tab', { name: /Part & Alat/i }))
    expect(within(dialog).getByText('Filter Oli Perkins')).toBeInTheDocument()
    expect(within(dialog).getByText('Tang Ampere Fluke 376')).toBeInTheDocument()

    await userEvent.click(within(dialog).getByRole('tab', { name: /Teknisi/i }))
    expect(within(dialog).getByText('Hendra Wijaya')).toBeInTheDocument()

    await userEvent.click(within(dialog).getByRole('tab', { name: /Riwayat Status/i }))
    expect(within(dialog).getByText(/Work Order dibuat/)).toBeInTheDocument()

    // Submit for approval
    await userEvent.click(within(dialog).getByRole('button', { name: /Ajukan Approval/i }))

    await waitFor(() => {
      const submitCall = calls.find(
        (c) => c.method === 'POST' && c.url === '/api/v1/work-orders/wo-1/submit',
      )
      expect(submitCall?.body).toEqual({ version: 1 })
    })
    expect(await screen.findByText('Diajukan untuk approval')).toBeInTheDocument()
  })

  it('requires mandatory reason when transitioning DIKERJAKAN to DITUNDA', async () => {
    handlers['POST /api/v1/work-orders/wo-2/transition'] = (body) => {
      const input = body as { reason: string; hold_timeout_hours?: number | null }
      return {
        status: 200,
        body: {
          ...inProgressWo,
          status: 'DITUNDA',
          hold_reason: input.reason,
          hold_timeout_hours: input.hold_timeout_hours ?? null,
          allowed_transitions: ['DIKERJAKAN'],
          version: 5,
        },
      }
    }

    renderPage()
    const table = await screen.findByRole('table')
    await userEvent.click(await within(table).findByRole('button', { name: 'WO-2026-0002' }))
    const detailDialog = await screen.findByRole('dialog', { name: /Detail Work Order/i })

    await userEvent.click(await within(detailDialog).findByRole('button', { name: /^Tunda$/i }))
    const holdDialog = await screen.findByRole('dialog', { name: /Tunda Work Order/i })

    // Submitting without reason fails validation
    await userEvent.click(within(holdDialog).getByRole('button', { name: /Tunda WO/i }))
    expect(await within(holdDialog).findByText('Alasan penundaan wajib diisi.')).toBeInTheDocument()
    expect(
      calls.some((c) => c.method === 'POST' && c.url.endsWith('/transition')),
    ).toBe(false)

    // Fill reason & timeout and submit
    await userEvent.type(
      within(holdDialog).getByLabelText(/Alasan penundaan/i),
      'Menunggu seal cadangan',
    )
    await userEvent.type(within(holdDialog).getByLabelText(/Batas waktu tunda/i), '12')
    await userEvent.click(within(holdDialog).getByRole('button', { name: /Tunda WO/i }))

    await waitFor(() => {
      const transitionCall = calls.find(
        (c) => c.method === 'POST' && c.url === '/api/v1/work-orders/wo-2/transition',
      )
      expect(transitionCall?.body).toEqual({
        target_status: 'DITUNDA',
        version: 4,
        reason: 'Menunggu seal cadangan',
        hold_timeout_hours: 12,
      })
    })
    expect(await screen.findByText('Status Work Order diperbarui')).toBeInTheDocument()
  })

  it('shows re-approval warning banner when editing an approved WO and surfaces reapproval_triggered toast', async () => {
    handlers['PATCH /api/v1/work-orders/wo-3'] = () => ({
      status: 200,
      body: {
        work_order: {
          ...approvedWo,
          status: 'MENUNGGU_APPROVAL',
          estimated_cost: '3000000',
          version: 3,
        },
        reapproval_triggered: true,
      },
    })

    renderPage()
    const table = await screen.findByRole('table')
    await userEvent.click(await within(table).findByRole('button', { name: 'WO-2026-0003' }))
    const detailDialog = await screen.findByRole('dialog', { name: /Detail Work Order/i })

    await userEvent.click(await within(detailDialog).findByRole('button', { name: /Edit Rencana/i }))
    const editDialog = await screen.findByRole('dialog', { name: /Edit Rencana Work Order/i })

    expect(
      within(editDialog).getByText(/Perubahan material.*otomatis mengajukan ulang approval/i),
    ).toBeInTheDocument()

    await userEvent.click(within(editDialog).getByRole('button', { name: /Lanjut ke Rencana/i }))
    const costInput = within(editDialog).getByLabelText(/Estimasi biaya/i)
    await userEvent.clear(costInput)
    await userEvent.type(costInput, '3000000')
    await userEvent.click(within(editDialog).getByRole('button', { name: /Simpan Perubahan/i }))

    expect(await screen.findByText('Approval ulang diajukan')).toBeInTheDocument()
  })

  it('renders hold escalation alert banner for escalated DITUNDA Work Orders', async () => {
    handlers['GET /api/v1/work-orders'] = () => ({
      status: 200,
      body: { items: [escalatedHoldWo], total: 1 },
    })

    renderPage()
    const table = await screen.findByRole('table')
    await userEvent.click(await within(table).findByRole('button', { name: 'WO-2026-0004' }))
    const detailDialog = await screen.findByRole('dialog', { name: /Detail Work Order/i })

    expect(await within(detailDialog).findByText('Eskalasi batas waktu tunda aktif')).toBeInTheDocument()
    expect(within(detailDialog).getByRole('button', { name: /Lanjutkan/i })).toBeInTheDocument()
  })

  it('renders mobile status filter chips, cards, and BottomSheet detail', async () => {
    mockMatchMedia(true)
    renderPage()

    // Status filter chips are rendered on mobile
    const chipGroup = await screen.findByRole('group', { name: 'Status' })
    expect(within(chipGroup).getByRole('button', { name: 'Semua status' })).toBeInTheDocument()
    expect(within(chipGroup).getByRole('button', { name: 'Menunggu approval' })).toBeInTheDocument()

    // Tap mobile card (contains WO number + title) to open BottomSheet
    const cardBtn = await screen.findByRole('button', {
      name: /WO-2026-0001.*Servis berkala 250 jam genset/i,
    })
    await userEvent.click(cardBtn)
    const sheet = await screen.findByRole('dialog', { name: /WO-2026-0001/i })
    expect(await within(sheet).findByRole('button', { name: /Ajukan Approval/i })).toBeInTheDocument()
  })

  it('syncs ?id= bidirectionally with URL and closes detail on browser Back', async () => {
    renderPage()
    const table = await screen.findByRole('table')
    await userEvent.click(await within(table).findByRole('button', { name: 'WO-2026-0001' }))
    await screen.findByRole('dialog', { name: /Detail Work Order/i })
    expect(window.location.search).toContain('id=wo-1')

    // Simulate browser Back button
    window.history.replaceState({}, '', '/wo')
    window.dispatchEvent(new PopStateEvent('popstate'))

    await waitFor(() => {
      expect(screen.queryByRole('dialog', { name: /Detail Work Order/i })).not.toBeInTheDocument()
    })
  })

  it('locks asset selector for verified ?createFromRequest= and rejects unverified requests', async () => {
    window.history.replaceState({}, '', '/wo?createFromRequest=wr-ok')
    handlers['GET /api/v1/work-requests/wr-ok'] = () => ({
      status: 200,
      body: {
        id: 'wr-ok',
        request_no: 'WR-2026-0010',
        asset_id: 'ast-1',
        asset_code: 'GS-001',
        asset_name: 'Genset Perkins 150 kVA',
        title: 'Getaran abnormal',
        description: 'Mesin bergetar keras',
        urgency: 'HIGH',
        status: 'VERIFIED',
        work_order_id: null,
        photos: [],
      },
    })

    const { unmount } = renderPage()
    const dialog = await screen.findByRole('dialog', { name: /Buat Work Order/i })
    expect(within(dialog).getByText(/WR-2026-0010/)).toBeInTheDocument()
    expect(within(dialog).queryByRole('button', { name: 'Ganti' })).not.toBeInTheDocument()
    unmount()

    // Unverified WR should show error toast and clear query param
    window.history.replaceState({}, '', '/wo?createFromRequest=wr-open')
    handlers['GET /api/v1/work-requests/wr-open'] = () => ({
      status: 200,
      body: {
        id: 'wr-open',
        request_no: 'WR-2026-0011',
        asset_id: 'ast-1',
        asset_code: 'GS-001',
        asset_name: 'Genset Perkins 150 kVA',
        title: 'Belum diverifikasi',
        description: '',
        urgency: 'LOW',
        status: 'OPEN',
        work_order_id: null,
        photos: [],
      },
    })

    renderPage()
    expect(await screen.findByText('Tidak dapat membuat Work Order')).toBeInTheDocument()
    expect(window.location.search).toBe('')
    expect(screen.queryByRole('dialog', { name: /Buat Work Order/i })).not.toBeInTheDocument()
  })

  it('handles 409 version_conflict honestly in detail modal when reload fails', async () => {
    handlers['POST /api/v1/work-orders/wo-1/submit'] = () => ({
      status: 409,
      body: { error: 'version_conflict' },
    })
    let getCount = 0
    handlers['GET /api/v1/work-orders/wo-1'] = () => {
      getCount += 1
      if (getCount === 1) return { status: 200, body: draftWo }
      return { status: 500, body: { error: 'internal_error' } }
    }

    renderPage()
    const table = await screen.findByRole('table')
    await userEvent.click(await within(table).findByRole('button', { name: 'WO-2026-0001' }))
    const dialog = await screen.findByRole('dialog', { name: /Detail Work Order/i })

    await userEvent.click(within(dialog).getByRole('button', { name: /Ajukan Approval/i }))

    expect(
      await screen.findByText(/gagal memuat data terbaru/i),
    ).toBeInTheDocument()
  })

  it('maps below_plan_total and plan-item validation errors to Step 2 and supports 400 validation_failed', async () => {
    handlers['POST /api/v1/work-orders'] = () => ({
      status: 400,
      body: {
        error: 'validation_failed',
        fields: {
          estimated_cost: 'below_plan_total',
          'tasks.0.title': 'required',
        },
      },
    })

    renderPage()
    const table = await screen.findByRole('table')
    await within(table).findByText('WO-2026-0001')

    await userEvent.click(screen.getByRole('button', { name: /Buat Work Order/i }))
    const dialog = await screen.findByRole('dialog', { name: /Buat Work Order/i })
    await userEvent.click(await within(dialog).findByRole('button', { name: /Genset Perkins 150 kVA/i }))
    await userEvent.type(within(dialog).getByLabelText(/Judul pekerjaan/i), 'Uji validasi biaya')
    await userEvent.click(within(dialog).getByRole('button', { name: /Lanjut ke Rencana/i }))
    await userEvent.click(within(dialog).getByRole('button', { name: /^Buat Work Order$/i }))

    expect(
      (
        await within(dialog).findAllByText(
          /Estimasi biaya tidak boleh lebih rendah dari total rencana part dan teknisi/i,
        )
      ).length,
    ).toBeGreaterThanOrEqual(1)
    expect(within(dialog).getByText('Judul tugas wajib diisi.')).toBeInTheDocument()
  })

  it('renders system actor fallback, hides zero duration, keeps toolbar on error, and supports pagination', async () => {
    const zeroDurWo: WorkOrderDetail = {
      ...draftWo,
      id: 'wo-zero',
      wo_no: 'WO-2026-0010',
      estimated_duration_minutes: 0,
      status_history: [
        {
          id: 'sh-sys',
          from_status: 'DIKERJAKAN',
          to_status: 'DITUNDA',
          actor_user_id: null,
          actor_name: null,
          reason: 'Eskalasi otomatis',
          created_at: '2026-05-10T09:00:00Z',
        },
      ],
    }
    handlers['GET /api/v1/work-orders'] = () => ({
      status: 200,
      body: { items: [zeroDurWo], total: 30 },
    })
    handlers['GET /api/v1/work-orders/wo-zero'] = () => ({ status: 200, body: zeroDurWo })

    renderPage()
    const table = await screen.findByRole('table')
    await userEvent.click(await within(table).findByRole('button', { name: 'WO-2026-0010' }))
    const dialog = await screen.findByRole('dialog', { name: /Detail Work Order/i })

    expect(within(dialog).queryByText('0 menit')).not.toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('tab', { name: /Riwayat Status/i }))
    expect(within(dialog).getByText(/Sistem · Eskalasi otomatis/)).toBeInTheDocument()

    await userEvent.click(within(dialog).getAllByRole('button', { name: 'Tutup' })[0])

    // Pagination next page
    await userEvent.click(screen.getByRole('button', { name: /Berikutnya|Next/i }))
    await waitFor(() => {
      expect(calls.some((c) => c.method === 'GET' && c.url.includes('offset=25'))).toBe(true)
    })

    // Domain error code mapping in both locales
    const codes = [
      'invalid_status',
      'approval_controlled',
      'work_request_not_verified',
      'work_request_already_linked',
      'work_request_asset_mismatch',
      'no_approval_rule',
      'approval_escalated',
      'self_approval',
      'employee_inactive',
      'vendor_inactive',
      'vendor_wrong_role',
      'approval_already_pending',
      'retroactive_approval_required',
    ]
    for (const code of codes) {
      const err = new ApiError(409, code, {})
      expect(workOrderErrorMessage(err, 'id')).not.toContain(code)
      expect(workOrderErrorMessage(err, 'en')).not.toContain(code)
    }
    expect(formatRetroactiveStatus('REQUIRED', 'id')).not.toContain('_')
    expect(formatRetroactiveStatus('PENDING', 'en')).not.toContain('_')
  })

  it('validates emergency_reason and creates an emergency WO with Darurat badge', async () => {
    const createdEmergencyWo: WorkOrderDetail = {
      ...inProgressWo,
      id: 'wo-emg-new',
      wo_no: 'WO-2026-0100',
      title: 'Perbaikan kebocoran pipa uap',
      is_emergency: true,
      emergency_reason: 'Pipa uap bocor dekat panel listrik utama.',
      retroactive_approval_status: 'REQUIRED',
      status: 'DIKERJAKAN',
      version: 1,
    }
    let listItems: WorkOrderDetail[] = [draftWo]
    handlers['GET /api/v1/work-orders'] = () => ({
      status: 200,
      body: { items: listItems, total: listItems.length },
    })
    handlers['POST /api/v1/work-orders'] = (body) => {
      const input = body as { is_emergency?: boolean; emergency_reason?: string; title: string }
      const next = {
        ...createdEmergencyWo,
        title: input.title,
        is_emergency: Boolean(input.is_emergency),
        emergency_reason: input.emergency_reason ?? '',
      }
      listItems = [next, draftWo]
      return { status: 201, body: next }
    }

    renderPage()
    const table = await screen.findByRole('table')
    await within(table).findByText('WO-2026-0001')

    await userEvent.click(screen.getByRole('button', { name: /Buat Work Order/i }))
    const dialog = await screen.findByRole('dialog', { name: /Buat Work Order/i })

    await userEvent.click(await within(dialog).findByRole('button', { name: /Genset Perkins 150 kVA/i }))
    await userEvent.type(
      within(dialog).getByLabelText(/Judul pekerjaan/i),
      'Perbaikan kebocoran pipa uap',
    )

    // Enable Emergency WO toggle
    const emergencyToggle = within(dialog).getByRole('switch', { name: /Work Order Darurat/i })
    await userEvent.click(emergencyToggle)
    expect(within(dialog).getByText('Mode Work Order Darurat')).toBeInTheDocument()

    // Try advancing without emergency_reason
    await userEvent.click(within(dialog).getByRole('button', { name: /Lanjut ke Rencana/i }))
    expect(
      await within(dialog).findByText('Alasan darurat wajib diisi untuk Work Order darurat.'),
    ).toBeInTheDocument()

    // Fill emergency_reason and complete creation
    await userEvent.type(
      within(dialog).getByLabelText(/Alasan darurat/i),
      'Pipa uap bocor dekat panel listrik utama.',
    )
    await userEvent.click(within(dialog).getByRole('button', { name: /Lanjut ke Rencana/i }))
    await userEvent.click(within(dialog).getByRole('button', { name: /^Buat Work Order$/i }))

    await waitFor(() => {
      const postCall = calls.find((c) => c.method === 'POST' && c.url === '/api/v1/work-orders')
      expect(postCall).toBeDefined()
      expect(postCall?.body).toMatchObject({
        is_emergency: true,
        emergency_reason: 'Pipa uap bocor dekat panel listrik utama.',
      })
    })
    expect(await screen.findByText('Work Order dibuat')).toBeInTheDocument()
    const updatedTable = await screen.findByRole('table')
    expect(await within(updatedTable).findByText('WO-2026-0100')).toBeInTheDocument()
    expect(within(updatedTable).getByText('Darurat')).toBeInTheDocument()
  })

  it('shows emergency banner, submits retroactive approval, and disables Tutup WO until approved', async () => {
    const completedEmergencyWo: WorkOrderDetail = {
      ...inProgressWo,
      id: 'wo-emg-done',
      wo_no: 'WO-2026-0055',
      status: 'SELESAI',
      retroactive_approval_status: 'REQUIRED',
      allowed_transitions: [],
      version: 6,
    }
    handlers['GET /api/v1/work-orders'] = () => ({
      status: 200,
      body: { items: [completedEmergencyWo], total: 1 },
    })
    handlers['GET /api/v1/work-orders/wo-emg-done'] = () => ({
      status: 200,
      body: completedEmergencyWo,
    })
    handlers['POST /api/v1/work-orders/wo-emg-done/submit'] = () => ({
      status: 200,
      body: {
        ...completedEmergencyWo,
        retroactive_approval_status: 'PENDING',
        retroactive_submitted_at: '2026-05-12T10:30:00Z',
        version: 7,
      },
    })

    renderPage()
    const table = await screen.findByRole('table')
    await userEvent.click(await within(table).findByRole('button', { name: 'WO-2026-0055' }))
    const dialog = await screen.findByRole('dialog', { name: /Detail Work Order/i })

    // Emergency banner & closing gate notice
    expect(await within(dialog).findByText('Work Order Darurat')).toBeInTheDocument()
    expect(
      within(dialog).getByText(/Kebocoran pompa utama berisiko menghentikan sistem pendingin/i),
    ).toBeInTheDocument()
    expect(
      within(dialog).getAllByText(
        /Work Order darurat tidak dapat ditutup sebelum approval retroaktif disetujui/i,
      ).length,
    ).toBeGreaterThanOrEqual(1)

    // Tutup WO button is disabled while retroactive status !== APPROVED and linked via aria-describedby
    const closeBtn = within(dialog).getByRole('button', { name: /Tutup WO/i })
    expect(closeBtn).toBeDisabled()
    expect(closeBtn).toHaveAttribute('aria-describedby')

    // Edit Rencana & Ajukan Approval Retroaktif buttons are present
    expect(within(dialog).getByRole('button', { name: /Edit Rencana/i })).toBeInTheDocument()
    await userEvent.click(
      within(dialog).getByRole('button', { name: /Ajukan Approval Retroaktif/i }),
    )

    await waitFor(() => {
      const submitCall = calls.find(
        (c) => c.method === 'POST' && c.url === '/api/v1/work-orders/wo-emg-done/submit',
      )
      expect(submitCall?.body).toEqual({ version: 6 })
    })
    expect(await screen.findByText('Approval retroaktif diajukan')).toBeInTheDocument()
    expect(await within(dialog).findByText('Menunggu approval retroaktif')).toBeInTheDocument()
  })

  it('loads Audit WO Darurat tab with KPI cards, per-site breakdown, and emergency WO list', async () => {
    handlers['GET /api/v1/work-orders/emergency-report'] = () => ({
      status: 200,
      body: {
        summary: {
          total_emergency: 4,
          total_all_wo: 20,
          emergency_ratio_pct: 20.0,
          required_retroactive: 1,
          pending_retroactive: 1,
          approved_retroactive: 2,
          rejected_retroactive: 0,
        },
        by_site: [
          {
            site_id: 'site-1',
            site_name: 'Cabang Surabaya',
            emergency_count: 3,
            total_wo_count: 12,
            emergency_ratio_pct: 25.0,
            required_retroactive: 1,
            pending_retroactive: 1,
            approved_retroactive: 1,
            rejected_retroactive: 0,
          },
          {
            site_id: 'site-2',
            site_name: 'Cabang Jakarta',
            emergency_count: 1,
            total_wo_count: 8,
            emergency_ratio_pct: 12.5,
            required_retroactive: 0,
            pending_retroactive: 0,
            approved_retroactive: 1,
            rejected_retroactive: 0,
          },
        ],
        items: [inProgressWo],
        total: 1,
      },
    })

    renderPage()
    const listTable = await screen.findByRole('table')
    await within(listTable).findByText('WO-2026-0001')

    await userEvent.click(screen.getByRole('tab', { name: /Audit WO Darurat/i }))

    await waitFor(() => {
      expect(
        calls.some((c) => c.method === 'GET' && c.url.startsWith('/api/v1/work-orders/emergency-report')),
      ).toBe(true)
    })

    // KPI cards
    expect(await screen.findByText('Total WO Darurat')).toBeInTheDocument()
    expect(screen.getByText('Rasio Darurat')).toBeInTheDocument()
    expect(screen.getByText('Belum / Menunggu Retroaktif')).toBeInTheDocument()
    expect(screen.getByText('Disetujui Retroaktif')).toBeInTheDocument()
    expect(screen.getByText('20%')).toBeInTheDocument()

    // Per-site breakdown
    const siteSection = screen.getByRole('region', { name: /Ringkasan per Site/i })
    expect(within(siteSection).getByText('Cabang Surabaya')).toBeInTheDocument()
    expect(within(siteSection).getByText('Cabang Jakarta')).toBeInTheDocument()

    // Emergency WO list + opening detail modal
    const emgListSection = screen.getByRole('region', { name: /Daftar WO Darurat/i })
    const emgTable = within(emgListSection).getByRole('table')
    expect(within(emgTable).getByText('Perlu approval retroaktif')).toBeInTheDocument()
    await userEvent.click(within(emgTable).getByRole('button', { name: 'WO-2026-0002' }))
    expect(await screen.findByRole('dialog', { name: /Detail Work Order/i })).toBeInTheDocument()
  })

  it('applies a Job Template in Create Work Order modal, prefills plan items, and submits job_template_id', async () => {
    const sampleTemplate = {
      id: 'tpl-genset-250',
      code: 'TPL-PM-GENSET-250',
      name: 'Servis Berkala Genset 250 Jam',
      description: 'Servis rutin 250 jam sesuai SOP.',
      category_id: 'cat-1',
      category_code: 'GEN',
      category_name: 'Genset',
      wo_type: 'MAINTENANCE',
      default_priority: 'HIGH',
      estimated_duration_minutes: 150,
      is_active: true,
      version: 1,
      created_by: 'u-admin',
      created_by_name: 'Admin',
      task_count: 1,
      part_count: 1,
      tool_count: 1,
      created_at: '2026-05-01T00:00:00Z',
      updated_at: '2026-05-01T00:00:00Z',
      tasks: [
        {
          id: 'tt-1',
          seq: 1,
          title: 'Matikan panel dan pasang LOTO',
          description: 'Pastikan tegangan 0V',
        },
      ],
      parts: [
        {
          id: 'tp-1',
          part_name: 'Filter Oli Perkins',
          part_code: 'FLT-001',
          planned_qty: '2',
          unit: 'pcs',
          unit_cost: '250000',
          notes: '',
        },
      ],
      tools: [
        {
          id: 'ttl-1',
          tool_name: 'Kunci Filter Oli',
          planned_qty: 1,
          notes: 'Ukuran sedang',
        },
      ],
    }

    handlers['GET /api/v1/job-templates'] = () => ({
      status: 200,
      body: { items: [sampleTemplate], total: 1 },
    })
    handlers['GET /api/v1/job-templates/tpl-genset-250'] = () => ({
      status: 200,
      body: sampleTemplate,
    })
    handlers['POST /api/v1/work-orders'] = () => ({
      status: 201,
      body: {
        ...draftWo,
        id: 'wo-from-tpl',
        wo_no: 'WO-2026-0099',
        job_template_id: 'tpl-genset-250',
        job_template_code: 'TPL-PM-GENSET-250',
        job_template_name: 'Servis Berkala Genset 250 Jam',
      },
    })

    // Deep link via ?templateId=tpl-genset-250
    window.history.replaceState({}, '', '/wo?templateId=tpl-genset-250')
    renderPage()

    const dialog = await screen.findByRole('dialog', { name: /Buat Work Order/i })
    expect(
      await within(dialog).findByText(/Template TPL-PM-GENSET-250 diterapkan ke rencana kerja\./i),
    ).toBeInTheDocument()

    // Duration and description are prefilled
    expect(within(dialog).getByLabelText(/Estimasi durasi/i)).toHaveValue(150)
    expect(within(dialog).getByLabelText(/Deskripsi/i)).toHaveValue(
      'Servis rutin 250 jam sesuai SOP.',
    )

    // Pick asset and fill title
    await userEvent.click(await within(dialog).findByRole('button', { name: /Genset Perkins 150 kVA/i }))
    await userEvent.type(within(dialog).getByLabelText(/Judul pekerjaan/i), 'PM 250 Jam Genset 01')

    // Go to Step 2 and verify tasks/parts/tools & auto-computed cost (2 * 250000 = 500000)
    await userEvent.click(within(dialog).getByRole('button', { name: /Lanjut ke Rencana/i }))
    expect(within(dialog).getByDisplayValue('Matikan panel dan pasang LOTO')).toBeInTheDocument()
    expect(within(dialog).getByDisplayValue('Filter Oli Perkins')).toBeInTheDocument()
    expect(within(dialog).getByDisplayValue('Kunci Filter Oli')).toBeInTheDocument()
    expect(within(dialog).getByLabelText(/Estimasi biaya/i)).toHaveValue(500000)

    // Submit and verify job_template_id is sent
    await userEvent.click(within(dialog).getByRole('button', { name: /Buat Work Order/i }))
    await waitFor(() => {
      const createCall = calls.find((c) => c.method === 'POST' && c.url === '/api/v1/work-orders')
      expect(createCall).toBeDefined()
      expect(createCall?.body).toMatchObject({
        asset_id: 'ast-1',
        job_template_id: 'tpl-genset-250',
        title: 'PM 250 Jam Genset 01',
        wo_type: 'MAINTENANCE',
        priority: 'HIGH',
        estimated_duration_minutes: 150,
        estimated_cost: '500000',
      })
    })
  })

  it('renders Alat Dipinjam tab with KPIs, overdue badge, and return action', async () => {
    handlers['GET /api/v1/work-orders/tools/loans'] = () => ({
      status: 200,
      body: {
        summary: {
          total_loaned: 2,
          total_overdue: 1,
          total_reserved: 3,
        },
        items: [
          {
            id: 'tl-loan-1',
            work_order_id: 'wo-2',
            work_order_no: 'WO-2026-0002',
            work_order_title: 'Perbaikan kebocoran seal pompa',
            work_order_status: 'DIKERJAKAN',
            site_id: 'site-1',
            site_name: 'Cabang Surabaya',
            tool_name: 'Tang Ampere Fluke 376',
            tool_asset_id: 'tool-ast-1',
            tool_asset_code: 'AU-007',
            tool_asset_name: 'Tang Ampere Fluke 376',
            planned_qty: 1,
            status: 'DIPINJAM',
            reserved_from: '2026-05-01T01:00:00Z',
            reserved_until: '2026-05-02T10:00:00Z',
            borrower_employee_id: 'emp-1',
            borrower_name: 'Hendra Wijaya',
            notes: '',
            is_overdue: true,
          },
        ],
        total: 1,
      },
    })
    handlers['GET /api/v1/asset-conditions'] = () => ({
      status: 200,
      body: { items: [{ id: 'cond-good', code: 'BAIK', name: 'Baik', severity: 10, is_active: true, version: 1 }] },
    })
    handlers['POST /api/v1/work-orders/wo-2/tools/tl-loan-1/return'] = () => ({
      status: 200,
      body: {
        tool: {
          id: 'tl-loan-1',
          tool_name: 'Tang Ampere Fluke 376',
          tool_asset_id: 'tool-ast-1',
          tool_asset_code: 'AU-007',
          tool_asset_name: 'Tang Ampere Fluke 376',
          planned_qty: 1,
          status: 'DIKEMBALIKAN',
          notes: '',
        },
        version: 5,
      },
    })

    renderPage()
    await screen.findByRole('button', { name: 'WO-2026-0001' })

    await userEvent.click(screen.getByRole('tab', { name: /Alat Dipinjam/i }))

    expect(await screen.findByText('Sedang Dipinjam')).toBeInTheDocument()
    expect(screen.getByText('Terlambat Kembali')).toBeInTheDocument()
    const loanTable = await screen.findByRole('table', { name: /Daftar peminjaman dan reservasi alat/i })
    expect(within(loanTable).getByText('AU-007')).toBeInTheDocument()
    expect(within(loanTable).getByText('Terlambat')).toBeInTheDocument()

    // Click Kembalikan -> opens ReturnToolDialog -> confirm
    await userEvent.click(within(loanTable).getByRole('button', { name: /Kembalikan/i }))
    const returnDialog = await screen.findByRole('dialog', { name: /Kembalikan Alat Kerja/i })
    await userEvent.click(within(returnDialog).getByRole('button', { name: /Konfirmasi Pengembalian/i }))

    await waitFor(() => {
      const returnCall = calls.find(
        (c) => c.method === 'POST' && c.url === '/api/v1/work-orders/wo-2/tools/tl-loan-1/return',
      )
      expect(returnCall).toBeDefined()
    })
  })

  it('supports checkout and return actions inside WorkOrderDetailModal', async () => {
    const woWithReservedTool: WorkOrderDetail = {
      ...inProgressWo,
      tools: [
        {
          id: 'tl-res-1',
          tool_name: 'Tang Ampere Fluke 376',
          tool_asset_id: 'tool-ast-1',
          tool_asset_code: 'AU-007',
          tool_asset_name: 'Tang Ampere Fluke 376',
          planned_qty: 1,
          status: 'DIPESAN',
          reserved_from: '2026-06-15T01:00:00Z',
          reserved_until: '2026-06-15T10:00:00Z',
          borrower_employee_id: 'emp-1',
          borrower_name: 'Hendra Wijaya',
          notes: 'Uji arus beban',
        },
      ],
    }

    handlers['GET /api/v1/work-orders/wo-2'] = () => ({ status: 200, body: woWithReservedTool })
    handlers['GET /api/v1/asset-conditions'] = () => ({
      status: 200,
      body: { items: [{ id: 'cond-good', code: 'BAIK', name: 'Baik', severity: 10, is_active: true, version: 1 }] },
    })
    handlers['POST /api/v1/work-orders/wo-2/tools/tl-res-1/checkout'] = () => ({
      status: 200,
      body: {
        tool: { ...woWithReservedTool.tools[0], status: 'DIPINJAM' },
        version: 5,
      },
    })
    handlers['POST /api/v1/work-orders/wo-2/tools/tl-res-1/return'] = () => ({
      status: 200,
      body: {
        tool: {
          ...woWithReservedTool.tools[0],
          status: 'DIKEMBALIKAN',
          return_condition_id: 'cond-good',
          return_condition_name: 'Baik',
        },
        version: 6,
      },
    })

    renderPage()
    await userEvent.click(await screen.findByRole('button', { name: 'WO-2026-0002' }))
    const detailDialog = await screen.findByRole('dialog', { name: /Detail Work Order/i })

    await userEvent.click(within(detailDialog).getByRole('tab', { name: /Part & Alat/i }))
    expect(within(detailDialog).getByText('Reservasi & Peminjaman Alat')).toBeInTheDocument()
    expect(within(detailDialog).getByText('AU-007')).toBeInTheDocument()

    // Checkout tool -> status transitions to Dipinjam
    await userEvent.click(within(detailDialog).getByRole('button', { name: /Pinjamkan/i }))
    expect(await within(detailDialog).findByText('Dipinjam')).toBeInTheDocument()

    // Return tool -> opens ReturnToolDialog -> confirms -> status becomes Dikembalikan
    await userEvent.click(within(detailDialog).getByRole('button', { name: /Kembalikan/i }))
    const returnDialog = await screen.findByRole('dialog', { name: /Kembalikan Alat Kerja/i })
    await userEvent.click(within(returnDialog).getByRole('button', { name: /Konfirmasi Pengembalian/i }))

    expect(await within(detailDialog).findByText('Dikembalikan')).toBeInTheDocument()
  })
})
