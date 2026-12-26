import { expect, test, type Page } from '@playwright/test'
import { requireE2E, signedIn } from './helpers'

const task = (id: string, kind: string, name: string, more: Record<string, unknown> = {}) => ({
  id, kind, name, step: 'starting', failed: false, target_id: `${id}-target`, project_id: 'p1', place: 'Shop / Production',
  from: '', to: '', done: 0, total: 1, detail: '', started_at: new Date().toISOString(), ...more,
})
const deploy = task('app:1', 'deploy', 'web')
const drain = task('drain:1', 'drain', 'node-2', { step: 'moving', total: 2, place: '' })
const move = task('app:2', 'move', 'blog', { from: 'node-2', to: 'node-1' })
const backup = task('operation:1', 'backup', 'orders', { step: 'running', place: 'Shop' })

test.describe('Running tasks on every page (#626)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  let tasks: ReturnType<typeof task>[]
  test.beforeEach(async ({ page }) => {
    tasks = []
    await page.route('**/api/tasks', (route) => route.fulfill({ json: { tasks } }))
  })

  const indicator = (page: Page) => page.locator('[data-state-of-tasks]')
  const go = (page: Page, name: string) => page.getByRole('navigation', { name: 'Main navigation' }).getByRole('link', { name }).click()

  test('it counts, opens its list, stays on every page and ends green', async ({ page }) => {
    tasks = [drain, move, backup, deploy]
    await signedIn(page)
    const button = page.getByRole('button', { name: '4 tasks in progress' })
    await expect(button).toBeVisible()
    for (const name of ['Nodes', 'Databases', 'Team & access', 'Sandboxes']) {
      await go(page, name)
      await expect(button).toBeVisible()
    }
    await button.press('Enter')
    const list = page.getByRole('menu')
    await expect(list.getByRole('menuitem')).toHaveCount(4)
    await expect(list.getByRole('menuitem', { name: /^Empty node-2/ })).toContainText('2 apps left')
    await expect(list.getByRole('menuitem', { name: /^Move blog/ })).toContainText('From node-2 to node-1')
    await expect(list.getByRole('menuitem', { name: /^Back up orders/ })).toContainText('Shop')
    // A new answer does not close the list nor lose the focus.
    tasks = [move, deploy]
    await expect(list.getByRole('menuitem')).toHaveCount(2, { timeout: 8000 })
    await page.keyboard.press('Escape')
    await expect(list).toBeHidden()
    tasks = []
    await expect(page.getByRole('button', { name: 'Everything is finished' })).toBeVisible({ timeout: 8000 })
    await expect(page.getByText('Deploy web: done')).toBeVisible()
    await expect(indicator(page)).toHaveCount(0, { timeout: 10000 })
  })

  test('a failure stays red until somebody opens it, also after a reload', async ({ page }) => {
    tasks = [backup]
    await signedIn(page)
    await expect(page.getByRole('button', { name: '1 task in progress' })).toBeVisible()
    tasks = [{ ...backup, step: 'failed', failed: true, detail: 'disk full' }]
    const failed = page.getByRole('button', { name: '1 task failed' })
    await expect(failed).toBeVisible({ timeout: 8000 })
    await page.reload()
    await failed.click()
    await expect(page.getByRole('menuitem')).toContainText('disk full')
    await page.getByRole('menuitem').click()
    await expect(page).toHaveURL(/\/databases\/operation:1-target$/)
    await expect(indicator(page)).toHaveCount(0)
    await page.reload()
    await expect(page.getByRole('navigation', { name: 'Main navigation' })).toBeVisible()
    await expect(indicator(page)).toHaveCount(0)
  })

  test('it says which apps cannot leave a node, on a phone too', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    tasks = [{ ...drain, step: 'stays', failed: true, total: 0, detail: 'blog, orders' }]
    await signedIn(page)
    await page.getByRole('button', { name: '1 task failed' }).click()
    await expect(page.getByRole('menuitem')).toContainText('their data is on this node: blog, orders')
    const box = await page.getByRole('menu').boundingBox()
    expect(box!.x).toBeGreaterThanOrEqual(0)
    expect(box!.x + box!.width).toBeLessThanOrEqual(390)
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  })

  test('the control plane answers with the list', async ({ page }) => {
    await page.unroute('**/api/tasks')
    const answer = page.waitForResponse('**/api/tasks')
    await signedIn(page)
    expect((await answer).status()).toBe(200)
    expect(Array.isArray((await (await answer).json() as { tasks: unknown }).tasks)).toBe(true)
  })
})
