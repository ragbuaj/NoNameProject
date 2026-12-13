import { ArrowLeft, ChevronDown, LayoutDashboard, Menu, Package, PanelLeftClose, PanelLeftOpen } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useAuth } from 'react-oidc-context'

import { AccountPanel } from '@/auth/AccountPanel'
import { startLogin } from '@/auth/login'
import { useSessionBootstrap } from '@/auth/useSessionBootstrap'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { LanguageToggle } from '@/components/ui/language-toggle'
import { NotificationBell, type NotificationItem } from '@/components/ui/notifications'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Skeleton } from '@/components/ui/skeleton'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useT } from '@/i18n'
import { cn } from '@/lib/utils'

import { OfflineBanner, UpdateBanner } from './Banners'
import { BottomSheet } from './BottomSheet'
import { useIsMobile } from './hooks'
import { MenuList, SidebarNav } from './Nav'
import { isCurrent, useVisibleRoutes } from './navState'
import { Page } from './pages'
import { allows, usePermissions } from './permState'
import { Link } from './router'
import { useRouter } from './routerContext'
import { matchRoute, mobileTabs } from './routes'

const SIDEBAR_STORAGE_KEY = 'nonameproject.sidebarCollapsed'

function readSidebarCollapsed(): boolean {
  if (typeof window === 'undefined') return false
  try {
    return window.localStorage.getItem(SIDEBAR_STORAGE_KEY) === 'true'
  } catch {
    return false
  }
}

function Message({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div role="status" className="mx-auto max-w-md space-y-2 rounded-lg border border-border bg-card p-6 text-center shadow-[0_1px_2px_rgba(17,24,39,0.05)]">
      <p className="font-semibold text-foreground">{title}</p>
      {children && <div className="text-sm text-muted-foreground">{children}</div>}
    </div>
  )
}

function getProfileLabel(profile: Record<string, unknown> | undefined, fallback: string): string {
  const candidates = [profile?.name, profile?.preferred_username, profile?.email]
  for (const value of candidates) {
    if (typeof value === 'string' && value.trim()) return value.trim()
  }
  return fallback
}

function getInitials(label: string): string {
  const parts = label
    .trim()
    .split(/[\s@._-]+/)
    .filter(Boolean)
  if (parts.length === 0) return 'U'
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase()
  return `${parts[0][0]}${parts[1][0]}`.toUpperCase()
}

interface NotificationControls {
  items: readonly NotificationItem[]
  onMarkRead: (id: string) => void
  onMarkAllRead: () => void
}

/** The screen for the current address, after the permission check. */
function RouteView() {
  const { path, go } = useRouter()
  const { t } = useT()
  const perms = usePermissions()
  const route = matchRoute(path)

  if (path.startsWith('/auth/')) return <Message title={t('shell.processingLogin')} />
  if (!route) {
    return (
      <Message title={t('shell.notFound')}>
        <Link to="/" className="font-medium text-primary underline underline-offset-2">
          {t('shell.goHome')}
        </Link>
      </Message>
    )
  }
  if (perms.status === 'signed-out' && route.access !== 'public') {
    // Data pages explain that sign-in is needed; a placeholder has nothing to show.
    if (!route.placeholder) return <Page id={route.id} path={path} go={go} />
    return <Message title={t('shell.signInToOpen', { title: t(route.titleKey) })} />
  }
  const ok = allows(perms, route.access)
  if (ok === null) {
    return (
      <div role="status" aria-label={t('shell.loadingAria')} className="space-y-3">
        <Skeleton className="h-8 w-48" />
        <Skeleton className="h-40 w-full" />
      </div>
    )
  }
  if (!ok) {
    return (
      <Message title={perms.status === 'error' ? t('shell.permCheckError') : t('shell.noAccess')}>
        {perms.status === 'error' ? (
          <Button variant="outline" onClick={perms.retry}>
            {t('common.retry')}
          </Button>
        ) : (
          t('shell.contactAdmin')
        )}
      </Message>
    )
  }
  return <Page id={route.id} path={path} go={go} />
}

