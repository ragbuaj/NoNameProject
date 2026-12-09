import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'

import type { Employee } from './api'
import { EmployeesPage } from './EmployeesPage'

const renderEmployees = (token = 't') => render(<EmployeesPage token={token} />, { wrapper: ToastProvider })

const company = { id: 'co-1', code: 'PT-A', name: 'PT Maju Jaya', is_active: true, version: 1 }
const site = { id: 's-1', company_id: 'co-1', parent_site_id: null, code: 'JKT', name: 'Jakarta', is_active: true, version: 1 }
const department = { id: 'd-1', company_id: 'co-1', code: 'IT', name: 'TI', is_active: true, version: 1 }

const budi: Employee = {
  id: 'e-1',
  company_id: 'co-1',
  site_id: 's-1',
  department_id: 'd-1',
  employee_no: '2020/001',
  name: 'Budi Contoh',
  position: 'Teknisi',
  is_active: true,
  user: null,
  version: 3,
}

type Reply = { status: number; body?: unknown }
type Handler = () => Reply | Promise<Reply>

let routes: Record<string, Handler>
let calls: { key: string; body: unknown }[]

const permissions = (...list: string[]) => () => ({ status: 200, body: { permissions: list, tenant_wide: list } })

beforeEach(() => {
  calls = []
  routes = {
    'GET /api/v1/me/permissions': permissions('masterdata.manage', 'user.manage'),
    'GET /api/v1/companies': () => ({ status: 200, body: { items: [company] } }),
    'GET /api/v1/sites?company_id=co-1': () => ({ status: 200, body: { items: [site] } }),
    'GET /api/v1/departments?company_id=co-1': () => ({ status: 200, body: { items: [department] } }),
    'GET /api/v1/employees?active=true': () => ({ status: 200, body: { items: [budi], next_cursor: null } }),
    'GET /api/v1/employee-linkable-users': () => ({
      status: 200,
      body: { items: [{ id: 'u-1', email: 'budi@example.test', display_name: 'Budi' }] },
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
      calls.push({ key, body: init.body ? JSON.parse(String(init.body)) : undefined })
      const r = (await routes[key]?.()) ?? { status: 404, body: { error: 'not_found' } }
      return new Response(r.body === undefined ? null : JSON.stringify(r.body), { status: r.status })
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('EmployeesPage', () => {
  it('lists active employees with their site and department', async () => {
    renderEmployees()

    const row = (await screen.findByRole('button', { name: 'Budi Contoh' })).closest('tr')!
    expect(within(row).getByText('2020/001')).toBeInTheDocument()
    expect(within(row).getByText('Jakarta')).toBeInTheDocument()
    expect(within(row).getByText('TI')).toBeInTheDocument()
  })

  it('does not ask for employee data without the permission', async () => {
    routes['GET /api/v1/me/permissions'] = permissions()
    renderEmployees()

    expect(await screen.findByText(/tidak punya izin/)).toBeInTheDocument()
    expect(calls.map((c) => c.key)).toEqual(['GET /api/v1/me/permissions'])
  })

  it('creates an employee and shows a taken number next to the field', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/employees'] = () => ({
      status: 409,
      body: { error: 'number_taken', fields: { employee_no: 'taken' } },
    })
    renderEmployees()
    await user.click(await screen.findByRole('button', { name: 'Tambah pegawai' }))
    const form = screen.getByRole('form', { name: 'Tambah pegawai' })
    await user.click(within(form).getByLabelText(/^Perusahaan/))
    await user.click(screen.getByRole('option', { name: 'PT Maju Jaya' }))
    await user.click(within(form).getByLabelText(/^Site/))
    await user.click(screen.getByRole('option', { name: 'Jakarta' }))
    await user.click(within(form).getByLabelText(/^Departemen/))
    await user.click(screen.getByRole('option', { name: 'TI' }))
    await user.type(within(form).getByLabelText(/^Nomor induk/), '2020/001')
    await user.type(within(form).getByLabelText(/^Nama/), 'Sari')
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    expect(await within(form).findByText('Nomor ini sudah dipakai di perusahaan tersebut.')).toBeInTheDocument()
    expect(await screen.findByText('Gagal menambahkan pegawai')).toBeInTheDocument()
    expect(calls.find((c) => c.key === 'POST /api/v1/employees')?.body).toEqual({
      company_id: 'co-1',
      site_id: 's-1',
      department_id: 'd-1',
      employee_no: '2020/001',
      name: 'Sari',
      position: '',
      is_active: true,
    })
  })

  it('asks before deactivating and sends the version', async () => {
    const user = userEvent.setup()
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    routes['PUT /api/v1/employees/e-1'] = () => ({ status: 200, body: { ...budi, is_active: false, version: 4 } })
    renderEmployees()
    await user.click(await screen.findByRole('button', { name: 'Budi Contoh' }))
    const form = screen.getByRole('form', { name: 'Ubah pegawai' })
    await user.click(within(form).getByLabelText('Aktif'))
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))
    expect(calls.some((c) => c.key.startsWith('PUT'))).toBe(false)

    await user.click(within(form).getByRole('button', { name: 'Simpan' }))
    expect(confirm).toHaveBeenCalledTimes(2)
    expect(calls.find((c) => c.key === 'PUT /api/v1/employees/e-1')?.body).toMatchObject({ is_active: false, version: 3 })
    expect(await screen.findByText('Tersimpan.')).toBeInTheDocument()
    expect(await screen.findByText('Pegawai dinonaktifkan')).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('links and unlinks an account', async () => {
    const user = userEvent.setup()
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const linked = { ...budi, user: { id: 'u-1', email: 'budi@example.test', display_name: 'Budi' } }
    routes['PUT /api/v1/employees/e-1/user'] = () => ({ status: 200, body: linked })
    routes['DELETE /api/v1/employees/e-1/user'] = () => ({ status: 204 })
    renderEmployees()
    await user.click(await screen.findByRole('button', { name: 'Aksi Budi Contoh' }))
    await user.click(await screen.findByRole('menuitem', { name: 'Tautkan akun' }))

    await user.click(screen.getByLabelText(/^Akun yang belum tertaut/))
    await user.click(await screen.findByRole('option', { name: 'Budi · budi@example.test' }))
    await user.click(screen.getByRole('button', { name: 'Tautkan' }))
    await user.click(await screen.findByRole('button', { name: 'Lepas tautan' }))

    expect(await screen.findByLabelText(/^Akun yang belum tertaut/)).toBeInTheDocument()
    expect(await screen.findByText('Tautan akun dilepas')).toBeInTheDocument()
    expect(calls.find((c) => c.key === 'PUT /api/v1/employees/e-1/user')?.body).toEqual({ user_id: 'u-1' })
    expect(calls.some((c) => c.key === 'DELETE /api/v1/employees/e-1/user')).toBe(true)
  })

  it('hides the account link without user.manage', async () => {
    const user = userEvent.setup()
    routes['GET /api/v1/me/permissions'] = permissions('masterdata.manage')
    renderEmployees()
    await user.click(await screen.findByRole('button', { name: 'Aksi Budi Contoh' }))
    expect(screen.queryByRole('menuitem', { name: /tautan|Tautkan/i })).not.toBeInTheDocument()
    await user.click(screen.getByRole('menuitem', { name: 'Ubah pegawai' }))

    expect(screen.getByRole('form', { name: 'Ubah pegawai' })).toBeInTheDocument()
    expect(screen.queryByText('Akun pengguna')).not.toBeInTheDocument()
  })

  it('does not let a late save take over another open form', async () => {
    const user = userEvent.setup()
    const sari = { ...budi, id: 'e-2', employee_no: '2020/002', name: 'Sari Contoh' }
    routes['GET /api/v1/employees?active=true'] = () => ({ status: 200, body: { items: [budi, sari], next_cursor: null } })
    let reply: (r: Reply) => void = () => {}
    routes['PUT /api/v1/employees/e-1'] = () => new Promise<Reply>((resolve) => (reply = resolve))
    renderEmployees()
    await user.click(await screen.findByRole('button', { name: 'Budi Contoh' }))
    await user.click(screen.getByRole('button', { name: 'Simpan' }))
    await user.keyboard('{Escape}')
    await user.click(screen.getByRole('button', { name: 'Sari Contoh' }))
    reply({ status: 200, body: { ...budi, version: 4 } })

    await vi.waitFor(() => expect(calls.filter((c) => c.key.startsWith('GET /api/v1/employees?'))).toHaveLength(2))
    expect(screen.getByLabelText(/^Nama/)).toHaveValue('Sari Contoh')
  })

  it('reloads the record after a version conflict', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/employees/e-1'] = () => ({ status: 409, body: { error: 'version_conflict' } })
    routes['GET /api/v1/employees/e-1'] = () => ({ status: 200, body: { ...budi, name: 'Budi Baru', version: 4 } })
    renderEmployees()
    await user.click(await screen.findByRole('button', { name: 'Budi Contoh' }))
    await user.click(screen.getByRole('button', { name: 'Simpan' }))

    expect(await screen.findByText(/isian dimuat ulang/)).toBeInTheDocument()
    expect(screen.getByLabelText(/^Nama/)).toHaveValue('Budi Baru')
  })

  it('blocks linking when no user is selected and clears the error once selected', async () => {
    const user = userEvent.setup()
    renderEmployees()
    await user.click(await screen.findByRole('button', { name: 'Aksi Budi Contoh' }))
    await user.click(await screen.findByRole('menuitem', { name: 'Tautkan akun' }))

    const select = screen.getByLabelText(/^Akun yang belum tertaut/)
    await user.click(screen.getByRole('button', { name: 'Tautkan' }))
    expect(calls.some((c) => c.key === 'PUT /api/v1/employees/e-1/user')).toBe(false)
    expect(select).toHaveAttribute('aria-invalid', 'true')
    expect(select).toHaveFocus()
    expect(screen.getByText('Wajib diisi.')).toHaveAttribute('role', 'alert')

    await user.click(select)
    await user.click(await screen.findByRole('option', { name: 'Budi · budi@example.test' }))
    expect(select).not.toHaveAttribute('aria-invalid', 'true')
  })

  it('auto-loads later pages when account facet finds no matches on page 1', async () => {
    const user = userEvent.setup()
    const linkedEmp: Employee = {
      ...budi,
      id: 'e-2',
      employee_no: '2020/002',
      name: 'Dewi Contoh',
      user: { id: 'u-2', email: 'dewi@example.test', display_name: 'Dewi' },
    }
    routes['GET /api/v1/employees?active=true'] = () => ({ status: 200, body: { items: [budi], next_cursor: 'p2' } })
    routes['GET /api/v1/employees?active=true&cursor=p2'] = () => ({
      status: 200,
      body: { items: [linkedEmp], next_cursor: null },
    })
    renderEmployees()
    expect(await screen.findByText('Budi Contoh')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /Tautan akun/i }))
    await user.click(await screen.findByRole('checkbox', { name: 'Tertaut' }))

    expect(await screen.findByText('Dewi Contoh')).toBeInTheDocument()
    expect(screen.queryByText('Tidak ada pegawai yang cocok.')).not.toBeInTheDocument()
  })
})
