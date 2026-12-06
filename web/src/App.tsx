import { useEffect, useState, type MouseEvent } from 'react'
import { useAuth } from 'react-oidc-context'

import { AccountPanel } from '@/auth/AccountPanel'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { AssetsPage } from '@/assets/AssetsPage'
import { AccessPage } from '@/access/AccessPage'
import { CategoriesPage } from '@/categories/CategoriesPage'
import { OrganizationPage } from '@/org/OrganizationPage'
import { LocationsPage } from '@/locations/LocationsPage'
import { EmployeesPage } from '@/employees/EmployeesPage'
import { TenantConfigPage } from '@/tenantconfig/TenantConfigPage'
import { VendorsPage } from '@/vendors/VendorsPage'
import { ImportsPage } from '@/imports/ImportsPage'

type CheckState = 'loading' | 'up' | 'down'

interface Checks {
  backend: CheckState
  database: CheckState
}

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

// Pages are picked by path. There are eight so far, so a router library is
// not worth it yet.
const ASSETS_PATH = '/aset'
const ORG_PATH = '/master/organisasi'
const LOCATIONS_PATH = '/master/lokasi'
const EMPLOYEES_PATH = '/master/pegawai'
const CATEGORIES_PATH = '/master/kategori'
const VENDORS_PATH = '/master/vendor'
const IMPORT_PATH = '/impor'
const ACCESS_PATH = '/pengaturan/role'
const CONFIG_PATH = '/pengaturan/konfigurasi'

function usePath(): [string, (to: string) => void] {
  const [path, setPath] = useState(window.location.pathname)
  useEffect(() => {
    const onPop = () => setPath(window.location.pathname)
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [])
  const go = (to: string) => {
    if (to === window.location.pathname) return
    window.history.pushState({}, '', to)
    setPath(to)
  }
  return [path, go]
}

function NavLink({ to, current, go, children }: { to: string; current: boolean; go: (to: string) => void; children: string }) {
  const onClick = (e: MouseEvent<HTMLAnchorElement>) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return
    e.preventDefault()
    go(to)
  }
  return (
    <a
      href={to}
      onClick={onClick}
      aria-current={current ? 'page' : undefined}
      className="rounded-md px-3 py-2 text-sm hover:bg-muted aria-[current=page]:bg-accent aria-[current=page]:font-medium"
    >
      {children}
    </a>
  )
}

