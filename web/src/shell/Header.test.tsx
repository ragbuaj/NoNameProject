import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it } from 'vitest'

import { Header } from './Header'
import { PermContext, type PermState } from './permState'
import { RouterProvider } from './router'

function renderHeader(perms: PermState) {
  return render(
    <RouterProvider>
      <PermContext.Provider value={perms}>
        <Header />
      </PermContext.Provider>
    </RouterProvider>,
  )
}

afterEach(() => {
  window.history.pushState({}, '', '/')
})

describe('Header', () => {
  it('opens quick-search with Ctrl+K, filters allowed menus, and navigates to /aset?q=', async () => {
    const user = userEvent.setup()
    renderHeader({ status: 'ready', held: new Set(['asset.read', 'role.manage']) })

    await user.keyboard('{Control>}k{/Control}')
    const dialog = screen.getByRole('dialog', { name: 'Pencarian cepat' })
    expect(dialog).toBeInTheDocument()

    // Allowed routes appear; disallowed routes do not.
    expect(within(dialog).getByRole('button', { name: /Role & hak akses/i })).toBeInTheDocument()
    expect(within(dialog).queryByRole('button', { name: /Stok/i })).not.toBeInTheDocument()

    const input = within(dialog).getByRole('searchbox', { name: 'Cari menu atau aset' })
    await user.type(input, 'genset')

    const assetSearchBtn = within(dialog).getByRole('button', { name: /Cari aset .*genset.* di Daftar Aset/i })
    await user.click(assetSearchBtn)

    expect(window.location.pathname).toBe('/aset')
    expect(window.location.search).toBe('?q=genset')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('hides asset search shortcut when user lacks asset.read', async () => {
    const user = userEvent.setup()
    renderHeader({ status: 'ready', held: new Set(['role.manage']) })

    await user.click(screen.getByRole('button', { name: 'Cari cepat (Ctrl+K)' }))
    const dialog = screen.getByRole('dialog', { name: 'Pencarian cepat' })
    await user.type(within(dialog).getByRole('searchbox', { name: 'Cari menu atau aset' }), 'pompa')

    expect(within(dialog).queryByRole('button', { name: /Cari aset/i })).not.toBeInTheDocument()
    expect(within(dialog).getByText(/Tidak ada menu yang cocok/i)).toBeInTheDocument()
  })

  it('opens notification popover with filter tabs and honest empty states', async () => {
    const user = userEvent.setup()
    renderHeader({ status: 'signed-out' })

    const bell = screen.getByRole('button', { name: 'Notifikasi' })
    expect(bell).toHaveAttribute('aria-expanded', 'false')
    await user.click(bell)
    expect(bell).toHaveAttribute('aria-expanded', 'true')

    const panel = screen.getByRole('region', { name: 'Daftar notifikasi' })
    expect(within(panel).getByText('Belum ada notifikasi')).toBeInTheDocument()

    await user.click(within(panel).getByRole('tab', { name: 'Approval' }))
    expect(within(panel).getByText('Belum ada notifikasi Approval')).toBeInTheDocument()

    await user.click(within(panel).getByRole('tab', { name: 'Work Order' }))
    expect(within(panel).getByText('Belum ada notifikasi Work Order')).toBeInTheDocument()

    await user.keyboard('{Escape}')
    expect(screen.queryByRole('region', { name: 'Daftar notifikasi' })).not.toBeInTheDocument()
  })
})
