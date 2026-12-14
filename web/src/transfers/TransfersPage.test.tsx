import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'
import { PermContext, type PermState } from '@/shell/permState'

import type { TransferDetail } from './api'
import { TransfersPage } from './TransfersPage'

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

const draftTransfer: TransferDetail = {
  id: 'tr-1',
  transfer_no: 'MUT-2026-001',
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
  status: 'DRAFT',
  reason: 'Cadangan daya operasional Cabang Surabaya',
  shipping_ref: '',
  handover_notes: '',
  current_approval_request_id: null,
  requested_by: 'u-1',
  requested_by_name: 'Agus Salim',
  submitted_at: null,
  approved_at: null,
  shipped_at: null,
  shipped_by: null,
  shipped_by_name: '',
  received_at: null,
  received_by: null,
  received_by_name: '',
  line_count: 1,
  version: 1,
  created_at: '2026-06-01T08:00:00Z',
  updated_at: '2026-06-01T08:00:00Z',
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
}

const approvedTransfer: TransferDetail = {
  ...draftTransfer,
  id: 'tr-2',
  transfer_no: 'MUT-2026-002',
  status: 'DISETUJUI',
  submitted_at: '2026-06-02T08:00:00Z',
  approved_at: '2026-06-02T10:00:00Z',
  version: 2,
}

const inTransitTransfer: TransferDetail = {
  ...approvedTransfer,
  id: 'tr-3',
  transfer_no: 'MUT-2026-003',
  status: 'DALAM_PERJALANAN',
  shipping_ref: 'SJ-2026-0411',
  shipped_at: '2026-06-03T09:00:00Z',
  shipped_by: 'u-1',
  shipped_by_name: 'Agus Salim',
  version: 3,
}

interface RecordedCall {
  method: string
  url: string
  body: unknown
}

let calls: RecordedCall[]
let store: Map<string, TransferDetail>
let nextSubmitError: { status: number; code: string } | null

function renderPage(permState?: PermState) {
  const perms: PermState = permState ?? {
    status: 'ready',
    held: new Set(['asset.transfer.request', 'asset.read']),
  }
  return render(
    <PermContext.Provider value={perms}>
      <ToastProvider>
        <TransfersPage token="tok-transfer-test" />
      </ToastProvider>
    </PermContext.Provider>,
  )
}

