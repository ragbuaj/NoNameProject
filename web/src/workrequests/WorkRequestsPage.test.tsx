import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { eventDetail, eventLabel } from '@/assets/api'
import { ToastProvider } from '@/components/ui/toast'
import { ApiError } from '@/org/api'
import { PermContext, type PermState } from '@/shell/permState'

import { workRequestErrorMessage, type WorkRequest, type WorkRequestPhoto } from './api'
import { WorkRequestsPage } from './WorkRequestsPage'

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
    held: new Set(['damage_report.create', 'wo.create', 'wo.read']),
  },
) {
  return render(
    <PermContext.Provider value={permState}>
      <ToastProvider>
        <WorkRequestsPage token="tok-test" />
      </ToastProvider>
    </PermContext.Provider>,
  )
}

const samplePhoto: WorkRequestPhoto = {
  id: 'photo-1',
  work_request_id: 'wr-1',
  file_name: 'kebocoran-oli.jpg',
  content_type: 'image/jpeg',
  size: 204800,
  status: 'READY',
  uploaded_by: 'u-op',
  created_at: '2026-05-10T08:01:00Z',
}

const openReport: WorkRequest = {
  id: 'wr-1',
  request_no: 'WR-2026-0001',
  asset_id: 'ast-1',
  asset_code: 'JKT-PMP-00001',
  asset_name: 'Pompa Cooling Tower 1',
  company_id: 'co-1',
  site_id: 'site-1',
  site_name: 'Jakarta Plant',
  department_id: 'dep-1',
  title: 'Motor pompa bergetar keras dan bocor oli',
  description: 'Terlihat rembesan oli di seal bawah sejak shift pagi.',
  urgency: 'HIGH',
  reported_by: 'u-op',
  reporter_name: 'Budi Santoso',
  reported_at: '2026-05-10T08:00:00Z',
  status: 'OPEN',
  verified_by: null,
  verifier_name: null,
  verified_at: null,
  verification_note: null,
  rejection_reason: null,
  work_order_id: null,
  version: 2,
  created_at: '2026-05-10T08:00:00Z',
  updated_at: '2026-05-10T08:00:00Z',
  photos: [samplePhoto],
}

const verifiedReport: WorkRequest = {
  ...openReport,
  id: 'wr-2',
  request_no: 'WR-2026-0002',
  title: 'Panel kontrol berkedip',
  urgency: 'MEDIUM',
  status: 'VERIFIED',
  verified_by: 'u-spv',
  verifier_name: 'Siti Rahma',
  verified_at: '2026-05-10T09:00:00Z',
  verification_note: 'Siap diterbitkan WO korektif',
  version: 3,
  photos: [],
}

const sampleAsset = {
  id: 'ast-1',
  asset_code: 'JKT-PMP-00001',
  name: 'Pompa Cooling Tower 1',
  category: { id: 'cat-1', name: 'Pompa' },
  company_id: 'co-1',
  site: { id: 'site-1', name: 'Jakarta Plant' },
  location: { id: 'loc-1', name: 'Area Utility' },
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

interface RecordedCall {
  method: string
  url: string
  body: unknown
}

let calls: RecordedCall[]
let handlers: Record<string, (body: unknown, url: string) => { status: number; body?: unknown }>

beforeEach(() => {
  mockMatchMedia(false)
  calls = []
  handlers = {
    'GET /api/v1/work-requests': () => ({ status: 200, body: { items: [openReport, verifiedReport] } }),
    'GET /api/v1/work-requests/wr-1': () => ({ status: 200, body: openReport }),
    'GET /api/v1/work-requests/wr-2': () => ({ status: 200, body: verifiedReport }),
    'GET /api/v1/assets': () => ({
      status: 200,
      body: { items: [sampleAsset], total: 1, limit: 25, offset: 0 },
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
      } else if (init.body !== undefined) {
        parsedBody = init.body
      }
      calls.push({ method, url, body: parsedBody })

      const exactKey = `${method} ${url}`
      const basePath = url.split('?')[0]
      const baseKey = `${method} ${basePath}`
      const handler = handlers[exactKey] ?? handlers[baseKey]
      const res = handler ? handler(parsedBody, url) : { status: 404, body: { error: 'not_found' } }
      return new Response(res.body === undefined ? null : JSON.stringify(res.body), {
        status: res.status,
        headers: { 'Content-Type': 'application/json' },
      })
    }),
  )
})

