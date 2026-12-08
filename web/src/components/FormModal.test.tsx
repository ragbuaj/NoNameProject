import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { FormModal } from './FormModal'

function setMobile(on: boolean) {
  vi.stubGlobal(
    'matchMedia',
    (query: string) => ({
      matches: on && query.includes('max-width'),
      media: query,
      addEventListener: () => {},
      removeEventListener: () => {},
    }),
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('FormModal', () => {
  it('renders a desktop Modal with title, description, footer, and closes via button & Escape', async () => {
    setMobile(false)
    const onClose = vi.fn()
    render(
      <FormModal
        open
        title="Tambah Vendor"
        description="Isi data kontak vendor baru."
        onClose={onClose}
        footer={<button type="button">Simpan</button>}
      >
        <input aria-label="Nama vendor" />
      </FormModal>,
    )

    const dialog = screen.getByRole('dialog', { name: 'Tambah Vendor' })
    expect(dialog).toHaveAttribute('data-slot', 'modal')
    expect(dialog).toHaveAccessibleDescription('Isi data kontak vendor baru.')
    expect(screen.getByLabelText('Nama vendor')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Simpan' })).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Tutup' }))
    await userEvent.keyboard('{Escape}')
    expect(onClose).toHaveBeenCalledTimes(2)
  })

  it('renders a mobile BottomSheet with the same content and closes via button & Escape', async () => {
    setMobile(true)
    const onClose = vi.fn()
    render(
      <FormModal
        open
        title="Tambah Vendor"
        description="Isi data kontak vendor baru."
        onClose={onClose}
        footer={<button type="button">Simpan</button>}
      >
        <input aria-label="Nama vendor" />
      </FormModal>,
    )

    const dialog = screen.getByRole('dialog', { name: 'Tambah Vendor' })
    expect(dialog).not.toHaveAttribute('data-slot', 'modal')
    expect(screen.getByText('Isi data kontak vendor baru.')).toBeInTheDocument()
    expect(screen.getByLabelText('Nama vendor')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Simpan' })).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Tutup' }))
    await userEvent.keyboard('{Escape}')
    expect(onClose).toHaveBeenCalledTimes(2)
  })

  it('renders nothing when closed', () => {
    setMobile(false)
    render(
      <FormModal open={false} title="Tambah Vendor" onClose={() => undefined}>
        <p>Form</p>
      </FormModal>,
    )
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
})
