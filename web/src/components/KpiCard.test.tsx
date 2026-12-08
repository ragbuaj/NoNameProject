import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import { KpiCard } from './KpiCard'

describe('KpiCard', () => {
  it('renders label, value, icon, and trend subtext', () => {
    render(
      <KpiCard
        label="Aset Aktif"
        value="1.284"
        trend="+18 aset bulan ini"
        trendTone="success"
        icon={<svg data-testid="kpi-icon" />}
        iconTone="info"
      />,
    )
    expect(screen.getByText('Aset Aktif')).toBeInTheDocument()
    expect(screen.getByText('1.284')).toBeInTheDocument()
    expect(screen.getByText('+18 aset bulan ini')).toBeInTheDocument()
    expect(screen.getByTestId('kpi-icon')).toBeInTheDocument()
  })

  it('omits optional icon and trend when not provided', () => {
    const { container } = render(<KpiCard label="Menunggu Approval" value={0} />)
    expect(screen.getByText('Menunggu Approval')).toBeInTheDocument()
    expect(screen.getByText('0')).toBeInTheDocument()
    expect(container.querySelector('[aria-hidden="true"]')).not.toBeInTheDocument()
  })
})
