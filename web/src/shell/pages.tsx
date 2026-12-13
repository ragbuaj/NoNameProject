import { ArrowRight, ChevronRight, RefreshCw } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { useAuth } from 'react-oidc-context'

import { AccessPage } from '@/access/AccessPage'
import { AssetsPage } from '@/assets/AssetsPage'
import { AccountPanel } from '@/auth/AccountPanel'
import { CategoriesPage } from '@/categories/CategoriesPage'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { EmployeesPage } from '@/employees/EmployeesPage'
import { useT } from '@/i18n'
import { ImportsPage } from '@/imports/ImportsPage'
import { LocationsPage } from '@/locations/LocationsPage'
import { OnboardingPage } from '@/onboarding/OnboardingPage'
import { OrganizationPage } from '@/org/OrganizationPage'
import { TenantConfigPage } from '@/tenantconfig/TenantConfigPage'
import { VendorsPage } from '@/vendors/VendorsPage'

import { useIsMobile } from './hooks'
import { MenuList } from './Nav'
import { useVisibleRoutes } from './navState'
import { Placeholder } from './Placeholder'
import { Link } from './router'
import { routeById, type AppRoute } from './routes'

type CheckState = 'loading' | 'up' | 'down'

async function probe(path: string, signal: AbortSignal): Promise<CheckState> {
  try {
    const res = await fetch(path, { signal, headers: { Accept: 'application/json' } })
    return res.ok ? 'up' : 'down'
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err
    return 'down'
  }
}

const statusLabelKey: Record<CheckState, string> = {
  loading: 'home.health.loading',
  up: 'home.health.up',
  down: 'home.health.down',
}

function StatusBadge({ state }: { state: CheckState }) {
  const { t } = useT()
  const variant = state === 'up' ? 'success' : state === 'down' ? 'danger' : 'neutral'
  return (
    <Badge variant={variant} dot={state !== 'loading'}>
      {t(statusLabelKey[state])}
    </Badge>
  )
}

const moduleDescriptionKey: Record<string, string> = {
  assets: 'home.module.assets',
  wo: 'home.module.wo',
  approval: 'home.module.approval',
  stocktake: 'home.module.stocktake',
  stock: 'home.module.stock',
  pm: 'home.module.pm',
  org: 'home.module.org',
  locations: 'home.module.locations',
  employees: 'home.module.employees',
  categories: 'home.module.categories',
  vendors: 'home.module.vendors',
  imports: 'home.module.imports',
  config: 'home.module.config',
  roles: 'home.module.roles',
  onboarding: 'home.module.onboarding',
}

function ShortcutRow({ route }: { route: AppRoute }) {
  const { t } = useT()
  const Icon = route.icon
  const descKey = moduleDescriptionKey[route.id]
  return (
    <Link
      to={route.path}
      className="flex min-h-11 items-center justify-between gap-3 border-b border-[var(--border-subtle)] px-5 py-3 text-left no-underline transition-colors last:border-b-0 hover:bg-muted focus-visible:ring-[3px] focus-visible:ring-ring/40"
    >
      <div className="flex min-w-0 items-center gap-3">
        {Icon && (
          <span className="inline-flex size-8 shrink-0 items-center justify-center rounded-md border border-border bg-muted text-primary">
            <Icon className="size-4" aria-hidden="true" />
          </span>
        )}
        <div className="min-w-0">
          <p className="truncate text-sm font-semibold text-foreground">{t(route.titleKey)}</p>
          {descKey && <p className="truncate text-xs text-muted-foreground">{t(descKey)}</p>}
        </div>
      </div>
      <div className="flex shrink-0 items-center gap-2">
        {route.placeholder && <Badge variant="neutral">{t('home.comingSoon')}</Badge>}
        <ChevronRight className="size-4 text-muted-foreground" aria-hidden="true" />
      </div>
    </Link>
  )
}