afterEach(() => {
  window.localStorage.removeItem('nonameproject.locale')
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('WorkRequestsPage', () => {
  it('renders damage reports list and filters by status and urgency', async () => {
    handlers['GET /api/v1/work-requests?status=OPEN'] = () => ({ status: 200, body: { items: [openReport] } })
    handlers['GET /api/v1/work-requests?status=OPEN&urgency=HIGH'] = () => ({
      status: 200,
      body: { items: [openReport] },
    })

    const user = userEvent.setup()
    renderPage()

    expect((await screen.findAllByText('WR-2026-0001')).length).toBeGreaterThan(0)
    expect((await screen.findAllByText('WR-2026-0002')).length).toBeGreaterThan(0)

    // Filter by status = OPEN
    await user.click(screen.getByRole('combobox', { name: 'Status' }))
    await user.click(await screen.findByRole('option', { name: 'Menunggu verifikasi' }))
    await waitFor(() =>
      expect(calls.some((c) => c.method === 'GET' && c.url.includes('status=OPEN'))).toBe(true),
    )

    // Filter by urgency = HIGH
    await user.click(screen.getByRole('combobox', { name: 'Urgensi' }))
    await user.click(await screen.findByRole('option', { name: 'Tinggi' }))
    await waitFor(() =>
      expect(
        calls.some((c) => c.method === 'GET' && c.url.includes('status=OPEN') && c.url.includes('urgency=HIGH')),
      ).toBe(true),
    )
  })

  it('validates empty title and creates a damage report with optional photo upload', async () => {
    const createdWr: WorkRequest = {
      ...openReport,
      id: 'wr-new',
      request_no: 'WR-2026-0003',
      title: 'Baut dudukan kendor',
      urgency: 'CRITICAL',
      photos: [],
    }

    handlers['POST /api/v1/work-requests'] = () => ({ status: 201, body: createdWr })
    handlers['POST /api/v1/work-requests/wr-new/photos'] = () => ({
      status: 201,
      body: {
        photo: { ...samplePhoto, id: 'photo-new', work_request_id: 'wr-new', file_name: 'baut.jpg', status: 'PENDING' },
        upload: {
          url: 'https://storage.example/upload/photo-new',
          method: 'PUT',
          headers: { 'Content-Type': 'image/jpeg' },
          expires_at: '2026-05-10T09:00:00Z',
        },
      },
    })
    handlers['PUT https://storage.example/upload/photo-new'] = () => ({ status: 200 })
    handlers['POST /api/v1/work-requests/wr-new/photos/photo-new/complete'] = () => ({
      status: 200,
      body: { ...samplePhoto, id: 'photo-new', work_request_id: 'wr-new', file_name: 'baut.jpg', status: 'READY' },
    })

    const user = userEvent.setup()
    renderPage()
    await screen.findAllByText('WR-2026-0001')

    await user.click(screen.getByRole('button', { name: /Lapor kerusakan/ }))
    const dialog = await screen.findByRole('dialog')

    // Pick asset from list
    await user.click(await within(dialog).findByRole('button', { name: /JKT-PMP-00001/ }))

    // Submit with empty title -> blocked with role="alert" and focus on title input
    await user.click(within(dialog).getByRole('button', { name: 'Kirim laporan' }))
    const alert = await within(dialog).findByRole('alert')
    expect(alert).toHaveTextContent('Ringkasan kerusakan wajib diisi.')
    const titleInput = within(dialog).getByLabelText(/Ringkasan kerusakan/)
    expect(titleInput).toHaveAttribute('aria-invalid', 'true')
    await waitFor(() => expect(titleInput).toHaveFocus())

    // Fill valid title, pick CRITICAL urgency, and attach a photo
    await user.type(titleInput, 'Baut dudukan kendor')
    await user.click(within(dialog).getByRole('button', { name: 'Kritis' }))

    const fileInput = dialog.querySelector<HTMLInputElement>('input[type="file"]')
    expect(fileInput).not.toBeNull()
    const photoFile = new File(['img-bytes'], 'baut.jpg', { type: 'image/jpeg' })
    fireEvent.change(fileInput!, { target: { files: [photoFile] } })
    expect(await within(dialog).findByText('baut.jpg')).toBeInTheDocument()

    await user.click(within(dialog).getByRole('button', { name: 'Kirim laporan' }))

    await waitFor(() =>
      expect(calls.some((c) => c.method === 'POST' && c.url === '/api/v1/work-requests')).toBe(true),
    )
    const createCall = calls.find((c) => c.method === 'POST' && c.url === '/api/v1/work-requests')
    expect(createCall?.body).toEqual({
      asset_id: 'ast-1',
      title: 'Baut dudukan kendor',
      urgency: 'CRITICAL',
    })

    await waitFor(() =>
      expect(calls.some((c) => c.method === 'PUT' && c.url === 'https://storage.example/upload/photo-new')).toBe(true),
    )
    await waitFor(() =>
      expect(
        calls.some((c) => c.method === 'POST' && c.url === '/api/v1/work-requests/wr-new/photos/photo-new/complete'),
      ).toBe(true),
    )
    expect(await screen.findByText('Laporan kerusakan terkirim')).toBeInTheDocument()
  })

  it('verifies a damage report with version and optional note', async () => {
    handlers['POST /api/v1/work-requests/wr-1/verify'] = () => ({
      status: 200,
      body: {
        ...openReport,
        status: 'VERIFIED',
        verifier_name: 'Supervisor A',
        verified_at: '2026-05-10T10:00:00Z',
        verification_note: 'Valid, segera buat WO',
        version: 3,
      },
    })

    const user = userEvent.setup()
    renderPage()
    const table = await screen.findByRole('table')

    await user.click(within(table).getByRole('button', { name: 'WR-2026-0001' }))
    const dialog = await screen.findByRole('dialog')

    await user.type(within(dialog).getByLabelText(/Catatan verifikasi/), 'Valid, segera buat WO')
    await user.click(within(dialog).getByRole('button', { name: /Verifikasi → Siap WO/ }))

    await waitFor(() =>
      expect(calls.some((c) => c.method === 'POST' && c.url === '/api/v1/work-requests/wr-1/verify')).toBe(true),
    )
    const verifyCall = calls.find((c) => c.method === 'POST' && c.url === '/api/v1/work-requests/wr-1/verify')
    expect(verifyCall?.body).toEqual({ version: 2, note: 'Valid, segera buat WO' })
    expect(await screen.findByText('Laporan terverifikasi')).toBeInTheDocument()
  })

  it('requires rejection reason and rejects when reason is provided', async () => {
    handlers['POST /api/v1/work-requests/wr-1/reject'] = () => ({
      status: 200,
      body: {
        ...openReport,
        status: 'REJECTED',
        verifier_name: 'Supervisor A',
        verified_at: '2026-05-10T10:05:00Z',
        rejection_reason: 'Duplikat laporan WR-2026-0000',
        version: 3,
      },
    })

    const user = userEvent.setup()
    renderPage()
    const table = await screen.findByRole('table')

    await user.click(within(table).getByRole('button', { name: 'WR-2026-0001' }))
    const dialog = await screen.findByRole('dialog')

    // Reject with empty reason -> blocked with role="alert"
    await user.click(within(dialog).getByRole('button', { name: 'Tolak' }))
    const alert = await within(dialog).findByRole('alert')
    expect(alert).toHaveTextContent('Alasan penolakan wajib diisi')
    const reasonInput = within(dialog).getByLabelText(/Alasan penolakan/)
    expect(reasonInput).toHaveAttribute('aria-invalid', 'true')
    await waitFor(() => expect(reasonInput).toHaveFocus())
    expect(calls.some((c) => c.method === 'POST' && c.url.endsWith('/reject'))).toBe(false)

    // Fill reason and submit
    await user.type(reasonInput, 'Duplikat laporan WR-2026-0000')
    await user.click(within(dialog).getByRole('button', { name: 'Tolak' }))

    await waitFor(() =>
      expect(calls.some((c) => c.method === 'POST' && c.url === '/api/v1/work-requests/wr-1/reject')).toBe(true),
    )
    const rejectCall = calls.find((c) => c.method === 'POST' && c.url === '/api/v1/work-requests/wr-1/reject')
    expect(rejectCall?.body).toEqual({ version: 2, reason: 'Duplikat laporan WR-2026-0000' })
    expect(await screen.findByText('Laporan ditolak')).toBeInTheDocument()
  })

  it('reloads fresh data and shows inline notice on 409 version_conflict', async () => {
    let getCount = 0
    handlers['GET /api/v1/work-requests/wr-1'] = () => {
      getCount += 1
      return {
        status: 200,
        body: getCount === 1 ? openReport : { ...openReport, status: 'VERIFIED', version: 3 },
      }
    }
    handlers['POST /api/v1/work-requests/wr-1/verify'] = () => ({
      status: 409,
      body: { error: 'version_conflict' },
    })

    const user = userEvent.setup()
    renderPage()
    const table = await screen.findByRole('table')

    await user.click(within(table).getByRole('button', { name: 'WR-2026-0001' }))
    const dialog = await screen.findByRole('dialog')

    await user.click(within(dialog).getByRole('button', { name: /Verifikasi → Siap WO/ }))

    expect(
      await within(dialog).findByText(/Laporan ini baru saja diubah oleh pengguna lain/),
    ).toBeInTheDocument()
    expect(getCount).toBeGreaterThanOrEqual(2)
  })

  it('hides Verify and Reject buttons for non-supervisors', async () => {
    const user = userEvent.setup()
    renderPage({ status: 'ready', held: new Set(['damage_report.create']) })
    const table = await screen.findByRole('table')

    await user.click(within(table).getByRole('button', { name: 'WR-2026-0001' }))
    const dialog = await screen.findByRole('dialog')

    expect(within(dialog).getByText('Motor pompa bergetar keras dan bocor oli')).toBeInTheDocument()
    expect(within(dialog).queryByRole('button', { name: /Verifikasi → Siap WO/ })).not.toBeInTheDocument()
    expect(within(dialog).queryByRole('button', { name: 'Tolak' })).not.toBeInTheDocument()
  })

  it('uses BottomSheet layout on mobile viewports', async () => {
    mockMatchMedia(true)
    const user = userEvent.setup()
    renderPage()

    // Open report form in BottomSheet
    await screen.findAllByText('WR-2026-0001')
    await user.click(screen.getByRole('button', { name: /Lapor kerusakan/ }))
    const reportSheet = await screen.findByRole('dialog')
    expect(within(reportSheet).getByRole('heading', { name: 'Lapor kerusakan' })).toBeInTheDocument()
    expect(reportSheet.querySelector('input[type="file"][capture="environment"]')).not.toBeNull()

    await user.click(within(reportSheet).getByRole('button', { name: 'Batal' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())

    // Open detail & verification in BottomSheet
    const cardButtons = screen.getAllByRole('button', { name: /WR-2026-0001/ })
    await user.click(cardButtons[cardButtons.length - 1])
    const detailSheet = await screen.findByRole('dialog')
    expect(within(detailSheet).getByRole('button', { name: /Verifikasi → Siap WO/ })).toBeInTheDocument()
    expect(within(detailSheet).getByRole('button', { name: 'Tolak' })).toBeInTheDocument()
  })

  it('maps 422 field errors onto inline fields in ReportDamageModal and focuses the first invalid input', async () => {
    handlers['POST /api/v1/work-requests'] = () => ({
      status: 422,
      body: {
        error: 'validation_failed',
        fields: {
          title: 'invalid_characters',
          description: 'too_long',
        },
      },
    })

    const user = userEvent.setup()
    renderPage()
    await screen.findAllByText('WR-2026-0001')

    await user.click(screen.getByRole('button', { name: /Lapor kerusakan/ }))
    const dialog = await screen.findByRole('dialog')
    await user.click(await within(dialog).findByRole('button', { name: /JKT-PMP-00001/ }))

    const titleInput = within(dialog).getByLabelText(/Ringkasan kerusakan/)
    await user.type(titleInput, 'Test title')
    await user.click(within(dialog).getByRole('button', { name: 'Kirim laporan' }))

    await waitFor(() => expect(titleInput).toHaveAttribute('aria-invalid', 'true'))
    await waitFor(() => expect(titleInput).toHaveFocus())
    const titleErrId = titleInput.getAttribute('aria-describedby')
    expect(titleErrId).toBeTruthy()
    expect(document.getElementById(titleErrId!)).toHaveTextContent(
      'Ringkasan kerusakan mengandung karakter yang tidak diizinkan.',
    )
    const descInput = within(dialog).getByLabelText(/Keterangan tambahan/)
    expect(descInput).toHaveAttribute('aria-invalid', 'true')
    expect(document.getElementById(descInput.getAttribute('aria-describedby')!)).toHaveTextContent(
      'Keterangan tambahan maksimal 4.000 karakter.',
    )
  })

  it('maps 422 verification_note error onto inline field in WorkRequestDetailModal', async () => {
    handlers['POST /api/v1/work-requests/wr-1/verify'] = () => ({
      status: 422,
      body: {
        error: 'validation_failed',
        fields: {
          verification_note: 'invalid_characters',
        },
      },
    })

    const user = userEvent.setup()
    renderPage()
    const table = await screen.findByRole('table')
    await user.click(within(table).getByRole('button', { name: 'WR-2026-0001' }))
    const dialog = await screen.findByRole('dialog')

    const noteInput = within(dialog).getByLabelText(/Catatan verifikasi/)
    await user.type(noteInput, 'Catatan')
    await user.click(within(dialog).getByRole('button', { name: /Verifikasi → Siap WO/ }))

    await waitFor(() => expect(noteInput).toHaveAttribute('aria-invalid', 'true'))
    await waitFor(() => expect(noteInput).toHaveFocus())
    const noteErrId = noteInput.getAttribute('aria-describedby')
    expect(noteErrId).toBeTruthy()
    expect(document.getElementById(noteErrId!)).toHaveTextContent(
      'Catatan verifikasi mengandung karakter yang tidak diizinkan.',
    )
  })

  it('shows fallback reload-failed notice and warning toast when 409 reload fails', async () => {
    let getCount = 0
    handlers['GET /api/v1/work-requests/wr-1'] = () => {
      getCount += 1
      if (getCount === 1) return { status: 200, body: openReport }
      return { status: 500, body: { error: 'internal_error' } }
    }
    handlers['POST /api/v1/work-requests/wr-1/verify'] = () => ({
      status: 409,
      body: { error: 'version_conflict' },
    })

    const user = userEvent.setup()
    renderPage()
    const table = await screen.findByRole('table')
    await user.click(within(table).getByRole('button', { name: 'WR-2026-0001' }))
    const dialog = await screen.findByRole('dialog')

    await user.click(within(dialog).getByRole('button', { name: /Verifikasi → Siap WO/ }))

    expect(await within(dialog).findByText(/data terbaru gagal dimuat ulang/)).toBeInTheDocument()
    expect(within(dialog).queryByText(/Data terbaru sudah dimuat ulang/)).not.toBeInTheDocument()
    expect(await screen.findByText('Laporan sudah diperbarui')).toBeInTheDocument()
  })

  it('shows inline error alert when asset search fails in ReportDamageModal', async () => {
    handlers['GET /api/v1/assets'] = () => ({
      status: 500,
      body: { error: 'internal_error' },
    })

    const user = userEvent.setup()
    renderPage()
    await screen.findAllByText('WR-2026-0001')

    await user.click(screen.getByRole('button', { name: /Lapor kerusakan/ }))
    const dialog = await screen.findByRole('dialog')

    expect(await within(dialog).findByRole('alert')).toBeInTheDocument()
    expect(within(dialog).queryByText('Tidak ada aset yang cocok.')).not.toBeInTheDocument()
  })
})

describe('workRequestErrorMessage and DAMAGE_REPORTED asset event', () => {
  it('handles distinct 422 field codes without conflating invalid_characters', () => {
    expect(
      workRequestErrorMessage(new ApiError(422, 'validation_failed', { title: 'invalid_characters' }), 'en'),
    ).toBe('Damage summary contains disallowed characters.')
    expect(
      workRequestErrorMessage(new ApiError(422, 'validation_failed', { description: 'too_long' }), 'en'),
    ).toBe('Additional details must be at most 4,000 characters.')
    expect(
      workRequestErrorMessage(new ApiError(422, 'validation_failed', { urgency: 'invalid' }), 'en'),
    ).toBe('Selected urgency level is invalid.')
    expect(
      workRequestErrorMessage(new ApiError(422, 'validation_failed', { verification_note: 'too_long' }), 'en'),
    ).toBe('Verification note must be at most 1,000 characters.')
    expect(
      workRequestErrorMessage(new ApiError(422, 'validation_failed', { rejection_reason: 'invalid_characters' }), 'en'),
    ).toBe('Rejection reason contains disallowed characters.')
    expect(
      workRequestErrorMessage(new ApiError(422, 'validation_failed', { size_bytes: 'too_large' }), 'en'),
    ).toBe('Photo is too large (maximum 10 MB).')
  })

  it('localizes DAMAGE_REPORTED event label and detail in ID and EN', () => {
    const evt = {
      id: 'ev-1',
      type: 'DAMAGE_REPORTED',
      actor_user_id: 'u-1',
      occurred_at: '2026-05-10T08:00:00Z',
      data: { request_no: 'WR-2026-0001', title: 'Pompa bocor', urgency: 'HIGH' },
    }
    expect(eventLabel('DAMAGE_REPORTED', 'id')).toBe('Kerusakan dilaporkan')
    expect(eventLabel('DAMAGE_REPORTED', 'en')).toBe('Damage reported')
    expect(eventDetail(evt, 'id')).toBe('WR-2026-0001 · Pompa bocor · Tinggi')
    expect(eventDetail(evt, 'en')).toBe('WR-2026-0001 · Pompa bocor · High')
  })
})
