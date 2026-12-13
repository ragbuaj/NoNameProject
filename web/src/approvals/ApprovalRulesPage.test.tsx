import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'

import type { ApprovalRule } from './api'
import { ApprovalRulesPage } from './ApprovalRulesPage'

const renderPage = (token = 'tok-1') =>
  render(
    <ToastProvider>
      <ApprovalRulesPage token={token} />
    </ToastProvider>,
  )

const sampleRule: ApprovalRule = {
  id: 'rule-1',
  name: 'WO Biaya Tinggi',
  document_type: 'WORK_ORDER',
  min_cost: '5000000.00',
  max_cost: '25000000.00',
  site_id: 'site-1',
  category_id: 'cat-1',
  priority: 'HIGH',
  priority_order: 10,
  is_active: true,
  version: 3,
  created_by: 'user-admin',
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-02T00:00:00Z',
  steps: [
    {
      id: 'st-1',
      step_no: 1,
      approver_type: 'ROLE',
      role_id: 'role-spv',
      site_mode: 'DOCUMENT_SITE',
      parent_levels: null,
      specific_site_id: null,
      user_id: null,
      reminder_hours: 12,
      timeout_hours: 24,
      escalation_type: 'NEXT_STEP',
      escalation_role_id: null,
      escalation_user_id: null,
    },
    {
      id: 'st-2',
      step_no: 2,
      approver_type: 'ROLE',
      role_id: 'role-mgr',
      site_mode: 'PARENT_SITE',
      parent_levels: 1,
      specific_site_id: null,
      user_id: null,
      reminder_hours: 24,
      timeout_hours: 48,
      escalation_type: 'TENANT_ADMIN',
      escalation_role_id: null,
      escalation_user_id: null,
    },
  ],
}

type Reply = { status: number; body?: unknown }
type Handler = (body: unknown) => Reply | Promise<Reply>

let routes: Record<string, Handler>
let calls: { key: string; body: unknown }[]

