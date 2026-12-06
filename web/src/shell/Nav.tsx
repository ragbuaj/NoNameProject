import type { AppRoute, Section } from './routes'
import { isCurrent, useVisibleRoutes } from './navState'
import { Link } from './router'
import { useRouter } from './routerContext'

const sectionTitle: Record<Section, string> = { main: 'Menu', settings: 'Pengaturan' }

const baseLink =
  'flex min-h-11 items-center gap-3 rounded-lg px-3 py-2 text-sm outline-none focus-visible:ring-[3px] md:min-h-9 aria-[current=page]:font-semibold'
// On the navy sidebar the current page is the amber pill; in the phone sheet (white) it is the primary colour.
const linkClasses = {
  sidebar: `${baseLink} text-sidebar-foreground hover:bg-sidebar-accent focus-visible:ring-sidebar-ring aria-[current=page]:bg-sidebar-primary aria-[current=page]:text-sidebar-primary-foreground`,
  sheet: `${baseLink} hover:bg-muted focus-visible:ring-ring/50 aria-[current=page]:bg-primary aria-[current=page]:text-primary-foreground`,
} as const
type Tone = keyof typeof linkClasses

function Group({ section, items, tone, onNavigate }: { section: Section; items: AppRoute[]; tone: Tone; onNavigate?: () => void }) {
  const { path } = useRouter()
  if (items.length === 0) return null
  const id = `nav-${section}`
  return (
    <div role="group" aria-labelledby={id} className="space-y-1">
      <p id={id} className={`px-3 text-xs font-medium uppercase tracking-wide ${tone === 'sidebar' ? 'text-sidebar-foreground/75' : 'text-muted-foreground'}`}>
        {sectionTitle[section]}
      </p>
      <ul className="space-y-0.5">
        {items.map((r) => (
          <li key={r.id}>
            <Link to={r.path} current={isCurrent(r, path)} className={linkClasses[tone]} onNavigate={onNavigate}>
              {r.icon && <r.icon className="size-4 shrink-0" aria-hidden="true" />}
              {r.label}
            </Link>
          </li>
        ))}
      </ul>
    </div>
  )
}

/** The sidebar entries: main modules first, then settings. */
export function SidebarNav() {
  const visible = useVisibleRoutes((r) => Boolean(r.section))
  return (
    <nav aria-label="Menu utama" className="space-y-4">
      <Group section="main" tone="sidebar" items={visible.filter((r) => r.section === 'main')} />
      <Group section="settings" tone="sidebar" items={visible.filter((r) => r.section === 'settings')} />
    </nav>
  )
}

/** Every menu entry as one list: the "Menu" sheet and the account screen on phones. */
export function MenuList({ heading, onNavigate }: { heading?: string; onNavigate?: () => void }) {
  const visible = useVisibleRoutes((r) => Boolean(r.section))
  return (
    <nav aria-label={heading ?? 'Menu'} className="space-y-4">
      {heading && <h2 className="px-3 text-sm font-medium text-muted-foreground">{heading}</h2>}
      <Group section="main" tone="sheet" items={visible.filter((r) => r.section === 'main')} onNavigate={onNavigate} />
      <Group section="settings" tone="sheet" items={visible.filter((r) => r.section === 'settings')} onNavigate={onNavigate} />
    </nav>
  )
}
