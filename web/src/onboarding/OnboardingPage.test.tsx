import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { LocaleProvider, useLocale } from '@/components/ui/language-toggle'
import { ToastProvider } from '@/components/ui/toast'
import { ApiError } from '@/org/api'
import { PermContext, type PermState } from '@/shell/permState'

import { onboardingErrorMessage, onboardingFieldMessage } from './api'
import { OnboardingPage } from './OnboardingPage'

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function LocaleSwitchButton() {
  const { locale, setLocale } = useLocale()
  return (
    <button type="button" onClick={() => setLocale(locale === 'id' ? 'en' : 'id')}>
      Toggle Locale ({locale})
    </button>
  )
}

const ALL_ONBOARDING_PERMS: PermState = {
  status: 'ready',
  held: new Set(['tenant.settings.manage', 'user.manage', 'role.manage', 'org.read']),
}

function renderOnboarding(options?: { token?: string; perms?: PermState; withLocaleToggle?: boolean }) {
  const token = options?.token ?? 'tok-test'
  const perms = options?.perms ?? ALL_ONBOARDING_PERMS
  return render(
    <LocaleProvider>
      <ToastProvider>
        <PermContext.Provider value={perms}>
          {options?.withLocaleToggle && <LocaleSwitchButton />}
          <OnboardingPage token={token} />
        </PermContext.Provider>
      </ToastProvider>
    </LocaleProvider>,
  )
}

function makeStatus(overrides?: Partial<Record<string, unknown>>) {
  return {
    tenant_id: 'a0000000-0000-4000-8000-00000000000a',
    tenant_slug: 'demo-a',
    tenant_name: 'Demo A',
    company_count: 1,
    site_count: 1,
    department_count: 1,
    user_count: 1,
    invitation_count: 0,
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
    keycloak_admin_configured: true,
    ...overrides,
  }
}