beforeEach(() => {
  mockMatchMedia(false)
  window.localStorage.removeItem('nonameproject.locale')
  calls = []
  nextSubmitError = null
  store = new Map<string, TransferDetail>([
    [draftTransfer.id, structuredClone(draftTransfer)],
    [approvedTransfer.id, structuredClone(approvedTransfer)],
    [inTransitTransfer.id, structuredClone(inTransitTransfer)],
  ])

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

      if (method === 'GET' && path === '/api/v1/transfers') {
        const items = Array.from(store.values())
        return new Response(
          JSON.stringify({
            summary: {
              total_draft: items.filter((i) => i.status === 'DRAFT').length,
              total_pending: items.filter((i) => i.status === 'DIAJUKAN').length,
              total_approved: items.filter((i) => i.status === 'DISETUJUI').length,
              total_in_transit: items.filter((i) => i.status === 'DALAM_PERJALANAN').length,
              total_received: items.filter((i) => i.status === 'DITERIMA').length,
            },
            items,
            total: items.length,
            limit: 25,
            offset: 0,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }

      if (method === 'POST' && path === '/api/v1/transfers') {
        const body = parsedBody as {
          to_site_id: string
          to_location_id: string
          reason: string
          lines: Array<{ asset_id: string }>
        }
        const created: TransferDetail = {
          ...structuredClone(draftTransfer),
          id: 'tr-new',
          transfer_no: 'MUT-2026-099',
          to_site_id: body.to_site_id,
          to_location_id: body.to_location_id,
          reason: body.reason,
          line_count: body.lines.length,
          version: 1,
        }
        store.set(created.id, created)
        return new Response(JSON.stringify(created), {
          status: 201,
          headers: { 'Content-Type': 'application/json' },
        })
      }

      const detailMatch = /^\/api\/v1\/transfers\/([^/]+)$/.exec(path)
      if (method === 'GET' && detailMatch) {
        const found = store.get(detailMatch[1])
        if (!found) return new Response(JSON.stringify({ error: 'not_found' }), { status: 404 })
        return new Response(JSON.stringify(found), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }

      const actionMatch = /^\/api\/v1\/transfers\/([^/]+)\/(submit|ship|receive|cancel)$/.exec(path)
      if (method === 'POST' && actionMatch) {
        const [, id, action] = actionMatch
        const current = store.get(id)
        if (!current) return new Response(JSON.stringify({ error: 'not_found' }), { status: 404 })

        if (action === 'submit' && nextSubmitError) {
          const err = nextSubmitError
          nextSubmitError = null
          return new Response(JSON.stringify({ error: err.code }), {
            status: err.status,
            headers: { 'Content-Type': 'application/json' },
          })
        }

        const updated = structuredClone(current)
        updated.version += 1
        if (action === 'submit') {
          updated.status = 'DIAJUKAN'
          updated.submitted_at = '2026-06-05T08:00:00Z'
        } else if (action === 'ship') {
          const body = parsedBody as { shipping_ref?: string }
          updated.status = 'DALAM_PERJALANAN'
          updated.shipping_ref = body.shipping_ref ?? ''
          updated.shipped_at = '2026-06-05T09:00:00Z'
          updated.shipped_by_name = 'Agus Salim'
        } else if (action === 'receive') {
          const body = parsedBody as { handover_notes?: string }
          updated.status = 'DITERIMA'
          updated.handover_notes = body.handover_notes ?? ''
          updated.received_at = '2026-06-05T10:00:00Z'
          updated.received_by_name = 'Dedi Pratama'
        } else if (action === 'cancel') {
          updated.status = 'DIBATALKAN'
        }
        store.set(id, updated)
        return new Response(JSON.stringify(updated), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }

      if (method === 'GET' && path === '/api/v1/companies') {
        return new Response(
          JSON.stringify({
            items: [{ id: 'comp-1', code: 'PT', name: 'PT Nusantara', is_active: true, version: 1 }],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }

      if (method === 'GET' && path === '/api/v1/sites') {
        return new Response(
          JSON.stringify({
            items: [
              { id: 'site-1', company_id: 'comp-1', parent_site_id: null, code: 'HQ', name: 'Kantor Pusat', is_active: true, version: 1 },
              { id: 'site-2', company_id: 'comp-1', parent_site_id: 'site-1', code: 'SBY', name: 'Cabang Surabaya', is_active: true, version: 1 },
            ],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }

      if (method === 'GET' && path === '/api/v1/departments') {
        return new Response(
          JSON.stringify({
            items: [{ id: 'dept-2', company_id: 'comp-1', code: 'FAS', name: 'Fasilitas Cabang', is_active: true, version: 1 }],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }

      if (method === 'GET' && path === '/api/v1/employees') {
        return new Response(
          JSON.stringify({
            items: [{ id: 'emp-2', company_id: 'comp-1', site_id: 'site-2', department_id: 'dept-2', employee_no: 'EMP-02', name: 'Dedi Pratama', position: 'Kepala Cabang', is_active: true, user: null, version: 1 }],
            next_cursor: null,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }

      if (method === 'GET' && path === '/api/v1/locations') {
        return new Response(
          JSON.stringify({
            items: [{ id: 'loc-2', site_id: 'site-2', parent_location_id: null, type: 'RUANGAN', warehouse_location_id: null, code: 'RG-01', name: 'Ruang Genset', is_active: true, version: 1 }],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }

      if (method === 'GET' && path === '/api/v1/assets') {
        return new Response(
          JSON.stringify({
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
              {
                id: 'ast-loaned',
                asset_code: 'TL-009',
                name: 'Bor Listrik Dipinjam',
                category: { id: 'cat-2', name: 'Alat' },
                company_id: 'comp-1',
                site: { id: 'site-1', name: 'Kantor Pusat' },
                location: { id: 'loc-1', name: 'Gudang Teknik' },
                department: { id: 'dept-1', name: 'Operasional' },
                status: 'DIPINJAM',
                is_tool: true,
                acquired_at: null,
                custom_fields: {},
                version: 1,
                component_count: 0,
                created_at: '2026-01-01T00:00:00Z',
                updated_at: '2026-01-01T00:00:00Z',
              },
            ],
            total: 2,
            limit: 100,
            offset: 0,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }

      if (method === 'GET' && path === '/api/v1/asset-conditions') {
        return new Response(
          JSON.stringify({
            items: [{ id: 'cond-1', code: 'BAIK', name: 'Baik', severity: 1, is_active: true, version: 1 }],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }

      return new Response(JSON.stringify({ items: [], total: 0 }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('TransfersPage', () => {
  it('renders KPI cards and transfer rows without raw underscores', async () => {
    renderPage()

    expect(await screen.findByText('MUT-2026-001')).toBeInTheDocument()
    expect(screen.getByText('MUT-2026-002')).toBeInTheDocument()
    expect(screen.getByText('MUT-2026-003')).toBeInTheDocument()

    expect(screen.getByTestId('kpi-pending')).toHaveTextContent('0')
    expect(screen.getByTestId('kpi-approved')).toHaveTextContent('1')
    expect(screen.getByTestId('kpi-in-transit')).toHaveTextContent('1')
    expect(screen.getByTestId('kpi-received')).toHaveTextContent('0')

    // Visible status badges never contain raw underscores
    expect(screen.queryByText('DALAM_PERJALANAN')).not.toBeInTheDocument()
    expect(screen.getAllByText('Dalam Perjalanan').length).toBeGreaterThan(0)
  })

  it('creates a new transfer request excluding ineligible assets', async () => {
    const user = userEvent.setup()
    renderPage()

    await screen.findByText('MUT-2026-001')

    await user.click(screen.getByRole('button', { name: /Buat Permintaan Mutasi/i }))
    const dialog = await screen.findByRole('dialog', { name: /Buat Permintaan Mutasi Aset/i })

    // Select origin site
    await user.click(within(dialog).getByLabelText(/Site Asal/i))
    await user.click(await screen.findByRole('option', { name: /Kantor Pusat/i }))

    // Eligible root asset appears with component count badge; DIPINJAM asset is excluded
    expect(await within(dialog).findByText('Genset Perkins 100 kVA')).toBeInTheDocument()
    expect(within(dialog).getByText(/\+2 komponen ikut berpindah/i)).toBeInTheDocument()
    expect(within(dialog).queryByText('Bor Listrik Dipinjam')).not.toBeInTheDocument()

    // Select the eligible asset
    await user.click(within(dialog).getByRole('checkbox'))

    // Select destination site & location
    await user.click(within(dialog).getByLabelText(/Site Tujuan/i))
    await user.click(await screen.findByRole('option', { name: /Cabang Surabaya/i }))

    await user.click(within(dialog).getByLabelText(/Lokasi Tujuan/i))
    await user.click(await screen.findByRole('option', { name: /Ruang Genset/i }))

    // Fill reason and submit
    await user.type(within(dialog).getByLabelText(/Alasan Mutasi/i), 'Relokasi unit cadangan')
    await user.click(within(dialog).getByRole('button', { name: /Simpan Draf Mutasi/i }))

    await waitFor(() => {
      expect(calls.some((c) => c.method === 'POST' && c.url === '/api/v1/transfers')).toBe(true)
    })
    expect(await screen.findByText(/Draf mutasi MUT-2026-099 berhasil disimpan/i)).toBeInTheDocument()
  })

  it('submits a DRAFT transfer for approval and handles 409 no_approval_rule', async () => {
    const user = userEvent.setup()
    renderPage()

    await screen.findByText('MUT-2026-001')
    await user.click(screen.getByRole('button', { name: 'Detail MUT-2026-001' }))

    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByTestId('transfer-stepper')).toBeInTheDocument()

    // First attempt returns 409 no_approval_rule
    nextSubmitError = { status: 409, code: 'no_approval_rule' }
    await user.click(within(dialog).getByRole('button', { name: /Ajukan Approval/i }))
    expect(
      (await screen.findAllByText(/Belum ada aturan approval aktif yang cocok/i)).length,
    ).toBeGreaterThan(0)

    // Second attempt succeeds
    await user.click(within(dialog).getByRole('button', { name: /Ajukan Approval/i }))
    await waitFor(() => {
      expect(
        calls.some((c) => c.method === 'POST' && c.url === '/api/v1/transfers/tr-1/submit'),
      ).toBe(true)
    })
    expect(await screen.findByText(/Mutasi MUT-2026-001 menunggu persetujuan/i)).toBeInTheDocument()
  })

  it('ships an approved transfer with shipping ref', async () => {
    const user = userEvent.setup()
    renderPage()

    await screen.findByText('MUT-2026-002')
    await user.click(screen.getByRole('button', { name: 'Detail MUT-2026-002' }))

    const dialog = await screen.findByRole('dialog')
    await user.click(await within(dialog).findByRole('button', { name: /Kirim Aset/i }))

    await user.type(within(dialog).getByLabelText(/No\. Surat Jalan/i), 'SJ-2026-0500')
    await user.click(within(dialog).getByRole('button', { name: /Konfirmasi Pengiriman/i }))

    await waitFor(() => {
      const shipCall = calls.find(
        (c) => c.method === 'POST' && c.url === '/api/v1/transfers/tr-2/ship',
      )
      expect(shipCall).toBeDefined()
      expect(shipCall?.body).toMatchObject({ version: 2, shipping_ref: 'SJ-2026-0500' })
    })
    expect(await screen.findByText(/MUT-2026-002 kini berstatus Dalam Perjalanan/i)).toBeInTheDocument()
  })

  it('receives an in-transit transfer with handover notes and MOVED notice', async () => {
    const user = userEvent.setup()
    renderPage()

    await screen.findByText('MUT-2026-003')
    await user.click(screen.getByRole('button', { name: 'Detail MUT-2026-003' }))

    const dialog = await screen.findByRole('dialog')
    await user.click(await within(dialog).findByRole('button', { name: /Konfirmasi Diterima/i }))

    expect(within(dialog).getByText(/mencatat riwayat perpindahan \(MOVED\)/i)).toBeInTheDocument()

    await user.type(
      within(dialog).getByLabelText(/Catatan Serah Terima/i),
      'Unit diterima baik dan lengkap',
    )
    await user.click(within(dialog).getByRole('button', { name: /Konfirmasi Serah Terima/i }))

    await waitFor(() => {
      const receiveCall = calls.find(
        (c) => c.method === 'POST' && c.url === '/api/v1/transfers/tr-3/receive',
      )
      expect(receiveCall).toBeDefined()
      expect(receiveCall?.body).toMatchObject({
        version: 3,
        handover_notes: 'Unit diterima baik dan lengkap',
      })
    })
    expect(
      await screen.findByText(/Mutasi MUT-2026-003 selesai dan aset telah berpindah/i),
    ).toBeInTheDocument()
  })
})
