import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useT } from '@/i18n'
import { cn } from '@/lib/utils'

import type { AppRoute, Section } from './routes'
import { isCurrent, useVisibleRoutes } from './navState'
import { Link } from './router'
import { useRouter } from './routerContext'

const sectionTitleKey: Record<Section, string> = {
  main: 'nav.section.main',
  settings: 'nav.section.settings',
}

const linkClass =
  'flex min-h-11 items-center gap-2.5 rounded-md px-2.5 py-1.5 text-[13px] font-medium text-muted-foreground whitespace-nowrap transition-colors outline-none hover:bg-secondary hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/40 aria-[current=page]:bg-accent aria-[current=page]:font-semibold aria-[current=page]:text-primary md:min-h-9'

function Group({
  section,
  items,
  collapsed,
  onNavigate,
}: {
  section: Section
  items: AppRoute[]
  collapsed?: boolean
  onNavigate?: (to: string) => void
}) {
  const { path } = useRouter()
  const { t } = useT()
  if (items.length === 0) return null
  const id = `nav-${section}`
  return (
    <div
      role="group"
      aria-labelledby={id}
      className={cn('space-y-0.5', collapsed && section === 'settings' && 'border-t border-border pt-2')}
    >
      <p
        id={id}
        className={
          collapsed ? 'sr-only' : 'px-2.5 pt-2 pb-1 text-[11px] font-semibold tracking-[0.02em] text-muted-foreground'
        }
      >
        {t(sectionTitleKey[section])}
      </p>
      <ul className="space-y-0.5">
        {items.map((r) => {
          const label = t(r.labelKey)
          const link = (
            <Link
              to={r.path}
              current={isCurrent(r, path)}
              aria-label={collapsed ? label : undefined}
              className={cn(linkClass, collapsed && 'justify-center px-0')}
              onClick={
                onNavigate
                  ? (e) => {
                      if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return
                      e.preventDefault()
                      onNavigate(r.path)
                    }
                  : undefined
              }
            >
              {r.icon && <r.icon className="size-[17px] shrink-0" aria-hidden="true" />}
              <span className={collapsed ? 'sr-only' : 'truncate'}>{label}</span>
            </Link>
          )
          return (
            <li key={r.id}>
              {collapsed ? (
                <Tooltip>
                  <TooltipTrigger asChild>{link}</TooltipTrigger>
                  <TooltipContent side="right">{label}</TooltipContent>
                </Tooltip>
              ) : (
                link
              )}
            </li>
          )
        })}
      </ul>
    </div>
  )
}

/** The sidebar entries: operational modules first, then master data and settings. */
export function SidebarNav({ collapsed = false }: { collapsed?: boolean }) {
  const { t } = useT()
  const visible = useVisibleRoutes((r) => Boolean(r.section))
  return (
    <nav aria-label={t('nav.mainAria')} className="space-y-3">
      <Group section="main" items={visible.filter((r) => r.section === 'main')} collapsed={collapsed} />
      <Group section="settings" items={visible.filter((r) => r.section === 'settings')} collapsed={collapsed} />
    </nav>
  )
}

/** Every menu entry as one list: the "Menu" sheet and the account screen on phones. */
export function MenuList({ heading, onNavigate }: { heading?: string; onNavigate?: (to: string) => void }) {
  const { t } = useT()
  const visible = useVisibleRoutes((r) => Boolean(r.section))
  return (
    <nav aria-label={heading ?? t('nav.menu')} className="space-y-3">
      {heading && <h2 className="px-2.5 text-xs font-semibold tracking-wide text-muted-foreground uppercase">{heading}</h2>}
      <Group section="main" items={visible.filter((r) => r.section === 'main')} onNavigate={onNavigate} />
      <Group section="settings" items={visible.filter((r) => r.section === 'settings')} onNavigate={onNavigate} />
    </nav>
  )
}
