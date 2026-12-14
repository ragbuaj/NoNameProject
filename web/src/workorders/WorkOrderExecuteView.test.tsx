import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'
import { ApiError } from '@/org/api'

import { workOrderErrorMessage, type WorkOrderDetail } from './api'
import { WorkOrderExecuteView } from './WorkOrderExecuteView'

const failureCodesFixture = [
  { id: 'sym-1', kind: 'SYMPTOM', parent_id: null, code: 'SYM-VIB', name: 'Getaran Berlebih', is_active: true, version: 1 },
  { id: 'sym-2', kind: 'SYMPTOM', parent_id: null, code: 'SYM-LEAK', name: 'Kebocoran Oli', is_active: true, version: 1 },
  { id: 'cau-1', kind: 'CAUSE', parent_id: 'sym-1', code: 'CAU-BRG', name: 'Bearing Aus', is_active: true, version: 1 },
  { id: 'cau-2', kind: 'CAUSE', parent_id: 'sym-2', code: 'CAU-SEAL', name: 'Seal Robek', is_active: true, version: 1 },
  { id: 'act-1', kind: 'ACTION', parent_id: 'cau-1', code: 'ACT-RPL', name: 'Ganti Bearing', is_active: true, version: 1 },
]

const conditionsFixture = [
  { id: 'cond-good', code: 'BAIK', name: 'Baik / Normal', severity: 10, is_active: true, version: 1 },
  { id: 'cond-warn', code: 'RUSAK_RINGAN', name: 'Rusak Ringan', severity: 50, is_active: true, version: 1 },
]

function makeDetail(overrides: Partial<WorkOrderDetail> = {}): WorkOrderDetail {
  return {
    id: 'wo-exec-1',
    wo_no: 'WO-2026-0042',
    work_request_id: null,
    asset_id: 'ast-1',
    asset_code: 'PMP-001',
    asset_name: 'Pompa Cooling Tower 1',
    company_id: 'co-1',
    site_id: 'site-1',
    site_name: 'Pabrik Utama',
    department_id: 'dep-1',
    department_name: 'Maintenance',
    title: 'Penggantian bearing pompa utama',
    description: 'Cek getaran dan ganti bearing jika aus.',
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
    assigned_employee_name: 'Budi Teknisi',
    vendor_id: null,
    vendor_name: null,
    scheduled_start: null,
    scheduled_end: null,
    estimated_duration_minutes: 60,
    estimated_cost: '500000',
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
    created_by: 'u-1',
    created_by_name: 'Supervisor',
    version: 2,
    created_at: '2026-06-10T07:00:00Z',
    updated_at: '2026-06-10T08:00:00Z',
    allowed_transitions: ['DITUNDA', 'SELESAI'],
    tasks: [
      { id: 't-1', seq: 1, title: 'Pasang LOTO panel', description: 'Pastikan arus mati', is_completed: false },
      { id: 't-2', seq: 2, title: 'Uji getaran setelah pasang', description: '', is_completed: true },
    ],
    parts: [
      {
        id: 'p-1',
        part_name: 'Bearing SKF 6205',
        part_code: 'BRG-6205',
        asset_component_id: null,
        planned_qty: '2',
        actual_qty: '0',
        unit: 'pcs',
        unit_cost: '150000',
        component_action: null,
        component_event_recorded: false,
        notes: '',
      },
    ],
    tools: [],
    labor: [
      {
        id: 'l-1',
        employee_id: 'emp-1',
        employee_name: 'Budi Teknisi',
        role_label: 'Teknisi Mekanik',
        planned_minutes: 60,
        actual_minutes: 0,
        timer_started_at: null,
        hourly_rate: '100000',
        notes: '',
      },
    ],
    photos: [],
    status_history: [],
    ...overrides,
  }
}

function renderExecuteView(
  detail: WorkOrderDetail,
  handlers: { onBack?: () => void; onUpdated?: (d: WorkOrderDetail) => void; onCompleted?: (d: WorkOrderDetail) => void } = {},
) {
  return render(
    <ToastProvider>
      <WorkOrderExecuteView
        woId={detail.id}
        token="tok-test"
        initialDetail={detail}
        onBack={handlers.onBack ?? vi.fn()}
        onUpdated={handlers.onUpdated}
        onCompleted={handlers.onCompleted}
      />
    </ToastProvider>,
  )
}

