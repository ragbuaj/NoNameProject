import { expect, test } from '@playwright/test'

import { mockApi, mockLogin, signIn } from './support.ts'

// The service worker only works on the production build served here.
test.use({ serviceWorkers: 'allow' })

test('manifest is installable: standalone, valid icons', async ({ page, request }) => {
  await page.goto('/')
  const href = await page.locator('link[rel="manifest"]').getAttribute('href')
  const manifest = await (await request.get(href!)).json()
  expect(manifest.display).toBe('standalone')
  expect(manifest.start_url).toBe('/')
  expect(manifest.theme_color).toBeTruthy()
  const sizes = manifest.icons.map((i: { sizes: string }) => i.sizes)
  expect(sizes).toEqual(expect.arrayContaining(['192x192', '512x512']))
  expect(manifest.icons.some((i: { purpose: string }) => i.purpose === 'maskable')).toBe(true)
  for (const icon of manifest.icons) {
    const res = await request.get(icon.src)
    expect(res.status()).toBe(200)
    expect(res.headers()['content-type']).toBe('image/png')
  }
})

test('service worker keeps the app shell offline but never API data', async ({ page, context }) => {
  await mockLogin(page)
  await mockApi(page, { permissions: ['asset.read'] })
  await page.goto('/')
  await page.evaluate(() => navigator.serviceWorker.ready)
  // Reload so the page is controlled and its files pass through the worker.
  await page.reload()
  await page.evaluate(() => navigator.serviceWorker.ready)
  await signIn(page, '/aset')
  await expect(page.getByRole('button', { name: /Pompa air utama/ }).first()).toBeAttached()

  const cached = await page.evaluate(async () => {
    const urls: string[] = []
    for (const name of await caches.keys()) for (const r of await (await caches.open(name)).keys()) urls.push(new URL(r.url).pathname)
    return urls
  })
  expect(cached.length).toBeGreaterThan(0)
  expect(cached.filter((u) => u.startsWith('/api') || u.startsWith('/auth'))).toEqual([])

  // Offline: the shell still opens (data would not load, and the banner says so).
  await context.setOffline(true)
  await page.goto('/')
  await expect(page.getByText(/^Offline\./)).toBeVisible()
  await context.setOffline(false)
})

test('logout wipes the caches', async ({ page }) => {
  await mockLogin(page)
  await mockApi(page, { permissions: ['asset.read'] })
  await signIn(page)
  await page.evaluate(() => navigator.serviceWorker.ready)
  await page.evaluate(async () => (await caches.open('leftover')).put('/leftover', new Response('x')))
  await page.getByRole('navigation', { name: 'Navigasi bawah' }).getByRole('link', { name: 'Akun' }).click()
  await page.getByRole('button', { name: 'Keluar' }).click()
  await page.waitForURL('**/')
  const names = await page.evaluate(async () => caches.keys())
  expect(names).not.toContain('leftover')
})
