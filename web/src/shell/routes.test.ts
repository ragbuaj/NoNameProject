import { describe, expect, it } from 'vitest'

import { matchRoute } from './routes'

describe('matchRoute', () => {
  it('matches long-form sub-paths under assets, categories, and roles', () => {
    expect(matchRoute('/aset/baru')?.id).toBe('assets')
    expect(matchRoute('/aset/ast-123/ubah')?.id).toBe('assets')
    expect(matchRoute('/aset/ast-123/ubah')?.title).toBe('Daftar aset')

    expect(matchRoute('/master/kategori/baru')?.id).toBe('categories')
    expect(matchRoute('/master/kategori/cat-42')?.id).toBe('categories')
    expect(matchRoute('/master/kategori/cat-42')?.title).toBe('Kategori aset')

    expect(matchRoute('/pengaturan/role/baru')?.id).toBe('roles')
    expect(matchRoute('/pengaturan/role/role-99')?.id).toBe('roles')
    expect(matchRoute('/pengaturan/role/role-99')?.title).toBe('Role & hak akses')
  })

  it('returns undefined for unknown routes', () => {
    expect(matchRoute('/tidak-ada')).toBeUndefined()
    expect(matchRoute('/master/vendor/sub-yang-tidak-aktif')).toBeUndefined()
  })
})
