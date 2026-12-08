import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { PageHeader } from './PageHeader'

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

describe('PageHeader', () => {
  it('renders kicker, visible h1, subtitle, and actions on desktop', () => {
    setMobile(false)
    render(
      <PageHeader
        kicker="Master data"
        title="Vendor"
        subtitle="Kelola rekanan pemasok dan perawatan."
        actions={<button type="button">Tambah vendor</button>}
      />,
    )

    expect(screen.getByText('Master data')).toBeInTheDocument()
    const heading = screen.getByRole('heading', { level: 1, name: 'Vendor' })
    expect(heading).not.toHaveClass('sr-only')
    expect(screen.getByText('Kelola rekanan pemasok dan perawatan.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Tambah vendor' })).toBeInTheDocument()
  })

  it('renders sr-only h1 while keeping subtitle and actions visible on mobile', () => {
    setMobile(true)
    render(
      <PageHeader
        kicker="Master data"
        title="Vendor"
        subtitle="Kelola rekanan"
        actions={<button type="button">Tambah vendor</button>}
      />,
    )

    const heading = screen.getByRole('heading', { level: 1, name: 'Vendor' })
    expect(heading).toHaveClass('sr-only')
    expect(screen.queryByText('Master data')).not.toBeInTheDocument()
    expect(screen.getByText('Kelola rekanan')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Tambah vendor' })).toBeInTheDocument()
  })
})
