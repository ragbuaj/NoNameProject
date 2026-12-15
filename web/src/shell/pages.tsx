import { Component, lazy, Suspense, useState, type ComponentType, type ReactNode } from 'react'
import { useAuth } from 'react-oidc-context'

import { AccountPanel } from '@/auth/AccountPanel'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { DashboardPage } from '@/dashboard/DashboardPage'
import { useT } from '@/i18n'

import { useIsMobile } from './hooks'
import { MenuList } from './Nav'
import { Placeholder } from './Placeholder'
import { routeById } from './routes'

const loadAccessPage = () => import('@/access/AccessPage').then((m) => ({ default: m.AccessPage }))
const loadApprovalInboxPage = () => import('@/approvals/ApprovalInboxPage').then((m) => ({ default: m.ApprovalInboxPage }))
const loadApprovalRulesPage = () => import('@/approvals/ApprovalRulesPage').then((m) => ({ default: m.ApprovalRulesPage }))
const loadAssetsPage = () => import('@/assets/AssetsPage').then((m) => ({ default: m.AssetsPage }))
const loadCategoriesPage = () => import('@/categories/CategoriesPage').then((m) => ({ default: m.CategoriesPage }))
const loadDisposalsPage = () => import('@/disposals/DisposalsPage').then((m) => ({ default: m.DisposalsPage }))
const loadEmployeesPage = () => import('@/employees/EmployeesPage').then((m) => ({ default: m.EmployeesPage }))
const loadImportsPage = () => import('@/imports/ImportsPage').then((m) => ({ default: m.ImportsPage }))
const loadJobTemplatesPage = () => import('@/jobtemplates/JobTemplatesPage').then((m) => ({ default: m.JobTemplatesPage }))
const loadLocationsPage = () => import('@/locations/LocationsPage').then((m) => ({ default: m.LocationsPage }))
const loadMaintenanceSchedulesPage = () => import('@/pm/MaintenanceSchedulesPage').then((m) => ({ default: m.MaintenanceSchedulesPage }))
const loadOnboardingPage = () => import('@/onboarding/OnboardingPage').then((m) => ({ default: m.OnboardingPage }))
const loadOrganizationPage = () => import('@/org/OrganizationPage').then((m) => ({ default: m.OrganizationPage }))
const loadStockPage = () => import('@/stock/StockPage').then((m) => ({ default: m.StockPage }))
const loadStocktakeScanPage = () => import('@/stocktakes/StocktakeScanPage').then((m) => ({ default: m.StocktakeScanPage }))
const loadStocktakesPage = () => import('@/stocktakes/StocktakesPage').then((m) => ({ default: m.StocktakesPage }))
const loadTenantConfigPage = () => import('@/tenantconfig/TenantConfigPage').then((m) => ({ default: m.TenantConfigPage }))
const loadTransfersPage = () => import('@/transfers/TransfersPage').then((m) => ({ default: m.TransfersPage }))
const loadVendorsPage = () => import('@/vendors/VendorsPage').then((m) => ({ default: m.VendorsPage }))
const loadMyTasksPage = () => import('@/workorders/MyTasksPage').then((m) => ({ default: m.MyTasksPage }))
const loadWorkOrdersPage = () => import('@/workorders/WorkOrdersPage').then((m) => ({ default: m.WorkOrdersPage }))
const loadWorkRequestsPage = () => import('@/workrequests/WorkRequestsPage').then((m) => ({ default: m.WorkRequestsPage }))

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

function PageLoading() {
  const { t } = useT()
  return (
    <div role="status" aria-label={t('shell.loadingAria')} className="space-y-3">
      <Skeleton className="h-8 w-48" />
      <Skeleton className="h-40 w-full" />
    </div>
  )
}

interface PageErrorBoundaryProps {
  title: string
  description: string
  retryLabel: string
  reloadLabel: string
  onRetry: () => void
  children: ReactNode
}

interface PageErrorBoundaryState {
  hasError: boolean
}

class PageErrorBoundary extends Component<PageErrorBoundaryProps, PageErrorBoundaryState> {
  state: PageErrorBoundaryState = { hasError: false }

  static getDerivedStateFromError(): PageErrorBoundaryState {
    return { hasError: true }
  }

  private handleRetry = () => {
    this.props.onRetry()
    this.setState({ hasError: false })
  }

  render() {
    if (this.state.hasError) {
      return (
        <div
          role="alert"
          className="mx-auto max-w-md space-y-3 rounded-lg border border-border bg-card p-6 text-center shadow-[0_1px_2px_rgba(17,24,39,0.05)]"
        >
          <p className="font-semibold text-foreground">{this.props.title}</p>
          <p className="text-sm text-muted-foreground">{this.props.description}</p>
          <div className="flex items-center justify-center gap-2">
            <Button size="sm" variant="outline" onClick={this.handleRetry}>
              {this.props.retryLabel}
            </Button>
            <Button size="sm" onClick={() => window.location.reload()}>
              {this.props.reloadLabel}
            </Button>
          </div>
        </div>
      )
    }
    return this.props.children
  }
}

function LazyRoute<P extends object>({
  routeId,
  loader,
  props,
}: {
  routeId: string
  loader: () => Promise<{ default: ComponentType<P> }>
  props: P
}) {
  const { t } = useT()
  const [LazyComponent, setLazyComponent] = useState(() => lazy(loader))

  return (
    <PageErrorBoundary
      key={routeId}
      title={t('shell.chunkErrorTitle')}
      description={t('shell.chunkErrorDescription')}
      retryLabel={t('common.retry')}
      reloadLabel={t('banner.reload')}
      onRetry={() => setLazyComponent(() => lazy(loader))}
    >
      <Suspense fallback={<PageLoading />}>
        <LazyComponent {...props} />
      </Suspense>
    </PageErrorBoundary>
  )
}