function DesktopShell({ notifications }: { notifications: NotificationControls }) {
  const { path } = useRouter()
  const { t } = useT()
  const auth = useAuth()
  const route = matchRoute(path)
  const userLabel = getProfileLabel(auth.user?.profile as Record<string, unknown> | undefined, t('route.account.label'))

  const [collapsed, setCollapsed] = useState<boolean>(readSidebarCollapsed)
  const toggleSidebar = () => {
    setCollapsed((prev) => {
      const next = !prev
      try {
        window.localStorage.setItem(SIDEBAR_STORAGE_KEY, String(next))
      } catch {
        // Ignore storage write failures.
      }
      return next
    })
  }

  const brandLink = (
    <Link
      to="/"
      aria-label={collapsed ? 'NoNameProject' : undefined}
      className={cn(
        'flex items-center gap-2.5 rounded-md p-2 text-foreground no-underline transition-colors outline-none hover:bg-secondary focus-visible:ring-[3px] focus-visible:ring-ring/40',
        collapsed && 'justify-center px-0',
      )}
    >
      <span
        aria-hidden="true"
        className="inline-flex size-8 shrink-0 items-center justify-center rounded-md bg-primary text-primary-foreground"
      >
        <Package className="size-[18px]" />
      </span>
      {!collapsed && (
        <span className="min-w-0">
          <span className="block truncate text-[13px] leading-tight font-bold text-foreground">NoNameProject</span>
          <span className="block truncate text-[11px] font-medium text-muted-foreground">Asset Management</span>
        </span>
      )}
    </Link>
  )

  return (
    <div className="flex min-h-dvh bg-background">
      <a
        href="#konten"
        className="sr-only focus:not-sr-only focus:fixed focus:top-2 focus:left-4 focus:z-50 focus:rounded-md focus:bg-primary focus:px-4 focus:py-2 focus:text-sm focus:font-semibold focus:text-primary-foreground focus:shadow-md"
      >
        {t('shell.skipToContent')}
      </a>
      <aside
        data-collapsed={collapsed ? 'true' : 'false'}
        className={cn(
          'sticky top-0 flex h-dvh shrink-0 flex-col gap-4 overflow-y-auto border-r border-border bg-sidebar py-4 transition-[width,padding] duration-200',
          collapsed ? 'w-[68px] px-2' : 'w-[248px] px-3',
        )}
      >
        {collapsed ? (
          <Tooltip>
            <TooltipTrigger asChild>{brandLink}</TooltipTrigger>
            <TooltipContent side="right">NoNameProject</TooltipContent>
          </Tooltip>
        ) : (
          brandLink
        )}
        <SidebarNav collapsed={collapsed} />
      </aside>
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="sticky top-0 z-30 flex h-14 shrink-0 items-center justify-between gap-4 border-b border-border bg-card px-4 lg:px-6">
          <div className="flex min-w-0 items-center gap-2.5">
            <button
              type="button"
              onClick={toggleSidebar}
              aria-expanded={!collapsed}
              aria-label={collapsed ? t('shell.expandSidebar') : t('shell.collapseSidebar')}
              title={collapsed ? t('shell.expandSidebar') : t('shell.collapseSidebar')}
              className="inline-flex size-9 shrink-0 cursor-pointer items-center justify-center rounded-md border border-transparent text-muted-foreground transition-colors outline-none hover:border-border hover:bg-secondary hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/40"
            >
              {collapsed ? <PanelLeftOpen className="size-[18px]" aria-hidden="true" /> : <PanelLeftClose className="size-[18px]" aria-hidden="true" />}
            </button>
            <span aria-hidden="true" className="h-5 w-px shrink-0 bg-border" />
            <span className="truncate text-sm font-semibold text-foreground">{route ? t(route.titleKey) : 'NoNameProject'}</span>
            {route?.section && (
              <Badge variant="neutral" className="hidden sm:inline-flex">
                {route.section === 'settings' ? t('nav.section.settings') : t('nav.section.main')}
              </Badge>
            )}
          </div>
          <div className="flex shrink-0 items-center gap-2.5">
            <LanguageToggle />
            <NotificationBell
              items={notifications.items}
              onMarkRead={notifications.onMarkRead}
              onMarkAllRead={notifications.onMarkAllRead}
            />
            {auth.isLoading || auth.activeNavigator ? (
              <span role="status" className="text-xs text-muted-foreground">
                {t('auth.checkingSession')}
              </span>
            ) : !auth.isAuthenticated ? (
              <Button size="sm" onClick={() => startLogin(auth)}>
                {t('auth.signIn')}
              </Button>
            ) : (
              <Popover>
                <PopoverTrigger asChild>
                  <button
                    type="button"
                    aria-label={t('shell.accountMenuAria')}
                    className="inline-flex h-9 cursor-pointer items-center gap-2 rounded-md border border-border bg-card pr-2.5 pl-1 text-[13px] font-medium text-foreground transition-colors outline-none hover:border-[#B8C2CE] hover:bg-secondary focus-visible:ring-[3px] focus-visible:ring-ring/40"
                  >
                    <span
                      aria-hidden="true"
                      className="inline-flex size-[26px] shrink-0 items-center justify-center rounded-full bg-accent text-[11px] font-bold text-primary"
                    >
                      {getInitials(userLabel)}
                    </span>
                    <span className="max-w-[140px] truncate">{userLabel}</span>
                    <ChevronDown className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
                  </button>
                </PopoverTrigger>
                <PopoverContent align="end" className="w-72 p-4">
                  <AccountPanel embedded />
                </PopoverContent>
              </Popover>
            )}
          </div>
        </header>
        <OfflineBanner />
        <UpdateBanner />
        <main id="konten" tabIndex={-1} className="mx-auto w-full max-w-7xl flex-1 p-6 outline-none">
          <RouteView />
        </main>
      </div>
    </div>
  )
}

