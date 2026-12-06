import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'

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
    expect(onSort).toHaveBeenCalledWith({ key: 'name', order: 'desc' })
  })

  it('shows skeleton rows on the first load and keeps old rows (busy) on later loads', () => {
    const { rerender } = render(<DataTable caption="x" columns={columns} rows={undefined} rowKey={(r) => r.id} loading />)
    expect(screen.getAllByTestId('skeleton-row')).toHaveLength(5)
    rerender(<DataTable caption="x" columns={columns} rows={rows} rowKey={(r) => r.id} loading />)
    expect(screen.queryByTestId('skeleton-row')).not.toBeInTheDocument()
    expect(screen.getByRole('table')).toHaveAttribute('aria-busy', 'true')
    expect(screen.getByText('Pompa')).toBeInTheDocument()
  })

  it('says which column is the actions column to screen readers only', () => {
    const cols: Column<Row>[] = [...columns, { id: 'act', header: 'Aksi', actions: true, cell: () => <button type="button">Ubah</button> }]
    render(<DataTable caption="x" columns={cols} rows={rows} rowKey={(r) => r.id} />)
    expect(screen.getByRole('columnheader', { name: 'Aksi' })).toBeInTheDocument()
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

/** Makes matchMedia answer for the desktop query only: `desktop` false = tablet/phone width. */
function stubViewport(desktop: boolean) {
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: query.includes('min-width') ? desktop : false,
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }))
}

describe('DataTable below 1024px (tablet and phone)', () => {
  afterEach(() => vi.unstubAllGlobals())

  const cols: Column<Row>[] = [
    { id: 'name', header: 'Nama', sortKey: 'name', primary: true, cell: (r) => <strong>{r.name}</strong> },
    { id: 'status', header: 'Status', cell: (r) => r.status },
    { id: 'hidden', header: 'Rahasia', cardHidden: true, cell: () => 'xyz' },
    { id: 'act', header: 'Aksi', actions: true, cell: (r) => <button type="button">Ubah {r.name}</button> },
  ]

  it('shows cards, not a table: title, label-value pairs and actions', () => {
    stubViewport(false)
    render(<DataTable caption="Daftar uji" columns={cols} rows={rows} rowKey={(r) => r.id} />)
    expect(screen.queryByRole('table')).not.toBeInTheDocument()
    const cards = within(screen.getByRole('list', { name: 'Daftar uji' })).getAllByRole('listitem')
    expect(cards).toHaveLength(2)
    expect(within(cards[0]).getByText('Pompa')).toBeInTheDocument()
    expect(within(cards[0]).getByText('Status')).toBeInTheDocument()
    expect(within(cards[0]).getByText('Aktif')).toBeInTheDocument()
    expect(within(cards[0]).getByRole('button', { name: 'Ubah Pompa' })).toBeInTheDocument()
    expect(within(cards[0]).queryByText('Rahasia')).not.toBeInTheDocument()
  })

  it('offers a sort select instead of header buttons', async () => {
    stubViewport(false)
    const onSort = vi.fn()
    render(<DataTable caption="x" columns={cols} rows={rows} rowKey={(r) => r.id} sort={{ key: 'name', order: 'asc' }} onSort={onSort} />)
    await userEvent.selectOptions(screen.getByLabelText('Urutkan'), 'name:desc')
    expect(onSort).toHaveBeenCalledWith({ key: 'name', order: 'desc' })
  })

  it('shows skeleton cards on the first load', () => {
    stubViewport(false)
    render(<DataTable caption="x" columns={cols} rows={undefined} rowKey={(r) => r.id} loading />)
    expect(screen.getAllByTestId('skeleton-card')).toHaveLength(3)
  })

  it('is a table again at desktop width', () => {
    stubViewport(true)
    render(<DataTable caption="x" columns={cols} rows={rows} rowKey={(r) => r.id} />)
    expect(screen.getByRole('table')).toBeInTheDocument()
  })
})
