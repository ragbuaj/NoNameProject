import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'
import { PermContext, type PermState } from '@/shell/permState'

import type { ApprovalDelegation, ApprovalInboxItem, ApprovalRequest } from './api'
import { ApprovalInboxPage } from './ApprovalInboxPage'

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

function renderInbox(
  token = 'tok',
  permState: PermState = { status: 'ready', held: new Set(['approval_rule.manage']) },
) {
  return render(
    <PermContext.Provider value={permState}>
      <ToastProvider>
        <ApprovalInboxPage token={token} />
      </ToastProvider>
    </PermContext.Provider>,
  )
}

const sampleRequest: ApprovalRequest = {
  id: 'req-1',
  document_type: 'WORK_ORDER',
  document_id: 'doc-1111-2222',
  document_ref: 'WO-2026-0042',
  round: 1,
  rule_id: 'rule-1',
  rule_name: 'WO Biaya Tinggi',
  company_id: 'co-1',
  site_id: 'site-1',
  department_id: null,
  category_id: null,
  cost: '15000000',
  priority: 'HIGH',
  requester_user_id: 'u-req',
  status: 'PENDING',
  current_step_no: 2,
  total_steps: 3,
  version: 4,
  submitted_at: '2026-05-01T08:00:00Z',
  decided_at: null,
  steps: [
    {
      id: 'st-1',
      step_no: 1,
      approver_type: 'ROLE',
      role_id: 'r-spv',
      site_mode: 'DOCUMENT_SITE',
      parent_levels: null,
      specific_site_id: null,
      user_id: null,
      reminder_hours: 12,
      timeout_hours: 24,
      escalation_type: 'NEXT_STEP',
      escalation_role_id: null,
      escalation_user_id: null,
      resolved_site_id: 'site-1',
      status: 'APPROVED',
      activated_at: '2026-05-01T08:00:00Z',
      reminded_at: null,
      due_at: '2026-05-02T08:00:00Z',
      decided_at: '2026-05-01T10:00:00Z',
    },
    {
      id: 'st-2',
      step_no: 2,
      approver_type: 'ROLE',
      role_id: 'r-mgr',
      site_mode: 'PARENT_SITE',
      parent_levels: 1,
      specific_site_id: null,
      user_id: null,
      reminder_hours: 24,
      timeout_hours: 48,
      escalation_type: 'TENANT_ADMIN',
      escalation_role_id: null,
      escalation_user_id: null,
      resolved_site_id: 'site-hq',
      status: 'PENDING',
      activated_at: '2026-05-01T10:00:00Z',
      reminded_at: null,
      due_at: '2026-05-03T10:00:00Z',
      decided_at: null,
    },
  ],
  actions: [
    {
      id: 'act-1',
      step_no: 0,
      action: 'SUBMITTED',
      actor_user_id: 'u-req',
      on_behalf_of_user_id: null,
      note: 'Mohon segera diproses',
      created_at: '2026-05-01T08:00:00Z',
    },
    {
      id: 'act-2',
      step_no: 1,
      action: 'APPROVED',
      actor_user_id: 'u-spv',
      on_behalf_of_user_id: 'u-orig-spv',
      note: 'Sudah dicek lapangan',
      created_at: '2026-05-01T10:00:00Z',
    },
  ],
}

const sampleInboxItem: ApprovalInboxItem = {
  request: sampleRequest,
  on_behalf_of_user_id: 'u-delegator',
}

const activeDelegation: ApprovalDelegation = {
  id: 'del-1',
  delegator_user_id: 'u-me',
  delegate_user_id: 'u-delegate-1',
  document_type: 'WORK_ORDER',
  starts_at: '2026-05-10T00:00:00Z',
  ends_at: '2026-05-20T23:59:59Z',
  reason: 'Cuti tahunan',
  status: 'ACTIVE',
  revoked_at: null,
  revoked_by: null,
  created_at: '2026-05-01T00:00:00Z',
}

type Handler = (init: RequestInit) => { status: number; body?: unknown }

let routes: Record<string, Handler>
let calls: { key: string; body: unknown; auth: string | null }[]

