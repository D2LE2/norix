import { expect, test, type Page } from '@playwright/test'
import { requireE2E } from './helpers'

const USER = { id: 'u1', name: 'Ana', email: 'ana@example.com', role: 'ROLE_OWNER' }
const TOKEN = 'a'.repeat(32)

test.describe('The door of the panel (#296)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  /** Without a session of the real panel, its other answers do not matter here. */
  const door = async (page: Page, configured: boolean) => {
    await page.route('**/v1.*/*', (route) => route.fulfill({ json: {} }))
    await page.route('**/GetBootstrapStatus', (route) => route.fulfill({ json: { configured } }))
  }

  test('the link of the installer creates the first account with three answers', async ({ page }) => {
    await door(page, false)
    let sent: Record<string, string> = {}
    await page.route('**/CreateInitialAdmin', (route) => {
      sent = route.request().postDataJSON()
      return route.fulfill({ json: { token: 't', user: USER } })
    })
    await page.goto(`/#setup=${TOKEN}`)
    await expect(page.getByRole('heading', { name: 'Create your account' })).toBeVisible()
    await expect(page.getByLabel('Installation token')).toHaveCount(0)
    expect(page.url()).not.toContain(TOKEN)
    await page.getByLabel('Your name').fill('Ana')
    await page.getByLabel('Email').fill('ana@example.com')
    await page.getByLabel('Password').fill('short')
    await page.getByRole('button', { name: 'Create the account' }).click()
    await expect(page.getByText('Password must be at least 12 characters')).toBeVisible()
    await page.getByLabel('Password').fill('a-long-password')
    await page.getByRole('button', { name: 'Show' }).click()
    await expect(page.getByLabel('Password')).toHaveAttribute('type', 'text')
    await page.getByRole('button', { name: 'Create the account' }).click()
    await expect(page.getByRole('heading', { name: 'Your panel is ready' })).toBeVisible({ timeout: 15_000 })
    expect(sent).toEqual({ organizationName: 'Ana', adminName: 'Ana', adminEmail: 'ana@example.com', adminPassword: 'a-long-password', bootstrapToken: TOKEN })
    await expect(page.getByRole('link', { name: 'Start' })).toHaveAttribute('href', '/nodes/new')
  })

  test('a wrong token asks for another one, and keeps what is written', async ({ page }) => {
    await door(page, false)
    await page.route('**/CreateInitialAdmin', (route) => route.fulfill({ status: 403, json: { code: 'permission_denied', message: 'BOOTSTRAP_TOKEN: the installation token is missing or wrong' } }))
    await page.goto(`/#setup=${TOKEN}`)
    await page.getByLabel('Your name').fill('Ana')
    await page.getByLabel('Email').fill('ana@example.com')
    await page.getByLabel('Password').fill('a-long-password')
    await page.getByRole('button', { name: 'Create the account' }).click()
    await expect(page.getByText('The installation token is wrong.')).toBeVisible()
    await expect(page.getByLabel('Installation token')).toBeVisible()
    await expect(page.getByLabel('Your name')).toHaveValue('Ana')
  })

  test('the code of the phone is a second step, with a way back', async ({ page }) => {
    await door(page, true)
    await page.route('**/v1.AuthService/Login', (route) => {
      const { totpCode } = route.request().postDataJSON() as { totpCode?: string }
      return totpCode === '123456'
        ? route.fulfill({ json: { token: 't', user: USER } })
        : route.fulfill({ status: 400, json: { code: 'failed_precondition', message: 'TOTP_REQUIRED' } })
    })
    await page.goto('/login')
    await expect(page.getByText(new URL(page.url()).host)).toBeVisible() // which panel this is
    await page.getByLabel('Email').fill('ana@example.com')
    await page.getByLabel('Password').fill('a-long-password')
    await page.getByRole('button', { name: 'Sign in' }).click()
    await expect(page.getByLabel('Code of your phone')).toBeFocused()
    await expect(page.getByRole('alert')).toHaveCount(0)
    await page.getByRole('button', { name: 'Back' }).click()
    await expect(page.getByLabel('Email')).toHaveValue('ana@example.com')
    await page.getByRole('button', { name: 'Sign in' }).click()
    await page.getByLabel('Code of your phone').fill('123456')
    await page.getByRole('button', { name: 'Sign in' }).click()
    await expect(page.getByLabel('Code of your phone')).toHaveCount(0)
  })

  test('the session of the identity provider only works in the tab that asked for it (#678)', async ({ page }) => {
    await door(page, true)
    await page.route('**/v1.AuthService/GetCurrentUser', (route) => route.fulfill({ json: { user: USER } }))
    await page.route('**/auth/oidc/providers', (route) => route.fulfill({ json: [{ id: 'p1', name: 'Company' }] }))
    await page.route('**/auth/saml/providers', (route) => route.fulfill({ json: [] }))
    let browser = ''
    await page.route('**/auth/*/start?*', (route) => {
      const asked = new URL(route.request().url())
      browser = asked.searchParams.get('browser') ?? ''
      return route.fulfill({ contentType: 'text/html', body: `<h1>${asked.pathname} ${asked.searchParams.get('provider_id')}</h1>` })
    })
    const session = () => page.evaluate(() => localStorage.getItem('norix_session_token'))

    // A link that somebody else made, with a session of their account.
    await page.goto(`/login#sso_token=${TOKEN}&browser=${'0'.repeat(32)}`)
    await expect(page.getByRole('alert')).toContainText('did not start in this tab')
    expect(page.url()).not.toContain(TOKEN)
    expect(await session()).toBeNull()

    await page.getByRole('button', { name: 'Sign in with Company' }).click()
    await expect(page.getByRole('heading', { name: '/auth/oidc/start p1' })).toBeVisible()
    expect(browser).toMatch(/^[0-9a-f]{32}$/)
    await page.goto(`/login#sso_token=${TOKEN}&browser=${browser}`)
    await expect(page.getByLabel('Password')).toHaveCount(0)
    expect(await session()).toBe(TOKEN)
    expect(page.url()).not.toContain(TOKEN)
  })

  test('a sign-in that starts at the company goes through the panel (#678)', async ({ page }) => {
    await door(page, true)
    await page.route('**/auth/saml/start?*', (route) => route.fulfill({ contentType: 'text/html', body: `<h1>${new URL(route.request().url()).searchParams.get('provider_id')}</h1>` }))
    await page.goto('/login?saml=s1')
    await expect(page.getByRole('heading', { name: 's1' })).toBeVisible()
  })
})
