import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import type { Employee } from './api'
import { EmployeesPage } from './EmployeesPage'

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

async function findRowButton(name: string) {
  const table = await screen.findByRole('table', { name: 'Daftar pegawai' })
  return within(table).findByRole('button', { name })
}

describe('EmployeesPage', () => {
  it('lists active employees with their site and department', async () => {
    render(<EmployeesPage token="t" />)

    const row = (await findRowButton('Budi Contoh')).closest('tr')!
    expect(screen.getByRole('heading', { level: 1, name: 'Pegawai' })).toBeInTheDocument()
    expect(within(row).getByText('2020/001')).toBeInTheDocument()
    expect(within(row).getByText('Jakarta')).toBeInTheDocument()
    expect(within(row).getByText('TI')).toBeInTheDocument()
  })

  it('filters via FilterBar drawer with badge and chip', async () => {
    const user = userEvent.setup()
    routes['GET /api/v1/employees?company_id=co-1&active=true'] = () => ({ status: 200, body: { items: [budi], next_cursor: null } })
    render(<EmployeesPage token="t" />)

    await findRowButton('Budi Contoh')
    await user.click(screen.getByRole('button', { name: /Filter/ }))
    const drawer = screen.getByRole('dialog', { name: 'Filter pegawai' })
    await user.selectOptions(within(drawer).getByLabelText('Perusahaan'), 'co-1')
    await user.click(within(drawer).getByRole('button', { name: 'Terapkan' }))

    expect(screen.getByText('Perusahaan: PT Maju Jaya')).toBeInTheDocument()
    expect(calls.some((c) => c.key === 'GET /api/v1/employees?company_id=co-1&active=true')).toBe(true)
  })

  it('does not ask for employee data without the permission', async () => {
    routes['GET /api/v1/me/permissions'] = permissions()
    render(<EmployeesPage token="t" />)

    expect(await screen.findByText(/tidak punya izin/)).toBeInTheDocument()
    expect(calls.map((c) => c.key)).toEqual(['GET /api/v1/me/permissions'])
  })

  it('creates an employee in FormModal and shows a taken number next to the field', async () => {
    const user = userEvent.setup()
    routes['POST /api/v1/employees'] = () => ({
      status: 409,
      body: { error: 'number_taken', fields: { employee_no: 'taken' } },
    })
    render(<EmployeesPage token="t" />)
    await user.click(await screen.findByRole('button', { name: 'Tambah pegawai' }))
    const dialog = screen.getByRole('dialog', { name: 'Tambah pegawai' })
    const form = within(dialog).getByRole('form', { name: 'Tambah pegawai' })
    await user.selectOptions(within(form).getByLabelText('Perusahaan'), 'co-1')
    await user.selectOptions(within(form).getByLabelText('Site'), 's-1')
    await user.selectOptions(within(form).getByLabelText('Departemen'), 'd-1')
    await user.type(within(form).getByLabelText('Nomor induk'), '2020/001')
    await user.type(within(form).getByLabelText('Nama'), 'Sari')
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))

    expect(await within(form).findByText('Nomor ini sudah dipakai di perusahaan tersebut.')).toBeInTheDocument()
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
    render(<EmployeesPage token="t" />)
    await user.click(await findRowButton('Budi Contoh'))
    const form = screen.getByRole('form', { name: 'Ubah pegawai' })
    await user.click(within(form).getByLabelText('Aktif'))
    await user.click(within(form).getByRole('button', { name: 'Simpan' }))
    expect(calls.some((c) => c.key.startsWith('PUT'))).toBe(false)

    await user.click(within(form).getByRole('button', { name: 'Simpan' }))
    expect(confirm).toHaveBeenCalledTimes(2)
    expect(calls.find((c) => c.key === 'PUT /api/v1/employees/e-1')?.body).toMatchObject({ is_active: false, version: 3 })
    expect(await screen.findByText('Pegawai nonaktif tidak bisa ditautkan.')).toBeInTheDocument()
  })

  it('links and unlinks an account inside FormModal', async () => {
    const user = userEvent.setup()
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const linked = { ...budi, user: { id: 'u-1', email: 'budi@example.test', display_name: 'Budi' } }
    routes['PUT /api/v1/employees/e-1/user'] = () => ({ status: 200, body: linked })
    routes['DELETE /api/v1/employees/e-1/user'] = () => ({ status: 204 })
    render(<EmployeesPage token="t" />)
    await user.click(await findRowButton('Budi Contoh'))

    const dialog = screen.getByRole('dialog', { name: 'Ubah pegawai' })
    await within(dialog).findByRole('option', { name: 'Budi · budi@example.test' })
    await user.selectOptions(within(dialog).getByLabelText('Akun yang belum tertaut'), 'u-1')
    await user.click(within(dialog).getByRole('button', { name: 'Tautkan' }))
    await user.click(await within(dialog).findByRole('button', { name: 'Lepas tautan' }))

    expect(await within(dialog).findByLabelText('Akun yang belum tertaut')).toBeInTheDocument()
    expect(calls.find((c) => c.key === 'PUT /api/v1/employees/e-1/user')?.body).toEqual({ user_id: 'u-1' })
    expect(calls.some((c) => c.key === 'DELETE /api/v1/employees/e-1/user')).toBe(true)
  })

  it('hides the account link without user.manage', async () => {
    const user = userEvent.setup()
    routes['GET /api/v1/me/permissions'] = permissions('masterdata.manage')
    render(<EmployeesPage token="t" />)
    await user.click(await findRowButton('Budi Contoh'))

    expect(screen.getByRole('form', { name: 'Ubah pegawai' })).toBeInTheDocument()
    expect(screen.queryByText('Akun pengguna')).not.toBeInTheDocument()
  })

  it('does not let a late save take over another open form', async () => {
    const user = userEvent.setup()
    const sari = { ...budi, id: 'e-2', employee_no: '2020/002', name: 'Sari Contoh' }
    routes['GET /api/v1/employees?active=true'] = () => ({ status: 200, body: { items: [budi, sari], next_cursor: null } })
    let reply: (r: Reply) => void = () => {}
    routes['PUT /api/v1/employees/e-1'] = () => new Promise<Reply>((resolve) => (reply = resolve))
    render(<EmployeesPage token="t" />)
    await user.click(await findRowButton('Budi Contoh'))
    await user.click(screen.getByRole('button', { name: 'Simpan' }))
    await user.keyboard('{Escape}')
    await user.click(await findRowButton('Sari Contoh'))
    reply({ status: 200, body: { ...budi, version: 4 } })

    await vi.waitFor(() => expect(calls.filter((c) => c.key.startsWith('GET /api/v1/employees?'))).toHaveLength(2))
    expect(screen.getByLabelText('Nama')).toHaveValue('Sari Contoh')
  })

  it('reloads the record after a version conflict', async () => {
    const user = userEvent.setup()
    routes['PUT /api/v1/employees/e-1'] = () => ({ status: 409, body: { error: 'version_conflict' } })
    routes['GET /api/v1/employees/e-1'] = () => ({ status: 200, body: { ...budi, name: 'Budi Baru', version: 4 } })
    render(<EmployeesPage token="t" />)
    await user.click(await findRowButton('Budi Contoh'))
    await user.click(screen.getByRole('button', { name: 'Simpan' }))

    expect(await screen.findByText(/isian dimuat ulang/)).toBeInTheDocument()
    expect(screen.getByLabelText('Nama')).toHaveValue('Budi Baru')
  })
})
