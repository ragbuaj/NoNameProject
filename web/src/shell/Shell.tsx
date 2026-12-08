import { useCallback, useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { ArrowLeft, Building2, LayoutDashboard, LogOut, Menu, PanelLeftClose, PanelLeftOpen } from 'lucide-react'
import { useAuth } from 'react-oidc-context'

import { AccountPanel } from '@/auth/AccountPanel'
import { startLogin } from '@/auth/login'
import { useSessionBootstrap } from '@/auth/useSessionBootstrap'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { clearPwaCaches } from '@/pwa/register'

import { OfflineBanner, UpdateBanner } from './Banners'
import { BottomSheet } from './BottomSheet'
import { Header } from './Header'
import { useIsMobile } from './hooks'
import { MobileMenuGrid, SidebarNav } from './Nav'
import { isCurrent, useVisibleRoutes } from './navState'
import { Page } from './pages'
import { allows, usePermissions } from './permState'
import { Link } from './router'
import { useRouter } from './routerContext'
import { matchRoute, mobileTabs } from './routes'

const SIDEBAR_STORAGE_KEY = 'nn.sidebar.collapsed'

function readSidebarCollapsed(): boolean {
  try {
    return window.localStorage.getItem(SIDEBAR_STORAGE_KEY) === '1'
  } catch {
    return false
  }
}

function writeSidebarCollapsed(next: boolean): void {
  try {
    window.localStorage.setItem(SIDEBAR_STORAGE_KEY, next ? '1' : '0')
  } catch {
    // Ignore storage errors (e.g. private browsing restrictions).
  }
}

function initialsOf(name?: string, email?: string): string {
  const source = (name || email || 'U').trim()
  const parts = source.split(/\s+/).filter(Boolean)
  if (parts.length >= 2) return (parts[0][0] + parts[1][0]).toUpperCase()
  return source.slice(0, 2).toUpperCase()
}

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  const tag = target.tagName
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable
}

function Message({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div role="status" className="mx-auto max-w-md space-y-2 rounded-[16px] border border-border bg-surface p-6 text-center">
      <p className="font-semibold text-ink">{title}</p>
      {children && <div className="text-sm text-ink-secondary">{children}</div>}
    </div>
  )
}

/** The screen for the current address, after the permission check. */
function RouteView() {
  const { path, go } = useRouter()
  const perms = usePermissions()
  const route = matchRoute(path)

  if (path.startsWith('/auth/')) return <Message title="Memproses login…" />
  if (!route) {
    return (
      <Message title="Halaman tidak ditemukan">
        <Link to="/" className="font-semibold text-primary underline underline-offset-2">
          Ke beranda
        </Link>
      </Message>
    )
  }
  if (perms.status === 'signed-out' && route.access !== 'public') {
    // Data pages explain that sign-in is needed; a placeholder has nothing to show.
    if (!route.placeholder) return <Page id={route.id} path={path} go={go} />
    return <Message title={`Masuk dulu untuk membuka ${route.title}.`} />
  }
  const ok = allows(perms, route.access)
  if (ok === null) {
    return (
      <div role="status" aria-label="Memuat" className="space-y-3">
        <Skeleton className="h-8 w-48" />
        <Skeleton className="h-40 w-full" />
      </div>
    )
  }
  if (!ok) {
    return (
      <Message title={perms.status === 'error' ? 'Izin tidak bisa diperiksa' : 'Anda tidak punya akses ke halaman ini'}>
        {perms.status === 'error' ? (
          <Button variant="outline" onClick={perms.retry}>
            Coba lagi
          </Button>
        ) : (
          'Hubungi admin kalau Anda merasa seharusnya bisa membukanya.'
        )}
      </Message>
    )
  }
  return <Page id={route.id} path={path} go={go} />
}