function Home() {
  const auth = useAuth()
  const mobile = useIsMobile()
  const { t } = useT()
  const operationalRoutes = useVisibleRoutes((r) => r.section === 'main' && r.id !== 'dashboard')
  const settingsRoutes = useVisibleRoutes((r) => r.section === 'settings')
  const canOpenAssets = operationalRoutes.some((r) => r.id === 'assets')

  const [checks, setChecks] = useState<{ backend: CheckState; database: CheckState }>({ backend: 'loading', database: 'loading' })
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const ctrl = new AbortController()
    Promise.all([probe('/healthz', ctrl.signal), probe('/readyz', ctrl.signal)])
      .then(([backend, database]) => setChecks({ backend, database }))
      .catch(() => {
        // Aborted because the component unmounted or a re-check started.
      })
    return () => ctrl.abort()
  }, [attempt])

  const recheck = () => {
    setChecks({ backend: 'loading', database: 'loading' })
    setAttempt((n) => n + 1)
  }

  return (
    <div className="space-y-5">
      {mobile ? (
        <h1 className="sr-only">{t('route.dashboard.title')}</h1>
      ) : (
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-1">
            <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">{t('home.title')}</h1>
            <p className="text-sm text-muted-foreground">{t('home.subtitle')}</p>
          </div>
          {canOpenAssets && (
            <Button asChild size="sm">
              <Link to="/aset" className="no-underline">
                {t('home.openAssets')}
                <ArrowRight className="size-4" aria-hidden="true" />
              </Link>
            </Button>
          )}
        </div>
      )}

      <div className="grid items-start gap-5 lg:grid-cols-[minmax(0,1.55fr)_minmax(0,1fr)]">
        <div className="min-w-0 space-y-5">
          <Card className="gap-0 overflow-hidden py-0">
            <CardHeader className="border-b border-[var(--border-subtle)] py-4">
              <CardTitle>{t('home.operational.title')}</CardTitle>
              <CardDescription>{t('home.operational.description')}</CardDescription>
            </CardHeader>
            {operationalRoutes.length > 0 ? (
              <div className="flex flex-col">
                {operationalRoutes.map((route) => (
                  <ShortcutRow key={route.id} route={route} />
                ))}
              </div>
            ) : (
              <CardContent className="py-6 text-sm text-muted-foreground">
                {auth.isAuthenticated ? t('home.operational.emptyAuthed') : t('home.operational.emptySignedOut')}
              </CardContent>
            )}
          </Card>

          {settingsRoutes.length > 0 && (
            <Card className="gap-0 overflow-hidden py-0">
              <CardHeader className="border-b border-[var(--border-subtle)] py-4">
                <CardTitle>{t('home.settings.title')}</CardTitle>
                <CardDescription>{t('home.settings.description')}</CardDescription>
              </CardHeader>
              <div className="flex flex-col">
                {settingsRoutes.map((route) => (
                  <ShortcutRow key={route.id} route={route} />
                ))}
              </div>
            </Card>
          )}
        </div>

        <div className="min-w-0 space-y-5">
          <Card className="gap-0 overflow-hidden py-0">
            <CardHeader className="border-b border-[var(--border-subtle)] py-4">
              <CardTitle>{t('home.health.title')}</CardTitle>
              <CardDescription>{t('home.health.description')}</CardDescription>
            </CardHeader>
            <CardContent className="space-y-4 py-4">
              <dl className="divide-y divide-[var(--border-subtle)]">
                <div className="flex items-center justify-between py-2.5 first:pt-0">
                  <dt className="text-sm font-medium text-muted-foreground">{t('home.health.backend')}</dt>
                  <dd aria-live="polite" data-testid="status-backend">
                    <StatusBadge state={checks.backend} />
                  </dd>
                </div>
                <div className="flex items-center justify-between py-2.5 last:pb-0">
                  <dt className="text-sm font-medium text-muted-foreground">{t('home.health.database')}</dt>
                  <dd aria-live="polite" data-testid="status-database">
                    <StatusBadge state={checks.database} />
                  </dd>
                </div>
              </dl>
              <Button className="w-full" variant="outline" size="sm" onClick={recheck}>
                <RefreshCw className="size-4" aria-hidden="true" />
                {t('home.health.recheck')}
              </Button>
            </CardContent>
          </Card>
        </div>
      </div>
    </div>
  )
}

/**
 * Heading of a screen plus the sign-in gate that every data page had on its
 * own. On phones the top app bar is the heading, so only a screen-reader
 * heading is left here.
 */
