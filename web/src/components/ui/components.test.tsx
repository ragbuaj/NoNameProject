import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { Combobox } from './combobox'
import { DatePicker } from './date-picker'
import { RowActionsMenu } from './dropdown-menu'
import { LocaleProvider } from './language-toggle'
import { NotificationBell } from './notifications'
import { Stepper } from './stepper'
import { TabButton, TabList, TabPanel, Tabs } from './tabs'
import { ToastProvider, useToast } from './toast'

afterEach(() => {
  window.localStorage.clear()
})

describe('DatePicker', () => {
  it('opens calendar popover, selects a date, and closes on Escape', async () => {
    const onChange = vi.fn()
    render(<DatePicker value="2026-05-15" onChange={onChange} ariaLabel="Tanggal beli" />)

    const trigger = screen.getByRole('button', { name: 'Tanggal beli' })
    expect(trigger).toHaveTextContent('15 Mei 2026')

    await userEvent.click(trigger)
    expect(screen.getByRole('dialog', { name: 'Pilih tanggal' })).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: '20 Mei 2026' }))
    expect(onChange).toHaveBeenCalledWith('2026-05-20')
    expect(screen.queryByRole('dialog', { name: 'Pilih tanggal' })).not.toBeInTheDocument()

    await userEvent.click(trigger)
    expect(screen.getByRole('dialog', { name: 'Pilih tanggal' })).toBeInTheDocument()
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByRole('dialog', { name: 'Pilih tanggal' })).not.toBeInTheDocument()
  })

  it('switches month, weekday, and action labels when locale is en', async () => {
    window.localStorage.setItem('nonameproject.locale', 'en')
    const onChange = vi.fn()
    render(
      <LocaleProvider>
        <DatePicker value="2026-05-15" onChange={onChange} ariaLabel="Purchase date" clearable />
      </LocaleProvider>
    )

    const trigger = screen.getByRole('button', { name: 'Purchase date' })
    expect(trigger).toHaveTextContent('15 May 2026')

    await userEvent.click(trigger)
    expect(screen.getByRole('dialog', { name: 'Select date' })).toBeInTheDocument()
    expect(screen.getByText('May 2026')).toBeInTheDocument()
    expect(screen.getByText('Mon')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Today' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Clear' })).toBeInTheDocument()
  })

  it('renders clear button as a sibling outside the trigger button and clears without opening popover', async () => {
    const onChange = vi.fn()
    render(<DatePicker value="2026-05-15" onChange={onChange} ariaLabel="Tanggal beli" clearable />)

    const trigger = screen.getByRole('button', { name: 'Tanggal beli' })
    const clearBtn = screen.getByRole('button', { name: 'Hapus tanggal' })
    expect(trigger.contains(clearBtn)).toBe(false)

    await userEvent.click(clearBtn)
    expect(onChange).toHaveBeenCalledWith('')
    expect(screen.queryByRole('dialog', { name: 'Pilih tanggal' })).not.toBeInTheDocument()
  })
})

describe('Combobox', () => {
  it('filters options, supports keyboard navigation, and selects on Enter', async () => {
    const onChange = vi.fn()
    render(
      <Combobox
        ariaLabel="Lokasi"
        value="gudang-a"
        onChange={onChange}
        options={[
          { value: 'gudang-a', label: 'Gudang Utama' },
          { value: 'kantor-b', label: 'Kantor Cabang' },
          { value: 'bengkel-c', label: 'Bengkel Selatan' },
        ]}
      />
    )

    const trigger = screen.getByRole('combobox', { name: 'Lokasi' })
    expect(trigger).toHaveTextContent('Gudang Utama')

    await userEvent.click(trigger)
    const search = screen.getByPlaceholderText('Cari...')
    const listbox = screen.getByRole('listbox')
    expect(search).toHaveAttribute('aria-controls', listbox.id)
    expect(search).toHaveAttribute('aria-activedescendant', `${listbox.id}-opt-0`)

    await userEvent.keyboard('{ArrowDown}')
    expect(search).toHaveAttribute('aria-activedescendant', `${listbox.id}-opt-1`)

    await userEvent.type(search, 'Bengkel')
    expect(search).toHaveAttribute('aria-activedescendant', `${listbox.id}-opt-0`)
    expect(screen.getByRole('option', { name: 'Bengkel Selatan' })).toHaveAttribute('id', `${listbox.id}-opt-0`)
    await userEvent.keyboard('{Enter}')

    expect(onChange).toHaveBeenCalledWith('bengkel-c')
  })
})

