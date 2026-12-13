import type { Locale } from '@/components/ui/language-toggle'

export type StatusBadgeVariant =
  | 'success'
  | 'warning'
  | 'danger'
  | 'info'
  | 'neutral'
  | 'accent'

const LABEL_MAP_ID: Record<string, string> = {
  AKTIF: 'Aktif',
  NONAKTIF: 'Nonaktif',
  TIDAK_AKTIF: 'Tidak Aktif',
  BAIK: 'Baik',
  GOOD: 'Baik',
  IDLE: 'Idle',
  TERSEDIA: 'Tersedia',
  AVAILABLE: 'Tersedia',
  DIPINJAM: 'Dipinjam',
  CHECKED_OUT: 'Dipinjam',
  DIPAKAI: 'Dipakai',
  DIGUNAKAN: 'Digunakan',
  IN_USE: 'Digunakan',
  DIPESAN: 'Dipesan',
  ORDERED: 'Dipesan',
  DALAM_PERBAIKAN: 'Dalam Perbaikan',
  UNDER_REPAIR: 'Dalam Perbaikan',
  DALAM_PROSES: 'Dalam Proses',
  IN_PROGRESS: 'Dalam Proses',
  MENUNGGU_APPROVAL: 'Menunggu Persetujuan',
  MENUNGGU_PERSETUJUAN: 'Menunggu Persetujuan',
  PENDING_APPROVAL: 'Menunggu Persetujuan',
  RUSAK_RINGAN: 'Rusak Ringan',
  MINOR_DAMAGE: 'Rusak Ringan',
  RUSAK_BERAT: 'Rusak Berat',
  MAJOR_DAMAGE: 'Rusak Berat',
  RUSAK: 'Rusak',
  DAMAGED: 'Rusak',
  HILANG: 'Hilang',
  DIHAPUSKAN: 'Dihapuskan',
  DISETUJUI: 'Disetujui',
  DITOLAK: 'Ditolak',
  SELESAI: 'Selesai',
  COMPLETED: 'Selesai',
  DITUTUP: 'Ditutup',
  CLOSED: 'Ditutup',
  TERBUKA: 'Terbuka',
  OPEN: 'Terbuka',
  DIBATALKAN: 'Dibatalkan',
  CANCELLED: 'Dibatalkan',
  CANCELED: 'Dibatalkan',
  TERLAMBAT: 'Terlambat',
  OVERDUE: 'Terlambat',
  JATUH_TEMPO: 'Jatuh Tempo',
  PERLU_KALIBRASI: 'Perlu Kalibrasi',
  BARU: 'Baru',
  NEW: 'Baru',
  DRAFT: 'Draf',
  ARSIP: 'Arsip',
  ARCHIVED: 'Arsip',
  MUTASI: 'Mutasi',
  TRANSFER: 'Mutasi',
  DARURAT: 'Darurat',
  EMERGENCY: 'Darurat',
  GUDANG: 'Gudang',
  WAREHOUSE: 'Gudang',
  GEDUNG: 'Gedung',
  BUILDING: 'Gedung',
  LANTAI: 'Lantai',
  FLOOR: 'Lantai',
  RUANGAN: 'Ruangan',
  ROOM: 'Ruangan',
  AREA: 'Area',
  ACTIVE: 'Aktif',
  INACTIVE: 'Nonaktif',
  PENDING: 'Menunggu',
  APPROVED: 'Disetujui',
  REJECTED: 'Ditolak',
  IN_REPAIR: 'Dalam Perbaikan',
  DISPOSED: 'Dihapuskan',
  LOST: 'Hilang',
  BORROWED: 'Dipinjam',
  RESERVED: 'Dipesan',
}

