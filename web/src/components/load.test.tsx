import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { assetFieldMessage } from '@/assets/api'
import { LocaleProvider } from '@/components/ui/language-toggle'
import { ApiError } from '@/org/api'

import { LoadStatus } from './load'
import type { TreeItem, TreeNode } from './tree/tree'
import { TreeView } from './tree/TreeView'

afterEach(() => {
  window.localStorage.removeItem('nonameproject.locale')
})

describe('H14 shared component localization', () => {
  it('localizes LoadStatus loading, error, and retry button in English', () => {
    window.localStorage.setItem('nonameproject.locale', 'en')
    const onRetry = vi.fn()

    const { rerender } = render(
      <LocaleProvider>
        <LoadStatus state={{ kind: 'loading' }} onRetry={onRetry} />
      </LocaleProvider>,
    )
    expect(screen.getByRole('status')).toHaveTextContent('Loading…')

    rerender(
      <LocaleProvider>
        <LoadStatus
          state={{ kind: 'error', error: new ApiError(403, 'forbidden'), message: 'Anda tidak punya izin' }}
          onRetry={onRetry}
        />
      </LocaleProvider>,
    )
    expect(screen.getByRole('alert')).toHaveTextContent('You do not have permission for this data or action.')
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
  })

  it('localizes TreeView toggle aria-label, inactive badge, and hides chevron icons from screen readers', () => {
    window.localStorage.setItem('nonameproject.locale', 'en')
    const roots: TreeNode<TreeItem>[] = [
      {
        depth: 0,
        item: { id: '1', code: 'HQ', name: 'Headquarters', is_active: false },
        children: [
          {
            depth: 1,
            item: { id: '2', code: 'F1', name: 'Floor 1', is_active: true },
            children: [],
          },
        ],
      },
    ]

    render(
      <LocaleProvider>
        <TreeView roots={roots} selectedId={null} onSelect={vi.fn()} label="Locations" />
      </LocaleProvider>,
    )

    const toggleBtn = screen.getByRole('button', { name: 'Collapse Headquarters' })
    expect(toggleBtn).toBeInTheDocument()
    expect(toggleBtn.querySelector('svg')).toHaveAttribute('aria-hidden', 'true')
    expect(screen.getByText('Inactive')).toBeInTheDocument()
  })

  it('passes en locale to fieldMessage fallback in assetFieldMessage', () => {
    expect(assetFieldMessage('unknown_field', 'taken', 'en')).toBe('This code is already in use.')
    expect(assetFieldMessage('unknown_field', 'taken', 'id')).toBe('Kode ini sudah dipakai.')
  })
})
