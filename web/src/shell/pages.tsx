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
import { ImportsPage } from '@/imports/ImportsPage'
import { LocationsPage } from '@/locations/LocationsPage'
import { OrganizationPage } from '@/org/OrganizationPage'
import { TenantConfigPage } from '@/tenantconfig/TenantConfigPage'
import { VendorsPage } from '@/vendors/VendorsPage'

import { useIsMobile } from './hooks'
import { MenuList } from './Nav'
import { Placeholder } from './Placeholder'
import { routeById } from './routes'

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

const label: Record<CheckState, string> = {
  loading: 'Memeriksa…',
  up: 'Aktif',
  down: 'Tidak terhubung',
}

function StatusBadge({ state }: { state: CheckState }) {
  const variant = state === 'up' ? 'default' : state === 'down' ? 'destructive' : 'secondary'
  return <Badge variant={variant}>{label[state]}</Badge>
}

function Home() {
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
    <div className="flex justify-center">
      <Card className="w-full max-w-md">
        <CardHeader>
          <CardTitle className="text-xl">NoNameProject</CardTitle>
          <CardDescription>Asset management · kerangka aplikasi</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <dl className="space-y-3">
            <div className="flex items-center justify-between">
              <dt className="text-sm text-muted-foreground">Backend</dt>
              <dd aria-live="polite" data-testid="status-backend">
                <StatusBadge state={checks.backend} />
              </dd>
            </div>
            <div className="flex items-center justify-between">
              <dt className="text-sm text-muted-foreground">Database</dt>
              <dd aria-live="polite" data-testid="status-database">
                <StatusBadge state={checks.database} />
              </dd>
            </div>
          </dl>
          <Button className="w-full" variant="outline" onClick={recheck}>
            Periksa ulang
          </Button>
        </CardContent>
      </Card>
    </div>
  )
}

/**
 * Heading of a screen plus the sign-in gate that every data page had on its
 * own. On phones the top app bar is the heading, so only a screen-reader
 * heading is left here.
 */
function AuthedPage({ kicker, heading, signedOut, children }: { kicker: string; heading: string; signedOut: string; children: (token: string) => ReactNode }) {
  const token = useAuth().user?.access_token
  const mobile = useIsMobile()
  return (
    <div className="space-y-4">
      {mobile ? (
        <h1 className="sr-only">{heading}</h1>
      ) : (
        <div>
          <p className="text-sm text-muted-foreground">{kicker}</p>
          <h1 className="text-2xl font-semibold">{heading}</h1>
        </div>
      )}
      {token ? children(token) : <p className="text-sm text-muted-foreground">{signedOut}</p>}
    </div>
  )
}

const ASSETS = '/aset'

function AccountScreen() {
  return (
    <div className="mx-auto max-w-md space-y-4">
      <h1 className="sr-only">Akun</h1>
      <Card>
        <CardContent>
          <AccountPanel />
        </CardContent>
      </Card>
      <MenuList heading="Menu lainnya" />
    </div>
  )
}

interface PageCtx {
  path: string
  go: (to: string) => void
}

/** The screen of each route id in routes.tsx. */
function render(id: string, { path, go }: PageCtx): ReactNode {
  const r = routeById(id)
  if (r.placeholder) return <Placeholder name={r.title} />
  switch (id) {
    case 'dashboard':
      return <Home />
    case 'account':
      return <AccountScreen />
    case 'assets': {
      const assetId = path.startsWith(ASSETS + '/') ? decodeURIComponent(path.slice(ASSETS.length + 1)) : null
      return (
        <AuthedPage kicker="Aset" heading="Daftar aset" signedOut="Masuk dulu untuk melihat aset.">
          {(token) => <AssetsPage token={token} assetId={assetId} onOpen={(next) => go(next ? `${ASSETS}/${encodeURIComponent(next)}` : ASSETS)} />}
        </AuthedPage>
      )
    }
    case 'org':
      return (
        <AuthedPage kicker="Master data" heading="Organisasi" signedOut="Masuk dulu untuk mengelola perusahaan, site, dan departemen.">
          {(token) => <OrganizationPage token={token} />}
        </AuthedPage>
      )
    case 'locations':
      return (
        <AuthedPage kicker="Master data" heading="Lokasi" signedOut="Masuk dulu untuk mengelola lokasi.">
          {(token) => <LocationsPage token={token} />}
        </AuthedPage>
      )
    case 'employees':
      return (
        <AuthedPage kicker="Master data" heading="Pegawai" signedOut="Masuk dulu untuk mengelola pegawai.">
          {(token) => <EmployeesPage token={token} />}
        </AuthedPage>
      )
    case 'categories':
      return (
        <AuthedPage kicker="Master data" heading="Kategori aset" signedOut="Masuk dulu untuk mengelola kategori aset.">
          {(token) => <CategoriesPage token={token} />}
        </AuthedPage>
      )
    case 'vendors':
      return (
        <AuthedPage kicker="Master data" heading="Vendor" signedOut="Masuk dulu untuk melihat vendor.">
          {(token) => <VendorsPage token={token} />}
        </AuthedPage>
      )
    case 'imports':
      return (
        <AuthedPage kicker="Data" heading="Impor Excel / CSV" signedOut="Masuk dulu untuk mengimpor data.">
          {(token) => <ImportsPage token={token} />}
        </AuthedPage>
      )
    case 'config':
      return (
        <AuthedPage kicker="Pengaturan" heading="Konfigurasi tenant" signedOut="Masuk dulu untuk melihat konfigurasi tenant.">
          {(token) => <TenantConfigPage token={token} />}
        </AuthedPage>
      )
    case 'roles':
      return (
        <AuthedPage kicker="Pengaturan" heading="Role & hak akses" signedOut="Masuk dulu untuk mengelola role dan penugasan.">
          {(token) => <AccessPage token={token} />}
        </AuthedPage>
      )
    default:
      return null
  }
}

/** Renders the screen of route `id`. */
export function Page({ id, path, go }: PageCtx & { id: string }) {
  return <>{render(id, { path, go })}</>
}