beforeEach(() => {
  calls = []
  routes = {
    'GET /api/v1/approval-rules': () => ({ status: 200, body: { items: [sampleRule] } }),
    'GET /api/v1/roles': () => ({
      status: 200,
      body: {
        items: [
          {
            id: 'role-spv',
            name: 'Supervisor Site',
            description: '',
            builtin_key: null,
            permissions: [],
            assigned_users: 2,
            version: 1,
          },
          {
            id: 'role-mgr',
            name: 'Regional Manager',
            description: '',
            builtin_key: null,
            permissions: [],
            assigned_users: 1,
            version: 1,
          },
        ],
      },
    }),
    'GET /api/v1/users': () => ({
      status: 200,
      body: {
        items: [
          { id: 'user-1', email: 'budi@example.com', display_name: 'Budi', status: 'ACTIVE' },
        ],
      },
    }),
    'GET /api/v1/asset-categories': () => ({
      status: 200,
      body: {
        items: [
          { id: 'cat-1', code: 'KDR', name: 'Kendaraan', fields: [], is_active: true, version: 1 },
        ],
      },
    }),
    'GET /api/v1/companies': () => ({
      status: 200,
      body: {
        items: [{ id: 'comp-1', code: 'PT', name: 'PT Nusantara', is_active: true, version: 1 }],
      },
    }),
    'GET /api/v1/sites?company_id=comp-1': () => ({
      status: 200,
      body: {
        items: [
          {
            id: 'site-1',
            company_id: 'comp-1',
            parent_site_id: null,
            code: 'JKT',
            name: 'Jakarta HQ',
            is_active: true,
            version: 1,
          },
        ],
      },
    }),
  }

  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
      const key = `${init.method ?? 'GET'} ${input.toString()}`
      const body = init.body ? JSON.parse(String(init.body)) : undefined
      calls.push({ key, body })
      const reply = (await routes[key]?.(body)) ?? { status: 404, body: { error: 'not_found' } }
      return new Response(reply.body === undefined ? null : JSON.stringify(reply.body), {
        status: reply.status,
      })
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ApprovalRulesPage', () => {
  it('renders rules list with conditions and steps count, and renders empty state', async () => {
    renderPage()

    expect(await screen.findByText('WO Biaya Tinggi')).toBeInTheDocument()
    expect(screen.getByText('Work Order')).toBeInTheDocument()
    expect(screen.getByText('2 langkah')).toBeInTheDocument()
    expect(screen.getByText(/Prioritas: Tinggi/)).toBeInTheDocument()
    expect(await screen.findByText(/Site: Jakarta HQ/)).toBeInTheDocument()
    expect(await screen.findByText(/Kategori aset: Kendaraan/)).toBeInTheDocument()
    expect(screen.getByText('Aktif')).toBeInTheDocument()
  })

  it('renders empty state and handles 403 on optional reference lookups gracefully', async () => {
    routes['GET /api/v1/approval-rules'] = () => ({ status: 200, body: { items: [] } })
    routes['GET /api/v1/roles'] = () => ({ status: 403, body: { error: 'forbidden' } })
    routes['GET /api/v1/users'] = () => ({ status: 403, body: { error: 'forbidden' } })
    routes['GET /api/v1/asset-categories'] = () => ({ status: 403, body: { error: 'forbidden' } })
    routes['GET /api/v1/companies'] = () => ({ status: 403, body: { error: 'forbidden' } })

    renderPage()

    expect(await screen.findByText('Belum ada aturan approval')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('filters rules by document_type', async () => {
    const user = userEvent.setup()
    const transferRule: ApprovalRule = {
      ...sampleRule,
      id: 'rule-2',
      name: 'Mutasi Antar Cabang',
      document_type: 'TRANSFER',
      steps: [sampleRule.steps[0]],
    }
    routes['GET /api/v1/approval-rules?document_type=TRANSFER'] = () => ({
      status: 200,
      body: { items: [transferRule] },
    })

    renderPage()
    await screen.findByText('WO Biaya Tinggi')

    await user.click(screen.getByLabelText('Jenis dokumen'))
    await user.click(screen.getByRole('option', { name: 'Mutasi Aset' }))

    expect(await screen.findByText('Mutasi Antar Cabang')).toBeInTheDocument()
    expect(screen.queryByText('WO Biaya Tinggi')).not.toBeInTheDocument()
    expect(calls.some((c) => c.key === 'GET /api/v1/approval-rules?document_type=TRANSFER')).toBe(
      true,
    )
  })

  it('creates a multi-step approval rule with exact POST payload and toast', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/approval-rules'] = (body) => ({
      status: 201,
      body: { ...(body as object), id: 'rule-new', version: 1 },
    })

    renderPage()
    await screen.findByText('WO Biaya Tinggi')

    await user.click(screen.getByRole('button', { name: 'Tambah aturan' }))
    const dialog = screen.getByRole('dialog')

    await user.type(within(dialog).getByLabelText(/^Nama aturan/), 'Persetujuan WO Berjenjang')
    await user.type(within(dialog).getByLabelText(/^Biaya minimum/), '1000000')
    await user.type(within(dialog).getByLabelText(/^Biaya maksimum/), '50000000')

    // Step 1: ROLE at DOCUMENT_SITE
    const step1 = within(dialog).getByRole('region', { name: 'Langkah 1' })
    await user.click(within(step1).getByLabelText(/^Role/))
    await user.click(screen.getByRole('option', { name: 'Supervisor Site' }))
    await user.type(within(step1).getByLabelText(/^Pengingat/), '12')
    await user.type(within(step1).getByLabelText(/^Timeout eskalasi/), '24')

    // Add Step 2: ROLE at PARENT_SITE level 1
    await user.click(within(dialog).getByRole('button', { name: 'Tambah langkah' }))
    const step2 = within(dialog).getByRole('region', { name: 'Langkah 2' })
    await user.click(within(step2).getByLabelText(/^Role/))
    await user.click(screen.getByRole('option', { name: 'Regional Manager' }))
    await user.click(within(step2).getByLabelText(/^Mode site/))
    await user.click(screen.getByRole('option', { name: 'Kantor induk (naik N tingkat)' }))
    expect(within(step2).getByLabelText(/^Naik tingkat/)).toHaveValue(1)

    await user.click(within(dialog).getByRole('button', { name: 'Simpan' }))

    expect(await screen.findByText('Aturan approval berhasil disimpan.')).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    const postCall = calls.find((c) => c.key === 'POST /api/v1/approval-rules')
    expect(postCall?.body).toEqual({
      name: 'Persetujuan WO Berjenjang',
      document_type: 'WORK_ORDER',
      min_cost: '1000000',
      max_cost: '50000000',
      site_id: null,
      category_id: null,
      priority: null,
      priority_order: 100,
      is_active: true,
      steps: [
        {
          step_no: 1,
          approver_type: 'ROLE',
          role_id: 'role-spv',
          site_mode: 'DOCUMENT_SITE',
          parent_levels: null,
          specific_site_id: null,
          user_id: null,
          reminder_hours: 12,
          timeout_hours: 24,
          escalation_type: 'NEXT_STEP',
          escalation_role_id: null,
          escalation_user_id: null,
        },
        {
          step_no: 2,
          approver_type: 'ROLE',
          role_id: 'role-mgr',
          site_mode: 'PARENT_SITE',
          parent_levels: 1,
          specific_site_id: null,
          user_id: null,
          reminder_hours: null,
          timeout_hours: null,
          escalation_type: 'NEXT_STEP',
          escalation_role_id: null,
          escalation_user_id: null,
        },
      ],
    })
  })

  it('validates client-side errors without calling the API', async () => {
    const user = userEvent.setup()
    renderPage()
    await screen.findByText('WO Biaya Tinggi')

    await user.click(screen.getByRole('button', { name: 'Tambah aturan' }))
    const dialog = screen.getByRole('dialog')

    // Leave name empty, set min_cost > max_cost, set reminder_hours >= timeout_hours, leave role_id empty
    await user.type(within(dialog).getByLabelText(/^Biaya minimum/), '5000')
    await user.type(within(dialog).getByLabelText(/^Biaya maksimum/), '1000')

    const step1 = within(dialog).getByRole('region', { name: 'Langkah 1' })
    await user.type(within(step1).getByLabelText(/^Pengingat/), '24')
    await user.type(within(step1).getByLabelText(/^Timeout eskalasi/), '24')

    await user.click(within(dialog).getByRole('button', { name: 'Simpan' }))

    const alerts = within(dialog).getAllByRole('alert')
    const alertText = alerts.map((el) => el.textContent).join(' | ')
    expect(alertText).toContain('Nama aturan wajib diisi.')
    expect(alertText).toContain('Biaya maksimum harus lebih besar atau sama dengan biaya minimum.')
    expect(alertText).toContain('Role wajib dipilih.')
    expect(alertText).toContain('Pengingat harus lebih kecil dari timeout eskalasi.')

    // No POST or PATCH was sent
    expect(calls.filter((c) => c.key.startsWith('POST') || c.key.startsWith('PATCH'))).toEqual([])
  })

  it('edits an existing rule sending version via PATCH and deletes a rule with toast', async () => {
    const user = userEvent.setup()
    routes['PATCH /api/v1/approval-rules/rule-1'] = (body) => ({
      status: 200,
      body: { ...sampleRule, ...(body as object), version: 4 },
    })
    routes['DELETE /api/v1/approval-rules/rule-1'] = () => ({ status: 204 })

    renderPage()
    await screen.findByText('WO Biaya Tinggi')

    // Edit rule
    await user.click(screen.getByRole('button', { name: 'Ubah' }))
    const dialog = screen.getByRole('dialog')
    const nameInput = within(dialog).getByLabelText(/^Nama aturan/)
    await user.clear(nameInput)
    await user.type(nameInput, 'WO Biaya Tinggi Revisi')
    await user.click(within(dialog).getByRole('button', { name: 'Simpan' }))

    expect(await screen.findByText('Aturan approval berhasil disimpan.')).toBeInTheDocument()
    const patchCall = calls.find((c) => c.key === 'PATCH /api/v1/approval-rules/rule-1')
    expect(patchCall?.body).toMatchObject({
      name: 'WO Biaya Tinggi Revisi',
      version: 3,
    })

    // Delete rule
    await user.click(screen.getByRole('button', { name: 'Hapus' }))
    const confirmDialog = screen.getByRole('dialog')
    await user.click(within(confirmDialog).getByRole('button', { name: 'Hapus' }))

    expect(await screen.findByText('Aturan approval berhasil dihapus.')).toBeInTheDocument()
    expect(calls.some((c) => c.key === 'DELETE /api/v1/approval-rules/rule-1')).toBe(true)
  })

  it('refreshes rule version on 409 version_conflict so retry succeeds without losing edits', async () => {
    const user = userEvent.setup()
    let patchCount = 0
    routes['PATCH /api/v1/approval-rules/rule-1'] = (body) => {
      patchCount += 1
      if (patchCount === 1) {
        return { status: 409, body: { error: 'version_conflict' } }
      }
      return { status: 200, body: { ...sampleRule, ...(body as object), version: 5 } }
    }
    routes['GET /api/v1/approval-rules/rule-1'] = () => ({
      status: 200,
      body: { ...sampleRule, version: 4 },
    })

    renderPage()
    await screen.findByText('WO Biaya Tinggi')

    await user.click(screen.getByRole('button', { name: 'Ubah' }))
    const dialog = screen.getByRole('dialog')
    const nameInput = within(dialog).getByLabelText(/^Nama aturan/)
    await user.clear(nameInput)
    await user.type(nameInput, 'WO Konflik')
    await user.click(within(dialog).getByRole('button', { name: 'Simpan' }))

    // Version conflict notice appears and edited value is preserved
    expect(
      await within(dialog).findByText(/Data sudah diubah oleh pengguna lain/),
    ).toBeInTheDocument()
    expect(within(dialog).getByLabelText(/^Nama aturan/)).toHaveValue('WO Konflik')

    // Retry uses refreshed version 4
    await user.click(within(dialog).getByRole('button', { name: 'Simpan' }))
    expect(await screen.findByText('Aturan approval berhasil disimpan.')).toBeInTheDocument()
    const patches = calls.filter((c) => c.key === 'PATCH /api/v1/approval-rules/rule-1')
    expect(patches).toHaveLength(2)
    expect(patches[0].body).toMatchObject({ version: 3 })
    expect(patches[1].body).toMatchObject({ version: 4, name: 'WO Konflik' })
  })

  it('links aria-describedby, focuses first invalid field, clears errors on edit and step reorder', async () => {
    const user = userEvent.setup()
    renderPage()
    await screen.findByText('WO Biaya Tinggi')

    await user.click(screen.getByRole('button', { name: 'Tambah aturan' }))
    const dialog = screen.getByRole('dialog')

    // Add a second step and submit with empty name + empty roles
    await user.click(within(dialog).getByRole('button', { name: 'Tambah langkah' }))
    await user.click(within(dialog).getByRole('button', { name: 'Simpan' }))

    const nameInput = within(dialog).getByLabelText(/^Nama aturan/)
    expect(nameInput).toHaveAttribute('aria-invalid', 'true')
    expect(nameInput).toHaveAttribute('aria-describedby', 'rule-name-error')
    expect(document.getElementById('rule-name-error')).toHaveTextContent('Nama aturan wajib diisi.')
    expect(nameInput).toHaveFocus()

    const step1 = within(dialog).getByRole('region', { name: 'Langkah 1' })
    const step1Role = within(step1).getByLabelText(/^Role/)
    expect(step1Role).toHaveAttribute('aria-describedby', 'step-0-role-error')
    expect(document.getElementById('step-0-role-error')).toHaveTextContent('Role wajib dipilih.')

    // Typing clears the name error immediately
    await user.type(nameInput, 'Aturan Baru')
    expect(nameInput).toHaveAttribute('aria-invalid', 'false')
    expect(nameInput).not.toHaveAttribute('aria-describedby')

    // Moving step 2 up clears step-keyed errors so stale errors do not attach to the wrong step
    const step2 = within(dialog).getByRole('region', { name: 'Langkah 2' })
    await user.click(within(step2).getByRole('button', { name: 'Pindahkan Langkah 2 ke atas' }))
    expect(document.getElementById('step-0-role-error')).toBeNull()
    expect(document.getElementById('step-1-role-error')).toBeNull()
  })

  it('validates max name length (120) and fallback UUID format client-side', async () => {
    const user = userEvent.setup()
    routes['GET /api/v1/roles'] = () => ({ status: 403, body: { error: 'forbidden' } })
    routes['GET /api/v1/users'] = () => ({ status: 403, body: { error: 'forbidden' } })
    routes['GET /api/v1/companies'] = () => ({ status: 403, body: { error: 'forbidden' } })

    renderPage()
    await screen.findByText('WO Biaya Tinggi')

    await user.click(screen.getByRole('button', { name: 'Tambah aturan' }))
    const dialog = screen.getByRole('dialog')

    const nameInput = within(dialog).getByLabelText(/^Nama aturan/)
    await user.type(nameInput, 'A'.repeat(121))

    const step1 = within(dialog).getByRole('region', { name: 'Langkah 1' })
    const roleInput = within(step1).getByPlaceholderText('UUID role')
    await user.type(roleInput, 'not-a-uuid')

    await user.click(within(dialog).getByRole('button', { name: 'Simpan' }))

    expect(document.getElementById('rule-name-error')).toHaveTextContent(
      'Nama aturan maksimal 120 karakter.',
    )
    expect(document.getElementById('step-0-role-error')).toHaveTextContent(
      'Format UUID role tidak valid.',
    )
    expect(calls.filter((c) => c.key.startsWith('POST'))).toEqual([])
  })

  it('maps 422 server field errors (including steps[i].foo) and focuses the first invalid field', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/approval-rules'] = () => ({
      status: 422,
      body: {
        error: 'validation_failed',
        fields: {
          'steps[0].role_id': 'not_found',
          priority_order: 'out_of_range',
        },
      },
    })

    renderPage()
    await screen.findByText('WO Biaya Tinggi')

    await user.click(screen.getByRole('button', { name: 'Tambah aturan' }))
    const dialog = screen.getByRole('dialog')

    await user.type(within(dialog).getByLabelText(/^Nama aturan/), 'Rule Validasi Server')
    const step1 = within(dialog).getByRole('region', { name: 'Langkah 1' })
    await user.click(within(step1).getByLabelText(/^Role/))
    await user.click(screen.getByRole('option', { name: 'Supervisor Site' }))

    await user.click(within(dialog).getByRole('button', { name: 'Simpan' }))

    const orderInput = within(dialog).getByLabelText(/^Urutan evaluasi/)
    expect(await screen.findByText('Nilai di luar rentang yang diizinkan.')).toBeInTheDocument()
    expect(orderInput).toHaveAttribute('aria-invalid', 'true')
    expect(orderInput).toHaveAttribute('aria-describedby', 'rule-priority-order-error')
    expect(orderInput).toHaveFocus()

    expect(document.getElementById('step-0-role-error')).toHaveTextContent(
      'Data referensi tidak ditemukan.',
    )
  })
})