describe('OnboardingPage', () => {
  const fetchMock = vi.fn<typeof fetch>()

  beforeEach(() => {
    window.localStorage.removeItem('nonameproject.locale')
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })

  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  it('validates step 1, submits atomic setup in step 2, and renders read-only summary once completed', async () => {
    const user = userEvent.setup()
    let completed = false

    fetchMock.mockImplementation(async (input, init) => {
      const url = typeof input === 'string' ? input : input.toString()
      const method = init?.method ?? 'GET'
      if (url === '/api/v1/onboarding/status' && method === 'GET') {
        return jsonResponse(
          makeStatus({
            company_count: completed ? 1 : 0,
            site_count: completed ? 1 : 0,
            department_count: 0,
            failure_code_count: completed ? 9 : 0,
            completed,
            asset_code_format: {
              format: '{SITE}-{KATEGORI}-{NO}',
              no_width: 4,
              version: completed ? 1 : 0,
              configured: completed,
              example: 'HQ-IT-0001',
            },
          }),
        )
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

    // Empty submit triggers inline validation alerts and focuses first invalid field.
    await user.click(screen.getByRole('button', { name: /Lanjut ke Format Kode/i }))
    expect(screen.getAllByRole('alert').length).toBeGreaterThanOrEqual(3)
    const compCodeInput = screen.getByLabelText(/Kode Perusahaan/i)
    expect(compCodeInput).toHaveAttribute('aria-invalid', 'true')
    expect(compCodeInput).toHaveAttribute('aria-describedby')
    expect(compCodeInput).toHaveFocus()

    // Fill required Step 1 fields and proceed to Step 2.
    await user.type(compCodeInput, 'PTMJ')
    await user.type(screen.getByLabelText(/Nama Perusahaan/i), 'PT Maju Jaya')
    await user.type(screen.getByLabelText(/Nama Site Pertama/i), 'Kantor Pusat')
    await user.click(screen.getByRole('button', { name: /Lanjut ke Format Kode/i }))

    expect(await screen.findByText(/Langkah 2: Format Kode Aset/i)).toBeInTheDocument()
    // Condition badges are formatted, never raw uppercase enums.
    expect(screen.getByText('Rusak Ringan')).toBeInTheDocument()
    expect(screen.queryByText('RUSAK_RINGAN')).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /Simpan & Aktifkan Fondasi/i }))

    await waitFor(() => {
      expect(screen.getByText(/Langkah 3: Undang Pengguna/i)).toBeInTheDocument()
    })

    // Navigating back to Step 2 shows read-only summary without a duplicate submit button.
    await user.click(screen.getByRole('button', { name: /Format Kode & Kondisi/i }))
    expect(screen.queryByRole('button', { name: /Simpan & Aktifkan Fondasi/i })).not.toBeInTheDocument()
    expect(screen.getByText('HQ-IT-0001')).toBeInTheDocument()
  })

  it('shows warning banner when Keycloak admin is unconfigured and lists formatted invitations', async () => {
    fetchMock.mockImplementation(async (input) => {
      const url = typeof input === 'string' ? input : input.toString()
      if (url === '/api/v1/onboarding/status') {
        return jsonResponse(makeStatus({ invitation_count: 1, keycloak_admin_configured: false }))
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
    expect(screen.getByText('Seluruh Tenant')).toBeInTheDocument()
    expect(screen.queryByText('TENANT')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Cabut undangan budi@example\.test/i })).toBeInTheDocument()
  })

  it('invites a user and revokes the pending invitation in Step 3', async () => {
    const user = userEvent.setup()
    let invitationCount = 0

    fetchMock.mockImplementation(async (input, init) => {
      const url = typeof input === 'string' ? input : input.toString()
      const method = init?.method ?? 'GET'
      if (url === '/api/v1/onboarding/status' && method === 'GET') {
        return jsonResponse(makeStatus({ invitation_count: invitationCount }))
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
      if (url === '/api/v1/invitations' && method === 'POST') {
        invitationCount = 1
        return jsonResponse(
          {
            id: '77777777-7777-4777-8777-777777777777',
            email: 'sari@example.test',
            display_name: 'Sari Dewi',
            role_id: '11111111-1111-4111-8111-111111111111',
            role_name: 'Supervisor',
            role_builtin_key: 'supervisor',
            scope_type: 'TENANT',
            scope_id: null,
            company_id: null,
            include_descendants: false,
            department_mode: 'ALL',
            department_id: null,
            invited_user_id: '88888888-8888-4888-8888-888888888888',
            status: 'pending',
            invited_by: '55555555-5555-4555-8555-555555555555',
            invited_by_name: 'Alice',
            expires_at: '2026-12-20T00:00:00Z',
            accepted_at: null,
            revoked_at: null,
            created_at: '2026-12-13T00:00:00Z',
          },
          201,
        )
      }
      if (url === '/api/v1/invitations/77777777-7777-4777-8777-777777777777/revoke' && method === 'POST') {
        return jsonResponse({
          id: '77777777-7777-4777-8777-777777777777',
          email: 'sari@example.test',
          display_name: 'Sari Dewi',
          role_id: '11111111-1111-4111-8111-111111111111',
          role_name: 'Supervisor',
          role_builtin_key: 'supervisor',
          scope_type: 'TENANT',
          scope_id: null,
          company_id: null,
          include_descendants: false,
          department_mode: 'ALL',
          department_id: null,
          invited_user_id: '88888888-8888-4888-8888-888888888888',
          status: 'revoked',
          invited_by: '55555555-5555-4555-8555-555555555555',
          invited_by_name: 'Alice',
          expires_at: '2026-12-20T00:00:00Z',
          accepted_at: null,
          revoked_at: '2026-12-13T09:00:00Z',
          created_at: '2026-12-13T00:00:00Z',
        })
      }
      return jsonResponse({ error: 'not_found' }, 404)
    })

    renderOnboarding()

    expect(await screen.findByText(/Langkah 3: Undang Pengguna/i)).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Undang Pengguna' }))
    await user.type(screen.getByLabelText(/Email/i), 'sari@example.test')
    await user.type(screen.getByLabelText(/Nama Lengkap/i), 'Sari Dewi')
    await user.click(screen.getByRole('button', { name: /Kirim Undangan/i }))

    expect(await screen.findByText('sari@example.test')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /Cabut undangan sari@example\.test/i }))
    expect(await screen.findByText(/Cabut Undangan\?/i)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: /Ya, Cabut/i }))

    await waitFor(() => {
      expect(screen.getByText('Dicabut')).toBeInTheDocument()
    })
  })

  it('preserves Step 1 and Step 2 edits and translates errors when toggling ID to EN without refetching', async () => {
    const user = userEvent.setup()
    let statusCalls = 0

    fetchMock.mockImplementation(async (input) => {
      const url = typeof input === 'string' ? input : input.toString()
      if (url === '/api/v1/onboarding/status') {
        statusCalls += 1
        return jsonResponse(
          makeStatus({
            company_count: 0,
            site_count: 0,
            department_count: 0,
            failure_code_count: 0,
            completed: false,
            asset_code_format: {
              format: '{SITE}-{KATEGORI}-{NO}',
              no_width: 4,
              version: 0,
              configured: false,
              example: 'HQ-IT-0001',
            },
          }),
        )
      }
      if (url === '/api/v1/invitations') return jsonResponse({ items: [] })
      if (url === '/api/v1/roles') return jsonResponse({ items: [] })
      if (url === '/api/v1/companies') return jsonResponse({ items: [] })
      return jsonResponse({ error: 'not_found' }, 404)
    })

    renderOnboarding({ withLocaleToggle: true })

    expect(await screen.findByText('Demo A')).toBeInTheDocument()
    expect(statusCalls).toBe(1)

    // Fill Step 1 and advance to Step 2.
    await user.type(screen.getByLabelText(/Kode Perusahaan/i), 'PTMJ')
    await user.type(screen.getByLabelText(/Nama Perusahaan/i), 'PT Maju Jaya')
    await user.type(screen.getByLabelText(/Nama Site Pertama/i), 'Kantor Pusat')
    await user.click(screen.getByRole('button', { name: /Lanjut ke Format Kode/i }))

    expect(await screen.findByText(/Langkah 2: Format Kode Aset/i)).toBeInTheDocument()

    // Edit Step 2 pattern to an invalid value (missing {NO}) and trigger validation.
    const patternInput = screen.getByLabelText(/Pola Format Kode Aset/i)
    await user.clear(patternInput)
    await user.type(patternInput, 'CUSTOM-{{SITE}')
    await user.click(screen.getByRole('button', { name: /Simpan & Aktifkan Fondasi/i }))
    expect(screen.getByText('Format wajib memuat {NO}.')).toBeInTheDocument()

    // Toggle locale to EN: must stay on Step 2, keep edits, translate error, and NOT refetch.
    await user.click(screen.getByRole('button', { name: /Toggle Locale/i }))

    expect(screen.getByText(/Step 2: Asset Code Format/i)).toBeInTheDocument()
    expect(screen.getByLabelText(/Asset Code Pattern/i)).toHaveValue('CUSTOM-{SITE}')
    expect(screen.getByText('Format must include {NO}.')).toBeInTheDocument()
    expect(statusCalls).toBe(1)
  })

  it('allows user.manage-only users to open Step 3 invitations without calling getStatus', async () => {
    const calledUrls: string[] = []

    fetchMock.mockImplementation(async (input) => {
      const url = typeof input === 'string' ? input : input.toString()
      calledUrls.push(url)
      if (url === '/api/v1/onboarding/status') {
        return jsonResponse({ error: 'forbidden' }, 403)
      }
      if (url === '/api/v1/invitations') {
        return jsonResponse({
          items: [
            {
              id: '99999999-9999-4999-8999-999999999999',
              email: 'ops@example.test',
              display_name: 'Ops User',
              role_id: '11111111-1111-4111-8111-111111111111',
              role_name: 'Operator',
              role_builtin_key: 'operator',
              scope_type: 'COMPANY',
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
      if (url === '/api/v1/companies') return jsonResponse({ error: 'forbidden' }, 403)
      return jsonResponse({ error: 'not_found' }, 404)
    })

    renderOnboarding({
      perms: { status: 'ready', held: new Set(['user.manage']) },
    })

    expect(await screen.findByText('ops@example.test')).toBeInTheDocument()
    expect(screen.getByText('Perusahaan')).toBeInTheDocument()
    expect(calledUrls).not.toContain('/api/v1/onboarding/status')
  })

  it('sets aria-invalid, aria-describedby, and focuses invalid SelectTrigger in invite dialog', async () => {
    const user = userEvent.setup()

    fetchMock.mockImplementation(async (input) => {
      const url = typeof input === 'string' ? input : input.toString()
      if (url === '/api/v1/onboarding/status') return jsonResponse(makeStatus())
      if (url === '/api/v1/invitations') return jsonResponse({ items: [] })
      if (url === '/api/v1/roles') return jsonResponse({ items: [] })
      if (url === '/api/v1/companies') return jsonResponse({ items: [] })
      return jsonResponse({ error: 'not_found' }, 404)
    })

    renderOnboarding()

    expect(await screen.findByText(/Langkah 3: Undang Pengguna/i)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Undang Pengguna' }))

    // Fill valid email so Role SelectTrigger is the first invalid field.
    await user.type(screen.getByLabelText(/Email/i), 'valid@example.test')
    await user.click(screen.getByRole('button', { name: /Kirim Undangan/i }))

    const roleTrigger = screen.getByRole('combobox', { name: /Role/i })
    expect(roleTrigger).toHaveAttribute('aria-invalid', 'true')
    const describedById = roleTrigger.getAttribute('aria-describedby')
    expect(describedById).toBeTruthy()
    const errorNode = document.getElementById(describedById!)
    expect(errorNode).toHaveTextContent('Wajib diisi.')
    await waitFor(() => {
      expect(roleTrigger).toHaveFocus()
    })
  })

  it('clears stale sites/departments when switching company and clears department_id error when switching to TENANT', async () => {
    const user = userEvent.setup()

    fetchMock.mockImplementation(async (input) => {
      const url = typeof input === 'string' ? input : input.toString()
      if (url === '/api/v1/onboarding/status') return jsonResponse(makeStatus())
      if (url === '/api/v1/invitations') return jsonResponse({ items: [] })
      if (url === '/api/v1/roles') {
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
      if (url === '/api/v1/companies') {
        return jsonResponse({
          items: [
            { id: 'comp-1', code: 'C1', name: 'PT Satu', is_active: true, version: 1 },
            { id: 'comp-2', code: 'C2', name: 'PT Dua', is_active: true, version: 1 },
          ],
        })
      }
      if (url === '/api/v1/sites?company_id=comp-1') {
        return jsonResponse({
          items: [{ id: 'site-1', company_id: 'comp-1', code: 'S1', name: 'Site Satu', is_active: true, version: 1 }],
        })
      }
      if (url === '/api/v1/departments?company_id=comp-1') {
        return jsonResponse({
          items: [{ id: 'dept-1', company_id: 'comp-1', code: 'D1', name: 'Dept Satu', is_active: true, version: 1 }],
        })
      }
      if (url === '/api/v1/sites?company_id=comp-2' || url === '/api/v1/departments?company_id=comp-2') {
        return jsonResponse({ error: 'internal' }, 500)
      }
      return jsonResponse({ error: 'not_found' }, 404)
    })

    renderOnboarding()

    expect(await screen.findByText(/Langkah 3: Undang Pengguna/i)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Undang Pengguna' }))

    await user.type(screen.getByLabelText(/Email/i), 'staff@example.test')
    await user.click(screen.getByRole('combobox', { name: /Role/i }))
    await user.click(await screen.findByRole('option', { name: 'Supervisor' }))

    // Switch scope to SITE and pick Company 1 so Site 1 and Dept 1 load.
    await user.click(screen.getByRole('combobox', { name: /Cakupan Organisasi/i }))
    await user.click(await screen.findByRole('option', { name: 'Site' }))

    await user.click(screen.getByRole('combobox', { name: /Perusahaan/i }))
    await user.click(await screen.findByRole('option', { name: 'C1 — PT Satu' }))

    // Verify Site 1 is loaded in Site dropdown, then pick it.
    await user.click(screen.getByRole('combobox', { name: /^Site/i }))
    await user.click(await screen.findByRole('option', { name: 'S1 — Site Satu' }))

    // Enable FIXED department mode and verify Dept 1 is loaded, without selecting it.
    await user.click(screen.getByRole('combobox', { name: /Filter Departemen/i }))
    await user.click(await screen.findByRole('option', { name: 'Departemen tertentu' }))
    await user.click(screen.getByRole('combobox', { name: /^Departemen/i }))
    expect(await screen.findByRole('option', { name: 'D1 — Dept Satu' })).toBeInTheDocument()
    await user.keyboard('{Escape}')

    // Submit to trigger department_id validation error.
    await user.click(screen.getByRole('button', { name: /Kirim Undangan/i }))
    expect(screen.getByRole('combobox', { name: /^Departemen/i })).toHaveAttribute('aria-invalid', 'true')

    // Switch company to Company 2 (whose fetch fails): prior sites and departments must be cleared.
    await user.click(screen.getByRole('combobox', { name: /Perusahaan/i }))
    await user.click(await screen.findByRole('option', { name: 'C2 — PT Dua' }))

    await waitFor(() => {
      expect(screen.getAllByRole('alert').some((a) => a.textContent?.includes('Terjadi kesalahan di server'))).toBe(true)
    })
    await user.click(screen.getByRole('combobox', { name: /^Site/i }))
    expect(screen.queryByRole('option', { name: 'S1 — Site Satu' })).not.toBeInTheDocument()
    await user.keyboard('{Escape}')

    await user.click(screen.getByRole('combobox', { name: /^Departemen/i }))
    expect(screen.queryByRole('option', { name: 'D1 — Dept Satu' })).not.toBeInTheDocument()
    await user.keyboard('{Escape}')

    // Switch scope to TENANT -> clears department_id error; switching back to COMPANY + FIXED must not resurface it.
    await user.click(screen.getByRole('combobox', { name: /Cakupan Organisasi/i }))
    await user.click(await screen.findByRole('option', { name: 'Seluruh Tenant' }))

    await user.click(screen.getByRole('combobox', { name: /Cakupan Organisasi/i }))
    await user.click(await screen.findByRole('option', { name: 'Perusahaan' }))

    await user.click(screen.getByRole('combobox', { name: /Filter Departemen/i }))
    await user.click(await screen.findByRole('option', { name: 'Departemen tertentu' }))
    expect(screen.getByRole('combobox', { name: /^Departemen/i })).toHaveAttribute('aria-invalid', 'false')
  })
})

describe('onboarding error and field message localization', () => {
  it('localizes API error codes and HTTP statuses in EN without leaking Indonesian or raw codes', () => {
    expect(onboardingErrorMessage(new ApiError(401, 'unauthorized'), 'en')).toBe(
      'Your session has expired. Please sign in again.',
    )
    expect(onboardingErrorMessage(new ApiError(403, 'forbidden'), 'en')).toBe(
      'You do not have permission to perform this action.',
    )
    expect(onboardingErrorMessage(new ApiError(403, 'other_code'), 'en')).toBe(
      'You do not have permission to perform this action.',
    )
    expect(onboardingErrorMessage(new ApiError(409, 'duplicate'), 'en')).toBe(
      'A record with this value already exists.',
    )
    expect(onboardingErrorMessage(new ApiError(409, 'busy'), 'en')).toBe(
      'Another operation is in progress. Please try again shortly.',
    )
    expect(onboardingErrorMessage(new ApiError(409, 'already_onboarded'), 'en')).toBe(
      'This tenant has already completed initial onboarding.',
    )
    expect(onboardingErrorMessage(new ApiError(409, 'last_admin'), 'en')).toBe(
      'Cannot remove or revoke the last tenant administrator.',
    )
    expect(onboardingErrorMessage(new ApiError(422, 'validation_failed'), 'en')).toBe(
      'Please review the highlighted fields.',
    )
    expect(onboardingErrorMessage(new ApiError(403, 'escalation'), 'en')).toBe(
      'You cannot grant permissions that you do not hold.',
    )
    expect(onboardingErrorMessage(new ApiError(500, 'unexpected_internal_code'), 'en')).toBe(
      'A server error occurred. Please try again later.',
    )
    expect(onboardingErrorMessage(new TypeError('Failed to fetch'), 'en')).toBe(
      'Unable to reach the server. Please try again.',
    )
  })

  it('localizes field error codes in EN and ID with localized fallback instead of raw snake_case', () => {
    expect(onboardingFieldMessage('invalid_id', 'en')).toBe('Invalid identifier.')
    expect(onboardingFieldMessage('invalid_id', 'id')).toBe('ID tidak valid.')
    expect(onboardingFieldMessage('invalid', 'en')).toBe('Invalid value.')
    expect(onboardingFieldMessage('not_allowed', 'en')).toBe('This value is not allowed.')
    expect(onboardingFieldMessage('code_too_long', 'en')).toBe('Code is too long.')
    expect(onboardingFieldMessage('some_unknown_snake_code', 'en')).toBe('Invalid value.')
    expect(onboardingFieldMessage('some_unknown_snake_code', 'id')).toBe('Isian tidak valid.')
  })
})
