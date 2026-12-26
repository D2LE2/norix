import { expect, test } from '@playwright/test'
import { requireE2E, signedIn } from './helpers'

const now = new Date().toISOString()
const home = {
  projects: [
    { id: 'p1', name: 'Shop', environments: 2, resources: 6, failing: 1, busy: 0, running: 5 },
    { id: 'p2', name: 'Tools', environments: 1, resources: 0, failing: 0, busy: 0, running: 0 },
  ],
  attention: [
    { kind: 'app', id: 'w1', project_id: 'p1', name: 'mail', detail: 'manifest unknown', answers: true, since: now },
    { kind: 'node', id: 'n3', project_id: '', name: 'node-3', detail: '', answers: false, since: now },
  ],
  deployments: [{ id: 'd1', workload_id: 'w1', project_id: 'p1', name: 'mail', place: 'Shop / Production', status: 'failed', at: now }],
}

test.describe('Home (#297)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  test('it shows projects, what needs attention and the last deployments', async ({ page }) => {
    await page.route('**/api/home', (route) => route.fulfill({ json: home }))
    await signedIn(page)
    const shop = page.getByRole('row', { name: /Shop/ })
    await expect(shop).toContainText('2 environments, 6 resources')
    await expect(shop).toContainText('1 failing')
    await expect(page.getByRole('row', { name: /Tools/ })).toContainText('Empty')
    await expect(page.getByRole('heading', { name: '2 things need your attention' })).toBeVisible()
    await expect(page.getByText('The last version did not start. The previous one still works.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'See mail' })).toHaveAttribute('href', '/projects/p1/workloads/w1')
    await expect(page.getByRole('link', { name: 'New resource in Shop' })).toHaveAttribute('href', '/projects/p1/new')
    await expect(page.getByRole('link', { name: /^mail.*Shop \/ Production/ })).toBeVisible()

    await page.setViewportSize({ width: 390, height: 844 })
    await expect(page.getByRole('heading', { name: '2 things need your attention' })).toBeInViewport()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)

    await page.getByRole('link', { name: 'New project' }).click()
    await expect(page.getByRole('dialog').getByRole('textbox')).toBeVisible()
    await expect(page).toHaveURL(/\/projects$/)
  })

  test('Projects has the same table, and a search when there are many (#298)', async ({ page }) => {
    const many = ['Tienda', 'Análisis', 'Blog', 'API', 'Mail', 'Lab'].map((name, i) => ({ id: `p${i}`, name, environments: 1, resources: i, failing: 0, busy: 0, running: i }))
    let requests = 0
    await page.route('**/v1.WorkloadService/ListWorkloads', (route) => { requests += 1; return route.continue() })
    await page.route('**/api/home', (route) => route.fulfill({ json: { projects: many, attention: [], deployments: [] } }))
    await signedIn(page)
    await page.goto('/projects')
    await expect(page.getByRole('row')).toHaveCount(7)
    await page.getByLabel('Search projects…').fill('analisis')
    await expect(page.getByRole('row')).toHaveCount(2)
    await expect(page.getByRole('link', { name: 'Análisis', exact: true })).toHaveAttribute('href', '/projects/p1')
    await page.getByLabel('Search projects…').fill('zzz')
    await expect(page.getByRole('status').filter({ hasText: 'No matching projects' })).toBeVisible()
    expect(requests).toBe(0) // it does not ask for the apps of each project
  })

  test('a new panel says how to start', async ({ page }) => {
    await page.route('**/api/home', (route) => route.fulfill({ json: { projects: [], attention: [], deployments: [] } }))
    await page.route('**/v1.AgentService/ListNodes', (route) => route.fulfill({ json: { nodes: [] } }))
    await signedIn(page)
    await expect(page.getByRole('heading', { name: 'Start here' })).toBeVisible()
    await expect(page.getByRole('list').getByRole('link', { name: 'Connect a node' })).toBeVisible()
    await expect(page.getByRole('link', { name: 'Publish an app' })).toHaveAttribute('href', '/new')
  })

  test('the control plane answers', async ({ page }) => {
    const answer = page.waitForResponse('**/api/home')
    await signedIn(page)
    expect((await answer).status()).toBe(200)
    expect(await (await answer).json()).toMatchObject({ attention: expect.any(Array), deployments: expect.any(Array), projects: expect.any(Array) })
  })
})
