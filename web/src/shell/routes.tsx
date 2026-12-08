import {
  Boxes,
  Building2,
  CalendarClock,
  ClipboardCheck,
  ClipboardList,
  FileCheck2,
  LayoutDashboard,
  Package,
  ScanLine,
  ShieldCheck,
  SlidersHorizontal,
  Tag,
  Truck,
  Upload,
  UserRound,
  Users,
  Warehouse,
  Wrench,
  type LucideIcon,
} from 'lucide-react'

import type { Access } from './permState'

// One list describes every screen: its address, its menu entry and who may
// see it. To add a menu entry or a page, add a row here (docs/shell-web.md).

export type Section = 'main' | 'settings'

export interface AppRoute {
  id: string
  /** Exact path; with `prefix` also every path below it. */
  path: string
  prefix?: boolean
  /** Menu text. */
  label: string
  /** Heading of the screen (top app bar on phones). */
  title: string
  /** Group in the sidebar and the menu sheet. Without it the route has no sidebar entry. */
  section?: Section
  icon?: LucideIcon
  access: Access
  /** The module is not built yet: the screen says so instead of inventing features. */
  placeholder?: boolean
}

// Permission codes come from the backend catalog (backend/internal/authz/catalog.go).
export const routes: readonly AppRoute[] = [
  { id: 'dashboard', path: '/', label: 'Dashboard', title: 'Beranda', section: 'main', icon: LayoutDashboard, access: 'public' },
  { id: 'assets', path: '/aset', prefix: true, label: 'Aset', title: 'Daftar aset', section: 'main', icon: Package, access: ['asset.read'] },
  { id: 'wo', path: '/wo', label: 'WO', title: 'Work order', section: 'main', icon: Wrench, access: ['wo.read', 'wo.create', 'wo.execute'], placeholder: true },
  { id: 'approval', path: '/approval', label: 'Approval', title: 'Approval', section: 'main', icon: FileCheck2, access: 'signed-in', placeholder: true },
  { id: 'stocktake', path: '/opname', label: 'Opname', title: 'Stock opname', section: 'main', icon: ClipboardCheck, access: ['stocktake.manage', 'stocktake.count'], placeholder: true },
  { id: 'stock', path: '/stok', label: 'Stok', title: 'Stok spare part', section: 'main', icon: Boxes, access: ['stock.move', 'stock.adjust', 'stock.adjust.request'], placeholder: true },
  { id: 'pm', path: '/jadwal-pm', label: 'Jadwal PM', title: 'Jadwal perawatan', section: 'main', icon: CalendarClock, access: ['pm.manage'], placeholder: true },

  { id: 'org', path: '/master/organisasi', label: 'Organisasi', title: 'Organisasi', section: 'settings', icon: Building2, access: ['org.read', 'org.manage'] },
  { id: 'locations', path: '/master/lokasi', label: 'Lokasi', title: 'Lokasi', section: 'settings', icon: Warehouse, access: ['org.read', 'location.manage'] },
  { id: 'employees', path: '/master/pegawai', label: 'Pegawai', title: 'Pegawai', section: 'settings', icon: Users, access: ['masterdata.manage'] },
  { id: 'categories', path: '/master/kategori', prefix: true, label: 'Kategori aset', title: 'Kategori aset', section: 'settings', icon: Tag, access: ['asset.read', 'asset.manage', 'masterdata.manage'] },
  { id: 'vendors', path: '/master/vendor', label: 'Vendor', title: 'Vendor', section: 'settings', icon: Truck, access: ['asset.read', 'wo.read', 'masterdata.manage'] },
  { id: 'imports', path: '/impor', label: 'Impor', title: 'Impor Excel / CSV', section: 'settings', icon: Upload, access: ['asset.manage', 'location.manage', 'masterdata.manage'] },
  { id: 'config', path: '/pengaturan/konfigurasi', label: 'Konfigurasi tenant', title: 'Konfigurasi tenant', section: 'settings', icon: SlidersHorizontal, access: ['tenant.settings.manage'] },
  { id: 'roles', path: '/pengaturan/role', prefix: true, label: 'Role & hak akses', title: 'Role & hak akses', section: 'settings', icon: ShieldCheck, access: ['role.manage'] },

  // Reached from the bottom navigation on phones (ADR-0018).
  { id: 'scan', path: '/scan', label: 'Scan', title: 'Scan QR', icon: ScanLine, access: ['asset.read'], placeholder: true },
  { id: 'tasks', path: '/tugas', label: 'Tugas', title: 'Tugas saya', icon: ClipboardList, access: 'signed-in', placeholder: true },
  { id: 'account', path: '/akun', label: 'Akun', title: 'Akun', icon: UserRound, access: 'public' },
]

export function matchRoute(path: string): AppRoute | undefined {
  return routes.find((r) => path === r.path || (r.prefix && path.startsWith(r.path + '/')))
}

export const routeById = (id: string): AppRoute => {
  const r = routes.find((x) => x.id === id)
  if (!r) throw new Error(`unknown route ${id}`)
  return r
}

/** Bottom navigation of the mobile shell: Beranda, Aset, Scan (middle), Tugas, Akun. */
export const mobileTabs: readonly AppRoute[] = ['dashboard', 'assets', 'scan', 'tasks', 'account'].map(routeById)

