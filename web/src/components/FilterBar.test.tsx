import { useState } from 'react'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { FilterBar, type FilterChip } from './FilterBar'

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

describe('FilterBar', () => {
  it('updates search input, shows active badge count, removes chips, and resets all', async () => {
    setMobile(false)
    const onSearch = vi.fn()
    const onRemoveStatus = vi.fn()
    const onRemoveSite = vi.fn()
    const onReset = vi.fn()

    function Harness() {
      const [q, setQ] = useState('')
      const chips: FilterChip[] = [
        { key: 'status', label: 'Status: Aktif', onRemove: onRemoveStatus },
        { key: 'site', label: 'Site: Jakarta', onRemove: onRemoveSite },
      ]
      return (
        <FilterBar
          searchValue={q}
          onSearchChange={(next) => {
            setQ(next)
            onSearch(next)
          }}
          searchPlaceholder="Cari aset…"
          chips={chips}
          onReset={onReset}
          extra={<button type="button">Tambah aset</button>}
        >
          <p>Kontrol filter</p>
        </FilterBar>
      )
    }

    render(<Harness />)

    const search = screen.getByPlaceholderText('Cari aset…')
    await userEvent.type(search, 'pompa')
    expect(onSearch).toHaveBeenLastCalledWith('pompa')

    const filterBtn = screen.getByRole('button', { name: /^Filter\b/i })
    expect(within(filterBtn).getByText('2')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Tambah aset' })).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Hapus filter Status: Aktif' }))
    expect(onRemoveStatus).toHaveBeenCalledTimes(1)

    await userEvent.click(screen.getByRole('button', { name: 'Reset semua' }))
    expect(onReset).toHaveBeenCalledTimes(1)
  })

  it('opens desktop slide-over drawer, supports Reset/Terapkan and Escape to close', async () => {
    setMobile(false)
    const onReset = vi.fn()
    const onApply = vi.fn()

    render(
      <FilterBar
        searchValue=""
        onSearchChange={() => undefined}
        activeCount={1}
        onReset={onReset}
        onApply={onApply}
      >
        <label>
          Kategori
          <select aria-label="Kategori">
            <option value="all">Semua</option>
          </select>
        </label>
      </FilterBar>,
    )

    await userEvent.click(screen.getByRole('button', { name: /Filter/i }))
    const drawer = screen.getByRole('dialog', { name: 'Filter' })
    expect(drawer).toHaveAttribute('data-slot', 'filter-drawer')
    expect(within(drawer).getByLabelText('Kategori')).toBeInTheDocument()

    await userEvent.click(within(drawer).getByRole('button', { name: 'Reset' }))
    expect(onReset).toHaveBeenCalledTimes(1)

    await userEvent.click(within(drawer).getByRole('button', { name: 'Terapkan' }))
    expect(onApply).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    // Re-open and close with Escape
    await userEvent.click(screen.getByRole('button', { name: /Filter/i }))
    expect(screen.getByRole('dialog', { name: 'Filter' })).toBeInTheDocument()
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('opens BottomSheet on mobile with the same filter controls', async () => {
    setMobile(true)
    render(
      <FilterBar searchValue="" onSearchChange={() => undefined} activeCount={0}>
        <p>Filter mobile</p>
      </FilterBar>,
    )

    await userEvent.click(screen.getByRole('button', { name: 'Filter' }))
    const dialog = screen.getByRole('dialog', { name: 'Filter' })
    expect(dialog).not.toHaveAttribute('data-slot', 'filter-drawer')
    expect(within(dialog).getByText('Filter mobile')).toBeInTheDocument()

    await userEvent.click(within(dialog).getByRole('button', { name: 'Terapkan' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
})
