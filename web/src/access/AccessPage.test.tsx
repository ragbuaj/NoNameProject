import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'

import type { Assignment, Permission, Role } from './api'
import { AccessPage } from './AccessPage'

const renderAccess = (token = 'tok') => render(<AccessPage token={token} />, { wrapper: ToastProvider })

const permissions: Permission[] = [
  {
    code: 'asset.read',
    group: 'Aset',
    label: 'Lihat aset & riwayat',
    has_data_scope: true,
    is_sensitive: false,
  },
  {
    code: 'asset.cost.read',
    group: 'Aset',
    label: 'Lihat nilai/biaya aset',
    has_data_scope: false,
    is_sensitive: false,
  },
  {
    code: 'role.manage',
    group: 'Administrasi',
    label: 'Kelola role & penugasan',
    has_data_scope: false,
    is_sensitive: true,
  },
]

const viewer: Role = {
  id: 'r-viewer',
  name: 'Viewer',
  description: '',
  builtin_key: 'viewer',
  permissions: [{ code: 'asset.read', data_scope: 'ALL' }],
  assigned_users: 2,
  version: 1,
}

const assignment: Assignment = {
  id: 'a-1',
  user_id: 'u-1',
  user_email: 'hendra@example.test',
  user_name: 'Hendra',
  role_id: 'r-viewer',
  role_name: 'Viewer',
  role_builtin_key: 'viewer',
  scope_type: 'SITE',
  scope_id: 's-kanwil',
  company_id: 'co-1',
  include_descendants: true,
  department_mode: 'FOLLOW_EMPLOYEE',
  department_id: null,
}

type Handler = (init: RequestInit) => { status: number; body?: unknown }

let routes: Record<string, Handler>
let calls: { key: string; body: unknown; auth: string | null }[]

