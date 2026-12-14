import {
  AlertTriangle,
  ArrowLeftRight,
  Boxes,
  Building2,
  CalendarClock,
  ClipboardCheck,
  ClipboardList,
  FileCheck2,
  FileSpreadsheet,
  LayoutDashboard,
  MapPin,
  Package,
  Rocket,
  ScanLine,
  Settings,
  ShieldCheck,
  Store,
  Tags,
  Trash2,
  UserRound,
  Users,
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
  /** Menu text (default Indonesian). */
  label: string
  /** Translation key for menu text. */
  labelKey: string
  /** Heading of the screen (top app bar on phones, default Indonesian). */
  title: string
  /** Translation key for screen heading. */
  titleKey: string
  /** Group in the sidebar and the menu sheet. Without it the route has no sidebar entry. */
  section?: Section
  icon?: LucideIcon
  access: Access
  /** The module is not built yet: the screen says so instead of inventing features. */
  placeholder?: boolean
}

// Permission codes come from the backend catalog (backend/internal/authz/catalog.go).
export const routes: readonly AppRoute[] = [
  { id: 'dashboard', path: '/', label: 'Dashboard', labelKey: 'route.dashboard.label', title: 'Beranda', titleKey: 'route.dashboard.title', section: 'main', icon: LayoutDashboard, access: 'public' },
  { id: 'assets', path: '/aset', prefix: true, label: 'Aset', labelKey: 'route.assets.label', title: 'Daftar aset', titleKey: 'route.assets.title', section: 'main', icon: Package, access: ['asset.read'] },
  { id: 'workRequests', path: '/laporan-kerusakan', label: 'Laporan kerusakan', labelKey: 'route.workRequests.label', title: 'Laporan kerusakan', titleKey: 'route.workRequests.title', section: 'main', icon: AlertTriangle, access: ['damage_report.create', 'wo.create', 'wo.read'] },
  { id: 'wo', path: '/wo', label: 'WO', labelKey: 'route.wo.label', title: 'Work order', titleKey: 'route.wo.title', section: 'main', icon: Wrench, access: ['wo.read', 'wo.create', 'wo.execute'] },
  { id: 'approval', path: '/approval', label: 'Approval', labelKey: 'route.approval.label', title: 'Approval', titleKey: 'route.approval.title', section: 'main', icon: FileCheck2, access: 'signed-in' },
  { id: 'stocktake', path: '/opname', label: 'Opname', labelKey: 'route.stocktake.label', title: 'Stock opname', titleKey: 'route.stocktake.title', section: 'main', icon: ClipboardCheck, access: ['stocktake.manage', 'stocktake.count'] },
  { id: 'stock', path: '/stok', label: 'Stok', labelKey: 'route.stock.label', title: 'Stok spare part', titleKey: 'route.stock.title', section: 'main', icon: Boxes, access: ['stock.move', 'stock.adjust', 'stock.adjust.request'], placeholder: true },
  { id: 'pm', path: '/jadwal-pm', label: 'Jadwal PM', labelKey: 'route.pm.label', title: 'Jadwal perawatan', titleKey: 'route.pm.title', section: 'main', icon: CalendarClock, access: ['pm.manage', 'wo.read'] },
  { id: 'transfers', path: '/mutasi', label: 'Mutasi aset', labelKey: 'route.transfers.label', title: 'Mutasi aset antar site', titleKey: 'route.transfers.title', section: 'main', icon: ArrowLeftRight, access: ['asset.transfer.request', 'asset.manage', 'asset.read'] },
  { id: 'disposals', path: '/disposal', label: 'Penghapusan aset', labelKey: 'route.disposals.label', title: 'Penghapusan aset (Disposal)', titleKey: 'route.disposals.title', section: 'main', icon: Trash2, access: ['asset.disposal.request', 'asset.manage', 'asset.read'] },

  { id: 'org', path: '/master/organisasi', label: 'Organisasi', labelKey: 'route.org.label', title: 'Organisasi', titleKey: 'route.org.title', section: 'settings', icon: Building2, access: ['org.read', 'org.manage'] },
  { id: 'locations', path: '/master/lokasi', label: 'Lokasi', labelKey: 'route.locations.label', title: 'Lokasi', titleKey: 'route.locations.title', section: 'settings', icon: MapPin, access: ['org.read', 'location.manage'] },
  { id: 'employees', path: '/master/pegawai', label: 'Pegawai', labelKey: 'route.employees.label', title: 'Pegawai', titleKey: 'route.employees.title', section: 'settings', icon: Users, access: ['masterdata.manage'] },
  { id: 'categories', path: '/master/kategori', label: 'Kategori aset', labelKey: 'route.categories.label', title: 'Kategori aset', titleKey: 'route.categories.title', section: 'settings', icon: Tags, access: ['asset.read', 'asset.manage', 'masterdata.manage'] },
  { id: 'vendors', path: '/master/vendor', label: 'Vendor', labelKey: 'route.vendors.label', title: 'Vendor', titleKey: 'route.vendors.title', section: 'settings', icon: Store, access: ['asset.read', 'wo.read', 'masterdata.manage'] },
  { id: 'jobTemplates', path: '/master/template-pekerjaan', label: 'Template pekerjaan', labelKey: 'route.jobTemplates.label', title: 'Template pekerjaan', titleKey: 'route.jobTemplates.title', section: 'settings', icon: ClipboardList, access: ['pm.manage', 'wo.create', 'wo.read'] },
  { id: 'imports', path: '/impor', label: 'Impor', labelKey: 'route.imports.label', title: 'Impor Excel / CSV', titleKey: 'route.imports.title', section: 'settings', icon: FileSpreadsheet, access: ['asset.manage', 'location.manage', 'masterdata.manage'] },
  { id: 'config', path: '/pengaturan/konfigurasi', label: 'Konfigurasi tenant', labelKey: 'route.config.label', title: 'Konfigurasi tenant', titleKey: 'route.config.title', section: 'settings', icon: Settings, access: ['tenant.settings.manage'] },
  { id: 'roles', path: '/pengaturan/role', label: 'Role & hak akses', labelKey: 'route.roles.label', title: 'Role & hak akses', titleKey: 'route.roles.title', section: 'settings', icon: ShieldCheck, access: ['role.manage'] },
  { id: 'approvalRules', path: '/pengaturan/approval', label: 'Aturan approval', labelKey: 'route.approvalRules.label', title: 'Aturan approval', titleKey: 'route.approvalRules.title', section: 'settings', icon: FileCheck2, access: ['approval_rule.manage'] },
  { id: 'onboarding', path: '/pengaturan/onboarding', label: 'Onboarding tenant', labelKey: 'route.onboarding.label', title: 'Onboarding tenant', titleKey: 'route.onboarding.title', section: 'settings', icon: Rocket, access: ['tenant.settings.manage', 'user.manage'] },

  // Reached from the bottom navigation on phones (ADR-0018).
  { id: 'scan', path: '/scan', label: 'Scan', labelKey: 'route.scan.label', title: 'Scan QR', titleKey: 'route.scan.title', icon: ScanLine, access: ['stocktake.count', 'stocktake.manage', 'asset.read'] },
  { id: 'tasks', path: '/tugas', label: 'Tugas', labelKey: 'route.tasks.label', title: 'Tugas saya', titleKey: 'route.tasks.title', icon: ClipboardList, access: 'signed-in' },
  { id: 'account', path: '/akun', label: 'Akun', labelKey: 'route.account.label', title: 'Akun', titleKey: 'route.account.title', icon: UserRound, access: 'public' },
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

