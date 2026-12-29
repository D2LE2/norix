import { expect, test } from '@playwright/test'
import { ensureSessionToken, requireE2E, uiLogin } from './helpers'

const file = '**/assets/ProjectsPage-*.js'

test.describe('A part of the panel cannot be downloaded (#549)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  test.beforeEach(async ({ page, request }) => {
    await ensureSessionToken(request)
    await uiLogin(page)
    await expect(page.getByRole('navigation', { name: 'Main navigation' })).toBeVisible()
  })

  test('once: the page appears by itself', async ({ page }) => {
    // Not `times: 1`: removing the route while the page reloads can leave the reload waiting forever.
    let requests = 0
    await page.route(file, (route) => (++requests === 1 ? route.abort('connectionreset') : route.continue()))
    await page.goto('/projects')
    await expect(page.getByRole('button', { name: 'New project' })).toBeVisible()
  })

  test('always: a message, without a loop, and the rest of the panel works', async ({ page }) => {
    let requests = 0
    await page.route(file, (route) => { requests += 1; return route.abort('connectionreset') })
    await page.goto('/projects')
    await expect.poll(() => requests).toBeGreaterThan(1)
    await expect(page.getByRole('heading', { name: 'This page could not be loaded' })).toBeVisible()
    await page.waitForTimeout(2000)
    expect(requests).toBeLessThan(5)

    await page.getByRole('navigation', { name: 'Main navigation' }).getByRole('link', { name: 'Nodes' }).click()
    await expect(page.getByRole('heading', { name: 'Nodes', level: 1 })).toBeVisible()
  })
})
