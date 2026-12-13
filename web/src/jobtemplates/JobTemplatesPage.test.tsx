import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'
import { PermContext, type PermState } from '@/shell/permState'
import { RouterContext } from '@/shell/routerContext'

import type { JobTemplateDetail } from './api'
import { JobTemplatesPage } from './JobTemplatesPage'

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

const sampleTemplate: JobTemplateDetail = {
  id: 'tpl-1',
  code: 'TPL-PM-GENSET-250',
  name: 'Servis Berkala Genset 250 Jam',
  description: 'Prosedur standar servis 250 jam genset Perkins.',
  category_id: 'cat-1',
  category_code: 'GEN',
  category_name: 'Genset',
  wo_type: 'MAINTENANCE',
  default_priority: 'HIGH',
  estimated_duration_minutes: 120,
  is_active: true,
  version: 2,
  created_by: 'u-admin',
  created_by_name: 'Budi Santoso',
  task_count: 2,
  part_count: 1,
  tool_count: 1,
  created_at: '2026-05-01T08:00:00Z',
  updated_at: '2026-05-02T09:00:00Z',
  tasks: [
    {
      id: 'tsk-1',
      seq: 1,
      title: 'Matikan breaker utama dan pasang tag LOTO',
      description: 'Pastikan panel aman sebelum servis.',
    },
    {
      id: 'tsk-2',
      seq: 2,
      title: 'Ganti oli mesin dan filter oli',
      description: '',
    },
  ],
  parts: [
    {
      id: 'prt-1',
      part_name: 'Filter Oli Perkins',
      part_code: 'FLT-001',
      planned_qty: '2',
      unit: 'pcs',
      unit_cost: '250000',
      notes: 'Gunakan part original',
    },
  ],
  tools: [
    {
      id: 'tl-1',
      tool_name: 'Kunci Filter Oli',
      planned_qty: 1,
      notes: 'Ukuran sedang',
    },
  ],
}

const inactiveTemplate: JobTemplateDetail = {
  ...sampleTemplate,
  id: 'tpl-2',
  code: 'TPL-INSP-CHILLER',
  name: 'Inspeksi Harian Chiller',
  category_id: null,
  category_code: null,
  category_name: null,
  wo_type: 'INSPECTION',
  default_priority: 'LOW',
  estimated_duration_minutes: 45,
  is_active: false,
  version: 1,
  task_count: 1,
  part_count: 0,
  tool_count: 0,
  tasks: [{ id: 'tsk-9', seq: 1, title: 'Cek tekanan refrigeran', description: '' }],
  parts: [],
  tools: [],
}

interface RecordedCall {
  method: string
  url: string
  body: unknown
}

let calls: RecordedCall[]
let handlers: Record<string, (body: unknown, url: string) => { status: number; body?: unknown }>

function renderPage(
  options: {
    permState?: PermState
    go?: (to: string, opts?: { replace?: boolean }) => void
  } = {},
) {
  const permState = options.permState ?? {
    status: 'ready',
    held: new Set(['pm.manage', 'wo.create', 'wo.read']),
  }
  const go = options.go ?? vi.fn()
  return {
    go,
    ...render(
      <RouterContext.Provider value={{ path: '/master/template-pekerjaan', search: '', go }}>
        <PermContext.Provider value={permState}>
          <ToastProvider>
            <JobTemplatesPage token="tok-test" />
          </ToastProvider>
        </PermContext.Provider>
      </RouterContext.Provider>,
    ),
  }
}

