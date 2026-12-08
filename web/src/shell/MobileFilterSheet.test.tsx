import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { MobileFilterSheet, type MobileFilterGroup, type MobileFilterToggle, type MobileFilterValue } from './MobileFilterSheet'

const groups: MobileFilterGroup[] = [
  {
    id: 'status',
    label: 'Status',
    options: [
      { value: 'AKTIF', label: 'Aktif' },
      { value: 'IDLE', label: 'Idle' },
    ],
  },
  {
    id: 'category',
    label: 'Kategori',
    multiple: false,
    options: [
      { value: 'c1', label: 'Genset' },
      { value: 'c2', label: 'HVAC' },
    ],
  },
]

const toggles: MobileFilterToggle[] = [
  { id: 'is_tool', label: 'Hanya Alat/Tools', description: 'Aset yang dapat dipinjam' },
]

describe('MobileFilterSheet', () => {
  it('supports multi-select chips, single-select chips, switch toggles, Reset, and Terapkan', async () => {
    const user = userEvent.setup()
    const onApply = vi.fn()
    const onClose = vi.fn()
    const onReset = vi.fn()
    const initial: MobileFilterValue = { chips: { status: ['AKTIF'], category: [] }, toggles: { is_tool: false } }

    render(
      <MobileFilterSheet
        open
        title="Filter Aset"
        groups={groups}
        toggles={toggles}
        value={initial}
        onApply={onApply}
        onReset={onReset}
        onClose={onClose}
      />,
    )

    const dialog = screen.getByRole('dialog', { name: 'Filter Aset' })
    expect(within(dialog).getByRole('button', { name: 'Aktif' })).toHaveAttribute('aria-pressed', 'true')

    // Multi-select adds Idle alongside Aktif
    await user.click(within(dialog).getByRole('button', { name: 'Idle' }))
    expect(within(dialog).getByRole('button', { name: 'Idle' })).toHaveAttribute('aria-pressed', 'true')

    // Single-select switches from Genset to HVAC
    await user.click(within(dialog).getByRole('button', { name: 'Genset' }))
    await user.click(within(dialog).getByRole('button', { name: 'HVAC' }))
    expect(within(dialog).getByRole('button', { name: 'Genset' })).toHaveAttribute('aria-pressed', 'false')
    expect(within(dialog).getByRole('button', { name: 'HVAC' })).toHaveAttribute('aria-pressed', 'true')

    // Switch toggle
    const sw = within(dialog).getByRole('switch', { name: 'Hanya Alat/Tools' })
    await user.click(sw)
    expect(sw).toHaveAttribute('aria-checked', 'true')

    // Apply emits drafted values and closes
    await user.click(within(dialog).getByRole('button', { name: 'Terapkan' }))
    expect(onApply).toHaveBeenCalledWith({
      chips: { status: ['AKTIF', 'IDLE'], category: ['c2'] },
      toggles: { is_tool: true },
    })
    expect(onClose).toHaveBeenCalledTimes(1)

    // Reset clears selections
    await user.click(within(dialog).getByRole('button', { name: 'Reset' }))
    expect(onReset).toHaveBeenCalledTimes(1)
    expect(within(dialog).getByRole('button', { name: 'Aktif' })).toHaveAttribute('aria-pressed', 'false')
    expect(within(dialog).getByRole('switch', { name: 'Hanya Alat/Tools' })).toHaveAttribute('aria-checked', 'false')
  })
})
