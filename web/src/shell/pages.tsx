import type { ReactNode } from 'react'
import { useAuth } from 'react-oidc-context'

import { AccessPage } from '@/access/AccessPage'
import { AssetsPage } from '@/assets/AssetsPage'
import { AccountPanel } from '@/auth/AccountPanel'
import { CategoriesPage } from '@/categories/CategoriesPage'
import { Card, CardContent } from '@/components/ui/card'
import { EmployeesPage } from '@/employees/EmployeesPage'
import { ImportsPage } from '@/imports/ImportsPage'
import { LocationsPage } from '@/locations/LocationsPage'
import { OrganizationPage } from '@/org/OrganizationPage'
import { TenantConfigPage } from '@/tenantconfig/TenantConfigPage'
import { VendorsPage } from '@/vendors/VendorsPage'

import { DashboardPage } from './DashboardPage'
import { useIsMobile } from './hooks'
import { MenuList } from './Nav'
import { Placeholder } from './Placeholder'
import { useRouter } from './routerContext'
import { routeById } from './routes'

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

function safeDecode(segment: string): string | null {
  try {
    return decodeURIComponent(segment)
  } catch {
    return null
  }
}

interface PageCtx {
  path: string
  search: string
  go: (to: string) => void
}

/** The screen of each route id in routes.tsx. */
function render(id: string, { path, search, go }: PageCtx): ReactNode {
  const r = routeById(id)
  if (r.placeholder) return <Placeholder name={r.title} />
  switch (id) {
    case 'dashboard':
      return <DashboardPage />
    case 'account':
      return <AccountScreen />
    case 'assets': {
      const assetId = path.startsWith(ASSETS + '/') ? safeDecode(path.slice(ASSETS.length + 1)) : null
      const initialQuery = new URLSearchParams(search).get('q') ?? ''
      return (
        <AuthedPage kicker="Aset" heading="Daftar aset" signedOut="Masuk dulu untuk melihat aset.">
          {(token) => (
            <AssetsPage
              token={token}
              assetId={assetId}
              initialQuery={initialQuery}
              onOpen={(next) => go(next ? `${ASSETS}/${encodeURIComponent(next)}` : ASSETS)}
            />
          )}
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
export function Page({ id, path, go }: Omit<PageCtx, 'search'> & { id: string }) {
  const { search } = useRouter()
  return <>{render(id, { path, search, go })}</>
}