describe('Stepper', () => {
  it('marks active step and invokes onStepChange when clicked', async () => {
    const onStepChange = vi.fn()
    render(
      <Stepper
        currentStep={1}
        onStepChange={onStepChange}
        steps={[
          { id: 'info', label: 'Informasi Dasar' },
          { id: 'lokasi', label: 'Lokasi & Pemilik' },
          { id: 'review', label: 'Konfirmasi' },
        ]}
      />
    )

    expect(screen.getByRole('button', { name: /Lokasi & Pemilik/i })).toHaveAttribute(
      'aria-current',
      'step'
    )
    await userEvent.click(screen.getByRole('button', { name: /Informasi Dasar/i }))
    expect(onStepChange).toHaveBeenCalledWith(0)
  })

  it('translates nav aria-label when locale is en', () => {
    window.localStorage.setItem('nonameproject.locale', 'en')
    render(
      <LocaleProvider>
        <Stepper currentStep={0} steps={[{ id: 'a', label: 'Step A' }]} />
      </LocaleProvider>
    )
    expect(screen.getByRole('navigation', { name: 'Form steps' })).toBeInTheDocument()
  })
})

describe('Tabs', () => {
  it('switches tab panels and keeps horizontal-only overflow classes', async () => {
    const onValueChange = vi.fn()
    render(
      <Tabs value="detail" onValueChange={onValueChange}>
        <TabList aria-label="Bagian aset">
          <TabButton value="detail">Detail</TabButton>
          <TabButton value="riwayat" badge={3}>
            Riwayat
          </TabButton>
        </TabList>
        <TabPanel value="detail">Konten detail</TabPanel>
        <TabPanel value="riwayat">Konten riwayat</TabPanel>
      </Tabs>
    )

    const tablist = screen.getByRole('tablist', { name: 'Bagian aset' })
    expect(tablist.className).toContain('overflow-x-auto')
    expect(tablist.className).toContain('overflow-y-hidden')
    expect(screen.getByText('Konten detail')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('tab', { name: /Riwayat/i }))
    expect(onValueChange).toHaveBeenCalledWith('riwayat')
  })
})

describe('RowActionsMenu', () => {
  it('opens menu in portal, executes item action, and closes', async () => {
    const onEdit = vi.fn()
    render(
      <RowActionsMenu
        ariaLabel="Aksi aset"
        items={[
          { id: 'edit', label: 'Ubah Aset', onSelect: onEdit },
          { id: 'delete', label: 'Hapus', variant: 'danger', onSelect: vi.fn(), separatorBefore: true },
        ]}
      />
    )

    await userEvent.click(screen.getByRole('button', { name: 'Aksi aset' }))
    expect(screen.getByRole('menu')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('menuitem', { name: 'Ubah Aset' }))
    expect(onEdit).toHaveBeenCalledOnce()
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
  })
})

describe('ToastProvider', () => {
  function Demo() {
    const { toast } = useToast()
    return (
      <button
        type="button"
        onClick={() => toast({ title: 'Aset tersimpan', description: 'Kode AST-001', variant: 'success', durationMs: 0 })}
      >
        Kirim
      </button>
    )
  }

  it('shows and dismisses toasts', async () => {
    render(
      <ToastProvider>
        <Demo />
      </ToastProvider>
    )

    await userEvent.click(screen.getByRole('button', { name: 'Kirim' }))
    expect(screen.getByText('Aset tersimpan')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Tutup notifikasi' }))
    expect(screen.queryByText('Aset tersimpan')).not.toBeInTheDocument()
  })
})

describe('NotificationBell', () => {
  it('displays unread count, filters tabs, and calls onMarkAllRead', async () => {
    const onMarkAllRead = vi.fn()
    render(
      <NotificationBell
        onMarkAllRead={onMarkAllRead}
        items={[
          { id: '1', title: 'Pengajuan baru', timestamp: '2m lalu', read: false },
          { id: '2', title: 'Perbaikan selesai', timestamp: '1j lalu', read: true },
        ]}
      />
    )

    const btn = screen.getByRole('button', { name: /Notifikasi \(1 belum dibaca\)/i })
    await userEvent.click(btn)
    const allTab = screen.getByRole('tab', { name: /Semua/i })
    const allPanelId = allTab.getAttribute('aria-controls')
    expect(allPanelId).toBeTruthy()
    expect(document.getElementById(allPanelId!)).toHaveAttribute('role', 'tabpanel')
    expect(screen.getByText('Pengajuan baru')).toBeInTheDocument()
    expect(screen.getByText('Perbaikan selesai')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('tab', { name: /Belum dibaca/i }))
    expect(screen.getByText('Pengajuan baru')).toBeInTheDocument()
    expect(screen.queryByText('Perbaikan selesai')).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: /Tandai semua dibaca/i }))
    expect(onMarkAllRead).toHaveBeenCalledOnce()
  })

  it('renders English notification labels when locale is en', async () => {
    window.localStorage.setItem('nonameproject.locale', 'en')
    const onMarkAllRead = vi.fn()
    render(
      <LocaleProvider>
        <NotificationBell
          onMarkAllRead={onMarkAllRead}
          items={[
            { id: '1', title: 'New request', timestamp: '2m ago', read: false },
          ]}
        />
      </LocaleProvider>
    )

    await userEvent.click(screen.getByRole('button', { name: /Notifications \(1 unread\)/i }))
    expect(screen.getByRole('tab', { name: /All \(1\)/i })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: /Unread \(1\)/i })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: /Mark all as read/i }))
    expect(onMarkAllRead).toHaveBeenCalledOnce()
  })
})
