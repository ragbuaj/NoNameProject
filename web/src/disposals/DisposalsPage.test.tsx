import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'
import { PermContext, type PermState } from '@/shell/permState'

import type { Disposal } from './api'
import { DisposalsPage } from './DisposalsPage'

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

const draftDisposal: Disposal = {
  id: 'dsp-1',
  disposal_no: 'DSP-2026-001',
  company_id: 'comp-1',
  site_id: 'site-1',
  site_code: 'HQ',
  site_name: 'Kantor Pusat',
  department_id: 'dept-1',
  department_name: 'Operasional',
  asset_id: 'ast-1',
  asset_code: 'AC-002',
  asset_name: 'AC Split Daikin 2 PK',
  asset_status: 'AKTIF',
  category_id: 'cat-1',
  category_name: 'HVAC',
  location_name: 'Ruang Rapat 2',
  acquisition_cost: '12500000.00',
  component_count: 2,
  method: 'SOLD',
  component_action: 'DETACH_IDLE',
  status: 'DRAFT',
  reason: 'Kompresor rusak berat dan biaya perbaikan melebihi nilai buku',
  proceeds_amount: '1850000.00',
  recipient_name: 'PT Bekas Jaya',
  disposal_date: '2026-06-15',
  current_approval_request_id: null,
  requested_by: 'u-1',
  requested_by_name: 'Agus Salim',
  submitted_at: null,
  approved_at: null,
  completed_at: null,
  version: 1,
  created_at: '2026-06-01T08:00:00Z',
  updated_at: '2026-06-01T08:00:00Z',
}

const pendingDisposal: Disposal = {
  ...draftDisposal,
  id: 'dsp-2',
  disposal_no: 'DSP-2026-002',
  asset_id: 'ast-2',
  asset_code: 'LP-005',
  asset_name: 'Laptop Lenovo L480',
  component_count: 0,
  method: 'SCRAPPED',
  component_action: 'DISPOSE_WITH_PARENT',
  status: 'DIAJUKAN',
  acquisition_cost: '8400000.00',
  proceeds_amount: null,
  recipient_name: '',
  submitted_at: '2026-06-02T09:00:00Z',
  version: 2,
}

const approvedDisposal: Disposal = {
  ...draftDisposal,
  id: 'dsp-3',
  disposal_no: 'DSP-2026-003',
  asset_id: 'ast-3',
  asset_code: 'FL-003',
  asset_name: 'Forklift Komatsu 2.5T',
  asset_status: 'DIHAPUSKAN',
  component_count: 0,
  method: 'DONATED',
  status: 'DISETUJUI',
  acquisition_cost: '48500000.00',
  proceeds_amount: null,
  recipient_name: 'SMK Negeri 2',
  submitted_at: '2026-06-02T09:00:00Z',
  approved_at: '2026-06-03T11:00:00Z',
  completed_at: '2026-06-03T11:00:00Z',
  version: 3,
}

interface RecordedCall {
  method: string
  url: string
  body: unknown
}

let calls: RecordedCall[]
let store: Map<string, Disposal>
let nextSubmitError: { status: number; code: string } | null

function renderPage(permList?: string[]) {
  const perms: PermState = {
    status: 'ready',
    held: new Set(permList ?? ['asset.disposal.request', 'asset.read', 'asset.cost.read']),
  }
  return render(
    <PermContext.Provider value={perms}>
      <ToastProvider>
        <DisposalsPage token="tok-disposal-test" />
      </ToastProvider>
    </PermContext.Provider>,
  )
}

