import { expect, test } from '@playwright/test'
import { ensureSessionToken, requireE2E, uiLogin } from './helpers'

test.describe('Session', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  test('only an ended session signs the user out', async ({ page, request }) => {
    await ensureSessionToken(request)
    await uiLogin(page)
    const renew = '**/v1.AuthService/RenewSession'
    const signIn = page.getByRole('button', { name: 'Sign in' })

    // The server does not answer, as when Norix restarts.
    await page.route(renew, (route) => route.abort())
    const failed = page.waitForEvent('requestfailed', (item) => item.url().includes('RenewSession'))
    await page.goto('/projects')
    await failed
    await page.waitForTimeout(500)
    await expect(signIn).toHaveCount(0)

    await page.unroute(renew)
    await page.route(renew, (route) => route.fulfill({
      status: 401, contentType: 'application/json', body: JSON.stringify({ code: 'unauthenticated', message: 'session is invalid or expired' }),
    }))
    await page.reload()
    await expect(signIn).toBeVisible()
  })
})
