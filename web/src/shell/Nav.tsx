import { LayoutDashboard } from 'lucide-react'

import type { AppRoute, Section } from './routes'
import { isCurrent, useVisibleRoutes } from './navState'
import { Link } from './router'
import { useRouter } from './routerContext'

const sectionTitle: Record<Section, string> = {
  main: 'Operasional',
  settings: 'Master & Akses',
}

const expandedLinkClass =
  'flex min-h-11 items-center gap-2.5 rounded-[10px] px-2.5 py-1.5 text-[13px] font-medium text-ink-secondary outline-none transition-colors hover:bg-canvas hover:text-ink focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-[current=page]:bg-cobalt-tint aria-[current=page]:font-semibold aria-[current=page]:text-primary md:min-h-[34px]'

const collapsedLinkClass =
  'group relative flex size-11 items-center justify-center rounded-[12px] text-ink-secondary outline-none transition-colors hover:bg-canvas hover:text-ink focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-[current=page]:bg-cobalt-tint aria-[current=page]:text-primary'

function Group({ section, items, onNavigate }: { section: Section; items: AppRoute[]; onNavigate?: () => void }) {
  const { path } = useRouter()
  if (items.length === 0) return null
  const id = `nav-${section}`
  return (
    <div role="group" aria-labelledby={id} className="space-y-1">
      <p id={id} className="px-2.5 pb-0.5 pt-1 text-[11px] font-semibold uppercase tracking-[0.06em] text-ink-muted">
        {sectionTitle[section]}
      </p>
      <ul className="space-y-0.5">
        {items.map((r) => {
          const Icon = r.icon ?? LayoutDashboard
          return (
            <li key={r.id}>
              <Link to={r.path} current={isCurrent(r, path)} className={expandedLinkClass} onNavigate={onNavigate}>
                <Icon className="size-[18px] shrink-0" aria-hidden="true" />
                <span className="truncate">{r.label}</span>
              </Link>
            </li>
          )
        })}
      </ul>
    </div>
  )
}

/**
 * The desktop sidebar entries: Operasional first, then Master & Akses.
 * Supports expanded (224px) and collapsed (72px icon rail + dark tooltip).
 */
export function SidebarNav({ collapsed = false }: { collapsed?: boolean }) {
  const { path } = useRouter()
  const visible = useVisibleRoutes((r) => Boolean(r.section))

  if (collapsed) {
    return (
      <nav aria-label="Menu utama" className="flex flex-1 flex-col items-center gap-1">
        <ul className="flex flex-col items-center gap-1">
          {visible.map((r) => {
            const Icon = r.icon ?? LayoutDashboard
            return (
              <li key={r.id}>
                <Link to={r.path} current={isCurrent(r, path)} aria-label={r.label} className={collapsedLinkClass}>
                  <Icon className="size-5 shrink-0" aria-hidden="true" />
                  <span
                    aria-hidden="true"
                    className="pointer-events-none invisible absolute left-[56px] top-1/2 z-50 flex h-8 -translate-y-1/2 items-center whitespace-nowrap rounded-[10px] bg-ink px-3 text-xs font-semibold text-white opacity-0 shadow-sm transition-opacity group-hover:visible group-hover:opacity-100 group-focus-visible:visible group-focus-visible:opacity-100"
                  >
                    <span className="absolute -left-1 top-1/2 size-2 -translate-y-1/2 rotate-45 bg-ink" />
                    {r.label}
                  </span>
                </Link>
              </li>
            )
          })}
        </ul>
      </nav>
    )
  }

  return (
    <nav aria-label="Menu utama" className="flex-1 space-y-3 overflow-y-auto pr-0.5">
      <Group section="main" items={visible.filter((r) => r.section === 'main')} />
      <Group section="settings" items={visible.filter((r) => r.section === 'settings')} />
    </nav>
  )
}

/** 3-column grid tile layout for the mobile "Menu" bottom sheet, filtered by permissions. */
export function MobileMenuGrid({ onNavigate }: { onNavigate?: () => void }) {
  const { path } = useRouter()
  const visible = useVisibleRoutes((r) => Boolean(r.section))
  const mainItems = visible.filter((r) => r.section === 'main')
  const settingsItems = visible.filter((r) => r.section === 'settings')

  const renderGrid = (section: Section, items: AppRoute[]) => {
    if (items.length === 0) return null
    const id = `mobile-menu-${section}`
    return (
      <div role="group" aria-labelledby={id} className="space-y-2">
        <p id={id} className="text-[11px] font-semibold uppercase tracking-[0.06em] text-ink-muted">
          {sectionTitle[section]}
        </p>
        <ul className="grid grid-cols-3 gap-2.5">
          {items.map((r) => {
            const Icon = r.icon ?? LayoutDashboard
            const active = isCurrent(r, path)
            return (
              <li key={r.id}>
                <Link
                  to={r.path}
                  current={active}
                  replace
                  onNavigate={onNavigate}
                  className="flex min-h-[88px] flex-col items-center justify-center gap-2 rounded-[14px] border border-border bg-canvas px-1.5 py-2.5 text-center text-xs font-semibold leading-tight text-ink outline-none transition-colors hover:bg-soft-surface focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-[current=page]:border-primary aria-[current=page]:bg-cobalt-tint aria-[current=page]:text-primary"
                >
                  <span
                    aria-hidden="true"
                    className="flex size-[38px] items-center justify-center rounded-[12px] border border-border bg-surface text-primary"
                  >
                    <Icon className="size-[19px]" />
                  </span>
                  <span className="line-clamp-2">{r.label}</span>
                </Link>
              </li>
            )
          })}
        </ul>
      </div>
    )
  }

  return (
    <nav aria-label="Menu" className="space-y-4">
      {renderGrid('main', mainItems)}
      {renderGrid('settings', settingsItems)}
    </nav>
  )
}

/** Every menu entry as a grouped list: used on the mobile Account screen. */
export function MenuList({ heading, onNavigate }: { heading?: string; onNavigate?: () => void }) {
  const visible = useVisibleRoutes((r) => Boolean(r.section))
  return (
    <nav aria-label={heading ?? 'Menu'} className="space-y-4">
      {heading && <h2 className="px-2.5 text-xs font-semibold uppercase tracking-[0.06em] text-ink-muted">{heading}</h2>}
      <Group section="main" items={visible.filter((r) => r.section === 'main')} onNavigate={onNavigate} />
      <Group section="settings" items={visible.filter((r) => r.section === 'settings')} onNavigate={onNavigate} />
    </nav>
  )
}