const LABEL_MAP_EN: Record<string, string> = {
  AKTIF: 'Active',
  ACTIVE: 'Active',
  NONAKTIF: 'Inactive',
  TIDAK_AKTIF: 'Inactive',
  INACTIVE: 'Inactive',
  BAIK: 'Good',
  GOOD: 'Good',
  IDLE: 'Idle',
  TERSEDIA: 'Available',
  AVAILABLE: 'Available',
  DIPINJAM: 'Checked Out',
  BORROWED: 'Checked Out',
  CHECKED_OUT: 'Checked Out',
  DIPAKAI: 'In Use',
  DIGUNAKAN: 'In Use',
  IN_USE: 'In Use',
  DIPESAN: 'Ordered',
  RESERVED: 'Ordered',
  ORDERED: 'Ordered',
  DALAM_PERBAIKAN: 'Under Repair',
  IN_REPAIR: 'Under Repair',
  UNDER_REPAIR: 'Under Repair',
  DALAM_PROSES: 'In Progress',
  IN_PROGRESS: 'In Progress',
  MENUNGGU_APPROVAL: 'Pending Approval',
  MENUNGGU_PERSETUJUAN: 'Pending Approval',
  PENDING_APPROVAL: 'Pending Approval',
  PENDING: 'Pending',
  RUSAK_RINGAN: 'Minor Damage',
  MINOR_DAMAGE: 'Minor Damage',
  RUSAK_BERAT: 'Major Damage',
  MAJOR_DAMAGE: 'Major Damage',
  RUSAK: 'Damaged',
  DAMAGED: 'Damaged',
  HILANG: 'Lost',
  LOST: 'Lost',
  DIHAPUSKAN: 'Disposed',
  DISPOSED: 'Disposed',
  DISETUJUI: 'Approved',
  APPROVED: 'Approved',
  DITOLAK: 'Rejected',
  REJECTED: 'Rejected',
  SELESAI: 'Completed',
  COMPLETED: 'Completed',
  DITUTUP: 'Closed',
  CLOSED: 'Closed',
  TERBUKA: 'Open',
  OPEN: 'Open',
  DIBATALKAN: 'Cancelled',
  CANCELLED: 'Cancelled',
  CANCELED: 'Cancelled',
  TERLAMBAT: 'Overdue',
  OVERDUE: 'Overdue',
  JATUH_TEMPO: 'Due',
  PERLU_KALIBRASI: 'Needs Calibration',
  BARU: 'New',
  NEW: 'New',
  DRAFT: 'Draft',
  ARSIP: 'Archived',
  ARCHIVED: 'Archived',
  MUTASI: 'Transfer',
  TRANSFER: 'Transfer',
  DARURAT: 'Emergency',
  EMERGENCY: 'Emergency',
  GUDANG: 'Warehouse',
  WAREHOUSE: 'Warehouse',
  GEDUNG: 'Building',
  BUILDING: 'Building',
  LANTAI: 'Floor',
  FLOOR: 'Floor',
  RUANGAN: 'Room',
  ROOM: 'Room',
  AREA: 'Area',
}

const VARIANT_MAP: Record<string, StatusBadgeVariant> = {
  // Success
  AKTIF: 'success',
  ACTIVE: 'success',
  BAIK: 'success',
  TERSEDIA: 'success',
  SELESAI: 'success',
  DISETUJUI: 'success',
  APPROVED: 'success',
  NORMAL: 'success',
  OK: 'success',

  // Warning
  DALAM_PERBAIKAN: 'warning',
  IN_REPAIR: 'warning',
  MENUNGGU_APPROVAL: 'warning',
  MENUNGGU_PERSETUJUAN: 'warning',
  PENDING: 'warning',
  WAITING: 'warning',
  RUSAK_RINGAN: 'warning',
  PERLU_KALIBRASI: 'warning',
  DIPESAN: 'warning',
  RESERVED: 'warning',
  DALAM_PROSES: 'warning',
  JATUH_TEMPO: 'warning',

  // Danger
  RUSAK_BERAT: 'danger',
  RUSAK: 'danger',
  HILANG: 'danger',
  LOST: 'danger',
  DITOLAK: 'danger',
  REJECTED: 'danger',
  TERLAMBAT: 'danger',
  OVERDUE: 'danger',
  KRITIS: 'danger',
  EXPIRED: 'danger',

  // Info
  DIPINJAM: 'info',
  BORROWED: 'info',
  DIPAKAI: 'info',
  DIGUNAKAN: 'info',
  IN_USE: 'info',
  ASSIGNED: 'info',
  MUTASI: 'info',
  TRANSFER: 'info',

  // Neutral
  IDLE: 'neutral',
  DIHAPUSKAN: 'neutral',
  DISPOSED: 'neutral',
  NONAKTIF: 'neutral',
  TIDAK_AKTIF: 'neutral',
  INACTIVE: 'neutral',
  DIBATALKAN: 'neutral',
  ARSIP: 'neutral',
  DRAFT: 'neutral',

  // Accent
  BARU: 'accent',
  NEW: 'accent',
  UTAMA: 'accent',
  PRIMARY: 'accent',
}

function normalizeKey(code: string): string {
  return code
    .trim()
    .replace(/[\s-]+/g, '_')
    .toUpperCase()
}

/**
 * Converts a raw enum or status code (e.g. `DALAM_PERBAIKAN`, `MENUNGGU_APPROVAL`)
 * into clean localized Title Case with spaces and no underscores.
 */
export function formatStatusLabel(code: string, locale: Locale = 'id'): string {
  const trimmed = code.trim()
  if (!trimmed) return ''

  const key = normalizeKey(trimmed)
  const labelMap = locale === 'en' ? LABEL_MAP_EN : LABEL_MAP_ID
  const mapped = labelMap[key]
  if (mapped) return mapped

  return key
    .split('_')
    .filter(Boolean)
    .map((word) => word.charAt(0) + word.slice(1).toLowerCase())
    .join(' ')
}

/**
 * Returns the semantic Badge variant matching a raw status or condition code.
 */
export function statusBadgeVariant(code: string): StatusBadgeVariant {
  const key = normalizeKey(code)
  return VARIANT_MAP[key] ?? 'neutral'
}