function AuthedPage({
  kicker,
  heading,
  signedOut,
  hideHeader,
  children,
}: {
  kicker: string
  heading: string
  signedOut: string
  hideHeader?: boolean
  children: (token: string) => ReactNode
}) {
  const token = useAuth().user?.access_token
  const mobile = useIsMobile()
  const showHeader = !hideHeader || !token
  return (
    <div className="space-y-5">
      {showHeader &&
        (mobile ? (
          <h1 className="sr-only">{heading}</h1>
        ) : (
          <div className="space-y-1">
            <p className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">{kicker}</p>
            <h1 className="text-[22px] leading-tight font-bold tracking-tight text-foreground">{heading}</h1>
          </div>
        ))}
      {token ? children(token) : <p className="text-sm text-muted-foreground">{signedOut}</p>}
    </div>
  )
}

const ASSETS = '/aset'

function AccountScreen() {
  const { t } = useT()
  return (
    <div className="mx-auto max-w-md space-y-4">
      <h1 className="sr-only">{t('route.account.title')}</h1>
      <AccountPanel />
      <Card className="py-3">
        <CardContent className="px-2">
          <MenuList heading={t('account.moreMenus')} />
        </CardContent>
      </Card>
    </div>
  )
}

interface PageCtx {
  path: string
  go: (to: string) => void
}

function decodeAssetId(path: string): string | null {
  if (!path.startsWith(ASSETS + '/')) return null
  try {
    return decodeURIComponent(path.slice(ASSETS.length + 1))
  } catch {
    return null
  }
}

/** Renders the screen of route `id`. */
export function Page({ id, path, go }: PageCtx & { id: string }) {
  const { t } = useT()
  const r = routeById(id)
  if (r.placeholder) return <Placeholder name={t(r.titleKey)} />
  switch (id) {
    case 'dashboard':
      return <Home />
    case 'account':
      return <AccountScreen />
    case 'assets': {
      const assetId = decodeAssetId(path)
      return (
        <AuthedPage kicker={t('page.kicker.assets')} heading={t(r.titleKey)} signedOut={t('page.signedOut.assets')} hideHeader>
          {(token) => <AssetsPage token={token} assetId={assetId} onOpen={(next) => go(next ? `${ASSETS}/${encodeURIComponent(next)}` : ASSETS)} />}
        </AuthedPage>
      )
    }
    case 'org':
      return (
        <AuthedPage kicker={t('page.kicker.masterData')} heading={t(r.titleKey)} signedOut={t('page.signedOut.org')}>
          {(token) => <OrganizationPage token={token} />}
        </AuthedPage>
      )
    case 'locations':
      return (
        <AuthedPage kicker={t('page.kicker.masterData')} heading={t(r.titleKey)} signedOut={t('page.signedOut.locations')}>
          {(token) => <LocationsPage token={token} />}
        </AuthedPage>
      )
    case 'employees':
      return (
        <AuthedPage kicker={t('page.kicker.masterData')} heading={t(r.titleKey)} signedOut={t('page.signedOut.employees')}>
          {(token) => <EmployeesPage token={token} />}
        </AuthedPage>
      )
    case 'categories':
      return (
        <AuthedPage kicker={t('page.kicker.masterData')} heading={t(r.titleKey)} signedOut={t('page.signedOut.categories')}>
          {(token) => <CategoriesPage token={token} />}
        </AuthedPage>
      )
    case 'vendors':
      return (
        <AuthedPage kicker={t('page.kicker.masterData')} heading={t(r.titleKey)} signedOut={t('page.signedOut.vendors')}>
          {(token) => <VendorsPage token={token} />}
        </AuthedPage>
      )
    case 'imports':
      return (
        <AuthedPage kicker={t('page.kicker.data')} heading={t(r.titleKey)} signedOut={t('page.signedOut.imports')}>
          {(token) => <ImportsPage token={token} />}
        </AuthedPage>
      )
    case 'config':
      return (
        <AuthedPage kicker={t('page.kicker.settings')} heading={t(r.titleKey)} signedOut={t('page.signedOut.config')}>
          {(token) => <TenantConfigPage token={token} />}
        </AuthedPage>
      )
    case 'roles':
      return (
        <AuthedPage kicker={t('page.kicker.settings')} heading={t(r.titleKey)} signedOut={t('page.signedOut.roles')}>
          {(token) => <AccessPage token={token} />}
        </AuthedPage>
      )
    case 'onboarding':
      return (
        <AuthedPage kicker={t('page.kicker.settings')} heading={t(r.titleKey)} signedOut={t('page.signedOut.onboarding')}>
          {(token) => <OnboardingPage token={token} />}
        </AuthedPage>
      )
    default:
      return null
  }
}
