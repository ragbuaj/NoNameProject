import { expect, test } from '@playwright/test'

import { mockApi, mockLogin, signIn } from './support.ts'

test('desktop shell: sidebar with groups, filtered by permission', async ({ page }) => {
  await mockLogin(page)
  await mockApi(page, { permissions: ['asset.read', 'role.manage'] })
  await signIn(page)
  const nav = page.getByRole('navigation', { name: 'Menu utama' })
  await expect(nav.getByRole('link', { name: 'Dashboard' })).toHaveAttribute('aria-current', 'page')
  await expect(nav.getByRole('link', { name: 'Aset', exact: true })).toBeVisible()
  await expect(nav.getByRole('link', { name: 'Role & hak akses' })).toBeVisible()
  await expect(nav.getByRole('link', { name: 'Stok' })).toHaveCount(0)
  await expect(page.getByRole('navigation', { name: 'Navigasi bawah' })).toHaveCount(0)
  await page.screenshot({ path: 'test-results/desktop-home.png' })

  await nav.getByRole('link', { name: 'Aset', exact: true }).click()
  await expect(page.getByRole('table', { name: 'Daftar aset' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Pompa air utama' })).toBeVisible()
  await page.screenshot({ path: 'test-results/desktop-assets.png' })
})

test('keyboard focus is visible on menu links', async ({ page }) => {
  await mockLogin(page)
  await mockApi(page, { permissions: ['asset.read'] })
  await page.goto('/')
  await page.keyboard.press('Tab') // skip link
  await page.keyboard.press('Tab')
  const focused = page.locator(':focus')
  await expect(focused).toBeVisible()
  const ring = await focused.evaluate((e) => getComputedStyle(e).boxShadow + getComputedStyle(e).outlineStyle)
  expect(ring).not.toBe('nonenone')
})

test('filters live in a side drawer: only search shows, badge counts active filters, chips and reset', async ({ page }) => {
  await mockLogin(page)
  await mockApi(page, { permissions: ['asset.read', 'asset.manage'] })
  await signIn(page, '/aset')
  await expect(page.getByRole('searchbox', { name: 'Cari kode atau nama' })).toBeVisible()
  await expect(page.getByLabel('Status', { exact: true })).toHaveCount(0)

  await page.getByRole('button', { name: /Filter/ }).click()
  const drawer = page.getByRole('dialog', { name: 'Filter' })
  await expect(drawer).toBeVisible()
  const box = await drawer.boundingBox()
  expect(box!.x + box!.width).toBeGreaterThan(1270) // docked to the right edge
  await drawer.getByLabel('Status').selectOption('IDLE')
  await page.screenshot({ path: 'test-results/desktop-filter-drawer.png' })
  await drawer.getByRole('button', { name: 'Selesai' }).click()

  await expect(page.getByLabel('1 filter aktif')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Hapus filter Status: Idle' })).toBeVisible()
  await page.getByRole('button', { name: 'Reset filter' }).click()
  await expect(page.getByLabel('1 filter aktif')).toHaveCount(0)
})

test('a long form is its own page (/aset/baru)', async ({ page }) => {
  await mockLogin(page)
  await mockApi(page, { permissions: ['asset.read', 'asset.manage', 'masterdata.manage'] })
  await signIn(page, '/aset')
  await page.getByRole('button', { name: /Tambah aset/ }).click()
  await expect(page).toHaveURL(/\/aset\/baru$/)
  await expect(page.getByRole('button', { name: /Kembali ke daftar/ })).toBeVisible()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await page.screenshot({ path: 'test-results/desktop-asset-form-page.png' })
})

test('a short form is a dialog over the list', async ({ page }) => {
  await mockLogin(page)
  await mockApi(page, { permissions: ['asset.read', 'masterdata.manage'], tenantWide: ['masterdata.manage'] })
  await signIn(page, '/master/vendor')
  await page.getByRole('button', { name: /Tambah vendor/ }).click()
  const dialog = page.getByRole('dialog', { name: 'Vendor baru' })
  await expect(dialog).toBeVisible()
  await expect(page).toHaveURL(/\/master\/vendor$/)
  await page.screenshot({ path: 'test-results/desktop-vendor-dialog.png' })
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
})

test.describe('tablet width', () => {
  test.use({ viewport: { width: 820, height: 1180 } })

  test('lists are cards below 1024px, a table from 1024px', async ({ page }) => {
    await mockLogin(page)
    await mockApi(page, { permissions: ['asset.read'] })
    await signIn(page, '/aset')
    await expect(page.getByRole('table')).toHaveCount(0)
    await expect(page.getByRole('list', { name: 'Daftar aset' }).getByRole('listitem')).toHaveCount(2)
    await page.screenshot({ path: 'test-results/tablet-assets.png' })
    await page.setViewportSize({ width: 1024, height: 800 })
    await expect(page.getByRole('table', { name: 'Daftar aset' })).toBeVisible()
  })
})