beforeEach(() => {
  calls = []
  mockMatchMedia(false)
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  routes = {
    'GET /api/v1/approvals/inbox': () => ({
      status: 200,
      body: { items: [sampleInboxItem] },
    }),
    'GET /api/v1/approvals/requests': () => ({
      status: 200,
      body: { items: [sampleRequest] },
    }),
    'GET /api/v1/approvals/requests/req-1': () => ({
      status: 200,
      body: sampleRequest,
    }),
    'GET /api/v1/approval-delegations': () => ({
      status: 200,
      body: { items: [activeDelegation] },
    }),
    'GET /api/v1/users': () => ({
      status: 403,
      body: { error: 'forbidden' },
    }),
  }

  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
      const key = `${init.method ?? 'GET'} ${input.toString()}`
      const headers = new Headers(init.headers)
      calls.push({
        key,
        body: init.body ? JSON.parse(String(init.body)) : undefined,
        auth: headers.get('Authorization'),
      })
      const r = routes[key]?.(init) ?? {
        status: 404,
        body: { error: 'not_found' },
      }
      return new Response(r.body === undefined ? null : JSON.stringify(r.body), { status: r.status })
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('ApprovalInboxPage', () => {
  it('renders inbox items with delegation badge, step progress, cost, and priority, and handles empty state', async () => {
    renderInbox('tok-1')

    expect(await screen.findByText('WO-2026-0042')).toBeInTheDocument()
    expect(screen.getByText('Work Order')).toBeInTheDocument()
    expect(screen.getByText('Tinggi')).toBeInTheDocument()
    expect(screen.getByText('Atas nama delegator')).toBeInTheDocument()
    expect(screen.getByText('Langkah 2 dari 3')).toBeInTheDocument()
    expect(screen.getByText(/15\.000\.000/)).toBeInTheDocument()
    expect(calls.every((c) => c.auth === 'Bearer tok-1')).toBe(true)

    // Empty state
    routes['GET /api/v1/approvals/inbox'] = () => ({ status: 200, body: { items: [] } })
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: /Muat ulang/ }))
    expect(await screen.findByText('Tidak ada persetujuan menunggu')).toBeInTheDocument()
  })

  it('opens Request Detail and shows snapshot steps and decision history', async () => {
    const user = userEvent.setup()
    renderInbox()

    await screen.findByText('WO-2026-0042')
    await user.click(screen.getByRole('button', { name: /Lihat detail/ }))

    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText('Tahapan persetujuan (snapshot)')).toBeInTheDocument()
    expect(within(dialog).getByText('Site dokumen')).toBeInTheDocument()
    expect(within(dialog).getByText('Kantor induk (naik N tingkat)')).toBeInTheDocument()
    expect(within(dialog).getByText('Riwayat keputusan')).toBeInTheDocument()
    expect(within(dialog).getByText('Mohon segera diproses')).toBeInTheDocument()
    expect(within(dialog).getByText('Sudah dicek lapangan')).toBeInTheDocument()
  })

  it('approves a request with its version and displays a success toast', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/approvals/requests/req-1/approve'] = () => ({
      status: 200,
      body: { ...sampleRequest, status: 'APPROVED', version: 5 },
    })

    renderInbox()
    await screen.findByText('WO-2026-0042')

    await user.click(screen.getByRole('button', { name: 'Setujui' }))
    const dialog = await screen.findByRole('dialog')
    await user.type(within(dialog).getByLabelText(/Catatan/), 'Disetujui sesuai anggaran')
    await user.click(within(dialog).getByRole('button', { name: 'Setujui' }))

    expect(await screen.findByText('Pengajuan berhasil disetujui.')).toBeInTheDocument()
    const approveCall = calls.find((c) => c.key === 'POST /api/v1/approvals/requests/req-1/approve')
    expect(approveCall?.body).toEqual({ version: 4, note: 'Disetujui sesuai anggaran' })
  })

  it('blocks rejection without a reason and submits once reason is provided', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/approvals/requests/req-1/reject'] = () => ({
      status: 200,
      body: { ...sampleRequest, status: 'REJECTED', version: 5 },
    })

    renderInbox()
    await screen.findByText('WO-2026-0042')

    await user.click(screen.getByRole('button', { name: 'Tolak' }))
    const dialog = await screen.findByRole('dialog')

    // Submit empty -> blocked with role="alert"
    await user.click(within(dialog).getByRole('button', { name: 'Tolak' }))
    const alert = within(dialog).getByRole('alert')
    expect(alert).toHaveTextContent('Alasan penolakan wajib diisi.')
    expect(calls.some((c) => c.key === 'POST /api/v1/approvals/requests/req-1/reject')).toBe(false)

    // Fill reason and submit
    await user.type(within(dialog).getByLabelText(/Alasan penolakan/), 'Biaya belum ada penawaran pembanding')
    await user.click(within(dialog).getByRole('button', { name: 'Tolak' }))

    expect(await screen.findByText('Pengajuan ditolak dan dikembalikan ke pembuat.')).toBeInTheDocument()
    const rejectCall = calls.find((c) => c.key === 'POST /api/v1/approvals/requests/req-1/reject')
    expect(rejectCall?.body).toEqual({ version: 4, note: 'Biaya belum ada penawaran pembanding' })
  })

  it('opens mobile BottomSheet with sticky bottom CTA for detail and decision', async () => {
    mockMatchMedia(true)
    const user = userEvent.setup()
    routes['POST /api/v1/approvals/requests/req-1/approve'] = () => ({
      status: 200,
      body: { ...sampleRequest, status: 'APPROVED', version: 5 },
    })

    renderInbox()
    await screen.findByText('WO-2026-0042')

    // Open detail in BottomSheet
    await user.click(screen.getByRole('button', { name: /Lihat detail/ }))
    const detailSheet = await screen.findByRole('dialog', { name: 'Detail Pengajuan' })
    const detailCta = await within(detailSheet).findByTestId('mobile-detail-cta')
    expect(detailCta.className).toContain('sticky')

    // Tap Approve from sticky bottom CTA -> opens Decision BottomSheet
    await user.click(within(detailCta).getByRole('button', { name: 'Setujui' }))
    const decisionSheet = await screen.findByRole('dialog', { name: 'Setujui pengajuan' })
    const decisionCta = within(decisionSheet).getByTestId('mobile-decision-cta')
    expect(decisionCta.className).toContain('sticky')

    await user.click(within(decisionCta).getByRole('button', { name: 'Setujui' }))
    expect(await screen.findByText('Pengajuan berhasil disetujui.')).toBeInTheDocument()
  })

