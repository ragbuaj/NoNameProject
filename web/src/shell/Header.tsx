import { useEffect, useId, useRef, useState, type FormEvent, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from 'react'
import { ArrowRight, Bell, Inbox, LayoutDashboard, Search } from 'lucide-react'

import { Modal } from '@/components/Modal'
import { cn } from '@/lib/utils'

import { useVisibleRoutes } from './navState'
import { allows, usePermissions } from './permState'
import { useRouter } from './routerContext'

type NotifTab = 'all' | 'approval' | 'wo'

const NOTIF_TABS: readonly { id: NotifTab; label: string; emptyTitle: string; emptyHint: string }[] = [
  {
    id: 'all',
    label: 'Semua',
    emptyTitle: 'Belum ada notifikasi',
    emptyHint: 'Notifikasi untuk Approval, Work Order, dan perawatan akan muncul di sini setelah modul aktif.',
  },
  {
    id: 'approval',
    label: 'Approval',
    emptyTitle: 'Belum ada notifikasi Approval',
    emptyHint: 'Modul Approval belum aktif.',
  },
  {
    id: 'wo',
    label: 'Work Order',
    emptyTitle: 'Belum ada notifikasi Work Order',
    emptyHint: 'Modul Work Order belum aktif.',
  },
]

export interface HeaderProps {
  /** Optional secondary action slot (e.g. Import / Export). */
  secondaryAction?: ReactNode
  /** Optional primary CTA slot per page. */
  primaryAction?: ReactNode
}

/**
 * Global desktop header: pill quick-search trigger (Ctrl+K) + notification
 * bell with honest empty-state popover + optional page action slots.
 */
export function Header({ secondaryAction, primaryAction }: HeaderProps) {
  const { go } = useRouter()
  const perms = usePermissions()
  const visibleRoutes = useVisibleRoutes()
  const canReadAssets = allows(perms, ['asset.read']) === true

  const [searchOpen, setSearchOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [notifOpen, setNotifOpen] = useState(false)
  const [notifTab, setNotifTab] = useState<NotifTab>('all')

  const searchInputRef = useRef<HTMLInputElement>(null)
  const bellRef = useRef<HTMLButtonElement>(null)
  const notifContainerRef = useRef<HTMLDivElement>(null)
  const tabRefs = useRef<Record<NotifTab, HTMLButtonElement | null>>({ all: null, approval: null, wo: null })
  const notifPanelId = useId()
  const tabIdPrefix = useId()

  // Ctrl+K / Cmd+K opens or closes the quick-search modal.
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setNotifOpen(false)
        setSearchOpen((prev) => {
          if (prev) setQuery('')
          return !prev
        })
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])

  // Focus the search input when the modal opens.
  useEffect(() => {
    if (!searchOpen) return
    const frame = window.requestAnimationFrame(() => searchInputRef.current?.focus())
    return () => window.cancelAnimationFrame(frame)
  }, [searchOpen])

  // Close notification popover on outside click or Escape (restoring focus to the bell).
  useEffect(() => {
    if (!notifOpen) return
    const onPointerDown = (e: MouseEvent) => {
      if (notifContainerRef.current && !notifContainerRef.current.contains(e.target as Node)) {
        setNotifOpen(false)
      }
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setNotifOpen(false)
        bellRef.current?.focus()
      }
    }
    document.addEventListener('mousedown', onPointerDown)
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('mousedown', onPointerDown)
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [notifOpen])

  const trimmed = query.trim()
  const lower = trimmed.toLowerCase()
  const filteredRoutes = lower
    ? visibleRoutes.filter(
        (r) => r.label.toLowerCase().includes(lower) || r.title.toLowerCase().includes(lower) || r.path.toLowerCase().includes(lower),
      )
    : visibleRoutes

  const closeSearch = () => {
    setSearchOpen(false)
    setQuery('')
  }

  const navigateTo = (to: string) => {
    closeSearch()
    go(to)
  }

  const onSearchSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (filteredRoutes.length > 0) {
      navigateTo(filteredRoutes[0].path)
    } else if (trimmed && canReadAssets) {
      navigateTo(`/aset?q=${encodeURIComponent(trimmed)}`)
    }
  }

  const onTabKeyDown = (e: ReactKeyboardEvent<HTMLButtonElement>, index: number) => {
    if (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft') return
    e.preventDefault()
    const nextIndex = (index + (e.key === 'ArrowRight' ? 1 : -1) + NOTIF_TABS.length) % NOTIF_TABS.length
    const nextTab = NOTIF_TABS[nextIndex].id
    setNotifTab(nextTab)
    tabRefs.current[nextTab]?.focus()
  }

  const activeNotifTab = NOTIF_TABS.find((t) => t.id === notifTab) ?? NOTIF_TABS[0]
  const activeTabId = `${tabIdPrefix}-tab-${activeNotifTab.id}`
  const activeTabPanelId = `${tabIdPrefix}-tabpanel-${activeNotifTab.id}`

  return (
    <header className="relative z-20 flex h-11 items-center gap-3">
      <button
        type="button"
        onClick={() => {
          setNotifOpen(false)
          setSearchOpen(true)
        }}
        aria-label="Cari cepat (Ctrl+K)"
        aria-haspopup="dialog"
        className="flex h-[42px] w-full max-w-[400px] items-center gap-2.5 rounded-full border border-border bg-surface pl-4 pr-2 text-left text-ink-muted outline-none transition-colors hover:border-ink-muted focus-visible:ring-[3px] focus-visible:ring-ring/50"
      >
        <Search className="size-[18px] shrink-0" aria-hidden="true" />
        <span className="min-w-0 flex-1 truncate text-[13px] font-medium">Cari menu atau aset…</span>
        <kbd className="inline-flex h-[26px] shrink-0 items-center rounded-[8px] border border-border bg-canvas px-2 font-mono text-[11px] font-semibold text-ink-secondary">
          Ctrl K
        </kbd>
      </button>

      <div className="flex-1" />

      {secondaryAction}

      <div ref={notifContainerRef} className="relative">
        <button
          ref={bellRef}
          type="button"
          onClick={() => setNotifOpen((prev) => !prev)}
          aria-label="Notifikasi"
          aria-expanded={notifOpen}
          aria-controls={notifPanelId}
          className={cn(
            'flex size-11 items-center justify-center rounded-[14px] border text-ink outline-none transition-colors focus-visible:ring-[3px] focus-visible:ring-ring/50',
            notifOpen ? 'border-primary bg-cobalt-tint text-primary' : 'border-border bg-surface hover:border-ink-muted',
          )}
        >
          <Bell className="size-[19px]" aria-hidden="true" />
        </button>

        {notifOpen && (
          <div
            id={notifPanelId}
            role="region"
            aria-label="Daftar notifikasi"
            className="absolute right-0 top-[54px] z-30 w-[360px] max-w-[calc(100vw-2rem)] overflow-hidden rounded-[16px] border border-border bg-surface shadow-sm"
          >
            <div className="flex items-center justify-between px-[18px] pb-3 pt-4">
              <span className="text-[15px] font-bold text-ink">Notifikasi</span>
              <span className="rounded-full bg-soft-surface px-2 py-0.5 font-mono text-[11px] font-semibold text-ink-secondary">
                0 baru
              </span>
            </div>

            <div role="tablist" aria-label="Filter notifikasi" className="flex gap-1.5 border-b border-border px-[18px] pb-3">
              {NOTIF_TABS.map((tab, index) => {
                const selected = tab.id === notifTab
                const tabId = `${tabIdPrefix}-tab-${tab.id}`
                const panelId = `${tabIdPrefix}-tabpanel-${tab.id}`
                return (
                  <button
                    key={tab.id}
                    ref={(el) => {
                      tabRefs.current[tab.id] = el
                    }}
                    id={tabId}
                    type="button"
                    role="tab"
                    aria-selected={selected}
                    aria-controls={panelId}
                    tabIndex={selected ? 0 : -1}
                    onClick={() => setNotifTab(tab.id)}
                    onKeyDown={(e) => onTabKeyDown(e, index)}
                    className={cn(
                      'inline-flex h-7 items-center rounded-full px-3 text-xs font-semibold outline-none transition-colors focus-visible:ring-[3px] focus-visible:ring-ring/50',
                      selected ? 'bg-ink text-white' : 'bg-soft-surface text-ink-secondary hover:text-ink',
                    )}
                  >
                    {tab.label}
                  </button>
                )
              })}
            </div>

            <div
              id={activeTabPanelId}
              role="tabpanel"
              aria-labelledby={activeTabId}
              className="flex flex-col items-center justify-center gap-2 px-6 py-9 text-center"
            >
              <div className="flex size-11 items-center justify-center rounded-[12px] bg-canvas text-ink-muted" aria-hidden="true">
                <Inbox className="size-5" />
              </div>
              <p className="text-sm font-semibold text-ink">{activeNotifTab.emptyTitle}</p>
              <p className="max-w-[260px] text-xs font-medium leading-relaxed text-ink-secondary">{activeNotifTab.emptyHint}</p>
            </div>
          </div>
        )}
      </div>

      {primaryAction}

      <Modal open={searchOpen} title="Pencarian cepat" description="Buka halaman yang diizinkan atau cari aset langsung." onClose={closeSearch} size="md">
        <form onSubmit={onSearchSubmit} className="space-y-4">
          <div className="relative">
            <Search className="pointer-events-none absolute left-3.5 top-1/2 size-4 -translate-y-1/2 text-ink-muted" aria-hidden="true" />
            <input
              ref={searchInputRef}
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Ketik nama menu atau kode/nama aset…"
              aria-label="Cari menu atau aset"
              className="h-11 w-full rounded-[11px] border border-border bg-canvas pl-10 pr-3 text-sm font-medium text-ink placeholder:text-ink-muted outline-none transition-colors focus:border-primary focus:bg-surface"
            />
          </div>

          {trimmed && canReadAssets && (
            <button
              type="button"
              onClick={() => navigateTo(`/aset?q=${encodeURIComponent(trimmed)}`)}
              className="flex w-full items-center justify-between gap-3 rounded-[12px] border border-primary/30 bg-cobalt-tint px-3.5 py-2.5 text-left text-sm font-semibold text-primary outline-none transition-colors hover:bg-cobalt-tint/80 focus-visible:ring-[3px] focus-visible:ring-ring/50"
            >
              <span className="truncate">Cari aset &ldquo;{trimmed}&rdquo; di Daftar Aset</span>
              <ArrowRight className="size-4 shrink-0" aria-hidden="true" />
            </button>
          )}

          <div className="space-y-1.5">
            <p className="text-[11px] font-semibold uppercase tracking-[0.06em] text-ink-muted">Menu yang tersedia</p>
            {filteredRoutes.length === 0 ? (
              <p className="rounded-[12px] border border-border bg-canvas px-3.5 py-4 text-center text-sm text-ink-secondary">
                Tidak ada menu yang cocok dengan &ldquo;{trimmed}&rdquo;.
              </p>
            ) : (
              <ul className="max-h-64 space-y-1 overflow-y-auto">
                {filteredRoutes.map((r) => {
                  const Icon = r.icon ?? LayoutDashboard
                  return (
                    <li key={r.id}>
                      <button
                        type="button"
                        onClick={() => navigateTo(r.path)}
                        className="flex min-h-10 w-full items-center gap-3 rounded-[10px] px-3 py-2 text-left text-sm font-medium text-ink outline-none transition-colors hover:bg-canvas focus-visible:ring-[3px] focus-visible:ring-ring/50"
                      >
                        <Icon className="size-4 shrink-0 text-ink-secondary" aria-hidden="true" />
                        <span className="min-w-0 flex-1 truncate">{r.label}</span>
                        <span className="font-mono text-[11px] text-ink-muted">{r.path}</span>
                      </button>
                    </li>
                  )
                })}
              </ul>
            )}
          </div>
        </form>
      </Modal>
    </header>
  )
}