function DesktopShell() {
  const auth = useAuth()
  const sidebarId = useId()
  const toggleBtnRef = useRef<HTMLButtonElement>(null)
  const [collapsed, setCollapsed] = useState<boolean>(readSidebarCollapsed)

  useEffect(() => {
    writeSidebarCollapsed(collapsed)
  }, [collapsed])

  const toggleSidebar = useCallback(() => {
    setCollapsed((prev) => !prev)
  }, [])

  // Ctrl+B / Cmd+B toggles the sidebar between expanded (224px) and collapsed (72px).
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'b' && !isEditableTarget(e.target)) {
        e.preventDefault()
        toggleSidebar()
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [toggleSidebar])

  const profile = auth.user?.profile as { name?: string; email?: string; preferred_username?: string } | undefined
  const displayName = profile?.name || profile?.preferred_username || profile?.email
  const avatarText = initialsOf(profile?.name, profile?.email)

  return (
    <div className="flex min-h-dvh gap-4 bg-canvas p-3.5 text-ink">
      <a
        href="#konten"
        className="sr-only focus:not-sr-only focus:fixed focus:left-4 focus:top-4 focus:z-50 focus:rounded-[10px] focus:border focus:border-primary focus:bg-surface focus:px-3 focus:py-2 focus:text-sm focus:font-semibold focus:text-primary"
      >
        Lewati ke konten
      </a>

      <aside
        id={sidebarId}
        aria-label="Sidebar navigasi"
        data-collapsed={collapsed ? 'true' : 'false'}
        className={cn(
          'sticky top-3.5 z-30 flex h-[calc(100dvh-1.75rem)] shrink-0 flex-col gap-3.5 rounded-[18px] border border-border bg-surface py-3.5 transition-[width] duration-150',
          collapsed ? 'w-[72px] items-center overflow-visible px-0' : 'w-[224px] overflow-hidden px-3',
        )}
      >
        <div className={cn('flex items-center', collapsed ? 'flex-col gap-3.5' : 'gap-2.5 px-0.5')}>
          <div
            className={cn(
              'flex shrink-0 items-center justify-center bg-primary font-bold text-primary-foreground',
              collapsed ? 'size-10 rounded-[12px] text-lg' : 'size-9 rounded-[11px] text-[17px]',
            )}
          >
            N
          </div>
          {!collapsed && (
            <div className="min-w-0 flex-1">
              <p className="truncate text-[15px] font-bold leading-[18px] text-ink">NoName</p>
              <p className="truncate text-[11px] font-medium leading-[14px] text-ink-muted">Asset Operations</p>
            </div>
          )}
          <button
            ref={toggleBtnRef}
            type="button"
            onClick={toggleSidebar}
            aria-label={collapsed ? 'Perluas sidebar' : 'Ciutkan sidebar'}
            aria-expanded={!collapsed}
            aria-controls={sidebarId}
            title={collapsed ? 'Perluas sidebar (Ctrl+B)' : 'Ciutkan sidebar (Ctrl+B)'}
            className={cn(
              'flex shrink-0 items-center justify-center rounded-[10px] outline-none transition-colors focus-visible:ring-[3px] focus-visible:ring-ring/50',
              collapsed
                ? 'size-9 border border-border bg-surface text-ink hover:bg-canvas'
                : 'size-8 text-ink-secondary hover:bg-canvas hover:text-ink',
            )}
          >
            {collapsed ? (
              <PanelLeftOpen className="size-4" aria-hidden="true" />
            ) : (
              <PanelLeftClose className="size-[18px]" aria-hidden="true" />
            )}
          </button>
        </div>

        {collapsed ? (
          <div aria-hidden="true" className="h-px w-11 bg-border" />
        ) : (
          <div className="flex items-center gap-2.5 rounded-[12px] border border-border bg-canvas px-2.5 py-2">
            <div className="flex size-[30px] shrink-0 items-center justify-center rounded-[9px] border border-border bg-surface text-primary">
              <Building2 className="size-4" aria-hidden="true" />
            </div>
            <div className="min-w-0 flex-1">
              <p className="truncate text-xs font-bold leading-4 text-ink">
                {auth.isAuthenticated ? displayName || 'Organisasi aktif' : 'Mode tamu'}
              </p>
              <p className="truncate text-[11px] font-medium leading-[14px] text-ink-secondary">
                {auth.isAuthenticated ? profile?.email || 'Sesi terautentikasi' : 'Masuk untuk akses penuh'}
              </p>
            </div>
          </div>
        )}

        <SidebarNav collapsed={collapsed} />

        <section
          aria-labelledby="account-heading"
          className={cn('mt-auto border-t border-border pt-3', collapsed ? 'flex w-full justify-center px-2' : 'space-y-2.5 px-0.5')}
        >
          <h2 id="account-heading" className="sr-only">
            Akun
          </h2>
          {collapsed ? (
            <Link
              to="/akun"
              aria-label="Akun"
              title="Akun"
              className="flex size-9 items-center justify-center rounded-full bg-cobalt-tint text-[13px] font-bold text-primary outline-none transition-colors hover:bg-cobalt-tint/80 focus-visible:ring-[3px] focus-visible:ring-ring/50"
            >
              {auth.isAuthenticated ? avatarText : '?'}
            </Link>
          ) : (
            <div className="space-y-2.5">
              {auth.isAuthenticated && (
                <div className="flex items-center gap-2.5">
                  <div
                    aria-hidden="true"
                    className="flex size-9 shrink-0 items-center justify-center rounded-full bg-cobalt-tint text-[13px] font-bold text-primary"
                  >
                    {avatarText}
                  </div>
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-[13px] font-semibold leading-[17px] text-ink">{displayName || 'Pengguna'}</p>
                    <p className="truncate text-[11px] font-medium leading-[14px] text-ink-muted">Sesi aktif</p>
                  </div>
                </div>
              )}
              <AccountPanel />
            </div>
          )}
        </section>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col gap-4 pr-2">
        <Header />
        <OfflineBanner />
        <UpdateBanner />
        <main id="konten" className="mx-auto w-full max-w-7xl flex-1 pb-6">
          <RouteView />
        </main>
      </div>
    </div>
  )
}

