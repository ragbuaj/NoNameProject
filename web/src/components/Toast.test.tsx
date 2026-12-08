import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { Toast } from './Toast'

describe('Toast', () => {
  it('renders a dark success status toast with optional action', async () => {
    const onAction = vi.fn()
    render(
      <Toast
        variant="success"
        title="Dokumen disetujui"
        description="MUT-26-0031 diteruskan ke tingkat 2"
        actionLabel="Urungkan"
        onAction={onAction}
      />,
    )
    const toast = screen.getByRole('status')
    expect(toast).toHaveAttribute('data-variant', 'success')
    expect(screen.getByText('Dokumen disetujui')).toBeInTheDocument()
    expect(screen.getByText('MUT-26-0031 diteruskan ke tingkat 2')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Urungkan' }))
    expect(onAction).toHaveBeenCalledTimes(1)
  })

  it('renders an assertive error alert toast with dismiss button', async () => {
    const onDismiss = vi.fn()
    render(
      <Toast
        variant="error"
        title="Gagal menyimpan transaksi"
        description="Saldo tidak mencukupi."
        onDismiss={onDismiss}
      />,
    )
    const toast = screen.getByRole('alert')
    expect(toast).toHaveAttribute('data-variant', 'error')
    expect(screen.getByText('Gagal menyimpan transaksi')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Tutup' }))
    expect(onDismiss).toHaveBeenCalledTimes(1)
  })
})
