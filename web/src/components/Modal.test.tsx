import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { Modal } from './Modal'

describe('Modal', () => {
  it('renders nothing while closed', () => {
    render(
      <Modal open={false} title="Transaksi Stok" onClose={() => undefined}>
        isi
      </Modal>,
    )
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('is a labelled modal dialog that takes focus and renders description and footer', () => {
    render(
      <Modal
        open
        title="Transaksi Stok"
        description="Catat mutasi stok gudang"
        onClose={() => undefined}
        footer={<button type="button">Simpan</button>}
      >
        <p>Form isi</p>
      </Modal>,
    )
    const dialog = screen.getByRole('dialog', { name: 'Transaksi Stok' })
    expect(dialog).toHaveAttribute('aria-modal', 'true')
    expect(dialog).toHaveAccessibleDescription('Catat mutasi stok gudang')
    expect(dialog).toHaveFocus()
    expect(screen.getByRole('button', { name: 'Simpan' })).toBeInTheDocument()
  })

  it('closes with Escape, close button, and backdrop click', async () => {
    const onClose = vi.fn()
    render(
      <Modal open title="Transaksi Stok" onClose={onClose}>
        <button type="button">Aksi</button>
      </Modal>,
    )
    await userEvent.keyboard('{Escape}')
    await userEvent.click(screen.getByRole('button', { name: 'Tutup' }))
    const backdrop = document.querySelector('[data-slot="modal-backdrop"]')
    expect(backdrop).not.toBeNull()
    await userEvent.click(backdrop!)
    expect(onClose).toHaveBeenCalledTimes(3)
  })

  it('traps Tab focus inside the modal and restores focus to the opener on close', async () => {
    function Harness({ open }: { open: boolean }) {
      return (
        <>
          <button type="button">Buka Modal</button>
          <Modal open={open} title="Transaksi Stok" onClose={() => undefined}>
            <button type="button">Simpan</button>
          </Modal>
        </>
      )
    }
    const { rerender } = render(<Harness open={false} />)
    screen.getByRole('button', { name: 'Buka Modal' }).focus()
    rerender(<Harness open />)
    await userEvent.tab() // Tutup
    await userEvent.tab() // Simpan
    await userEvent.tab() // wraps back to Tutup
    expect(screen.getByRole('button', { name: 'Tutup' })).toHaveFocus()
    rerender(<Harness open={false} />)
    expect(screen.getByRole('button', { name: 'Buka Modal' })).toHaveFocus()
  })
})
