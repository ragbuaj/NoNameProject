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
