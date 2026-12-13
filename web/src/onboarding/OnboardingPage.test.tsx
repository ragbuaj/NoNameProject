import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { LocaleProvider } from '@/components/ui/language-toggle'
import { ToastProvider } from '@/components/ui/toast'

import { OnboardingPage } from './OnboardingPage'

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function renderOnboarding(token = 'tok-test') {
  return render(
    <LocaleProvider>
      <ToastProvider>
        <OnboardingPage token={token} />
      </ToastProvider>
    </LocaleProvider>,
  )
}

describe('OnboardingPage', () => {
  const fetchMock = vi.fn<typeof fetch>()

  beforeEach(() => {
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })

  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('validates step 1 and submits atomic setup in step 2', async () => {
    const user = userEvent.setup()
    let completed = false

    fetchMock.mockImplementation(async (input, init) => {
      const url = typeof input === 'string' ? input : input.toString()
      const method = init?.method ?? 'GET'
      if (url === '/api/v1/onboarding/status' && method === 'GET') {
        return jsonResponse({
          tenant_id: 'a0000000-0000-4000-8000-00000000000a',
          tenant_slug: 'demo-a',
          tenant_name: 'Demo A',
          company_count: completed ? 1 : 0,
          site_count: completed ? 1 : 0,
          department_count: 0,
          user_count: 1,
          invitation_count: 0,
          condition_count: 3,
          failure_code_count: completed ? 9 : 0,
          completed,
          asset_code_format: {
            format: '{SITE}-{KATEGORI}-{NO}',
            no_width: 4,
            version: completed ? 1 : 0,
            configured: completed,
            example: 'HQ-IT-0001',
          },
          keycloak_admin_configured: true,
        })
      }
      if (url === '/api/v1/invitations' && method === 'GET') {
        return jsonResponse({ items: [] })
      }
      if (url === '/api/v1/roles' && method === 'GET') {
        return jsonResponse({
          items: [
            {
              id: '11111111-1111-4111-8111-111111111111',
              name: 'Supervisor',
              description: '',
              builtin_key: 'supervisor',
              permissions: [],
              assigned_users: 0,
              version: 1,
            },
          ],
        })
      }
      if (url === '/api/v1/companies' && method === 'GET') {
        return jsonResponse({ items: [] })
      }
      if (url === '/api/v1/onboarding/setup' && method === 'POST') {
        completed = true
        return jsonResponse(
          {
            company_id: '22222222-2222-4222-8222-222222222222',
            company_code: 'PTMJ',
            company_name: 'PT Maju Jaya',
            site_id: '33333333-3333-4333-8333-333333333333',
            site_code: 'HQ',
            site_name: 'Kantor Pusat',
            department_id: null,
            asset_code_format: {
              format: '{SITE}-{KATEGORI}-{NO}',
              no_width: 4,
              version: 1,
              configured: true,
              example: 'HQ-IT-0001',
            },
          },
          201,
        )
      }
      return jsonResponse({ error: 'not_found' }, 404)
    })

    renderOnboarding()

    expect(await screen.findByText('Demo A')).toBeInTheDocument()

    // Empty submit triggers inline validation alerts.
    await user.click(screen.getByRole('button', { name: /Lanjut ke Format Kode/i }))
    expect(screen.getAllByRole('alert').length).toBeGreaterThanOrEqual(3)

    // Fill required Step 1 fields and proceed to Step 2.
    await user.type(screen.getByLabelText(/Kode Perusahaan/i), 'PTMJ')
    await user.type(screen.getByLabelText(/Nama Perusahaan/i), 'PT Maju Jaya')
    await user.type(screen.getByLabelText(/Nama Site Pertama/i), 'Kantor Pusat')
    await user.click(screen.getByRole('button', { name: /Lanjut ke Format Kode/i }))

    expect(await screen.findByText(/Langkah 2: Format Kode Aset/i)).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /Simpan & Aktifkan Fondasi/i }))

    await waitFor(() => {
      expect(screen.getByText(/Langkah 3: Undang Pengguna/i)).toBeInTheDocument()
    })
  })

  it('shows warning banner when Keycloak admin is unconfigured and lists invitations', async () => {
    fetchMock.mockImplementation(async (input) => {
      const url = typeof input === 'string' ? input : input.toString()
      if (url === '/api/v1/onboarding/status') {
        return jsonResponse({
          tenant_id: 'a0000000-0000-4000-8000-00000000000a',
          tenant_slug: 'demo-a',
          tenant_name: 'Demo A',
          company_count: 1,
          site_count: 1,
          department_count: 1,
          user_count: 1,
          invitation_count: 1,
          condition_count: 3,
          failure_code_count: 9,
          completed: true,
          asset_code_format: {
            format: '{SITE}-{KATEGORI}-{NO}',
            no_width: 4,
            version: 1,
            configured: true,
            example: 'HQ-IT-0001',
          },
          keycloak_admin_configured: false,
        })
      }
      if (url === '/api/v1/invitations') {
        return jsonResponse({
          items: [
            {
              id: '44444444-4444-4444-8444-444444444444',
              email: 'budi@example.test',
              display_name: 'Budi Santoso',
              role_id: '11111111-1111-4111-8111-111111111111',
              role_name: 'Supervisor',
              role_builtin_key: 'supervisor',
              scope_type: 'TENANT',
              scope_id: null,
              company_id: null,
              include_descendants: false,
              department_mode: 'ALL',
              department_id: null,
              invited_user_id: null,
              status: 'pending',
              invited_by: '55555555-5555-4555-8555-555555555555',
              invited_by_name: 'Alice',
              expires_at: '2026-12-20T00:00:00Z',
              accepted_at: null,
              revoked_at: null,
              created_at: '2026-12-13T00:00:00Z',
            },
          ],
        })
      }
      if (url === '/api/v1/roles') return jsonResponse({ items: [] })
      if (url === '/api/v1/companies') return jsonResponse({ items: [] })
      return jsonResponse({ error: 'not_found' }, 404)
    })

    renderOnboarding()

    expect(await screen.findByText(/Keycloak Admin API belum dikonfigurasi/i)).toBeInTheDocument()
    expect(screen.getByText('budi@example.test')).toBeInTheDocument()
    expect(screen.getByText('Supervisor')).toBeInTheDocument()
  })
})
