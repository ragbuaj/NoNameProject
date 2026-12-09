import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ToastProvider } from '@/components/ui/toast'

import { formatMeterValue } from './api'
import { MetersSection } from './MetersSection'

const renderMeters = (canManage = true) =>
  render(
    <ToastProvider>
      <MetersSection token="t" assetId="ast-1" canManage={canManage} />
    </ToastProvider>,
  )

const hours = {
  id: 'm-1',
  name: 'Jam operasi',
  unit: 'jam',
  created_at: '2026-03-01T01:00:00Z',
  latest: { id: 'r-2', seq: 2, kind: 'READING', value: '1250.50', delta: '50.50', read_at: '2026-03-15T01:00:00Z', recorded_at: '2026-03-15T01:00:01Z' },
}
const km = { id: 'm-2', name: 'Odometer', unit: 'km', created_at: '2026-03-01T01:00:00Z', latest: null }

interface Call {
  method: string
  url: string
  body: unknown
}

let calls: Call[]
// What the next write answers with: a status and a JSON body.
let writeAnswer: { status: number; body: unknown }

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

beforeEach(() => {
  calls = []
  writeAnswer = { status: 201, body: {} }
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
      const method = init.method ?? 'GET'
      const url = input.toString()
      calls.push({ method, url, body: init.body ? JSON.parse(init.body as string) : undefined })
      if (method === 'GET' && url.endsWith('/meters')) return json(200, { items: [hours, km] })
      if (method === 'GET' && url.includes('/readings')) {
        return json(200, { items: [hours.latest, { ...hours.latest, id: 'r-1', seq: 1, value: '1200.00', delta: '0.00' }], next_cursor: null })
      }
      return json(writeAnswer.status, writeAnswer.body)
    }),
  )
})

afterEach(() => vi.unstubAllGlobals())

const writes = () => calls.filter((c) => c.method !== 'GET')

describe('formatMeterValue', () => {
  it('groups digits the Indonesian way and keeps the decimals exact', () => {
    expect(formatMeterValue('1250.50')).toBe('1.250,5')
    expect(formatMeterValue('1000000.00')).toBe('1.000.000')
    expect(formatMeterValue('0.10')).toBe('0,1')
    expect(formatMeterValue('999999999999.99')).toBe('999.999.999.999,99')
  })
})

