import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { BottomSheet } from './BottomSheet'

describe('BottomSheet', () => {
  it('renders nothing while closed', () => {
    render(
      <BottomSheet open={false} title="Menu" onClose={() => undefined}>
        isi
      </BottomSheet>,
    )
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('is a labelled modal dialog that takes focus', () => {
    render(
      <BottomSheet open title="Menu" onClose={() => undefined}>
        <button>Satu</button>
      </BottomSheet>,
    )
    const dialog = screen.getByRole('dialog', { name: 'Menu' })
    expect(dialog).toHaveAttribute('aria-modal', 'true')
    expect(dialog).toHaveFocus()
  })

  it('closes with Escape and with the close button', async () => {
    const onClose = vi.fn()
    render(
      <BottomSheet open title="Menu" onClose={onClose}>
        <button>Satu</button>
      </BottomSheet>,
    )
    await userEvent.keyboard('{Escape}')
    await userEvent.click(screen.getByRole('button', { name: 'Tutup' }))
    expect(onClose).toHaveBeenCalledTimes(2)
  })

  it('keeps Tab inside the sheet and gives focus back to the opener', async () => {
    function Harness({ open }: { open: boolean }) {
      return (
        <>
          <button>Pembuka</button>
          <BottomSheet open={open} title="Menu" onClose={() => undefined}>
            <button>Satu</button>
          </BottomSheet>
        </>
      )
    }
    const { rerender } = render(<Harness open={false} />)
    screen.getByRole('button', { name: 'Pembuka' }).focus()
    rerender(<Harness open />)
    await userEvent.tab() // Tutup
    await userEvent.tab() // Satu
    await userEvent.tab() // wraps to Tutup, not out of the sheet
    expect(screen.getByRole('button', { name: 'Tutup' })).toHaveFocus()
    rerender(<Harness open={false} />)
    expect(screen.getByRole('button', { name: 'Pembuka' })).toHaveFocus()
  })

  it('locks body scroll while open and restores previous overflow on close', () => {
    document.body.style.overflow = 'auto'
    const { rerender } = render(
      <BottomSheet open title="Menu" onClose={() => undefined}>
        <button>Satu</button>
      </BottomSheet>,
    )
    expect(document.body.style.overflow).toBe('hidden')
    rerender(
      <BottomSheet open={false} title="Menu" onClose={() => undefined}>
        <button>Satu</button>
      </BottomSheet>,
    )
    expect(document.body.style.overflow).toBe('auto')
  })
})
