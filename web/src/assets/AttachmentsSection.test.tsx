import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AttachmentsSection } from './AttachmentsSection'

const doc = {
  id: 'att-1',
  kind: 'DOCUMENT',
  file_name: 'manual.pdf',
  content_type: 'application/pdf',
  size: 2048,
  status: 'READY',
  created_at: '2026-03-15T01:00:00Z',
}

let calls: string[]

beforeEach(() => {
  calls = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
      calls.push(`${init.method ?? 'GET'} ${input.toString()}`)
      return new Response(JSON.stringify({ items: [doc], url: 'https://files.test/x' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    }),
  )
})

afterEach(() => vi.unstubAllGlobals())

describe('AttachmentsSection', () => {
  it('lists files and lets a manager upload and delete', async () => {
    render(<AttachmentsSection token="t" assetId="ast-1" canManage />)
    expect(await screen.findByText('manual.pdf')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Unggah/ })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Hapus manual.pdf' })).toBeInTheDocument()
    expect(calls).toContain('GET /api/v1/assets/ast-1/attachments')
  })

  it('hides upload and delete for a reader but keeps download and the label', async () => {
    render(<AttachmentsSection token="t" assetId="ast-1" canManage={false} />)
    expect(await screen.findByText('manual.pdf')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Unggah/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Hapus manual.pdf' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Unduh manual.pdf' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Cetak label QR/ })).toBeInTheDocument()
  })

  it('asks the server for a short-lived URL on download', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    render(<AttachmentsSection token="t" assetId="ast-1" canManage={false} />)
    await userEvent.click(await screen.findByRole('button', { name: 'Unduh manual.pdf' }))
    await waitFor(() => expect(open).toHaveBeenCalledWith('https://files.test/x', '_blank', 'noopener'))
    expect(calls).toContain('GET /api/v1/assets/ast-1/attachments/att-1/download')
    open.mockRestore()
  })
})