beforeEach(() => {
  mockMatchMedia(false)
  window.localStorage.removeItem('nonameproject.locale')
  calls = []
  nextSubmitError = null
  store = new Map<string, Disposal>([
    [draftDisposal.id, structuredClone(draftDisposal)],
    [pendingDisposal.id, structuredClone(pendingDisposal)],
    [approvedDisposal.id, structuredClone(approvedDisposal)],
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

      if (method === 'GET' && path === '/api/v1/disposals') {
        const items = Array.from(store.values())
        return new Response(
          JSON.stringify({
            summary: {
              total_draft: items.filter((i) => i.status === 'DRAFT').length,
              total_pending: items.filter((i) => i.status === 'DIAJUKAN').length,
              total_approved: items.filter((i) => i.status === 'DISETUJUI').length,
              total_rejected: items.filter((i) => i.status === 'DITOLAK').length,
            },
            items,
            total: items.length,
            limit: 25,
            offset: 0,
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }

      if (method === 'POST' && path === '/api/v1/disposals') {
        const body = parsedBody as {
          asset_id: string
          method: Disposal['method']
          component_action?: Disposal['component_action']
          reason: string
          proceeds_amount?: string | null
          recipient_name?: string
          disposal_date?: string | null
        }
        const created: Disposal = {
          ...structuredClone(draftDisposal),
          id: 'dsp-new',
          disposal_no: 'DSP-2026-099',
          asset_id: body.asset_id,
          method: body.method,
          component_action: body.component_action ?? 'DISPOSE_WITH_PARENT',
          reason: body.reason,
          proceeds_amount: body.proceeds_amount ?? null,
          recipient_name: body.recipient_name ?? '',
          disposal_date: body.disposal_date ?? null,
          status: 'DRAFT',
          version: 1,
        }
        store.set(created.id, created)
        return new Response(JSON.stringify(created), {
          status: 201,
          headers: { 'Content-Type': 'application/json' },
        })
      }

      const detailMatch = /^\/api\/v1\/disposals\/([^/]+)$/.exec(path)
      if (method === 'GET' && detailMatch) {
        const found = store.get(detailMatch[1])
        if (!found) return new Response(JSON.stringify({ error: 'not_found' }), { status: 404 })
        return new Response(JSON.stringify(found), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }

      const actionMatch = /^\/api\/v1\/disposals\/([^/]+)\/(submit|cancel)$/.exec(path)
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
        } else if (action === 'cancel') {
          updated.status = 'DIBATALKAN'
        }
        store.set(id, updated)
        return new Response(JSON.stringify(updated), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      }

      if (method === 'GET' && path === '/api/v1/assets') {
        return new Response(
          JSON.stringify({
            items: [
              {
                id: 'ast-1',
                asset_code: 'AC-002',
                name: 'AC Split Daikin 2 PK',
                category: { id: 'cat-1', name: 'HVAC' },
                company_id: 'comp-1',
                site: { id: 'site-1', name: 'Kantor Pusat' },
                location: { id: 'loc-1', name: 'Ruang Rapat 2' },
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
                id: 'ast-disposed',
                asset_code: 'OLD-01',
                name: 'Printer Sudah Dihapuskan',
                category: { id: 'cat-2', name: 'IT' },
                company_id: 'comp-1',
                site: { id: 'site-1', name: 'Kantor Pusat' },
                location: { id: 'loc-1', name: 'Gudang' },
                department: { id: 'dept-1', name: 'Operasional' },
                status: 'DIHAPUSKAN',
                is_tool: false,
                acquired_at: null,
                custom_fields: {},
                version: 1,
                component_count: 0,
                created_at: '2026-01-01T00:00:00Z',
                updated_at: '2026-01-01T00:00:00Z',
              },
              {
                id: 'ast-loaned',
                asset_code: 'TL-009',
                name: 'Bor Listrik Dipinjam',
                category: { id: 'cat-3', name: 'Alat' },
                company_id: 'comp-1',
                site: { id: 'site-1', name: 'Kantor Pusat' },
                location: { id: 'loc-1', name: 'Gudang' },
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
            total: 3,
            limit: 100,
            offset: 0,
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

describe('DisposalsPage', () => {
  it('renders danger banner, KPI cards, and cost column when asset.cost.read is granted', async () => {
    renderPage(['asset.disposal.request', 'asset.read', 'asset.cost.read'])

    expect(await screen.findByText('DSP-2026-001')).toBeInTheDocument()
    expect(screen.getByText('DSP-2026-002')).toBeInTheDocument()
    expect(screen.getByText('DSP-2026-003')).toBeInTheDocument()

    // Permanent irreversible danger banner
    const banner = screen.getByTestId('disposal-danger-banner')
    expect(banner).toHaveTextContent(/Tindakan Tidak Dapat Dibatalkan/i)
    expect(banner).toHaveTextContent(/Dihapuskan/i)

    // KPI counts
    expect(screen.getByTestId('kpi-draft')).toHaveTextContent('1')
    expect(screen.getByTestId('kpi-pending')).toHaveTextContent('1')
    expect(screen.getByTestId('kpi-approved')).toHaveTextContent('1')
    expect(screen.getByTestId('kpi-rejected')).toHaveTextContent('0')

    // Cost column visible with IDR formatting
    expect(screen.getByText('Nilai Perolehan / Jual')).toBeInTheDocument()
    expect(screen.getByText('Rp 12.500.000')).toBeInTheDocument()
    expect(screen.getByText('Jual: Rp 1.850.000')).toBeInTheDocument()

    // No raw underscores in visible status/method labels
    expect(screen.queryByText('DISPOSE_WITH_PARENT')).not.toBeInTheDocument()
    expect(screen.queryByText('DETACH_IDLE')).not.toBeInTheDocument()
  })

  it('hides cost column and detail cost fields when asset.cost.read is absent', async () => {
    const user = userEvent.setup()
    renderPage(['asset.disposal.request', 'asset.read'])

    expect(await screen.findByText('DSP-2026-001')).toBeInTheDocument()
    expect(screen.queryByText('Nilai Perolehan / Jual')).not.toBeInTheDocument()
    expect(screen.queryByText('Rp 12.500.000')).not.toBeInTheDocument()

    // Open detail modal -> cost fields remain hidden
    await user.click(screen.getByRole('button', { name: 'Detail DSP-2026-001' }))
    const dialog = await screen.findByRole('dialog')
    expect(await within(dialog).findByTestId('disposal-stepper')).toBeInTheDocument()
    expect(within(dialog).queryByTestId('detail-acquisition-cost')).not.toBeInTheDocument()
    expect(within(dialog).queryByTestId('detail-proceeds-amount')).not.toBeInTheDocument()
  })

  it('creates a disposal with component action selector when selected asset has components', async () => {
    const user = userEvent.setup()
    renderPage()

    await screen.findByText('DSP-2026-001')

    await user.click(screen.getByRole('button', { name: /Ajukan Penghapusan/i }))
    const dialog = await screen.findByRole('dialog', { name: /Ajukan Penghapusan Aset/i })

    // Open asset select — ineligible DIHAPUSKAN & DIPINJAM assets are excluded
    await user.click(within(dialog).getByLabelText(/Aset Target/i))
    expect(await screen.findByRole('option', { name: /AC Split Daikin 2 PK/i })).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: /Printer Sudah Dihapuskan/i })).not.toBeInTheDocument()
    expect(screen.queryByRole('option', { name: /Bor Listrik Dipinjam/i })).not.toBeInTheDocument()

    await user.click(screen.getByRole('option', { name: /AC Split Daikin 2 PK/i }))

    // Component action selector appears because component_count = 2
    const compSelect = within(dialog).getByLabelText(/Penanganan Komponen/i)
    expect(compSelect).toBeInTheDocument()
    await user.click(compSelect)
    await user.click(await screen.findByRole('option', { name: /Lepas komponen menjadi Idle/i }))

    // Choose SOLD method -> reveals proceeds_amount & buyer fields
    await user.click(within(dialog).getByLabelText(/Metode Penghapusan/i))
    await user.click(await screen.findByRole('option', { name: 'Dijual' }))

    await user.type(within(dialog).getByLabelText(/Nilai Penjualan/i), '2100000')
    await user.type(within(dialog).getByLabelText(/Pembeli/i), 'CV Mitra Lelang')
    await user.type(within(dialog).getByLabelText(/Alasan Penghapusan/i), 'Rusak berat permanen')

    await user.click(within(dialog).getByRole('button', { name: /Simpan Draf Penghapusan/i }))

    await waitFor(() => {
      const postCall = calls.find((c) => c.method === 'POST' && c.url === '/api/v1/disposals')
      expect(postCall).toBeDefined()
      expect(postCall?.body).toMatchObject({
        asset_id: 'ast-1',
        method: 'SOLD',
        component_action: 'DETACH_IDLE',
        proceeds_amount: '2100000',
        recipient_name: 'CV Mitra Lelang',
        reason: 'Rusak berat permanen',
      })
    })
    expect(
      await screen.findByText(/Draf penghapusan DSP-2026-099 berhasil disimpan/i),
    ).toBeInTheDocument()
  })

  it('submits a DRAFT disposal for approval and handles 409 no_approval_rule', async () => {
    const user = userEvent.setup()
    renderPage()

    await screen.findByText('DSP-2026-001')
    await user.click(screen.getByRole('button', { name: 'Detail DSP-2026-001' }))

    const dialog = await screen.findByRole('dialog')
    expect(await within(dialog).findByTestId('disposal-stepper')).toBeInTheDocument()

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
        calls.some((c) => c.method === 'POST' && c.url === '/api/v1/disposals/dsp-1/submit'),
      ).toBe(true)
    })
    expect(
      await screen.findByText(/Pengajuan DSP-2026-001 menunggu persetujuan/i),
    ).toBeInTheDocument()
  })

  it('cancels a DRAFT disposal after confirmation', async () => {
    const user = userEvent.setup()
    renderPage()

    await screen.findByText('DSP-2026-001')
    await user.click(screen.getByRole('button', { name: 'Detail DSP-2026-001' }))

    const dialog = await screen.findByRole('dialog')
    await user.click(await within(dialog).findByRole('button', { name: /^Batalkan$/i }))
    await user.click(within(dialog).getByRole('button', { name: /Ya, Batalkan Pengajuan/i }))

    await waitFor(() => {
      const cancelCall = calls.find(
        (c) => c.method === 'POST' && c.url === '/api/v1/disposals/dsp-1/cancel',
      )
      expect(cancelCall).toBeDefined()
      expect(cancelCall?.body).toMatchObject({ version: 1 })
    })
    expect(
      await screen.findByText(/Pengajuan penghapusan DSP-2026-001 telah dibatalkan/i),
    ).toBeInTheDocument()
  })
})
