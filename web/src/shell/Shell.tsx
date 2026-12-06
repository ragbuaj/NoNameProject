import { ArrowLeft, LayoutDashboard, Menu } from 'lucide-react'
import type { ReactNode } from 'react'
import { useAuth } from 'react-oidc-context'

import { AccountPanel } from '@/auth/AccountPanel'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { startLogin } from '@/auth/login'
import { useSessionBootstrap } from '@/auth/useSessionBootstrap'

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

const SHEET_QUERY = 'sheet=menu'

function Message({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div role="status" className="mx-auto max-w-md space-y-2 rounded-md border bg-background p-6 text-center">
      <p className="font-medium">{title}</p>
      {children && <div className="text-sm text-muted-foreground">{children}</div>}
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
        <Link to="/" className="underline underline-offset-2">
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
  return (
    <div className="flex min-h-dvh bg-muted/40">
      <a href="#konten" className="sr-only focus:not-sr-only focus:absolute focus:z-50 focus:m-2 focus:rounded-md focus:bg-background focus:p-2">
        Lewati ke konten
      </a>
      <aside className="sticky top-0 flex h-dvh w-60 shrink-0 flex-col gap-4 overflow-y-auto bg-sidebar p-3 text-sidebar-foreground on-sidebar">
        <p className="px-3 pt-1 text-lg font-bold">NoNameProject</p>
        <SidebarNav />
        <section aria-labelledby="account-heading" className="mt-auto space-y-2 px-1">
          <h2 id="account-heading" className="sr-only">
            Akun
          </h2>
          <AccountPanel />
        </section>
      </aside>
      <div className="flex min-w-0 flex-1 flex-col">
        <OfflineBanner />
        <UpdateBanner />
        <main id="konten" className="mx-auto w-full max-w-7xl p-4">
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
  const route = matchRoute(path)
  const tabIds = new Set(mobileTabs.map((t) => t.id))
  const tabs = useVisibleRoutes((r) => tabIds.has(r.id))
  const isTabRoot = Boolean(route && tabIds.has(route.id) && path === route.path)
  const sheetOpen = new URLSearchParams(search).get('sheet') === 'menu'

  const openSheet = () => go(`${path}?${SHEET_QUERY}`, { state: { sheet: true } })
  const closeSheet = () => {
    // Opened by a push: step back so history stays clean; opened by a link: just drop the query.
    if ((window.history.state as { sheet?: boolean } | null)?.sheet) window.history.back()
    else go(path, { replace: true })
  }
  const back = () => (window.history.length > 1 ? window.history.back() : go('/'))

  return (
    <div className="flex min-h-dvh flex-col bg-muted/40">
      <header className="sticky top-0 z-30 border-b bg-background pt-[env(safe-area-inset-top)]">
        <div className="flex h-14 items-center gap-1 px-2">
          {!isTabRoot && (
            <button
              type="button"
              aria-label="Kembali"
              onClick={back}
              className="flex size-11 items-center justify-center rounded-md outline-none hover:bg-muted focus-visible:ring-[3px] focus-visible:ring-ring/50"
            >
              <ArrowLeft className="size-5" aria-hidden="true" />
            </button>
          )}
          <p className="min-w-0 flex-1 truncate px-2 text-base font-semibold">{route?.title ?? 'NoNameProject'}</p>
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
            className="flex size-11 items-center justify-center rounded-md outline-none hover:bg-muted focus-visible:ring-[3px] focus-visible:ring-ring/50"
          >
            <Menu className="size-5" aria-hidden="true" />
          </button>
        </div>
      </header>
      <OfflineBanner />
      <UpdateBanner />
      <main className="flex-1 p-3 pb-[calc(5.5rem+env(safe-area-inset-bottom))]">
        <RouteView />
      </main>
      <nav aria-label="Navigasi bawah" className="fixed inset-x-0 bottom-0 z-30 border-t bg-background pb-[env(safe-area-inset-bottom)]">
        <ul className="mx-auto flex h-16 max-w-md items-stretch justify-around">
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
                      ? 'flex size-14 -translate-y-3 items-center justify-center rounded-full bg-primary text-primary-foreground shadow-lg outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50'
                      : 'flex min-h-11 min-w-11 flex-col items-center justify-center gap-0.5 rounded-md px-2 text-xs text-muted-foreground outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-[current=page]:font-semibold aria-[current=page]:text-foreground'
                  }
                >
                  <Icon className={center ? 'size-6' : 'size-5'} aria-hidden="true" />
                  {!center && <span>{label}</span>}
                </Link>
              </li>
            )
          })}
        </ul>
      </nav>
      <BottomSheet open={sheetOpen} title="Menu" onClose={closeSheet}>
        <MenuList onNavigate={() => undefined} />
      </BottomSheet>
    </div>
  )
}

/** Desktop layout from 768px up, a separate app-like shell below (ADR-0018). */
export function Shell() {
  useSessionBootstrap()
  return useIsMobile() ? <MobileShell /> : <DesktopShell />
}
