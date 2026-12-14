import { expect, test } from '@playwright/test'

import { mockApi, mockLogin, signIn } from './support.ts'

test.beforeEach(async ({ page }) => {
  await mockLogin(page)
  await mockApi(page, { permissions: ['asset.read', 'wo.read'] })
})

test('phone shell: bottom navigation with Scan in the middle, no sidebar', async ({ page }) => {
  await signIn(page)
  const bottom = page.getByRole('navigation', { name: 'Navigasi bawah' })
  await expect(bottom.getByRole('link')).toHaveCount(5)
  const labels = await bottom.getByRole('link').evaluateAll((els) => els.map((e) => e.getAttribute('aria-label')))
  expect(labels).toEqual(['Beranda', 'Aset', 'Scan', 'Tugas', 'Akun'])
  await expect(page.getByRole('navigation', { name: 'Menu utama' })).toHaveCount(0)
  await page.screenshot({ path: 'test-results/mobile-home.png' })
})

test('touch targets are at least 44x44 and the page does not scroll sideways', async ({ page }) => {
  await signIn(page)
  const targets = page.getByRole('navigation', { name: 'Navigasi bawah' }).getByRole('link').or(page.getByRole('button', { name: 'Menu' }))
  for (const el of await targets.all()) {
    const box = await el.boundingBox()
    expect(box!.width).toBeGreaterThanOrEqual(44)
    expect(box!.height).toBeGreaterThanOrEqual(44)
  }
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow).toBeLessThanOrEqual(0)
})

test('asset list is cards, not a table, and fields use 16px text', async ({ page }) => {
  await signIn(page)
  await page.getByRole('navigation', { name: 'Navigasi bawah' }).getByRole('link', { name: 'Aset', exact: true }).click()
  await expect(page).toHaveURL(/\/aset$/)
  await expect(page.getByRole('button', { name: /Pompa air utama/ })).toBeVisible()
  await expect(page.getByRole('table')).toBeHidden()
  const search = page.getByRole('searchbox').or(page.locator('input[type="search"], input[type="text"]').first())
  const size = await search.first().evaluate((e) => parseFloat(getComputedStyle(e).fontSize))
  expect(size).toBeGreaterThanOrEqual(16)
  await page.screenshot({ path: 'test-results/mobile-assets.png' })
})

test('menu opens as a bottom sheet kept in the address; Back closes it', async ({ page }) => {
  await signIn(page)
  await page.getByRole('button', { name: 'Menu' }).click()
  await expect(page).toHaveURL(/sheet=menu/)
  const sheet = page.getByRole('dialog', { name: 'Menu' })
  await expect(sheet.getByRole('link', { name: 'WO' })).toBeVisible()
  await page.screenshot({ path: 'test-results/mobile-sheet.png' })
  await page.goBack()
  await expect(sheet).toBeHidden()
  await expect(page).not.toHaveURL(/sheet=/)
})

test('menu opens /stok with Back button, and Scan is one tap away with no Back button', async ({ page }) => {
  await mockApi(page, { permissions: ['asset.read', 'wo.read', 'stocktake.count', 'stock.move'] })
  await signIn(page)
  await page.getByRole('button', { name: 'Menu' }).click()
  await page.getByRole('dialog', { name: 'Menu' }).getByRole('link', { name: 'Stok' }).click()
  await expect(page).toHaveURL(/\/stok$/)
  await expect(page.getByRole('heading', { name: 'Stok spare part' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Kembali' })).toBeVisible()
  await page.getByRole('navigation', { name: 'Navigasi bawah' }).getByRole('link', { name: 'Scan' }).click()
  await expect(page).toHaveURL(/\/scan$/)
  // Inner screens get a back button; tab roots do not.
  await expect(page.getByRole('button', { name: 'Kembali' })).toHaveCount(0)
  await page.screenshot({ path: 'test-results/mobile-stock.png' })
})

test('shows an offline banner and removes it when the network is back', async ({ page, context }) => {
  await signIn(page)
  await context.setOffline(true)
  await expect(page.getByText(/^Offline\./)).toBeVisible()
  await context.setOffline(false)
  await expect(page.getByText(/^Offline\./)).toBeHidden()
})

test('menus follow the permissions of the user', async ({ page }) => {
  await signIn(page)
  await page.getByRole('button', { name: 'Menu' }).click()
  const sheet = page.getByRole('dialog', { name: 'Menu' })
  await expect(sheet.getByRole('link', { name: 'WO' })).toBeVisible()
  await expect(sheet.getByRole('link', { name: 'Role & hak akses' })).toHaveCount(0)
  await expect(sheet.getByRole('link', { name: 'Stok' })).toHaveCount(0)
})

test('faceted filter popover works on mobile without sideways scroll', async ({ page }) => {
  await signIn(page, '/aset')
  await page.getByRole('button', { name: /^Status/ }).click()
  await page.getByRole('checkbox', { name: 'Idle' }).click()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('button', { name: /Hapus filter Status/i })).toBeVisible()
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow).toBeLessThanOrEqual(0)
})

test('a short form opens as a dialog modal on mobile', async ({ page }) => {
  await mockApi(page, { permissions: ['asset.read', 'masterdata.manage'], tenantWide: ['masterdata.manage'] })
  await signIn(page, '/master/vendor')
  await page.getByRole('button', { name: /Tambah vendor/ }).click()
  const dialog = page.getByRole('dialog', { name: /Vendor baru/i })
  await expect(dialog).toBeVisible()
  await page.screenshot({ path: 'test-results/mobile-vendor-dialog.png' })
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
})

test('a long form is its own page, without sideways scroll', async ({ page }) => {
  await mockApi(page, { permissions: ['asset.read', 'asset.manage', 'masterdata.manage'] })
  await signIn(page, '/aset')
  await page.getByRole('button', { name: /Tambah aset/ }).click()
  await expect(page.getByRole('button', { name: /Kembali ke Daftar Aset/ })).toBeVisible()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow).toBeLessThanOrEqual(0)
})