const DELEGATE_UUID = '11111111-1111-4111-8111-111111111111'

  it('validates ends_at > starts_at when creating a delegation and revokes an active delegation', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/approval-delegations'] = () => ({
      status: 201,
      body: {
        ...activeDelegation,
        id: 'del-2',
        delegate_user_id: DELEGATE_UUID,
        reason: 'Dinas luar kota',
      },
    })
    routes['POST /api/v1/approval-delegations/del-1/revoke'] = () => ({
      status: 200,
      body: { ...activeDelegation, status: 'REVOKED', revoked_at: '2026-05-02T00:00:00Z' },
    })

    renderInbox()
    await screen.findByText('WO-2026-0042')

    // Does not eagerly fetch /api/v1/users without role.manage permission
    expect(calls.some((c) => c.key === 'GET /api/v1/users')).toBe(false)

    // Switch to Delegasi tab
    await user.click(screen.getByRole('tab', { name: 'Delegasi' }))
    expect(await screen.findByText('Cuti tahunan')).toBeInTheDocument()
    // UTC date formatting prevents shifting 23:59:59Z into the next day in UTC+7
    expect(screen.getByText(/10 Mei 2026 – 20 Mei 2026/)).toBeInTheDocument()

    // Open Add Delegation dialog
    await user.click(screen.getByRole('button', { name: /Tambah delegasi/ }))
    const dialog = await screen.findByRole('dialog')

    // Invalid UUID format is blocked client-side and focuses the invalid input
    const delegateInput = within(dialog).getByLabelText(/Penerima delegasi/)
    await user.type(delegateInput, 'not-a-uuid')
    await user.click(within(dialog).getByRole('button', { name: 'Simpan' }))
    expect(delegateInput).toHaveAttribute('aria-invalid', 'true')
    const describedBy = delegateInput.getAttribute('aria-describedby')
    expect(describedBy).toBeTruthy()
    expect(document.getElementById(describedBy!)).toHaveTextContent('Format UUID pengguna tidak valid.')
    expect(delegateInput).toHaveFocus()

    await user.clear(delegateInput)
    await user.type(delegateInput, DELEGATE_UUID)

    // Pick starts_at = day 15, ends_at = day 10 (invalid: ends_at < starts_at)
    await user.click(within(dialog).getByLabelText(/Mulai berlaku/))
    await user.click(screen.getByRole('button', { name: /^15 / }))

    await user.click(within(dialog).getByLabelText(/Berakhir pada/))
    await user.click(screen.getByRole('button', { name: /^10 / }))

    await user.click(within(dialog).getByRole('button', { name: 'Simpan' }))
    expect(within(dialog).getByRole('alert')).toHaveTextContent('Tanggal berakhir harus setelah tanggal mulai.')
    expect(calls.some((c) => c.key === 'POST /api/v1/approval-delegations')).toBe(false)

    // Fix ends_at = day 20 (valid)
    await user.click(within(dialog).getByLabelText(/Berakhir pada/))
    await user.click(screen.getByRole('button', { name: /^20 / }))
    await user.type(within(dialog).getByLabelText(/Alasan/), 'Dinas luar kota')

    await user.click(within(dialog).getByRole('button', { name: 'Simpan' }))
    expect(await screen.findByText('Delegasi berhasil dibuat.')).toBeInTheDocument()
    const createCall = calls.find((c) => c.key === 'POST /api/v1/approval-delegations')
    expect(createCall).toBeDefined()
    const createBody = createCall?.body as
      | { delegate_user_id: string; document_type: string | null; reason: string; starts_at: string; ends_at: string }
      | undefined
    expect(createBody).toMatchObject({
      delegate_user_id: DELEGATE_UUID,
      document_type: null,
      reason: 'Dinas luar kota',
    })
    expect(createBody?.starts_at).toMatch(/15T00:00:00Z$/)
    expect(createBody?.ends_at).toMatch(/20T23:59:59Z$/)

    // Revoke active delegation
    await user.click(screen.getByRole('button', { name: 'Cabut' }))
    expect(await screen.findByText('Delegasi berhasil dicabut.')).toBeInTheDocument()
    expect(calls.some((c) => c.key === 'POST /api/v1/approval-delegations/del-1/revoke')).toBe(true)
  })

  it('handles 409 version_conflict in DecisionModal by showing inline alert, refreshing lists, and disabling submit when closed', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/approvals/requests/req-1/approve'] = () => ({
      status: 409,
      body: { error: 'version_conflict' },
    })
    routes['GET /api/v1/approvals/requests/req-1'] = () => ({
      status: 200,
      body: { ...sampleRequest, status: 'APPROVED', version: 5 },
    })

    renderInbox()
    await screen.findByText('WO-2026-0042')

    const initialInboxCalls = calls.filter((c) => c.key === 'GET /api/v1/approvals/inbox').length
    await user.click(screen.getByRole('button', { name: 'Setujui' }))
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Setujui' }))

    expect(
      await within(dialog).findByText('Data sudah diubah oleh pengguna lain. Data terbaru telah dimuat ulang.'),
    ).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Setujui' })).toBeDisabled()
    expect(calls.filter((c) => c.key === 'GET /api/v1/approvals/inbox').length).toBeGreaterThan(initialInboxCalls)
  })

  it('maps 422 field errors in AddDelegationModal to inline alerts and focuses the invalid field', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/approval-delegations'] = () => ({
      status: 422,
      body: {
        error: 'validation_failed',
        fields: { delegate_user_id: 'cannot_delegate_to_self' },
      },
    })

    renderInbox()
    await screen.findByText('WO-2026-0042')

    await user.click(screen.getByRole('tab', { name: 'Delegasi' }))
    await user.click(screen.getByRole('button', { name: /Tambah delegasi/ }))
    const dialog = await screen.findByRole('dialog')

    const delegateInput = within(dialog).getByLabelText(/Penerima delegasi/)
    await user.type(delegateInput, DELEGATE_UUID)
    await user.click(within(dialog).getByLabelText(/Mulai berlaku/))
    await user.click(screen.getByRole('button', { name: /^15 / }))
    await user.click(within(dialog).getByLabelText(/Berakhir pada/))
    await user.click(screen.getByRole('button', { name: /^20 / }))

    await user.click(within(dialog).getByRole('button', { name: 'Simpan' }))
    expect(
      await within(dialog).findByText('Anda tidak dapat mendelegasikan persetujuan ke diri sendiri.'),
    ).toBeInTheDocument()
    expect(delegateInput).toHaveAttribute('aria-invalid', 'true')
    expect(delegateInput).toHaveFocus()
  })

  it('hides decision buttons in RequestDetailModal when request status is ESCALATED', async () => {
    const user = userEvent.setup()
    routes['GET /api/v1/approvals/requests/req-1'] = () => ({
      status: 200,
      body: { ...sampleRequest, status: 'ESCALATED' },
    })

    renderInbox()
    await screen.findByText('WO-2026-0042')
    await user.click(screen.getByRole('button', { name: /Lihat detail/ }))

    const dialog = await screen.findByRole('dialog')
    await within(dialog).findByText('Tahapan persetujuan (snapshot)')
    expect(within(dialog).queryByRole('button', { name: 'Setujui' })).not.toBeInTheDocument()
    expect(within(dialog).queryByRole('button', { name: 'Tolak' })).not.toBeInTheDocument()
  })
})
