import { expect, test } from '@playwright/test'
import { connectPost, ensureSessionToken, requireE2E, uiLogin } from './helpers'

test.describe('Menu, search and account (#599)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  let project: { id: string }
  test.beforeEach(async ({ page, request }) => {
    const token = await ensureSessionToken(request)
    const created = await connectPost(request, '/v1.ProjectService/CreateProject', { name: `menu-${Date.now()}` }, token)
    project = (await created.json() as { project: { id: string } }).project
    const workload = { projectId: project.id, name: 'escaparate', imageOrSource: 'nginx:alpine', sourceKind: 'image' }
    const made = await connectPost(request, '/v1.WorkloadService/CreateWorkload', { workload }, token)
    expect(made.ok(), await made.text()).toBeTruthy()
    await uiLogin(page)
    await expect(page.getByRole('navigation', { name: 'Main navigation' })).toBeVisible()
  })

  test('the whole menu fits on a laptop, with one main action', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    const search = page.getByRole('button', { name: 'Search' })
    expect((await search.boundingBox())?.height).toBe(40)
    await page.getByRole('button', { name: 'More', exact: true }).click()
    await expect(page.getByRole('button', { name: 'Less', exact: true })).toHaveAttribute('aria-expanded', 'true')
    for (const name of ['Observability', 'Notifications']) {
      await expect(page.getByRole('link', { name })).toBeInViewport({ ratio: 1 })
    }
    expect((await search.boundingBox())?.height).toBe(40)

    await page.goto('/nodes')
    await expect(page.getByRole('heading', { name: 'Nodes', level: 1 })).toBeVisible()
    await expect(page.getByRole('link', { name: 'New resource' })).toHaveCount(0)
    // A page that is under "More" is always in view.
    await page.goto('/network')
    await expect(page.getByRole('navigation', { name: 'Main navigation' }).locator('[aria-current=page]')).toHaveText('Networks')
  })

  test('the search goes to an application, to its logs and to a page', async ({ page }) => {
    await page.keyboard.press('Control+k')
    const box = page.getByRole('combobox')
    await box.fill('escap')
    await page.getByRole('option', { name: /^escaparate/ }).first().click()
    await expect(page).toHaveURL(/\/workloads\/[^/]+$/)
    const menu = page.locator('[data-slot=sidebar]')
    await expect(menu.getByText('escaparate', { exact: true })).toBeVisible()
    await expect(menu.locator('.nx-status')).toBeVisible()

    await page.keyboard.press('Control+k')
    await box.fill('logs escaparate')
    await expect(page.getByRole('option', { name: /^Logs of escaparate/ }).first()).toBeVisible()
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/\/logs$/)
    await page.getByRole('navigation', { name: 'Back' }).getByRole('link').click()
    await expect(page).toHaveURL(new RegExp(`/projects/[^/]+$`))

    await page.keyboard.press('Control+k')
    await box.fill('nothing-like-this')
    await expect(page.getByText('Nothing is called “nothing-like-this”.')).toBeVisible()
    await box.fill('restore')
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/\/ops$/)
  })

  test('the account changes the theme and the language', async ({ page }) => {
    const account = page.getByRole('button', { name: /^Account of/ })
    await account.click()
    await page.getByRole('menuitem', { name: 'Use the light theme' }).click()
    await expect(page.locator('html')).not.toHaveClass(/dark/)
    await account.click()
    await page.getByRole('menuitem', { name: 'Cambiar a español' }).click()
    await expect(page.getByRole('button', { name: /^Cuenta de/ })).toBeVisible()
  })

  test('on a phone the menu opens, works with the keyboard and closes', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    const open = page.getByRole('button', { name: 'Open menu' })
    await open.click()
    const nodes = page.getByRole('navigation', { name: 'Main navigation' }).getByRole('link', { name: 'Nodes' })
    await expect(nodes).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(nodes).toBeHidden()
    await expect(open).toBeFocused()
    await page.keyboard.press('Enter')
    await nodes.press('Enter')
    await expect(page.getByRole('heading', { name: 'Nodes', level: 1 })).toBeVisible()
    await expect(nodes).toBeHidden()
    await page.getByRole('button', { name: 'Search' }).click()
    await expect(page.getByRole('combobox')).toBeFocused()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  })
})
