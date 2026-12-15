import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AssetForm } from './AssetForm'

const categories = [
  {
    id: 'cat-1',
    code: 'KDR',
    name: 'Kendaraan',
    is_active: true,
    version: 1,
    fields: [{ key: 'chassis_no', label: 'No. Rangka', type: 'text', required: true }],
  },
]
const companies = [{ id: 'co-1', code: 'HQ', name: 'Headquarters', is_active: true, version: 1 }]
const sites = [{ id: 'site-1', company_id: 'co-1', parent_site_id: null, code: 'JKT', name: 'Jakarta', is_active: true, version: 1 }]
const locations = [{ id: 'loc-1', site_id: 'site-1', parent_id: null, code: 'G1', name: 'Gudang 1', is_active: true, version: 1 }]
const departments = [{ id: 'dep-1', company_id: 'co-1', code: 'OPS', name: 'Operasional', is_active: true, version: 1 }]

beforeEach(() => {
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
    vi.fn(async (input: RequestInfo | URL) => {
      const url = input.toString()
      const ok = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })
      if (url === '/api/v1/asset-categories') return ok({ items: categories })
      if (url === '/api/v1/companies') return ok({ items: companies })
      if (url === '/api/v1/asset-conditions') return ok({ items: [] })
      if (url.startsWith('/api/v1/vendors')) return ok({ items: [], next_cursor: null })
      if (url.startsWith('/api/v1/sites')) return ok({ items: sites })
      if (url.startsWith('/api/v1/departments')) return ok({ items: departments })
      if (url.startsWith('/api/v1/employees')) return ok({ items: [], next_cursor: null })
      if (url.startsWith('/api/v1/locations')) return ok({ items: locations })
      return new Response(JSON.stringify({ error: 'not_found' }), { status: 404 })
    }),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AssetForm validation', () => {
  it('blocks advancing from Step 1 when required fields are empty, focuses first invalid field, and clears errors on change', async () => {
    const user = userEvent.setup()
    const onSubmit = vi.fn().mockResolvedValue(undefined)
    render(<AssetForm token="t" initial={null} onSubmit={onSubmit} onCancel={() => {}} />)

    await user.click(screen.getByRole('button', { name: /Lanjut/ }))

    expect(onSubmit).not.toHaveBeenCalled()
    expect(screen.getAllByRole('alert').some((el) => el.textContent?.includes('Periksa kembali isian yang ditandai.'))).toBe(true)
    const nameInput = screen.getByLabelText(/^Nama/)
    expect(nameInput).toHaveAttribute('aria-invalid', 'true')
    expect(nameInput).toHaveFocus()
    expect(screen.getByLabelText(/^Kategori/)).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByLabelText(/^Site/)).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByLabelText(/^Lokasi/)).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByLabelText(/^Departemen/)).toHaveAttribute('aria-invalid', 'true')
    // Still on Step 1 (cost field from Step 2 is not rendered).
    expect(screen.queryByLabelText(/Nilai perolehan/)).not.toBeInTheDocument()

    // Typing clears the name error without stealing focus.
    await user.type(nameInput, 'Truk 01')
    expect(nameInput).toHaveAttribute('aria-invalid', 'false')
    expect(nameInput).toHaveFocus()
  })

  it('validates Step 2 acquisition cost and required dynamic fields before advancing to Step 3', async () => {
    const user = userEvent.setup()
    const onSubmit = vi.fn().mockResolvedValue(undefined)
    render(<AssetForm token="t" initial={null} onSubmit={onSubmit} onCancel={() => {}} />)

    // Fill Step 1 completely.
    await user.type(screen.getByLabelText(/^Nama/), 'Truk 01')
    await user.click(screen.getByLabelText(/^Kategori/))
    await user.click(await screen.findByRole('option', { name: 'Kendaraan (KDR)' }))
    await user.click(screen.getByLabelText(/^Site/))
    await user.click(await screen.findByRole('option', { name: 'Jakarta (JKT)' }))
    await waitFor(() => expect(screen.getByLabelText(/^Lokasi/)).toBeEnabled())
    await user.click(screen.getByLabelText(/^Lokasi/))
    await user.click(await screen.findByRole('option', { name: /Gudang 1/ }))
    await user.click(screen.getByLabelText(/^Departemen/))
    await user.click(await screen.findByRole('option', { name: 'Operasional (OPS)' }))

    await user.click(screen.getByRole('button', { name: /Lanjut/ }))

    // Now on Step 2.
    const costInput = await screen.findByLabelText(/Nilai perolehan/)
    await user.type(costInput, '-500')
    await user.click(screen.getByRole('button', { name: /Lanjut/ }))

    expect(onSubmit).not.toHaveBeenCalled()
    expect(costInput).toHaveAttribute('aria-invalid', 'true')
    expect(costInput).toHaveFocus()
    const chassisInput = screen.getByLabelText(/^No\. Rangka/)
    expect(chassisInput).toHaveAttribute('aria-invalid', 'true')
    // Still on Step 2 (Step 3 Custodian is not rendered).
    expect(screen.queryByLabelText(/^Penanggung jawab/)).not.toBeInTheDocument()

    // Fixing both fields clears their errors and allows advancing to Step 3.
    await user.clear(costInput)
    await user.type(costInput, '150000')
    expect(costInput).toHaveAttribute('aria-invalid', 'false')
    await user.type(chassisInput, 'MH12345')
    expect(chassisInput).toHaveAttribute('aria-invalid', 'false')

    await user.click(screen.getByRole('button', { name: /Lanjut/ }))
    expect(await screen.findByLabelText(/^Penanggung jawab/)).toBeInTheDocument()
  })
})
