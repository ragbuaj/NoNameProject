import type { ReactNode } from 'react'
import { useAuth } from 'react-oidc-context'

import { AccessPage } from '@/access/AccessPage'
import { AssetsPage, type AssetViewMode } from '@/assets/AssetsPage'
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
import { MenuList } from './Nav'
import { Placeholder } from './Placeholder'
import { useRouter } from './routerContext'
import { routeById } from './routes'

/** Sign-in gate shared by data screens; each page renders its own PageHeader. */
function AuthedPage({ signedOut, children }: { signedOut: string; children: (token: string) => ReactNode }) {
  const token = useAuth().user?.access_token
  return token ? <>{children(token)}</> : <p className="text-sm text-ink-secondary">{signedOut}</p>
}

const ASSETS = '/aset'
const CATEGORIES = '/master/kategori'
const ROLES = '/pengaturan/role'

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
      const sub = path.startsWith(ASSETS + '/') ? path.slice(ASSETS.length + 1) : ''
      const parts = sub ? sub.split('/').filter(Boolean) : []
      let mode: AssetViewMode = 'list'
      let assetId: string | null = null
      if (parts.length === 1 && parts[0] === 'baru') {
        mode = 'create'
      } else if (parts.length === 2 && parts[1] === 'ubah') {
        assetId = safeDecode(parts[0])
        mode = assetId ? 'edit' : 'list'
      } else if (parts.length >= 1) {
        assetId = safeDecode(parts[0])
        mode = assetId ? 'detail' : 'list'
      }
      const initialQuery = new URLSearchParams(search).get('q') ?? ''
      return (
        <AuthedPage signedOut="Masuk dulu untuk melihat aset.">
          {(token) => (
            <AssetsPage
              token={token}
              mode={mode}
              assetId={assetId}
              initialQuery={initialQuery}
              onNavigate={go}
            />
          )}
        </AuthedPage>
      )
    }
    case 'org':
      return (
        <AuthedPage signedOut="Masuk dulu untuk mengelola perusahaan, site, dan departemen.">
          {(token) => <OrganizationPage token={token} />}
        </AuthedPage>
      )
    case 'locations':
      return (
        <AuthedPage signedOut="Masuk dulu untuk mengelola lokasi.">
          {(token) => <LocationsPage token={token} />}
        </AuthedPage>
      )
    case 'employees':
      return (
        <AuthedPage signedOut="Masuk dulu untuk mengelola pegawai.">
          {(token) => <EmployeesPage token={token} />}
        </AuthedPage>
      )
    case 'categories': {
      const rawSeg = path.startsWith(CATEGORIES + '/') ? path.slice(CATEGORIES.length + 1).split('/').filter(Boolean)[0] : undefined
      const segment = rawSeg ? safeDecode(rawSeg) : null
      const formTarget = segment === 'baru' ? 'new' : segment
      return (
        <AuthedPage signedOut="Masuk dulu untuk mengelola kategori aset.">
          {(token) => (
            <CategoriesPage
              token={token}
              formTarget={formTarget}
              onNavigate={(next) =>
                go(next === 'new' ? `${CATEGORIES}/baru` : next ? `${CATEGORIES}/${encodeURIComponent(next)}` : CATEGORIES)
              }
            />
          )}
        </AuthedPage>
      )
    }
    case 'vendors':
      return (
        <AuthedPage signedOut="Masuk dulu untuk melihat vendor.">
          {(token) => <VendorsPage token={token} />}
        </AuthedPage>
      )
    case 'imports':
      return (
        <AuthedPage signedOut="Masuk dulu untuk mengimpor data.">
          {(token) => <ImportsPage token={token} />}
        </AuthedPage>
      )
    case 'config':
      return (
        <AuthedPage signedOut="Masuk dulu untuk melihat konfigurasi tenant.">
          {(token) => <TenantConfigPage token={token} />}
        </AuthedPage>
      )
    case 'roles': {
      const rawSeg = path.startsWith(ROLES + '/') ? path.slice(ROLES.length + 1).split('/').filter(Boolean)[0] : undefined
      const segment = rawSeg ? safeDecode(rawSeg) : null
      const roleTarget = segment === 'baru' ? 'new' : segment
      return (
        <AuthedPage signedOut="Masuk dulu untuk mengelola role dan penugasan.">
          {(token) => (
            <AccessPage
              token={token}
              roleTarget={roleTarget}
              onNavigate={(next) =>
                go(next === 'new' ? `${ROLES}/baru` : next ? `${ROLES}/${encodeURIComponent(next)}` : ROLES)
              }
            />
          )}
        </AuthedPage>
      )
    }
    default:
      return null
  }
}

/** Renders the screen of route `id`. */
export function Page({ id, path, go }: Omit<PageCtx, 'search'> & { id: string }) {
  const { search } = useRouter()
  return <>{render(id, { path, search, go })}</>
}