const tabLabel: Record<string, string> = { dashboard: 'Beranda' }

function MobileShell() {
  const { path, search, go } = useRouter()
  const auth = useAuth()
  const [signingOut, setSigningOut] = useState(false)
  const [logoutError, setLogoutError] = useState<string | null>(null)
  const route = matchRoute(path)
  const tabIds = new Set(mobileTabs.map((t) => t.id))
  const tabs = useVisibleRoutes((r) => tabIds.has(r.id))
  const isTabRoot = Boolean(route && tabIds.has(route.id) && path === route.path)
  const sheetOpen = new URLSearchParams(search).get('sheet') === 'menu'

  const openSheet = () => {
    setLogoutError(null)
    const params = new URLSearchParams(search)
    params.set('sheet', 'menu')
    go(`${path}?${params.toString()}`, { state: { sheet: true } })
  }
  const closeSheet = () => {
    // Opened by a push: step back so history stays clean; opened by a link: drop only sheet=menu.
    if ((window.history.state as { sheet?: boolean } | null)?.sheet) {
      window.history.back()
      return
    }
    const params = new URLSearchParams(search)
    params.delete('sheet')
    const rest = params.toString()
    go(rest ? `${path}?${rest}` : path, { replace: true })
  }
  const back = () => (window.history.length > 1 ? window.history.back() : go('/'))

  const logout = async () => {
    if (signingOut) return
    setSigningOut(true)
    setLogoutError(null)
    try {
      await clearPwaCaches()
      await auth.signoutRedirect()
    } catch {
      setLogoutError('Gagal keluar dari sesi. Coba lagi.')
      setSigningOut(false)
    }
  }

  return (
    <div className="flex min-h-dvh flex-col bg-canvas text-ink">
      <header className="sticky top-0 z-30 border-b border-border bg-surface pt-[env(safe-area-inset-top)]">
        <div className="flex h-14 items-center gap-1.5 px-3">
          {!isTabRoot && (
            <button
              type="button"
              aria-label="Kembali"
              onClick={back}
              className="flex size-11 items-center justify-center rounded-[12px] text-ink outline-none transition-colors hover:bg-canvas focus-visible:ring-[3px] focus-visible:ring-ring/50"
            >
              <ArrowLeft className="size-5" aria-hidden="true" />
            </button>
          )}
          <p className="min-w-0 flex-1 truncate px-1 text-base font-bold text-ink">{route?.title ?? 'NoNameProject'}</p>
          {!auth.isAuthenticated && !auth.isLoading && !auth.activeNavigator && (
            <Button size="sm" onClick={() => startLogin(auth)}>
              Masuk
            </Button>
          )}
          <button
            type="button"
            aria-label="Menu"
            aria-haspopup="dialog"
            onClick={openSheet}
            className="flex size-11 items-center justify-center rounded-[14px] border border-border bg-surface text-ink outline-none transition-colors hover:bg-canvas focus-visible:ring-[3px] focus-visible:ring-ring/50"
          >
            <Menu className="size-5" aria-hidden="true" />
          </button>
        </div>
      </header>
      <OfflineBanner />
      <UpdateBanner />
      <main id="konten" className="flex-1 p-3.5 pb-[calc(6rem+env(safe-area-inset-bottom))]">
        <RouteView />
      </main>
      <nav
        aria-label="Navigasi bawah"
        className="fixed inset-x-0 bottom-0 z-30 border-t border-border bg-surface pb-[env(safe-area-inset-bottom)]"
      >
        <ul className="mx-auto flex h-[68px] max-w-md items-stretch justify-around px-1">
          {tabs.map((t) => {
            const Icon = t.icon ?? LayoutDashboard
            const label = tabLabel[t.id] ?? t.label
            const current = isCurrent(t, path)
            const center = t.id === 'scan'
            return (
              <li key={t.id} className="flex flex-1 items-center justify-center">
                <Link
                  to={t.path}
                  current={current}
                  aria-label={label}
                  className={
                    center
                      ? 'flex min-h-12 min-w-[60px] flex-col items-center justify-start gap-0.5 text-[11px] font-bold text-primary outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50'
                      : 'group flex min-h-12 min-w-11 flex-col items-center justify-center gap-0.5 rounded-[12px] px-1 text-[11px] font-semibold text-ink-secondary outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-[current=page]:font-bold aria-[current=page]:text-primary'
                  }
                >
                  {center ? (
                    <>
                      <span
                        aria-hidden="true"
                        className="-mt-6 flex size-[60px] items-center justify-center rounded-full border-4 border-canvas bg-primary text-primary-foreground shadow-sm"
                      >
                        <Icon className="size-[26px]" />
                      </span>
                      <span className="-mt-0.5">{label}</span>
                    </>
                  ) : (
                    <>
                      <span
                        aria-hidden="true"
                        className={cn(
                          'flex h-[30px] w-14 items-center justify-center rounded-[15px] transition-colors',
                          current ? 'bg-cobalt-tint text-primary' : 'bg-transparent text-ink-secondary',
                        )}
                      >
                        <Icon className="size-[21px]" />
                      </span>
                      <span>{label}</span>
                    </>
                  )}
                </Link>
              </li>
            )
          })}
        </ul>
      </nav>
      <BottomSheet
        open={sheetOpen}
        title="Menu"
        onClose={closeSheet}
        footer={
          auth.isAuthenticated ? (
            <div className="space-y-2">
              {logoutError && (
                <p role="alert" className="text-center text-xs font-medium text-destructive">
                  {logoutError}
                </p>
              )}
              <Button
                type="button"
                variant="dangerOutline"
                disabled={signingOut}
                className="min-h-12 w-full rounded-[12px] text-sm font-bold"
                onClick={() => void logout()}
              >
                <LogOut className="size-4" aria-hidden="true" />
                {signingOut ? 'Keluar…' : 'Keluar'}
              </Button>
            </div>
          ) : undefined
        }
      >
        <MobileMenuGrid onNavigate={() => undefined} />
      </BottomSheet>
    </div>
  )
}

/** Desktop layout from 768px up, a separate app-like shell below (ADR-0018). */
export function Shell() {
  useSessionBootstrap()
  return useIsMobile() ? <MobileShell /> : <DesktopShell />
}
