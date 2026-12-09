import { act, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'

import { LocaleProvider } from '@/components/ui/language-toggle'

import {
  dictionaries,
  formatDateForLocale,
  formatNumberForLocale,
  pick,
  translate,
  useL,
  useT,
} from './index'

afterEach(() => {
  window.localStorage.clear()
})

describe('translate', () => {
  it('returns Indonesian and English strings for known keys', () => {
    expect(translate('id', 'common.save')).toBe('Simpan')
    expect(translate('en', 'common.save')).toBe('Save')
    expect(translate('id', 'common.notifications')).toBe('Notifikasi')
    expect(translate('en', 'common.notifications')).toBe('Notifications')
  })

  it('interpolates {name} placeholders and leaves unknown placeholders intact', () => {
    expect(translate('id', 'notifications.all', { count: 4 })).toBe('Semua (4)')
    expect(translate('en', 'notifications.all', { count: 4 })).toBe('All (4)')
    expect(
      translate('en', 'notifications.unreadAria', { label: 'Notifications', count: 3 })
    ).toBe('Notifications (3 unread)')
    expect(translate('en', 'notifications.all', {})).toBe('All ({count})')
  })

  it('falls back to Indonesian dictionary when missing in English, then to raw key', () => {
    dictionaries.id['test.idOnlyKey'] = 'Hanya Indonesia'
    try {
      expect(translate('en', 'test.idOnlyKey')).toBe('Hanya Indonesia')
    } finally {
      delete dictionaries.id['test.idOnlyKey']
    }
    expect(translate('en', 'nonexistent.key')).toBe('nonexistent.key')
    expect(translate('id', 'nonexistent.key')).toBe('nonexistent.key')
  })
})

describe('pick & formatters', () => {
  it('picks Indonesian or English inline text', () => {
    expect(pick('id', 'Simpan', 'Save')).toBe('Simpan')
    expect(pick('en', 'Simpan', 'Save')).toBe('Save')
  })

  it('formats dates and numbers per locale', () => {
    expect(formatDateForLocale('en', '2026-05-15')).toContain('2026')
    expect(formatDateForLocale('id', '2026-05-15')).toContain('2026')
    expect(formatDateForLocale('en', 'invalid-date')).toBe('')

    expect(formatNumberForLocale('en', 1234567)).toBe('1,234,567')
    expect(formatNumberForLocale('id', 1234567)).toBe('1.234.567')
  })
})

describe('useT and useL', () => {
  it('switches translations live between id and en via LocaleProvider', () => {
    const { result } = renderHook(
      () => ({
        i18n: useT(),
        pickInline: useL(),
      }),
      { wrapper: LocaleProvider }
    )

    expect(result.current.i18n.locale).toBe('id')
    expect(result.current.i18n.t('common.save')).toBe('Simpan')
    expect(result.current.i18n.l('Beranda', 'Home')).toBe('Beranda')
    expect(result.current.pickInline('Pengaturan', 'Settings')).toBe('Pengaturan')
    expect(result.current.i18n.formatNumber(1500)).toBe('1.500')

    act(() => {
      result.current.i18n.setLocale('en')
    })

    expect(result.current.i18n.locale).toBe('en')
    expect(result.current.i18n.t('common.save')).toBe('Save')
    expect(result.current.i18n.l('Beranda', 'Home')).toBe('Home')
    expect(result.current.pickInline('Pengaturan', 'Settings')).toBe('Settings')
    expect(result.current.i18n.formatNumber(1500)).toBe('1,500')
  })
})