describe('MetersSection', () => {
  it('lists the meters with their latest reading and unit', async () => {
    renderMeters(true)
    expect(await screen.findByText('Jam operasi')).toBeInTheDocument()
    expect(screen.getByText('1.250,5')).toBeInTheDocument()
    expect(screen.getByText('Odometer')).toBeInTheDocument()
    expect(screen.getByText(/Belum ada pembacaan \(km\)/)).toBeInTheDocument()
    expect(calls[0]).toMatchObject({ method: 'GET', url: '/api/v1/assets/ast-1/meters' })
  })

  it('shows a reader the values and the log, but no way to write', async () => {
    renderMeters(false)
    expect(await screen.findByText('Jam operasi')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Tambah meter/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Catat/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Reset/ })).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: /Riwayat/ }))
    expect(await screen.findByRole('list', { name: 'Riwayat pembacaan Jam operasi' })).toBeInTheDocument()
    expect(screen.getByText(/^1\.200 jam/)).toBeInTheDocument()
  })

  it('sends the typed value as a string, not a number', async () => {
    renderMeters(true)
    await screen.findByText('Jam operasi')
    await userEvent.click(screen.getAllByRole('button', { name: /Catat/ })[0])
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText(/^Pembacaan \(jam\)/), '1300.25')
    await userEvent.click(screen.getByRole('button', { name: 'Simpan pembacaan' }))
    await waitFor(() => expect(writes()).toHaveLength(1))
    expect(writes()[0]).toEqual({ method: 'POST', url: '/api/v1/assets/ast-1/meters/m-1/readings', body: { value: '1300.25' } })
    expect(await screen.findByText('Pembacaan dicatat.')).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    // The list is read again after a write.
    expect(calls.filter((c) => c.method === 'GET' && c.url.endsWith('/meters'))).toHaveLength(2)
  })

  it('refuses a malformed value before asking the server', async () => {
    renderMeters(true)
    await screen.findByText('Jam operasi')
    await userEvent.click(screen.getAllByRole('button', { name: /Catat/ })[0])
    for (const bad of ['-5', '1e3', '1,5', '1.234', 'abc']) {
      await userEvent.clear(screen.getByLabelText(/^Pembacaan \(jam\)/))
      await userEvent.type(screen.getByLabelText(/^Pembacaan \(jam\)/), bad)
      await userEvent.click(screen.getByRole('button', { name: 'Simpan pembacaan' }))
      expect(await screen.findByRole('alert')).toHaveTextContent(/maksimal 2 desimal/)
    }
    expect(writes()).toHaveLength(0)
  })

  it('explains a value below the last reading and points at Reset', async () => {
    writeAnswer = { status: 422, body: { error: 'validation_failed', fields: { value: 'backwards' } } }
    renderMeters(true)
    await screen.findByText('Jam operasi')
    await userEvent.click(screen.getAllByRole('button', { name: /Catat/ })[0])
    await userEvent.type(screen.getByLabelText(/^Pembacaan \(jam\)/), '10')
    await userEvent.click(screen.getByRole('button', { name: 'Simpan pembacaan' }))
    expect(await within(screen.getByRole('dialog')).findByRole('alert')).toHaveTextContent(/lebih kecil dari pembacaan terakhir.*Reset/)
    // The form stays open with what was typed.
    expect(screen.getByLabelText(/^Pembacaan \(jam\)/)).toHaveValue('10')
  })

  it('needs a reason to reset, and sends it with the new value', async () => {
    renderMeters(true)
    await screen.findByText('Jam operasi')
    await userEvent.click(screen.getByRole('button', { name: /Reset/ }))
    await userEvent.type(screen.getByLabelText(/^Nilai baru \(jam\)/), '0')
    await userEvent.click(screen.getByRole('button', { name: 'Reset meter' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Wajib diisi.')
    expect(writes()).toHaveLength(0)

    await userEvent.type(screen.getByLabelText(/^Alasan reset/), 'Hour meter diganti')
    await userEvent.click(screen.getByRole('button', { name: 'Reset meter' }))
    await waitFor(() => expect(writes()).toHaveLength(1))
    expect(writes()[0]).toEqual({
      method: 'POST',
      url: '/api/v1/assets/ast-1/meters/m-1/reset',
      body: { value: '0', reason: 'Hour meter diganti' },
    })
  })

  it('does not offer a reset to a meter that has no reading', async () => {
    renderMeters(true)
    await screen.findByText('Odometer')
    // One Reset button (Jam operasi), none for the empty Odometer.
    expect(screen.getAllByRole('button', { name: /Reset/ })).toHaveLength(1)
  })

  it('adds a meter with its unit and an optional first value', async () => {
    renderMeters(true)
    await screen.findByText('Jam operasi')
    await userEvent.click(screen.getByRole('button', { name: /Tambah meter/ }))
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Simpan meter' }))
    expect((await screen.findAllByRole('alert')).length).toBe(2)
    await userEvent.type(screen.getByLabelText(/Nama meter/), 'Siklus')
    await userEvent.type(screen.getByLabelText(/Satuan/), 'kali')
    await userEvent.type(screen.getByLabelText(/Nilai awal/), '0')
    await userEvent.click(screen.getByRole('button', { name: 'Simpan meter' }))
    await waitFor(() => expect(writes()).toHaveLength(1))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(writes()[0]).toEqual({
      method: 'POST',
      url: '/api/v1/assets/ast-1/meters',
      body: { name: 'Siklus', unit: 'kali', initial_value: '0' },
    })
  })

  it('says so when the name is taken', async () => {
    writeAnswer = { status: 409, body: { error: 'meter_name_taken' } }
    renderMeters(true)
    await screen.findByText('Jam operasi')
    await userEvent.click(screen.getByRole('button', { name: /Tambah meter/ }))
    await userEvent.type(screen.getByLabelText(/Nama meter/), 'Jam operasi')
    await userEvent.type(screen.getByLabelText(/Satuan/), 'jam')
    await userEvent.click(screen.getByRole('button', { name: 'Simpan meter' }))
    expect(await within(screen.getByRole('dialog')).findByRole('alert')).toHaveTextContent('Nama meter ini sudah dipakai')
  })

  it('focuses the first invalid field and clears errors when typing in AddMeter and RecordReading', async () => {
    renderMeters(true)
    await screen.findByText('Jam operasi')

    // AddMeter: empty submit focuses Nama meter and typing clears its error without stealing focus.
    await userEvent.click(screen.getByRole('button', { name: /Tambah meter/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Simpan meter' }))
    const nameInput = screen.getByLabelText(/Nama meter/)
    expect(nameInput).toHaveAttribute('aria-invalid', 'true')
    expect(nameInput).toHaveFocus()
    await userEvent.type(nameInput, 'Siklus')
    expect(nameInput).toHaveAttribute('aria-invalid', 'false')
    expect(nameInput).toHaveFocus()
    await userEvent.click(screen.getByRole('button', { name: 'Batal' }))

    // RecordReading: empty submit shows required alert, focuses input, and clears on input.
    await userEvent.click(screen.getAllByRole('button', { name: /Catat/ })[0])
    await userEvent.click(screen.getByRole('button', { name: 'Simpan pembacaan' }))
    const readingInput = screen.getByLabelText(/^Pembacaan \(jam\)/)
    expect(readingInput).toHaveAttribute('aria-invalid', 'true')
    expect(readingInput).toHaveFocus()
    expect(within(screen.getByRole('dialog')).getByRole('alert')).toHaveTextContent('Wajib diisi.')
    await userEvent.type(readingInput, '1300')
    expect(readingInput).toHaveAttribute('aria-invalid', 'false')
    expect(writes()).toHaveLength(0)
  })
})