function Home() {
  const [checks, setChecks] = useState<Checks>({ backend: 'loading', database: 'loading' })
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

function Organization() {
  const auth = useAuth()
  const token = auth.user?.access_token
  return (
    <div className="space-y-4">
      <div>
        <p className="text-sm text-muted-foreground">Master data</p>
        <h1 className="text-2xl font-semibold">Organisasi</h1>
      </div>
      {token ? (
        <OrganizationPage token={token} />
      ) : (
        <p className="text-sm text-muted-foreground">Masuk dulu untuk mengelola perusahaan, site, dan departemen.</p>
      )}
    </div>
  )
}

function Locations() {
  const auth = useAuth()
  const token = auth.user?.access_token
  return (
    <div className="space-y-4">
      <div>
        <p className="text-sm text-muted-foreground">Master data</p>
        <h1 className="text-2xl font-semibold">Lokasi</h1>
      </div>
      {token ? (
        <LocationsPage token={token} />
      ) : (
        <p className="text-sm text-muted-foreground">Masuk dulu untuk mengelola lokasi.</p>
      )}
    </div>
  )
}

function Employees() {
  const auth = useAuth()
  const token = auth.user?.access_token
  return (
    <div className="space-y-4">
      <div>
        <p className="text-sm text-muted-foreground">Master data</p>
        <h1 className="text-2xl font-semibold">Pegawai</h1>
      </div>
      {token ? (
        <EmployeesPage token={token} />
      ) : (
        <p className="text-sm text-muted-foreground">Masuk dulu untuk mengelola pegawai.</p>
      )}
    </div>
  )
}

function Categories() {
  const auth = useAuth()
  const token = auth.user?.access_token
  return (
    <div className="space-y-4">
      <div>
        <p className="text-sm text-muted-foreground">Master data</p>
        <h1 className="text-2xl font-semibold">Kategori aset</h1>
      </div>
      {token ? (
        <CategoriesPage token={token} />
      ) : (
        <p className="text-sm text-muted-foreground">Masuk dulu untuk mengelola kategori aset.</p>
      )}
    </div>
  )
}

function Assets({ path, go }: { path: string; go: (to: string) => void }) {
  const auth = useAuth()
  const token = auth.user?.access_token
  const id = path.startsWith(ASSETS_PATH + '/') ? decodeURIComponent(path.slice(ASSETS_PATH.length + 1)) : null
  return (
    <div className="space-y-4">
      <div>
        <p className="text-sm text-muted-foreground">Aset</p>
        <h1 className="text-2xl font-semibold">Daftar aset</h1>
      </div>
      {token ? (
        <AssetsPage token={token} assetId={id} onOpen={(next) => go(next ? `${ASSETS_PATH}/${encodeURIComponent(next)}` : ASSETS_PATH)} />
      ) : (
        <p className="text-sm text-muted-foreground">Masuk dulu untuk melihat aset.</p>
      )}
    </div>
  )
}

function Vendors() {
  const auth = useAuth()
  const token = auth.user?.access_token
  return (
    <div className="space-y-4">
      <div>
        <p className="text-sm text-muted-foreground">Master data</p>
        <h1 className="text-2xl font-semibold">Vendor</h1>
      </div>
      {token ? (
        <VendorsPage token={token} />
      ) : (
        <p className="text-sm text-muted-foreground">Masuk dulu untuk melihat vendor.</p>
      )}
    </div>
  )
}

function Imports() {
  const auth = useAuth()
  const token = auth.user?.access_token
  return (
    <div className="space-y-4">
      <div>
        <p className="text-sm text-muted-foreground">Data</p>
        <h1 className="text-2xl font-semibold">Impor Excel / CSV</h1>
      </div>
      {token ? (
        <ImportsPage token={token} />
      ) : (
        <p className="text-sm text-muted-foreground">Masuk dulu untuk mengimpor data.</p>
      )}
    </div>
  )
}

function TenantConfig() {
  const auth = useAuth()
  const token = auth.user?.access_token
  return (
    <div className="space-y-4">
      <div>
        <p className="text-sm text-muted-foreground">Pengaturan</p>
        <h1 className="text-2xl font-semibold">Konfigurasi tenant</h1>
      </div>
      {token ? (
        <TenantConfigPage token={token} />
      ) : (
        <p className="text-sm text-muted-foreground">Masuk dulu untuk melihat konfigurasi tenant.</p>
      )}
    </div>
  )
}

function Access() {
  const auth = useAuth()
  const token = auth.user?.access_token
  return (
    <div className="space-y-4">
      <div>
        <p className="text-sm text-muted-foreground">Pengaturan</p>
        <h1 className="text-2xl font-semibold">Role & hak akses</h1>
      </div>
      {token ? (
        <AccessPage token={token} />
      ) : (
        <p className="text-sm text-muted-foreground">Masuk dulu untuk mengelola role dan penugasan.</p>
      )}
    </div>
  )
}

export default function App() {
  const [path, go] = usePath()
  const onAssets = path === ASSETS_PATH || path.startsWith(ASSETS_PATH + '/')
  const onOrg = path === ORG_PATH
  const onAccess = path === ACCESS_PATH
  const onLocations = path === LOCATIONS_PATH
  const onEmployees = path === EMPLOYEES_PATH
  const onCategories = path === CATEGORIES_PATH
  const onVendors = path === VENDORS_PATH
  const onImport = path === IMPORT_PATH
  const onConfig = path === CONFIG_PATH

  return (
    <div className="min-h-svh bg-muted/40">
      <header className="border-b bg-background">
        <div className="mx-auto flex max-w-7xl flex-wrap items-start justify-between gap-4 p-4">
          <nav aria-label="Menu utama" className="flex flex-wrap items-center gap-1">
            <span className="mr-3 font-semibold">NoNameProject</span>
            <NavLink to="/" current={!onAssets && !onOrg && !onLocations && !onAccess && !onEmployees && !onCategories && !onVendors && !onImport && !onConfig} go={go}>
              Beranda
            </NavLink>
            <NavLink to={ASSETS_PATH} current={onAssets} go={go}>
              Aset
            </NavLink>
            <NavLink to={ORG_PATH} current={onOrg} go={go}>
              Organisasi
            </NavLink>
            <NavLink to={LOCATIONS_PATH} current={onLocations} go={go}>
              Lokasi
            </NavLink>
            <NavLink to={EMPLOYEES_PATH} current={onEmployees} go={go}>
              Pegawai
            </NavLink>
            <NavLink to={CATEGORIES_PATH} current={onCategories} go={go}>
              Kategori aset
            </NavLink>
            <NavLink to={VENDORS_PATH} current={onVendors} go={go}>
              Vendor
            </NavLink>
            <NavLink to={IMPORT_PATH} current={onImport} go={go}>
              Impor
            </NavLink>
            <NavLink to={CONFIG_PATH} current={onConfig} go={go}>
              Konfigurasi tenant
            </NavLink>
            <NavLink to={ACCESS_PATH} current={onAccess} go={go}>
              Role & hak akses
            </NavLink>
          </nav>
          <section aria-labelledby="account-heading" className="w-56 space-y-2">
            <h2 id="account-heading" className="sr-only">
              Akun
            </h2>
            <AccountPanel />
          </section>
        </div>
      </header>
      <main className="mx-auto max-w-7xl p-4">{onAssets ? <Assets path={path} go={go} /> : onOrg ? <Organization /> : onLocations ? <Locations /> : onEmployees ? <Employees /> : onAccess ? <Access /> : onCategories ? <Categories /> : onVendors ? <Vendors /> : onImport ? <Imports /> : onConfig ? <TenantConfig /> : <Home />}</main>
    </div>
  )
}
