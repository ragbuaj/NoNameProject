import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'

import { DataTable, Pager, type Column } from './DataTable'

interface Row {
  id: string
  name: string
  status: string
}

const columns: Column<Row>[] = [
  { id: 'name', header: 'Nama', sortKey: 'name', cell: (r) => r.name },
  { id: 'status', header: 'Status', cell: (r) => r.status },
]
const rows: Row[] = [
  { id: '1', name: 'Pompa', status: 'Aktif' },
  { id: '2', name: 'Genset', status: 'Rusak' },
]

describe('DataTable', () => {
  it('renders a captioned table with a row per record', () => {
    render(<DataTable caption="Daftar uji" columns={columns} rows={rows} rowKey={(r) => r.id} />)
    const table = screen.getByRole('table', { name: 'Daftar uji' })
    expect(within(table).getAllByRole('row')).toHaveLength(3)
    expect(within(table).getByText('Genset')).toBeInTheDocument()
  })

  it('makes only sortable headers buttons and reports the sort key and direction', async () => {
    const onSort = vi.fn()
    render(<DataTable caption="x" columns={columns} rows={rows} rowKey={(r) => r.id} sort={{ key: 'name', order: 'asc' }} onSort={onSort} />)
    expect(screen.getByRole('columnheader', { name: 'Nama' })).toHaveAttribute('aria-sort', 'ascending')
    expect(screen.getByRole('columnheader', { name: 'Status' })).not.toHaveAttribute('aria-sort')
    expect(screen.queryByRole('button', { name: 'Status' })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Nama' }))
    expect(onSort).toHaveBeenCalledWith('name')
  })

  it('shows skeleton rows on the first load and keeps old rows (busy) on later loads', () => {
    const { rerender } = render(<DataTable caption="x" columns={columns} rows={undefined} rowKey={(r) => r.id} loading />)
    expect(screen.getAllByTestId('skeleton-row')).toHaveLength(5)
    rerender(<DataTable caption="x" columns={columns} rows={rows} rowKey={(r) => r.id} loading />)
    expect(screen.queryByTestId('skeleton-row')).not.toBeInTheDocument()
    expect(screen.getByRole('table')).toHaveAttribute('aria-busy', 'true')
    expect(screen.getByText('Pompa')).toBeInTheDocument()
  })

  it('renders cards next to the table when renderCard is given', () => {
    render(<DataTable caption="x" columns={columns} rows={rows} rowKey={(r) => r.id} renderCard={(r) => <span>kartu {r.name}</span>} cardsHeader={<p>kepala kartu</p>} />)
    expect(screen.getByText('kartu Pompa')).toBeInTheDocument()
    expect(screen.getByText('kepala kartu')).toBeInTheDocument()
  })
})

describe('Pager', () => {
  it('renders nothing for a single page', () => {
    const { container } = render(<Pager offset={0} pageSize={25} total={10} onChange={() => undefined} />)
    expect(container).toBeEmptyDOMElement()
  })

  it('pages forward and back and disables the ends', async () => {
    const onChange = vi.fn()
    render(<Pager offset={0} pageSize={25} total={60} onChange={onChange} />)
    expect(screen.getByRole('button', { name: 'Sebelumnya' })).toBeDisabled()
    await userEvent.click(screen.getByRole('button', { name: 'Berikutnya' }))
    expect(onChange).toHaveBeenCalledWith(25)
  })
})
