import { expect, test, type Page } from '@playwright/test'
import { requireE2E, signedIn } from './helpers'

const OWNER = { id: 'u1', name: 'Ana', email: 'ana@example.com', role: 'owner', sso: false, two_step: true, created_at: '2026-12-01T10:00:00Z' }
const MEMBER = { ...OWNER, id: 'u2', name: 'Luis', email: 'luis@example.com', role: 'member', sso: true, two_step: false }

test.describe('Team and access (#305)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  // Against the real panel, from the link to the first sign-in and the removal.
  test('an invited person enters with the link, once, and leaves when they are removed', async ({ page, browser }) => {
    test.setTimeout(120_000)
    const email = `luz-${Date.now()}@example.com`
    await signedIn(page)
    await page.goto('/access')
    await page.getByRole('button', { name: 'Invite a person' }).click()
    await page.getByRole('dialog').getByLabel('Email').fill(email)
    await page.getByRole('button', { name: 'Create the link' }).click()
    const link = await page.getByTestId('invitation-link').innerText()
    await page.getByRole('button', { name: 'Close', exact: true }).first().click()
    await expect(page.getByRole('row', { name: email })).toContainText('Waiting until')

    const other = await (await browser.newContext()).newPage()
    await other.goto(link)
    await expect(other.getByText(email)).toBeVisible({ timeout: 15_000 })
    await other.getByLabel('Your name').fill('Luz')
    await other.getByLabel('Password', { exact: true }).fill('a-long-password-1')
    await other.getByRole('button', { name: 'Create my account' }).click()
    await expect(other.getByText('Your account is ready')).toBeVisible({ timeout: 15_000 })
    await expect(other.getByLabel('Email')).toHaveValue(email)
    await other.getByLabel('Password').fill('a-long-password-1')
    await other.getByRole('button', { name: 'Sign in', exact: true }).click()
    await expect(other.getByRole('button', { name: /Account of Luz/ })).toBeVisible({ timeout: 20_000 })
    await other.goto('/access')
    await expect(other.getByRole('row', { name: email })).toContainText('Member')
    await expect(other.getByRole('button', { name: 'Invite a person' })).toHaveCount(0)

    const again = await (await browser.newContext()).newPage()
    await again.goto(link)
    await expect(again.getByRole('alert')).toContainText('This invitation does not work', { timeout: 15_000 })

    await page.reload()
    await page.getByRole('row', { name: email }).getByRole('button', { name: 'Remove' }).click()
    const dialog = page.getByRole('alertdialog')
    await dialog.getByRole('textbox').fill(email)
    await dialog.getByRole('button', { name: 'Remove' }).click()
    await expect(page.getByText('Person removed')).toBeVisible()
    await expect(page.getByRole('row', { name: email })).toHaveCount(0)
    const token = await other.evaluate(() => localStorage.getItem('norix_session_token'))
    expect((await other.request.get(new URL('/api/people', link).href, { headers: { Authorization: `Bearer ${token}` } })).status()).toBe(401)
  })

  const people = async (page: Page) => {
    await page.route('**/api/people', (route) => route.fulfill({ json: { me: 'u1', people: [OWNER, MEMBER], invitations: [] } }))
    await signedIn(page)
  }

  test('nobody can change the owner, and the page fits on a phone', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await people(page)
    await page.goto('/access')
    await expect(page.getByRole('row', { name: /Ana/ }).getByRole('button')).toHaveCount(0)
    const row = page.getByRole('row', { name: /Luis/ })
    await expect(row).toContainText('The account of your company')
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
    await row.getByRole('button', { name: 'Remove' }).click()
    await expect(page.getByRole('alertdialog')).toContainText('remove them there too')
  })

  test('a token says what it can do, and shows its value once', async ({ page }) => {
    await people(page)
    await page.route('**/v1.AuthService/ListPersonalAccessTokens', (route) => route.fulfill({ json: { tokens: [] } }))
    await page.route('**/v1.AuthService/CreatePersonalAccessToken', (route) => route.fulfill({ json: { plaintext: 'norix_pat_once' } }))
    await page.goto('/access/account')
    await expect(page.getByText('Choose what each one can do')).toBeVisible({ timeout: 15_000 })
    await page.getByRole('button', { name: 'Create token' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Name').fill('laptop')
    const sent = page.waitForRequest(/CreatePersonalAccessToken$/)
    await dialog.getByRole('button', { name: 'Create token' }).click()
    const body = (await sent).postDataJSON() as { expiresAt: string; scopes: string[] }
    expect(body.scopes).toEqual(['read'])
    const days = (Date.parse(body.expiresAt) - Date.now()) / 86_400_000
    expect(Math.round(days)).toBe(90)
    await expect(page.getByTestId('new-token')).toHaveText('norix_pat_once')
  })

  // Against the real panel (#352).
  test('a token that can only look does not change anything', async ({ page }) => {
    await signedIn(page)
    await page.goto('/access/account')
    const name = `look-${Date.now()}`
    const make = async (label: string, all: boolean) => {
      await page.getByRole('button', { name: 'Create token' }).click()
      const dialog = page.getByRole('dialog')
      await dialog.getByLabel('Name').fill(label)
      if (all) {
        await dialog.getByLabel('Can').click()
        await page.getByRole('option', { name: 'The same as you' }).click()
      }
      await dialog.getByRole('button', { name: 'Create token' }).click()
      const token = await page.getByTestId('new-token').innerText()
      await page.getByRole('button', { name: 'Close', exact: true }).first().click()
      return token
    }
    const call = async (token: string, method: string, data: object) =>
      (await page.request.post(new URL(`/api/v1.${method}`, page.url()).href, { headers: { Authorization: `Bearer ${token}` }, data })).status()

    const look = await make(name, false)
    await expect(page.getByRole('row', { name })).toContainText('Only look')
    expect(await call(look, 'ProjectService/ListProjects', {})).toBe(200)
    expect((await page.request.get('/api/home', { headers: { Authorization: `Bearer ${look}` } })).status()).toBe(200)
    expect(await call(look, 'ProjectService/CreateProject', { project: { name: 'no' } })).toBe(403)
    expect(await call(look, 'AuthService/CreatePersonalAccessToken', { name: 'more', scopes: ['*'] })).toBe(403)

    const all = await make(`all-${name}`, true)
    expect(await call(all, 'ProjectService/CreateProject', {})).toBe(400) // It can, but the name is missing.
    // It does not give an access that stays when somebody revokes it (#678).
    expect(await call(all, 'AuthService/CreatePersonalAccessToken', { name: 'more', scopes: ['*'] })).toBe(403)
  })

  test('the organization has its teams, and a team saves its limits', async ({ page }) => {
    await signedIn(page)
    await page.goto('/access/organization')
    await page.getByRole('link', { name: /Default/ }).click()
    await page.route('**/v1.TeamService/SetTeamQuota', (route) => route.fulfill({ json: {} }))
    await page.getByLabel('Apps', { exact: true }).fill('3')
    const sent = page.waitForRequest(/SetTeamQuota$/)
    await page.getByRole('button', { name: 'Save' }).click()
    expect((await sent).postDataJSON()).toMatchObject({ quota: { maxWorkloads: 3 } })
  })
})
