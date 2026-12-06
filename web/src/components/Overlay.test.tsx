import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { FormDialog, Overlay } from './Overlay'

/** matchMedia answering the phone query (max-width: 767px) only. */
function stubPhone(phone: boolean) {
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: query.includes('max-width') ? phone : false,
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }))
}

afterEach(() => vi.unstubAllGlobals())

describe('Overlay', () => {
  it('is a centered dialog on larger screens and closes with Escape', async () => {
    stubPhone(false)
    const onClose = vi.fn()
    render(
      <FormDialog open title="Vendor baru" onClose={onClose}>
        <p>isi form</p>
      </FormDialog>,
    )
    expect(screen.getByRole('dialog', { name: 'Vendor baru' })).toBeInTheDocument()
    await userEvent.keyboard('{Escape}')
    expect(onClose).toHaveBeenCalled()
  })

  it('renders nothing while closed', () => {
    stubPhone(false)
    render(
      <FormDialog open={false} title="Vendor baru" onClose={() => undefined}>
        <p>isi form</p>
      </FormDialog>,
    )
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('becomes a bottom sheet on a phone, with the footer inside', async () => {
    stubPhone(true)
    const onClose = vi.fn()
    render(
      <Overlay open title="Filter" variant="drawer" onClose={onClose} footer={<button type="button">Selesai</button>}>
        <p>isi filter</p>
      </Overlay>,
    )
    const sheet = screen.getByRole('dialog', { name: 'Filter' })
    expect(sheet).toHaveClass('rounded-t-2xl')
    expect(screen.getByRole('button', { name: 'Selesai' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Tutup' }))
    expect(onClose).toHaveBeenCalled()
  })

  it('closes a phone sheet with the Back button', async () => {
    stubPhone(true)
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const onClose = vi.fn()
    render(
      <Overlay open title="Filter" onClose={onClose}>
        <p>isi</p>
      </Overlay>,
    )
    await vi.advanceTimersByTimeAsync(5) // the history entry is pushed after a tick
    window.dispatchEvent(new PopStateEvent('popstate'))
    expect(onClose).toHaveBeenCalled()
    vi.useRealTimers()
  })
})