beforeEach(() => {
  window.localStorage.removeItem('nonameproject.locale')
})

afterEach(() => {
  vi.unstubAllGlobals()
  window.localStorage.removeItem('nonameproject.locale')
})

describe('WorkOrderExecuteView', () => {
  it('optimistically toggles a checklist item and reverts with danger toast on failure', async () => {
    const detail = makeDetail()
    let failNext = false
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString()
      const method = init?.method ?? 'GET'
      if (url === `/api/v1/work-orders/${detail.id}` && method === 'GET') {
        return new Response(JSON.stringify(detail), { status: 200 })
      }
      if (url === '/api/v1/failure-codes') {
        return new Response(JSON.stringify({ items: failureCodesFixture }), { status: 200 })
      }
      if (url === '/api/v1/asset-conditions') {
        return new Response(JSON.stringify({ items: conditionsFixture }), { status: 200 })
      }
      if (url === `/api/v1/work-orders/${detail.id}/tasks/t-1` && method === 'PATCH') {
        if (failNext) {
          return new Response(JSON.stringify({ error: 'invalid_status' }), { status: 409 })
        }
        const body = JSON.parse(String(init?.body)) as { is_completed: boolean }
        return new Response(
          JSON.stringify({
            task: { ...detail.tasks[0], is_completed: body.is_completed },
            version: 3,
          }),
          { status: 200 },
        )
      }
      return new Response('{}', { status: 200 })
    })
    vi.stubGlobal('fetch', fetchMock)

    const user = userEvent.setup()
    renderExecuteView(detail)

    const taskBtn = await screen.findByRole('checkbox', { name: /Pasang LOTO panel/i })
    expect(taskBtn).toHaveAttribute('aria-checked', 'false')

    // Success toggle
    await user.click(taskBtn)
    await waitFor(() => expect(taskBtn).toHaveAttribute('aria-checked', 'true'))

    // Now fail next toggle -> should revert back to true and show error toast
    failNext = true
    await user.click(taskBtn)
    await waitFor(() => expect(taskBtn).toHaveAttribute('aria-checked', 'true'))
    expect(await screen.findByText('Gagal memperbarui checklist')).toBeInTheDocument()
  })

  it('starts and pauses the labor timer and updates the completion gate', async () => {
    const detail = makeDetail({
      tasks: [{ id: 't-1', seq: 1, title: 'Done task', description: '', is_completed: true }],
      post_work_condition_id: 'cond-good',
    })
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString()
      const method = init?.method ?? 'GET'
      if (url === `/api/v1/work-orders/${detail.id}` && method === 'GET') {
        return new Response(JSON.stringify(detail), { status: 200 })
      }
      if (url === '/api/v1/failure-codes') {
        return new Response(JSON.stringify({ items: failureCodesFixture }), { status: 200 })
      }
      if (url === '/api/v1/asset-conditions') {
        return new Response(JSON.stringify({ items: conditionsFixture }), { status: 200 })
      }
      if (url === `/api/v1/work-orders/${detail.id}/labor/timer` && method === 'POST') {
        const body = JSON.parse(String(init?.body)) as { action: 'START' | 'PAUSE' }
        if (body.action === 'START') {
          return new Response(
            JSON.stringify({
              labor: {
                ...detail.labor[0],
                timer_started_at: new Date().toISOString(),
              },
              version: 3,
            }),
            { status: 200 },
          )
        }
        return new Response(
          JSON.stringify({
            labor: {
              ...detail.labor[0],
              actual_minutes: 15,
              timer_started_at: null,
            },
            version: 4,
          }),
          { status: 200 },
        )
      }
      return new Response('{}', { status: 200 })
    })
    vi.stubGlobal('fetch', fetchMock)

    const user = userEvent.setup()
    renderExecuteView(detail)

    // Initially all requirements met -> Selesaikan WO is enabled
    const completeBtn = await screen.findByRole('button', { name: /Selesaikan WO/i })
    expect(completeBtn).toBeEnabled()

    // Switch to Jam Kerja tab & start timer
    await user.click(screen.getByRole('tab', { name: /Jam Kerja/i }))
    await user.click(screen.getByRole('button', { name: /Mulai Timer/i }))

    // Timer running -> Jeda Timer appears & Selesaikan WO becomes disabled
    expect(await screen.findByRole('button', { name: /Jeda Timer/i })).toBeInTheDocument()
    expect(screen.getByText('Timer masih berjalan')).toBeInTheDocument()
    expect(completeBtn).toBeDisabled()

    // Pause timer -> Selesaikan WO re-enables and actual minutes shown
    await user.click(screen.getByRole('button', { name: /Jeda Timer/i }))
    await waitFor(() => expect(completeBtn).toBeEnabled())
    expect(screen.getByText(/Total aktual: 15 menit/i)).toBeInTheDocument()
  })

  it('records actual part with component action INSTALL', async () => {
    const detail = makeDetail()
    let postedPartBody: Record<string, unknown> | null = null

    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = typeof input === 'string' ? input : input.toString()
        const method = init?.method ?? 'GET'
        if (url === `/api/v1/work-orders/${detail.id}` && method === 'GET') {
          return new Response(JSON.stringify(detail), { status: 200 })
        }
        if (url === '/api/v1/failure-codes') {
          return new Response(JSON.stringify({ items: failureCodesFixture }), { status: 200 })
        }
        if (url === '/api/v1/asset-conditions') {
          return new Response(JSON.stringify({ items: conditionsFixture }), { status: 200 })
        }
        if (url.startsWith('/api/v1/assets?')) {
          return new Response(
            JSON.stringify({
              items: [
                {
                  id: 'comp-1',
                  asset_code: 'CMP-BRG-01',
                  name: 'Bearing Motor Cadangan',
                  status: 'IDLE',
                  site: { id: 'site-1', name: 'Pabrik Utama' },
                },
              ],
              total: 1,
            }),
            { status: 200 },
          )
        }
        if (url === `/api/v1/work-orders/${detail.id}/parts/actual` && method === 'POST') {
          postedPartBody = JSON.parse(String(init?.body)) as Record<string, unknown>
          return new Response(
            JSON.stringify({
              part: {
                id: 'p-new',
                part_name: String(postedPartBody.part_name),
                part_code: String(postedPartBody.part_code ?? ''),
                asset_component_id: postedPartBody.asset_component_id ?? null,
                planned_qty: '0',
                actual_qty: String(postedPartBody.actual_qty),
                unit: String(postedPartBody.unit ?? 'pcs'),
                unit_cost: '0',
                component_action: postedPartBody.component_action ?? null,
                component_event_recorded: true,
                notes: '',
              },
              version: 3,
            }),
            { status: 200 },
          )
        }
        return new Response('{}', { status: 200 })
      }),
    )

    const user = userEvent.setup()
    renderExecuteView(detail)

    await user.click(screen.getByRole('tab', { name: /Part/i }))
    await user.type(screen.getByLabelText(/Cari \/ Scan kode komponen aset/i), 'CMP-BRG')
    await user.click(await screen.findByRole('button', { name: /CMP-BRG-01/i }))
    await user.click(screen.getByRole('button', { name: 'Pasang komponen' }))
    await user.click(screen.getByRole('button', { name: /Catat Penggunaan Part/i }))

    await waitFor(() => expect(postedPartBody).not.toBeNull())
    expect(postedPartBody).toMatchObject({
      asset_component_id: 'comp-1',
      component_action: 'INSTALL',
      actual_qty: '1',
    })
    expect(await screen.findByText('Riwayat komponen tercatat')).toBeInTheDocument()
  })

  it('cascades failure codes, saves post-work condition, and unlocks Selesaikan WO', async () => {
    const detail = makeDetail({
      tasks: [{ id: 't-1', seq: 1, title: 'Pasang LOTO panel', description: '', is_completed: true }],
      post_work_condition_id: null,
    })
    const onCompleted = vi.fn()
    let patchBody: Record<string, unknown> | null = null

    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = typeof input === 'string' ? input : input.toString()
        const method = init?.method ?? 'GET'
        if (url === `/api/v1/work-orders/${detail.id}` && method === 'GET') {
          return new Response(JSON.stringify(detail), { status: 200 })
        }
        if (url === '/api/v1/failure-codes') {
          return new Response(JSON.stringify({ items: failureCodesFixture }), { status: 200 })
        }
        if (url === '/api/v1/asset-conditions') {
          return new Response(JSON.stringify({ items: conditionsFixture }), { status: 200 })
        }
        if (url === `/api/v1/work-orders/${detail.id}/execution` && method === 'PATCH') {
          patchBody = JSON.parse(String(init?.body)) as Record<string, unknown>
          return new Response(
            JSON.stringify({
              ...detail,
              version: 3,
              failure_symptom_id: patchBody.failure_symptom_id,
              failure_cause_id: patchBody.failure_cause_id,
              failure_action_id: patchBody.failure_action_id,
              post_work_condition_id: patchBody.post_work_condition_id,
              completion_notes: patchBody.completion_notes,
            }),
            { status: 200 },
          )
        }
        if (url === `/api/v1/work-orders/${detail.id}/transition` && method === 'POST') {
          return new Response(
            JSON.stringify({
              ...detail,
              version: 4,
              status: 'SELESAI',
              post_work_condition_id: 'cond-good',
            }),
            { status: 200 },
          )
        }
        return new Response('{}', { status: 200 })
      }),
    )

    const user = userEvent.setup()
    renderExecuteView(detail, { onCompleted })

    // Selesaikan WO is disabled because condition is missing
    const completeBtn = await screen.findByRole('button', { name: /Selesaikan WO/i })
    expect(completeBtn).toBeDisabled()
    expect(completeBtn).toHaveAttribute('aria-describedby')
    expect(screen.getByText('Kondisi aset belum diisi')).toBeInTheDocument()

    // Open Hasil Kerja tab
    await user.click(screen.getByRole('tab', { name: /Hasil Kerja/i }))

    // Cause and Action selects are disabled before Symptom is chosen
    expect(screen.getByLabelText(/Penyebab/i)).toBeDisabled()
    expect(screen.getByLabelText(/Tindakan/i)).toBeDisabled()

    // Pick Symptom -> enables Cause
    await user.click(screen.getByLabelText(/Gejala/i))
    await user.click(await screen.findByRole('option', { name: /SYM-VIB — Getaran Berlebih/i }))
    expect(screen.getByLabelText(/Penyebab/i)).toBeEnabled()

    // Pick Cause -> enables Action
    await user.click(screen.getByLabelText(/Penyebab/i))
    await user.click(await screen.findByRole('option', { name: /CAU-BRG — Bearing Aus/i }))
    expect(screen.getByLabelText(/Tindakan/i)).toBeEnabled()

    // Pick Action
    await user.click(screen.getByLabelText(/Tindakan/i))
    await user.click(await screen.findByRole('option', { name: /ACT-RPL — Ganti Bearing/i }))

    // Pick Post-Work Condition
    await user.click(screen.getByLabelText(/Kondisi Aset Setelah Kerja/i))
    await user.click(await screen.findByRole('option', { name: /BAIK — Baik \/ Normal/i }))

    // Type notes and save
    await user.type(screen.getByLabelText(/Catatan hasil kerja/i), 'Getaran kembali normal.')
    await user.click(screen.getByRole('button', { name: /Simpan Hasil Kerja/i }))

    await waitFor(() => expect(patchBody).not.toBeNull())
    expect(patchBody).toMatchObject({
      version: 2,
      failure_symptom_id: 'sym-1',
      failure_cause_id: 'cau-1',
      failure_action_id: 'act-1',
      post_work_condition_id: 'cond-good',
      completion_notes: 'Getaran kembali normal.',
    })

    // Selesaikan WO is now enabled -> click to complete
    await waitFor(() => expect(completeBtn).toBeEnabled())
    await user.click(completeBtn)
    await waitFor(() => expect(onCompleted).toHaveBeenCalledTimes(1))
  })

  it('uploads a photo using { photo, version } response and merges version without re-fetching detail', async () => {
    const detail = makeDetail({ version: 2 })
    let getDetailCount = 0
    const onUpdated = vi.fn()

    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = typeof input === 'string' ? input : input.toString()
        const method = init?.method ?? 'GET'
        if (url === `/api/v1/work-orders/${detail.id}` && method === 'GET') {
          getDetailCount += 1
          return new Response(JSON.stringify(detail), { status: 200 })
        }
        if (url === '/api/v1/failure-codes') {
          return new Response(JSON.stringify({ items: failureCodesFixture }), { status: 200 })
        }
        if (url === '/api/v1/asset-conditions') {
          return new Response(JSON.stringify({ items: conditionsFixture }), { status: 200 })
        }
        if (url === `/api/v1/work-orders/${detail.id}/photos/upload` && method === 'POST') {
          return new Response(
            JSON.stringify({
              photo: {
                id: 'ph-1',
                phase: 'BEFORE',
                file_name: 'before.jpg',
                content_type: 'image/jpeg',
                size_bytes: 2048,
                uploaded_by: 'u-1',
                created_at: '2026-06-10T08:05:00Z',
              },
              upload_url: 'https://storage.example.test/upload/ph-1',
              expires_in: 300,
            }),
            { status: 201 },
          )
        }
        if (url === 'https://storage.example.test/upload/ph-1' && method === 'PUT') {
          return new Response(null, { status: 200 })
        }
        if (url === `/api/v1/work-orders/${detail.id}/photos/ph-1/complete` && method === 'POST') {
          return new Response(
            JSON.stringify({
              photo: {
                id: 'ph-1',
                phase: 'BEFORE',
                file_name: 'before.jpg',
                content_type: 'image/jpeg',
                size_bytes: 2048,
                uploaded_by: 'u-1',
                created_at: '2026-06-10T08:05:00Z',
              },
              version: 5,
            }),
            { status: 200 },
          )
        }
        return new Response('{}', { status: 200 })
      }),
    )

    const user = userEvent.setup()
    const { container } = renderExecuteView(detail, { onUpdated })

    await user.click(screen.getByRole('tab', { name: /Foto/i }))
    const fileInput = container.querySelector('input[type="file"]') as HTMLInputElement
    expect(fileInput).toHaveAttribute('tabindex', '-1')
    expect(fileInput).toHaveAttribute('aria-hidden', 'true')
    const file = new File(['fake-jpg'], 'before.jpg', { type: 'image/jpeg' })
    await user.upload(fileInput, file)

    expect(await screen.findByText('before.jpg')).toBeInTheDocument()
    await waitFor(() =>
      expect(onUpdated).toHaveBeenCalledWith(expect.objectContaining({ version: 5 })),
    )
    expect(getDetailCount).toBe(1)
  })

  it('maps new execution error codes in workOrderErrorMessage', () => {
    expect(
      workOrderErrorMessage(
        new ApiError(422, 'completion_requirements_unmet', {}, [], [
          'tasks_incomplete',
          'timer_running',
          'condition_required',
        ]),
        'id',
      ),
    ).toContain('kondisi aset setelah kerja belum diisi')
    expect(
      workOrderErrorMessage(
        new ApiError(422, 'completion_requirements_unmet', {}, [], ['condition_required']),
        'en',
      ),
    ).toContain('post-work asset condition is missing')
    expect(workOrderErrorMessage(new ApiError(409, 'timer_already_running'), 'en')).toContain(
      'already running',
    )
    expect(workOrderErrorMessage(new ApiError(409, 'timer_not_running'), 'id')).toContain(
      'Tidak ada timer',
    )
    expect(workOrderErrorMessage(new ApiError(409, 'file_changed'), 'en')).toContain(
      'uploaded file changed',
    )
    expect(workOrderErrorMessage(new ApiError(422, 'photo_limit_reached'), 'en')).toContain(
      'Maximum number of photos',
    )
    expect(workOrderErrorMessage(new ApiError(422, 'invalid_failure_hierarchy'), 'id')).toContain(
      'Gejala',
    )
    expect(workOrderErrorMessage(new ApiError(422, 'condition_inactive'), 'en')).toContain(
      'inactive',
    )
    expect(
      workOrderErrorMessage(
        new ApiError(422, 'validation_failed', { asset_component_id: 'already_installed' }),
        'en',
      ),
    ).toContain('already installed')
    expect(
      workOrderErrorMessage(
        new ApiError(422, 'validation_failed', { actual_qty: 'invalid' }),
        'id',
      ),
    ).toContain('lebih dari 0')
  })
})
