import { expect, test } from '@playwright/test'

import { mockApi, mockLogin, signIn } from './support.ts'

test('desktop shell: sidebar with groups, filtered by permission, and collapsible', async ({ page }) => {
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
  await expect(page.getByRole('button', { name: 'Pompa air utama', exact: true })).toBeVisible()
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

test('faceted filters: popover selection, active filter chip, and reset', async ({ page }) => {
  await mockLogin(page)
  await mockApi(page, { permissions: ['asset.read', 'asset.manage'] })
  await signIn(page, '/aset')
  await expect(page.getByRole('searchbox')).toBeVisible()

  await page.getByRole('button', { name: 'Status', exact: true }).first().click()
  await page.getByRole('checkbox', { name: 'Idle' }).click()
  await page.screenshot({ path: 'test-results/desktop-filter-popover.png' })
  await page.keyboard.press('Escape')

  await expect(page.getByRole('button', { name: /Hapus filter Status/i })).toBeVisible()
  await page.getByRole('button', { name: /Reset semua/i }).click()
  await expect(page.getByRole('button', { name: /Hapus filter Status/i })).toHaveCount(0)
})

test('a long form is its own page without duplicate index heading', async ({ page }) => {
  await mockLogin(page)
  await mockApi(page, { permissions: ['asset.read', 'asset.manage', 'masterdata.manage'] })
  await signIn(page, '/aset')
  await page.getByRole('button', { name: /Tambah aset/ }).click()
  await expect(page.getByRole('button', { name: /Kembali ke Daftar Aset/ })).toBeVisible()
  await expect(page.getByRole('heading', { level: 1, name: 'Tambah aset' })).toBeVisible()
  await expect(page.getByRole('heading', { level: 1, name: 'Daftar aset' })).toHaveCount(0)
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await page.screenshot({ path: 'test-results/desktop-asset-form-page.png' })
})

test('a short form is a dialog over the list', async ({ page }) => {
  await mockLogin(page)
  await mockApi(page, { permissions: ['asset.read', 'masterdata.manage'], tenantWide: ['masterdata.manage'] })
  await signIn(page, '/master/vendor')
  await page.getByRole('button', { name: /Tambah vendor/ }).click()
  const dialog = page.getByRole('dialog', { name: /Vendor baru/i })
  await expect(dialog).toBeVisible()
  await expect(page).toHaveURL(/\/master\/vendor$/)
  await page.screenshot({ path: 'test-results/desktop-vendor-dialog.png' })
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
})

test.describe('responsive breakpoint', () => {
  test.use({ viewport: { width: 640, height: 900 } })

  test('lists are cards below 768px, a table from 768px', async ({ page }) => {
    await mockLogin(page)
    await mockApi(page, { permissions: ['asset.read'] })
    await signIn(page, '/aset')
    await expect(page.getByRole('table')).toBeHidden()
    await expect(page.getByRole('button', { name: /Pompa air utama/ })).toBeVisible()
    await page.setViewportSize({ width: 1024, height: 800 })
    await expect(page.getByRole('table', { name: 'Daftar aset' })).toBeVisible()
  })
})