beforeEach(() => {
  calls = []
  routes = {
    'GET /api/v1/permissions': () => ({
      status: 200,
      body: { items: permissions },
    }),
    'GET /api/v1/roles': () => ({ status: 200, body: { items: [viewer] } }),
    'GET /api/v1/role-assignments': () => ({
      status: 200,
      body: { items: [assignment] },
    }),
    'GET /api/v1/users': () => ({
      status: 200,
      body: {
        items: [
          {
            id: 'u-1',
            email: 'hendra@example.test',
            display_name: 'Hendra',
            status: 'active',
          },
        ],
      },
    }),
    'GET /api/v1/companies': () => ({
      status: 200,
      body: {
        items: [
          {
            id: 'co-1',
            code: 'PT',
            name: 'PT Maju Jaya',
            is_active: true,
            version: 1,
          },
        ],
      },
    }),
    'GET /api/v1/sites?company_id=co-1': () => ({
      status: 200,
      body: {
        items: [
          {
            id: 's-kanwil',
            company_id: 'co-1',
            parent_site_id: null,
            code: 'KW',
            name: 'Kanwil Jatim',
            is_active: true,
            version: 1,
          },
        ],
      },
    }),
    'GET /api/v1/departments?company_id=co-1': () => ({
      status: 200,
      body: { items: [] },
    }),
  }
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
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

describe('AccessPage', () => {
  it('shows a built-in role read-only, with the token attached', async () => {
    const user = userEvent.setup()
    renderAccess('tok')
    await user.click(await screen.findByRole('button', { name: /Viewer/ }))
    expect(await screen.findByText(/Dipakai 2 pengguna/)).toBeInTheDocument()
    const read = screen.getByRole('checkbox', { name: /Lihat aset & riwayat/ })
    expect(read).toBeChecked()
    expect(read).toBeDisabled()
    expect(screen.getByRole('button', { name: /Duplikat/ })).toBeEnabled()
    expect(screen.queryByRole('button', { name: 'Simpan' })).not.toBeInTheDocument()
    expect(calls.every((c) => c.auth === 'Bearer tok')).toBe(true)
  })

  it('creates a custom role with a data scope', async () => {
    routes['POST /api/v1/roles'] = () => ({
      status: 201,
      body: {
        ...viewer,
        id: 'r-new',
        name: 'Teknisi Senior',
        builtin_key: null,
      },
    })
    const user = userEvent.setup()
    renderAccess('tok')
    await user.click(await screen.findByRole('button', { name: /Role baru/ }))
    await user.type(screen.getByLabelText(/^Nama/), 'Teknisi Senior')
    await user.click(screen.getByRole('checkbox', { name: /Lihat aset & riwayat/ }))
    await user.click(screen.getByRole('combobox', { name: /Cakupan data Lihat aset/ }))
    await user.click(screen.getByRole('option', { name: 'Hanya miliknya' }))
    await user.click(screen.getByRole('button', { name: 'Buat role' }))
    expect(await screen.findByText('Role ditambahkan')).toBeInTheDocument()
    const post = calls.find((c) => c.key === 'POST /api/v1/roles')
    expect(post?.body).toEqual({
      name: 'Teknisi Senior',
      description: '',
      permissions: [{ code: 'asset.read', data_scope: 'OWN' }],
    })
  })

  it('explains an escalation refusal with permission names', async () => {
    routes['POST /api/v1/roles'] = () => ({
      status: 403,
      body: { error: 'escalation', permissions: ['asset.cost.read'] },
    })
    const user = userEvent.setup()
    renderAccess('tok')
    await user.click(await screen.findByRole('button', { name: /Role baru/ }))
    await user.type(screen.getByLabelText(/^Nama/), 'Biaya')
    await user.click(screen.getByRole('checkbox', { name: /Lihat nilai\/biaya aset/ }))
    await user.click(screen.getByRole('button', { name: 'Buat role' }))
    const dialog = screen.getByRole('dialog')
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('tidak Anda miliki: Lihat nilai/biaya aset')
    expect(await screen.findByText('Gagal menambahkan role')).toBeInTheDocument()
  })

  it('says so when the user may not manage roles', async () => {
    routes['GET /api/v1/roles'] = () => ({
      status: 403,
      body: { error: 'forbidden' },
    })
    renderAccess('tok')
    expect(await screen.findByRole('alert')).toHaveTextContent('tidak punya hak mengelola role')
  })

  it('lists assignments and adds one for a site with its descendants', async () => {
    routes['POST /api/v1/role-assignments'] = () => ({
      status: 201,
      body: assignment,
    })
    const user = userEvent.setup()
    renderAccess('tok')
    await user.click(await screen.findByRole('tab', { name: 'Penugasan' }))
    const table = await screen.findByRole('table')
    const row = within(table).getByRole('row', { name: /Hendra/ })
    expect(row).toHaveTextContent('Kanwil Jatim beserta bawahan')
    expect(row).toHaveTextContent('Ikuti departemen pegawai')

    await user.click(screen.getByRole('button', { name: /Tambah penugasan/ }))
    const dialog = screen.getByRole('dialog')
    await user.click(within(dialog).getByRole('combobox', { name: 'Pengguna' }))
    await user.click(screen.getByRole('option', { name: 'Hendra' }))
    await user.click(within(dialog).getByRole('combobox', { name: 'Role' }))
    await user.click(screen.getByRole('option', { name: 'Viewer' }))
    await user.click(within(dialog).getByRole('combobox', { name: 'Site' }))
    await user.click(screen.getByRole('option', { name: 'Kanwil Jatim' }))
    await user.click(within(dialog).getByRole('checkbox', { name: /Beserta semua site bawahannya/ }))
    await user.click(within(dialog).getByRole('button', { name: /Tambah penugasan/ }))
    const post = calls.find((c) => c.key === 'POST /api/v1/role-assignments')
    expect(post?.body).toEqual({
      user_id: 'u-1',
      role_id: 'r-viewer',
      scope_type: 'SITE',
      scope_id: 's-kanwil',
      include_descendants: true,
      department_mode: 'FOLLOW_EMPLOYEE',
      department_id: null,
    })
  })

  it('shows the last-admin refusal when revoking', async () => {
    routes['DELETE /api/v1/role-assignments/a-1'] = () => ({
      status: 409,
      body: { error: 'last_admin' },
    })
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const user = userEvent.setup()
    renderAccess('tok')
    await user.click(await screen.findByRole('tab', { name: 'Penugasan' }))
    await user.click(await screen.findByRole('button', { name: 'Cabut Viewer dari Hendra' }))
    const alerts = await screen.findAllByRole('alert')
    expect(alerts.some((el) => el.textContent?.includes('minimal satu Admin Tenant aktif'))).toBe(true)
    expect(await screen.findByText('Gagal mencabut penugasan')).toBeInTheDocument()
  })

  it('validates role form before calling API, focuses first invalid field, and clears errors on change', async () => {
    const user = userEvent.setup()
    renderAccess('tok')
    await user.click(await screen.findByRole('button', { name: /Role baru/ }))
    const dialog = screen.getByRole('dialog')
    const form = dialog.querySelector('form')!
    expect(form).toHaveAttribute('novalidate')

    await user.click(within(dialog).getByRole('button', { name: 'Buat role' }))
    expect(calls.some((c) => c.key === 'POST /api/v1/roles')).toBe(false)

    const nameInput = within(dialog).getByLabelText(/^Nama/)
    expect(nameInput).toHaveAttribute('aria-invalid', 'true')
    expect(nameInput).toHaveFocus()
    expect(within(dialog).getByText('Pilih minimal satu hak akses.')).toHaveAttribute('role', 'alert')

    await user.type(nameInput, 'Operator')
    expect(nameInput).not.toHaveAttribute('aria-invalid', 'true')

    await user.click(within(dialog).getByRole('button', { name: 'Buat role' }))
    expect(calls.some((c) => c.key === 'POST /api/v1/roles')).toBe(false)
    const firstPerm = within(dialog).getByRole('checkbox', { name: /Lihat aset & riwayat/ })
    expect(firstPerm).toHaveAttribute('aria-invalid', 'true')
    expect(firstPerm).toHaveFocus()

    await user.click(firstPerm)
    expect(within(dialog).queryByText('Pilih minimal satu hak akses.')).not.toBeInTheDocument()
  })

  it('validates assignment form before calling API, including fixed department, and clears errors on change', async () => {
    routes['GET /api/v1/departments?company_id=co-1'] = () => ({
      status: 200,
      body: {
        items: [{ id: 'd-1', company_id: 'co-1', code: 'IT', name: 'TI', is_active: true, version: 1 }],
      },
    })
    const user = userEvent.setup()
    renderAccess('tok')
    await user.click(await screen.findByRole('tab', { name: 'Penugasan' }))
    await screen.findByRole('table')

    await user.click(screen.getByRole('button', { name: /Tambah penugasan/ }))
    const dialog = screen.getByRole('dialog')
    expect(dialog.querySelector('form')).toHaveAttribute('novalidate')

    await user.click(within(dialog).getByRole('button', { name: /Tambah penugasan/ }))
    expect(calls.some((c) => c.key === 'POST /api/v1/role-assignments')).toBe(false)

    const userSelect = within(dialog).getByRole('combobox', { name: 'Pengguna' })
    const roleSelect = within(dialog).getByRole('combobox', { name: 'Role' })
    const siteSelect = within(dialog).getByRole('combobox', { name: 'Site' })
    expect(userSelect).toHaveAttribute('aria-invalid', 'true')
    expect(roleSelect).toHaveAttribute('aria-invalid', 'true')
    expect(siteSelect).toHaveAttribute('aria-invalid', 'true')
    expect(userSelect).toHaveFocus()

    await user.click(userSelect)
    await user.click(screen.getByRole('option', { name: 'Hendra' }))
    expect(userSelect).not.toHaveAttribute('aria-invalid', 'true')

    await user.click(roleSelect)
    await user.click(screen.getByRole('option', { name: 'Viewer' }))
    await user.click(siteSelect)
    await user.click(screen.getByRole('option', { name: 'Kanwil Jatim' }))

    await user.click(within(dialog).getByRole('combobox', { name: 'Departemen' }))
    await user.click(screen.getByRole('option', { name: 'Departemen tertentu' }))
    await user.click(within(dialog).getByRole('button', { name: /Tambah penugasan/ }))
    expect(calls.some((c) => c.key === 'POST /api/v1/role-assignments')).toBe(false)

    const deptSelect = within(dialog).getByRole('combobox', { name: 'Pilih departemen' })
    expect(deptSelect).toHaveAttribute('aria-invalid', 'true')
    expect(deptSelect).toHaveFocus()
  })
})

describe('AccessPage editing', () => {
  const custom: Role = {
    ...viewer,
    id: 'r-custom',
    name: 'Teknisi Senior',
    builtin_key: null,
    assigned_users: 0,
    version: 4,
  }

  it('saves a custom role with the version it was read at', async () => {
    routes['GET /api/v1/roles'] = () => ({
      status: 200,
      body: { items: [custom] },
    })
    routes['PUT /api/v1/roles/r-custom'] = () => ({
      status: 200,
      body: { ...custom, version: 5 },
    })
    const user = userEvent.setup()
    renderAccess('tok')
    await user.click(await screen.findByRole('button', { name: /Teknisi Senior/ }))
    await user.click(await screen.findByRole('checkbox', { name: /Lihat nilai\/biaya aset/ }))
    await user.click(screen.getByRole('button', { name: 'Simpan' }))
    const put = calls.find((c) => c.key === 'PUT /api/v1/roles/r-custom')
    expect(put?.body).toMatchObject({
      version: 4,
      permissions: [{ code: 'asset.read' }, { code: 'asset.cost.read' }],
    })
  })

  it('does not refetch when the access token is renewed', async () => {
    const user = userEvent.setup()
    const { rerender } = renderAccess('tok')
    await user.click(await screen.findByRole('button', { name: /Viewer/ }))
    await screen.findByText(/Dipakai 2 pengguna/)
    const before = calls.length
    rerender(<AccessPage token="tok-2" />)
    await screen.findByText(/Dipakai 2 pengguna/)
    expect(calls.length).toBe(before)
  })
})
