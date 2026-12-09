import { describe, expect, it } from 'vitest'

import { formatStatusLabel, statusBadgeVariant } from './status'

describe('formatStatusLabel', () => {
  it('maps known Indonesian domain enum codes to clean Title Case without underscores', () => {
    expect(formatStatusLabel('DALAM_PERBAIKAN')).toBe('Dalam Perbaikan')
    expect(formatStatusLabel('MENUNGGU_APPROVAL')).toBe('Menunggu Persetujuan')
    expect(formatStatusLabel('RUSAK_RINGAN')).toBe('Rusak Ringan')
    expect(formatStatusLabel('RUSAK_BERAT')).toBe('Rusak Berat')
    expect(formatStatusLabel('AKTIF')).toBe('Aktif')
    expect(formatStatusLabel('BAIK')).toBe('Baik')
    expect(formatStatusLabel('IDLE')).toBe('Idle')
    expect(formatStatusLabel('DIPINJAM')).toBe('Dipinjam')
    expect(formatStatusLabel('DIPESAN')).toBe('Dipesan')
    expect(formatStatusLabel('HILANG')).toBe('Hilang')
    expect(formatStatusLabel('DIHAPUSKAN')).toBe('Dihapuskan')
  })

  it('handles lowercase, mixed-case, whitespace, and unknown underscore codes without leaking underscores', () => {
    expect(formatStatusLabel('  dalam_perbaikan  ')).toBe('Dalam Perbaikan')
    expect(formatStatusLabel('rusak-berat')).toBe('Rusak Berat')
    expect(formatStatusLabel('CUSTOM_STATUS_BARU')).toBe('Custom Status Baru')
    expect(formatStatusLabel('CUSTOM_STATUS_BARU')).not.toContain('_')
    expect(formatStatusLabel('')).toBe('')
  })

  it('returns crisp English labels when locale is en', () => {
    expect(formatStatusLabel('AKTIF', 'en')).toBe('Active')
    expect(formatStatusLabel('DALAM_PERBAIKAN', 'en')).toBe('Under Repair')
    expect(formatStatusLabel('MENUNGGU_APPROVAL', 'en')).toBe('Pending Approval')
    expect(formatStatusLabel('RUSAK_RINGAN', 'en')).toBe('Minor Damage')
    expect(formatStatusLabel('RUSAK_BERAT', 'en')).toBe('Major Damage')
    expect(formatStatusLabel('BAIK', 'en')).toBe('Good')
    expect(formatStatusLabel('SELESAI', 'en')).toBe('Completed')
    expect(formatStatusLabel('DITUTUP', 'en')).toBe('Closed')
    expect(formatStatusLabel('DIPINJAM', 'en')).toBe('Checked Out')
    expect(formatStatusLabel('DIPESAN', 'en')).toBe('Ordered')
    expect(formatStatusLabel('IDLE', 'en')).toBe('Idle')
    expect(formatStatusLabel('HILANG', 'en')).toBe('Lost')
    expect(formatStatusLabel('DIHAPUSKAN', 'en')).toBe('Disposed')
    expect(formatStatusLabel('DARURAT', 'en')).toBe('Emergency')
    expect(formatStatusLabel('GUDANG', 'en')).toBe('Warehouse')
    expect(formatStatusLabel('GEDUNG', 'en')).toBe('Building')
    expect(formatStatusLabel('LANTAI', 'en')).toBe('Floor')
    expect(formatStatusLabel('RUANGAN', 'en')).toBe('Room')
    expect(formatStatusLabel('AREA', 'en')).toBe('Area')
  })
})

describe('statusBadgeVariant', () => {
  it('returns the expected semantic variant for domain status codes', () => {
    expect(statusBadgeVariant('AKTIF')).toBe('success')
    expect(statusBadgeVariant('BAIK')).toBe('success')
    expect(statusBadgeVariant('DALAM_PERBAIKAN')).toBe('warning')
    expect(statusBadgeVariant('MENUNGGU_APPROVAL')).toBe('warning')
    expect(statusBadgeVariant('RUSAK_RINGAN')).toBe('warning')
    expect(statusBadgeVariant('DIPESAN')).toBe('warning')
    expect(statusBadgeVariant('RUSAK_BERAT')).toBe('danger')
    expect(statusBadgeVariant('HILANG')).toBe('danger')
    expect(statusBadgeVariant('DIPINJAM')).toBe('info')
    expect(statusBadgeVariant('IDLE')).toBe('neutral')
    expect(statusBadgeVariant('DIHAPUSKAN')).toBe('neutral')
    expect(statusBadgeVariant('BARU')).toBe('accent')
  })

  it('falls back to neutral for unknown codes and normalizes casing', () => {
    expect(statusBadgeVariant('aktif')).toBe('success')
    expect(statusBadgeVariant('UNKNOWN_CODE')).toBe('neutral')
  })
})