/** Renders the screen of route `id`. */
export function Page({ id, path, go }: PageCtx & { id: string }) {
  const { t } = useT()
  const r = routeById(id)
  if (r.placeholder) return <Placeholder name={t(r.titleKey)} />
  if (id === 'dashboard') return <DashboardPage />
  if (id === 'account') return <AccountScreen />

  switch (id) {
    case 'assets': {
      const assetId = decodeAssetId(path)
      return (
        <AuthedPage kicker={t('page.kicker.assets')} heading={t(r.titleKey)} signedOut={t('page.signedOut.assets')} hideHeader>
          {(token) => (
            <LazyRoute
              key={id}
              routeId={id}
              loader={loadAssetsPage}
              props={{ token, assetId, onOpen: (next) => go(next ? `${ASSETS}/${encodeURIComponent(next)}` : ASSETS) }}
            />
          )}
        </AuthedPage>
      )
    }
    case 'workRequests':
      return (
        <AuthedPage kicker={t('nav.section.main')} heading={t(r.titleKey)} signedOut={t('page.signedOut.workRequests')} hideHeader>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadWorkRequestsPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'wo':
      return (
        <AuthedPage kicker={t('nav.section.main')} heading={t(r.titleKey)} signedOut={t('shell.signInToOpen', { title: t(r.titleKey) })} hideHeader>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadWorkOrdersPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'tasks':
      return (
        <AuthedPage kicker={t('nav.section.main')} heading={t(r.titleKey)} signedOut={t('shell.signInToOpen', { title: t(r.titleKey) })} hideHeader>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadMyTasksPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'pm':
      return (
        <AuthedPage kicker={t('nav.section.main')} heading={t(r.titleKey)} signedOut={t('shell.signInToOpen', { title: t(r.titleKey) })} hideHeader>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadMaintenanceSchedulesPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'transfers':
      return (
        <AuthedPage kicker={t('nav.section.main')} heading={t(r.titleKey)} signedOut={t('shell.signInToOpen', { title: t(r.titleKey) })} hideHeader>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadTransfersPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'disposals':
      return (
        <AuthedPage kicker={t('nav.section.main')} heading={t(r.titleKey)} signedOut={t('shell.signInToOpen', { title: t(r.titleKey) })} hideHeader>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadDisposalsPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'stocktake':
      return (
        <AuthedPage kicker={t('nav.section.main')} heading={t(r.titleKey)} signedOut={t('shell.signInToOpen', { title: t(r.titleKey) })} hideHeader>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadStocktakesPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'stock':
      return (
        <AuthedPage kicker={t('nav.section.main')} heading={t(r.titleKey)} signedOut={t('shell.signInToOpen', { title: t(r.titleKey) })} hideHeader>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadStockPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'scan':
      return (
        <AuthedPage kicker={t('nav.section.main')} heading={t(r.titleKey)} signedOut={t('shell.signInToOpen', { title: t(r.titleKey) })} hideHeader>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadStocktakeScanPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'org':
      return (
        <AuthedPage kicker={t('page.kicker.masterData')} heading={t(r.titleKey)} signedOut={t('page.signedOut.org')}>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadOrganizationPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'locations':
      return (
        <AuthedPage kicker={t('page.kicker.masterData')} heading={t(r.titleKey)} signedOut={t('page.signedOut.locations')}>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadLocationsPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'employees':
      return (
        <AuthedPage kicker={t('page.kicker.masterData')} heading={t(r.titleKey)} signedOut={t('page.signedOut.employees')}>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadEmployeesPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'categories':
      return (
        <AuthedPage kicker={t('page.kicker.masterData')} heading={t(r.titleKey)} signedOut={t('page.signedOut.categories')}>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadCategoriesPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'vendors':
      return (
        <AuthedPage kicker={t('page.kicker.masterData')} heading={t(r.titleKey)} signedOut={t('page.signedOut.vendors')}>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadVendorsPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'jobTemplates':
      return (
        <AuthedPage kicker={t('page.kicker.masterData')} heading={t(r.titleKey)} signedOut={t('shell.signInToOpen', { title: t(r.titleKey) })} hideHeader>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadJobTemplatesPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'imports':
      return (
        <AuthedPage kicker={t('page.kicker.data')} heading={t(r.titleKey)} signedOut={t('page.signedOut.imports')}>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadImportsPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'config':
      return (
        <AuthedPage kicker={t('page.kicker.settings')} heading={t(r.titleKey)} signedOut={t('page.signedOut.config')}>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadTenantConfigPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'roles':
      return (
        <AuthedPage kicker={t('page.kicker.settings')} heading={t(r.titleKey)} signedOut={t('page.signedOut.roles')}>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadAccessPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'approval':
      return (
        <AuthedPage kicker={t('nav.section.main')} heading={t(r.titleKey)} signedOut={t('shell.signInToOpen', { title: t(r.titleKey) })} hideHeader>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadApprovalInboxPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'approvalRules':
      return (
        <AuthedPage kicker={t('page.kicker.settings')} heading={t(r.titleKey)} signedOut={t('shell.signInToOpen', { title: t(r.titleKey) })} hideHeader>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadApprovalRulesPage} props={{ token }} />}
        </AuthedPage>
      )
    case 'onboarding':
      return (
        <AuthedPage kicker={t('page.kicker.settings')} heading={t(r.titleKey)} signedOut={t('page.signedOut.onboarding')}>
          {(token) => <LazyRoute key={id} routeId={id} loader={loadOnboardingPage} props={{ token }} />}
        </AuthedPage>
      )
    default:
      return null
  }
}
