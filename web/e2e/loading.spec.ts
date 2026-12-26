import { expect, test } from '@playwright/test'
import { ensureSessionToken, requireE2E, uiLogin } from './helpers'

test.describe('Loading and errors (#380, #460)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  test('the sign-in page does not download the rest of the panel', async ({ page }) => {
    const files: string[] = []
    page.on('request', (request) => { if (request.url().endsWith('.js')) files.push(request.url()) })
    await page.goto('/login')
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
    await page.waitForLoadState('networkidle')
    expect(files.length).toBeGreaterThan(0)
    expect(files.filter((url) => /routes|OverviewPage|AgentMetricsChart|NodeShellPanel/.test(url))).toEqual([])
  })

  test('without an answer, the sign-in page says so and tries again', async ({ page }) => {
    await page.route(/GetBootstrapStatus/, (route) => route.abort('connectionrefused'))
    await page.goto('/login')
    await expect(page.getByRole('heading', { name: 'The panel does not answer' })).toBeVisible()
    await expect(page.getByRole('alert')).toBeVisible()
    await page.unroute(/GetBootstrapStatus/)
    await page.getByRole('button', { name: 'Reload' }).click()
    await expect(page.getByLabel('Email')).toBeVisible()
  })

  test('every main page shows that it is loading on a slow connection', async ({ page, request }) => {
    test.slow()
    await ensureSessionToken(request)
    await uiLogin(page)
    await expect(page.getByRole('navigation', { name: 'Main navigation' })).toBeVisible()
    // Remember if a bar or a skeleton ever appeared: it can be gone when the test looks.
    await page.addInitScript(() => {
      const look = () => {
        if (document.querySelector('[role=progressbar], [role=status][aria-label^=Loading], [data-slot=skeleton]')) document.documentElement.dataset.sawLoading = 'yes'
      }
      new MutationObserver(look).observe(document, { childList: true, subtree: true, attributes: true, attributeFilter: ['role'] })
    })
    await page.route(/\/(api|assets|ops)\//, async (route) => {
      await new Promise((resolve) => setTimeout(resolve, 700))
      await route.continue().catch(() => undefined) // the page may be gone
    })
    for (const path of ['/overview', '/projects', '/nodes', '/domains', '/databases', '/ops', '/network', '/teams']) {
      await test.step(path, async () => {
        await page.goto(path, { waitUntil: 'commit' })
        await expect(page.getByRole('heading', { level: 1 })).toBeVisible({ timeout: 20_000 })
        await expect(page.locator('html')).toHaveAttribute('data-saw-loading', 'yes')
      })
    }
    await page.unrouteAll({ behavior: 'ignoreErrors' })
  })
})