const tabLabelKey: Record<string, string> = { dashboard: 'route.dashboard.tab' }

function MobileShell({ notifications }: { notifications: NotificationControls }) {
  const { path, search, go } = useRouter()
  const { t } = useT()
  const auth = useAuth()
  const route = matchRoute(path)
  const tabIds = new Set(mobileTabs.map((tab) => tab.id))
  const tabs = useVisibleRoutes((r) => tabIds.has(r.id))
  const isTabRoot = Boolean(route && tabIds.has(route.id) && path === route.path)
  const sheetOpen = new URLSearchParams(search).get('sheet') === 'menu'

  const openSheet = () => {
    const params = new URLSearchParams(search)
    params.set('sheet', 'menu')
    go(`${path}?${params.toString()}`, { state: { sheet: true } })
  }
  const closeSheet = () => {
    // Opened by a push: step back so history stays clean; opened by a link: just drop the query.
    if ((window.history.state as { sheet?: boolean } | null)?.sheet) {
      window.history.back()
    } else {
      const params = new URLSearchParams(search)
      params.delete('sheet')
      const nextSearch = params.toString()
      go(nextSearch ? `${path}?${nextSearch}` : path, { replace: true })
    }
  }
  const back = () => (window.history.length > 1 ? window.history.back() : go('/'))

  return (
    <div className="flex min-h-dvh flex-col bg-background">
      <header className="sticky top-0 z-30 border-b border-border bg-card pt-[env(safe-area-inset-top)]">
        <div className="flex h-14 items-center gap-1 px-2">
          {!isTabRoot && (
            <button
              type="button"
              aria-label={t('common.back')}
              onClick={back}
              className="flex size-11 shrink-0 items-center justify-center rounded-md text-foreground transition-colors outline-none hover:bg-secondary focus-visible:ring-[3px] focus-visible:ring-ring/50"
            >
              <ArrowLeft className="size-5" aria-hidden="true" />
            </button>
          )}
          <p className="min-w-0 flex-1 truncate px-2 text-base font-semibold text-foreground">{route ? t(route.titleKey) : 'NoNameProject'}</p>
          {!auth.isAuthenticated && !auth.isLoading && !auth.activeNavigator && (
            <Button size="sm" onClick={() => startLogin(auth)}>
              {t('auth.signIn')}
            </Button>
          )}
          <LanguageToggle className="h-11 border-0 bg-transparent px-2 text-foreground shadow-none hover:bg-secondary" />
          <NotificationBell
            items={notifications.items}
            onMarkRead={notifications.onMarkRead}
            onMarkAllRead={notifications.onMarkAllRead}
            className="size-11 border-0 bg-transparent text-foreground shadow-none hover:bg-secondary"
          />
          <button
            type="button"
            aria-label={t('nav.menu')}
            aria-haspopup="dialog"
            onClick={openSheet}
            className="flex size-11 shrink-0 items-center justify-center rounded-md text-foreground transition-colors outline-none hover:bg-secondary focus-visible:ring-[3px] focus-visible:ring-ring/50"
          >
            <Menu className="size-5" aria-hidden="true" />
          </button>
        </div>
      </header>
      <OfflineBanner />
      <UpdateBanner />
      <main id="konten" tabIndex={-1} className="flex-1 p-3 pb-[calc(5.25rem+env(safe-area-inset-bottom))] outline-none">
        <RouteView />
      </main>
      <nav aria-label={t('shell.bottomNavAria')} className="fixed inset-x-0 bottom-0 z-30 border-t border-border bg-card pb-[env(safe-area-inset-bottom)]">
        <ul
          className={
            tabs.length === 5
              ? 'mx-auto grid h-16 max-w-md grid-cols-5 items-center gap-0.5 px-1.5 py-1'
              : 'mx-auto grid h-16 max-w-md auto-cols-fr grid-flow-col items-center gap-0.5 px-1.5 py-1'
          }
        >
          {tabs.map((tab) => {
            const Icon = tab.icon ?? LayoutDashboard
            const label = t(tabLabelKey[tab.id] ?? tab.labelKey)
            const current = isCurrent(tab, path)
            const center = tab.id === 'scan'
            return (
              <li key={tab.id} className="flex min-w-0 items-center justify-center">
                <Link
                  to={tab.path}
                  current={current}
                  aria-label={label}
                  className={
                    center
                      ? 'flex min-h-[46px] w-full min-w-0 flex-col items-center justify-center gap-0.5 rounded-lg bg-primary px-1 py-1 text-[11px] leading-tight font-semibold text-primary-foreground shadow-xs transition-colors outline-none hover:bg-[#153E70] focus-visible:ring-[3px] focus-visible:ring-ring/50'
                      : 'flex min-h-11 w-full min-w-0 flex-col items-center justify-center gap-0.5 rounded-md px-1 py-1 text-[11px] leading-tight font-medium text-muted-foreground transition-colors outline-none hover:bg-secondary focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-[current=page]:font-semibold aria-[current=page]:text-primary'
                  }
                >
                  <Icon className="size-5 shrink-0" aria-hidden="true" />
                  <span className="max-w-full truncate">{label}</span>
                </Link>
              </li>
            )
          })}
        </ul>
      </nav>
      <BottomSheet open={sheetOpen} title={t('nav.menu')} onClose={closeSheet}>
        <MenuList onNavigate={(to) => go(to, { replace: true })} />
      </BottomSheet>
    </div>
  )
}

/** Desktop layout from 768px up, a separate app-like shell below (ADR-0018). */
export function Shell() {
  useSessionBootstrap()
  const [items, setItems] = useState<NotificationItem[]>([])
  const notifications: NotificationControls = {
    items,
    onMarkRead: (id) => setItems((prev) => prev.map((item) => (item.id === id ? { ...item, read: true } : item))),
    onMarkAllRead: () => setItems((prev) => prev.map((item) => ({ ...item, read: true }))),
  }
  return useIsMobile() ? <MobileShell notifications={notifications} /> : <DesktopShell notifications={notifications} />
}
