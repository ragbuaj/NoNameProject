import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'

import { ReserveToolDialog, ReturnToolDialog } from './ToolLoanDialogs'

interface RecordedCall {
  method: string
  url: string
  body: unknown
}

let calls: RecordedCall[]
let handlers: Record<string, (body: unknown, url: string) => { status: number; body?: unknown }>

const sampleToolAsset = {
  id: 'tool-ast-1',
  asset_code: 'AU-007',
  name: 'Tang Ampere Fluke 376',
  category: { id: 'cat-t', name: 'Alat Ukur' },
  company_id: 'co-1',
  site: { id: 'site-1', name: 'Cabang Surabaya' },
  location: { id: 'loc-1', name: 'Gudang Alat' },
  department: { id: 'dep-1', name: 'Engineering' },
  status: 'AKTIF',
  is_tool: true,
  acquired_at: null,
  custom_fields: {},
  version: 1,
  component_count: 0,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
}

beforeEach(() => {
  window.localStorage.removeItem('nonameproject.locale')
  calls = []
  handlers = {
    'GET /api/v1/assets': () => ({
      status: 200,
      body: { items: [sampleToolAsset], total: 1, limit: 100, offset: 0 },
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
    'GET /api/v1/work-orders/tools/tool-ast-1/schedule': () => ({
      status: 200,
      body: { tool_asset_id: 'tool-ast-1', items: [] },
    }),
    'GET /api/v1/asset-conditions': () => ({
      status: 200,
      body: {
        items: [
          { id: 'cond-good', code: 'BAIK', name: 'Baik / Normal', severity: 10, is_active: true, version: 1 },
          { id: 'cond-minor', code: 'RUSAK_RINGAN', name: 'Rusak Ringan', severity: 50, is_active: true, version: 1 },
        ],
      },
    }),
  }

  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString()
      const method = (init?.method ?? 'GET').toUpperCase()
      const parsedBody =
        typeof init?.body === 'string' && init.body.length > 0 ? JSON.parse(init.body) : undefined
      calls.push({ method, url, body: parsedBody })

      const pathOnly = url.split('?')[0]
      const key = `${method} ${pathOnly}`
      const handler = handlers[key]
      const res = handler ? handler(parsedBody, url) : { status: 200, body: { items: [], total: 0 } }
      return new Response(res.body === undefined ? null : JSON.stringify(res.body), {
        status: res.status,
        headers: { 'Content-Type': 'application/json' },
      })
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('ReserveToolDialog', () => {
  it('shows live Bebas Bentrok badge and reserves tool successfully', async () => {
    const onReserved = vi.fn()
    const onOpenChange = vi.fn()
    handlers['POST /api/v1/work-orders/wo-1/tools/reserve'] = () => ({
      status: 200,
      body: {
        tool: {
          id: 'tl-new',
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
        version: 2,
      },
    })

    render(
      <ToastProvider>
        <ReserveToolDialog
          open
          onOpenChange={onOpenChange}
          token="tok-test"
          woId="wo-1"
          woNo="WO-2026-0001"
          defaultStartIso="2026-06-15T00:00:00Z"
          defaultEndIso="2026-06-15T23:59:59Z"
          onReserved={onReserved}
        />
      </ToastProvider>,
    )

    // Pick tool asset
    const assetTrigger = await screen.findByRole('combobox', { name: /Aset Alat/i })
    await waitFor(() => expect(assetTrigger).toBeEnabled())
    await userEvent.click(assetTrigger)
    await userEvent.click(await screen.findByRole('option', { name: /AU-007 · Tang Ampere Fluke 376/i }))

    // Live availability check shows Bebas Bentrok
    expect(await screen.findByText('Bebas Bentrok')).toBeInTheDocument()

    // Submit reservation
    await userEvent.click(screen.getByRole('button', { name: /Simpan Reservasi/i }))

    await waitFor(() => {
      expect(onReserved).toHaveBeenCalledTimes(1)
      expect(onOpenChange).toHaveBeenCalledWith(false)
    })

    const reserveCall = calls.find(
      (c) => c.method === 'POST' && c.url === '/api/v1/work-orders/wo-1/tools/reserve',
    )
    expect(reserveCall?.body).toMatchObject({
      tool_asset_id: 'tool-ast-1',
    })
  })

  it('detects live schedule overlap and handles 409 tool_reservation_conflict on submit', async () => {
    handlers['GET /api/v1/work-orders/tools/tool-ast-1/schedule'] = () => ({
      status: 200,
      body: {
        tool_asset_id: 'tool-ast-1',
        items: [
          {
            id: 'slot-conflict',
            work_order_id: 'wo-other',
            work_order_no: 'WO-2026-0152',
            status: 'DIPESAN',
            reserved_from: '2026-06-15T00:00:00Z',
            reserved_until: '2026-06-16T23:59:59Z',
          },
        ],
      },
    })
    handlers['POST /api/v1/work-orders/wo-1/tools/reserve'] = () => ({
      status: 409,
      body: { error: 'tool_reservation_conflict' },
    })

    const onReserved = vi.fn()
    render(
      <ToastProvider>
        <ReserveToolDialog
          open
          onOpenChange={vi.fn()}
          token="tok-test"
          woId="wo-1"
          woNo="WO-2026-0001"
          defaultStartIso="2026-06-15T00:00:00Z"
          defaultEndIso="2026-06-15T23:59:59Z"
          onReserved={onReserved}
        />
      </ToastProvider>,
    )

    const assetTrigger = await screen.findByRole('combobox', { name: /Aset Alat/i })
    await waitFor(() => expect(assetTrigger).toBeEnabled())
    await userEvent.click(assetTrigger)
    await userEvent.click(await screen.findByRole('option', { name: /AU-007 · Tang Ampere Fluke 376/i }))

    // Live conflict detection lists conflicting WO
    expect(await screen.findByText('Bentrok Jadwal')).toBeInTheDocument()
    expect(screen.getByText(/WO-2026-0152/)).toBeInTheDocument()

    // Submitting returns 409 and shows inline conflict alert + error toast
    await userEvent.click(screen.getByRole('button', { name: /Simpan Reservasi/i }))
    expect(
      (await screen.findAllByText(/sudah dipesan atau dipinjam pada rentang jadwal yang bentrok/i))
        .length,
    ).toBeGreaterThanOrEqual(1)
    expect(onReserved).not.toHaveBeenCalled()
  })
})

describe('ReturnToolDialog', () => {
  it('submits return condition and notes and calls onReturned', async () => {
    const onReturned = vi.fn()
    const onOpenChange = vi.fn()
    handlers['POST /api/v1/work-orders/wo-1/tools/tl-1/return'] = () => ({
      status: 200,
      body: {
        tool: {
          id: 'tl-1',
          tool_name: 'Tang Ampere Fluke 376',
          tool_asset_id: 'tool-ast-1',
          tool_asset_code: 'AU-007',
          tool_asset_name: 'Tang Ampere Fluke 376',
          planned_qty: 1,
          status: 'DIKEMBALIKAN',
          return_condition_id: 'cond-good',
          return_condition_name: 'Baik / Normal',
          return_notes: 'Kabel probe lengkap',
          notes: '',
        },
        version: 3,
      },
    })

    render(
      <ToastProvider>
        <ReturnToolDialog
          open
          onOpenChange={onOpenChange}
          token="tok-test"
          woId="wo-1"
          tool={{
            id: 'tl-1',
            tool_name: 'Tang Ampere Fluke 376',
            tool_asset_code: 'AU-007',
            tool_asset_name: 'Tang Ampere Fluke 376',
          }}
          onReturned={onReturned}
        />
      </ToastProvider>,
    )

    const condTrigger = await screen.findByRole('combobox', { name: /Kondisi saat kembali/i })
    await userEvent.click(condTrigger)
    await userEvent.click(await screen.findByRole('option', { name: /BAIK — Baik \/ Normal/i }))

    await userEvent.type(screen.getByLabelText(/Catatan pengembalian/i), 'Kabel probe lengkap')
    await userEvent.click(screen.getByRole('button', { name: /Konfirmasi Pengembalian/i }))

    await waitFor(() => {
      expect(onReturned).toHaveBeenCalledTimes(1)
      expect(onOpenChange).toHaveBeenCalledWith(false)
    })

    const returnCall = calls.find(
      (c) => c.method === 'POST' && c.url === '/api/v1/work-orders/wo-1/tools/tl-1/return',
    )
    expect(returnCall?.body).toEqual({
      return_condition_id: 'cond-good',
      return_notes: 'Kabel probe lengkap',
    })
  })
})