beforeEach(() => {
  mockMatchMedia(false)
  window.localStorage.removeItem('nonameproject.locale')
  calls = []
  handlers = {
    'GET /api/v1/job-templates': () => ({
      status: 200,
      body: { items: [sampleTemplate, inactiveTemplate], total: 2 },
    }),
    'GET /api/v1/job-templates/tpl-1': () => ({ status: 200, body: sampleTemplate }),
    'GET /api/v1/job-templates/tpl-2': () => ({ status: 200, body: inactiveTemplate }),
    'GET /api/v1/asset-categories': () => ({
      status: 200,
      body: {
        items: [
          { id: 'cat-1', code: 'GEN', name: 'Genset', fields: [], is_active: true, version: 1 },
        ],
      },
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

describe('JobTemplatesPage', () => {
  it('renders template list and supports search and filter queries', async () => {
    renderPage()

    const table = await screen.findByRole('table')
    expect(await within(table).findByText('TPL-PM-GENSET-250')).toBeInTheDocument()
    expect(within(table).getByText('Servis Berkala Genset 250 Jam')).toBeInTheDocument()
    expect(within(table).getByText('TPL-INSP-CHILLER')).toBeInTheDocument()
    expect(within(table).getByText('120 menit')).toBeInTheDocument()
    expect(within(table).getByText('2 tugas · 1 part · 1 alat')).toBeInTheDocument()

    const search = screen.getByRole('searchbox', { name: 'Cari template pekerjaan' })
    await userEvent.type(search, 'Genset')

    await waitFor(() => {
      expect(calls.some((c) => c.method === 'GET' && c.url.includes('search=Genset'))).toBe(true)
    })
  })

  it('validates required fields and creates a new job template with tasks, parts, and tools', async () => {
    const createdTemplate: JobTemplateDetail = {
      ...sampleTemplate,
      id: 'tpl-new',
      code: 'TPL-CAL-01',
      name: 'Kalibrasi Sensor Suhu',
      estimated_duration_minutes: 60,
    }
    handlers['POST /api/v1/job-templates'] = () => ({ status: 201, body: createdTemplate })

    renderPage()
    await screen.findByRole('table')

    await userEvent.click(screen.getByRole('button', { name: /Buat Template/i }))
    const dialog = await screen.findByRole('dialog', { name: /Buat Template Pekerjaan/i })

    // Submit empty -> validation errors
    await userEvent.click(within(dialog).getByRole('button', { name: /Simpan Template/i }))
    expect(await within(dialog).findByText('Kode template wajib diisi.')).toBeInTheDocument()
    expect(within(dialog).getByText('Nama template wajib diisi.')).toBeInTheDocument()

    // Fill fields
    await userEvent.type(within(dialog).getByLabelText(/Kode template/i), 'TPL-CAL-01')
    await userEvent.type(within(dialog).getByLabelText(/Nama template/i), 'Kalibrasi Sensor Suhu')
    await userEvent.type(within(dialog).getByLabelText(/Estimasi durasi/i), '60')

    // Add task, part, tool rows
    await userEvent.click(within(dialog).getByRole('button', { name: /Tambah tugas/i }))
    await userEvent.type(
      within(dialog).getByLabelText('Langkah pekerjaan… 1'),
      'Bandingkan pembacaan dengan termometer standar',
    )

    await userEvent.click(within(dialog).getByRole('button', { name: /Tambah part/i }))
    await userEvent.type(within(dialog).getByLabelText('Nama part 1'), 'Thermal Paste')

    await userEvent.click(within(dialog).getByRole('button', { name: /Tambah alat/i }))
    await userEvent.type(within(dialog).getByLabelText('Nama alat 1'), 'Kalibrator Fluke 725')

    await userEvent.click(within(dialog).getByRole('button', { name: /Simpan Template/i }))

    await waitFor(() => {
      const postCall = calls.find((c) => c.method === 'POST' && c.url === '/api/v1/job-templates')
      expect(postCall).toBeDefined()
      expect(postCall?.body).toMatchObject({
        code: 'TPL-CAL-01',
        name: 'Kalibrasi Sensor Suhu',
        estimated_duration_minutes: 60,
        tasks: [{ seq: 1, title: 'Bandingkan pembacaan dengan termometer standar', description: '' }],
        parts: [{ part_name: 'Thermal Paste', planned_qty: '1', unit: 'pcs', unit_cost: '0' }],
        tools: [{ tool_name: 'Kalibrator Fluke 725', planned_qty: 1, notes: '' }],
      })
    })
    expect(await screen.findByText('Template pekerjaan dibuat')).toBeInTheDocument()
  })

  it('opens detail modal, switches tabs, toggles active status, edits, and navigates to create WO', async () => {
    const deactivated: JobTemplateDetail = { ...sampleTemplate, is_active: false, version: 3 }
    const reactivated: JobTemplateDetail = { ...sampleTemplate, is_active: true, version: 4 }
    let toggleCount = 0
    handlers['POST /api/v1/job-templates/tpl-1/active'] = () => {
      toggleCount += 1
      return { status: 200, body: toggleCount === 1 ? deactivated : reactivated }
    }
    handlers['PATCH /api/v1/job-templates/tpl-1'] = () => ({
      status: 200,
      body: { ...reactivated, name: 'Servis Berkala Genset 250 Jam (Revisi)', version: 5 },
    })

    const { go } = renderPage()
    const table = await screen.findByRole('table')
    await userEvent.click(within(table).getByRole('button', { name: 'TPL-PM-GENSET-250' }))

    const dialog = await screen.findByRole('dialog', { name: /Detail Template Pekerjaan/i })
    expect(
      await within(dialog).findByText('Matikan breaker utama dan pasang tag LOTO'),
    ).toBeInTheDocument()

    // Switch tabs
    await userEvent.click(within(dialog).getByRole('tab', { name: /Estimasi Part/i }))
    expect(within(dialog).getByText('Filter Oli Perkins')).toBeInTheDocument()

    await userEvent.click(within(dialog).getByRole('tab', { name: /Estimasi Alat/i }))
    expect(within(dialog).getByText('Kunci Filter Oli')).toBeInTheDocument()

    // Deactivate
    await userEvent.click(within(dialog).getByRole('button', { name: /Nonaktifkan/i }))
    await waitFor(() => {
      const toggleCall = calls.find(
        (c) => c.method === 'POST' && c.url === '/api/v1/job-templates/tpl-1/active',
      )
      expect(toggleCall?.body).toEqual({ version: 2, is_active: false })
    })
    expect(await screen.findByText('Template dinonaktifkan')).toBeInTheDocument()
    expect(
      within(dialog).queryByRole('button', { name: /Buat WO dari Template/i }),
    ).not.toBeInTheDocument()

    // Re-activate
    await userEvent.click(within(dialog).getByRole('button', { name: /Aktifkan/i }))
    expect(await screen.findByText('Template diaktifkan')).toBeInTheDocument()

    // Edit template
    await userEvent.click(within(dialog).getByRole('button', { name: /Edit Template/i }))
    const editDialog = await screen.findByRole('dialog', { name: /Edit Template Pekerjaan/i })
    const nameInput = within(editDialog).getByLabelText(/Nama template/i)
    await userEvent.clear(nameInput)
    await userEvent.type(nameInput, 'Servis Berkala Genset 250 Jam (Revisi)')
    await userEvent.click(within(editDialog).getByRole('button', { name: /Simpan Perubahan/i }))

    await waitFor(() => {
      const patchCall = calls.find(
        (c) => c.method === 'PATCH' && c.url === '/api/v1/job-templates/tpl-1',
      )
      expect(patchCall?.body).toMatchObject({
        version: 4,
        name: 'Servis Berkala Genset 250 Jam (Revisi)',
      })
    })
    expect(await screen.findByText('Template pekerjaan diperbarui')).toBeInTheDocument()

    // Click "Buat WO dari Template" -> navigates to /wo?templateId=tpl-1
    const detailDialogAfter = await screen.findByRole('dialog', {
      name: /Detail Template Pekerjaan/i,
    })
    await userEvent.click(
      within(detailDialogAfter).getByRole('button', { name: /Buat WO dari Template/i }),
    )
    expect(go).toHaveBeenCalledWith('/wo?templateId=tpl-1')
  })

  it('renders mobile card list and BottomSheet detail', async () => {
    mockMatchMedia(true)
    renderPage()

    const card = await screen.findByRole('button', {
      name: /TPL-PM-GENSET-250.*Servis Berkala Genset 250 Jam/i,
    })
    expect(card).toBeInTheDocument()
    await userEvent.click(card)

    const sheet = await screen.findByRole('dialog', { name: /TPL-PM-GENSET-250/i })
    expect(
      await within(sheet).findByText('Matikan breaker utama dan pasang tag LOTO'),
    ).toBeInTheDocument()
    expect(
      within(sheet).getByRole('button', { name: /Buat WO dari Template/i }),
    ).toBeInTheDocument()
  })
})
