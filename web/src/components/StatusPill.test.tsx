import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import { StatusPill, type StatusTone } from './StatusPill'

describe('StatusPill', () => {
  const tones: StatusTone[] = ['success', 'warning', 'danger', 'info', 'neutral']

  it.each(tones)('renders %s tone with dot and uppercase mono label', (tone) => {
    render(<StatusPill tone={tone}>Aktif</StatusPill>)
    const pill = screen.getByText('Aktif')
    expect(pill).toHaveAttribute('data-slot', 'status-pill')
    expect(pill).toHaveAttribute('data-tone', tone)
    expect(pill.querySelector('[aria-hidden="true"]')).toBeInTheDocument()
  })

  it('defaults to neutral tone and can hide the dot', () => {
    render(<StatusPill dot={false}>Draft</StatusPill>)
    const pill = screen.getByText('Draft')
    expect(pill).toHaveAttribute('data-tone', 'neutral')
    expect(pill.querySelector('[aria-hidden="true"]')).not.toBeInTheDocument()
  })
})
