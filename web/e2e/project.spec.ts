import { expect, test, type Page } from '@playwright/test'
import { connectPost, ensureSessionToken, requireE2E, signedIn } from './helpers'

const at = new Date().toISOString()
const resource = (kind: string, id: string, name: string, more: object) => ({
  kind, id, name, environment_id: '', source: '', from_git: false, status: 'running', domain: '', address: '', nodes: 'node-1', changed_at: at, ...more,
})
const PROJECT = {
  id: 'p1',
  name: 'Shop',
  environments: [{ id: 'e1', name: 'Production', slug: 'production', isolated: false }, { id: 'e2', name: 'Staging', slug: 'staging', isolated: true }],
  resources: [
    resource('app', 'a1', 'web', { environment_id: 'e1', source: 'https://github.com/acme/web.git', from_git: true, domain: 'shop.example.com' }),
    resource('app', 'a2', 'web-next', { environment_id: 'e2', source: 'nginx:1.29', status: 'failed', address: 'http://10.0.0.4:30001' }),
    resource('database', 'd1', 'orders', { environment_id: 'e1', source: 'postgres', status: 'ready' }),
    resource('compose', 's1', 'todo', { environment_id: 'e1', source: 'https://github.com/acme/todo.git', changed_at: null }),
  ],
}
const STACK = {
  id: 's1', projectId: 'p1', name: 'todo', gitUrl: 'https://github.com/acme/todo.git', gitRef: 'main', composePath: 'compose.yml', assignedNodeId: 'n1',
  desiredAction: 'up', status: 'running', publicServices: ['web'], domains: { web: 'todo.example.com' },
  services: [{ name: 'web', state: 'running', ports: '80/tcp' }, { name: 'migrate', state: 'exited', exitCode: 0 }],
}

test.describe('Project (#299)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })
  const open = async (page: Page, path: string) => {
    await page.route('**/api/projects/p1', (route) => route.fulfill({ json: PROJECT }))
    await signedIn(page)
    await page.goto(path)
  }

  test('one table has the apps, the databases and the Compose apps of the environment', async ({ page }) => {
    let lists = 0
    await page.route('**/v1.WorkloadService/ListWorkloads', (route) => { lists += 1; return route.continue() })
    await open(page, '/projects/p1')
    await expect(page.getByRole('heading', { name: 'Shop', level: 1 })).toBeVisible()
    await expect(page.getByRole('row')).toHaveCount(4)
    await expect(page.getByRole('link', { name: 'shop.example.com' })).toHaveAttribute('href', 'https://shop.example.com')
    await expect(page.getByRole('link', { name: /orders/ })).toHaveAttribute('href', '/databases/d1')
    await expect(page.getByRole('link', { name: /^todo/ })).toHaveAttribute('href', '/projects/p1/compose/s1')

    await page.getByRole('navigation', { name: 'Environments' }).getByRole('link', { name: /Staging/ }).click()
    await expect(page).toHaveURL(/env=staging/)
    await expect(page.getByRole('row', { name: /web-next/ })).toContainText('Failed')
    await expect(page.getByRole('link', { name: '10.0.0.4:30001' })).toBeVisible()
    await expect(page.getByText('shop.example.com')).toHaveCount(0)
    // Production has the database and the Compose app (#616, #658).
    await expect(page.getByRole('row')).toHaveCount(2)
    await expect(page.getByRole('link', { name: 'New resource' }).locator('visible=true')).toHaveAttribute('href', '/projects/p1/new?env=staging')
    expect(lists).toBe(0) // one request has everything

    await page.setViewportSize({ width: 390, height: 844 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  })

  test('a Compose app has its own page', async ({ page }) => {
    await page.route('**/v1.WorkloadService/GetComposeStack', (route) => route.fulfill({ json: { stack: STACK, logs: [] } }))
    const actions: Record<string, unknown>[] = []
    await page.route('**/v1.WorkloadService/ComposeStackAction', (route) => {
      actions.push(route.request().postDataJSON() as Record<string, unknown>)
      return route.fulfill({ json: { stack: { ...STACK, status: 'removing', desiredAction: 'down' } } })
    })
    await page.route('**/api/compose/s1/usage', (route) => route.fulfill({ json: { now: null, points: [], cpu_peak: null, memory_peak: null, old_node: null, room: null } }))
    await open(page, '/projects/p1/compose/s1')
    await expect(page.getByRole('heading', { name: 'todo', level: 1 })).toBeVisible()
    await expect(page.getByRole('row', { name: /migrate/ })).toContainText('Finished')
    await page.goto('/projects/p1/compose/s1/danger')
    await page.getByRole('button', { name: 'Delete the Compose app' }).click()
    const dialog = page.getByRole('alertdialog')
    await dialog.getByLabel('Delete its volumes too').check()
    // The data cannot be recovered, so it asks for the name.
    await expect(dialog.getByRole('button', { name: 'Delete', exact: true })).toBeDisabled()
    await dialog.getByRole('textbox').fill('todo')
    await dialog.getByRole('button', { name: 'Delete', exact: true }).click()
    await expect(page).toHaveURL(/\/projects\/p1$/)
    expect(actions).toEqual([expect.objectContaining({ id: 's1', action: 'delete', purgeVolumes: true })])
  })

  test('environments and shared variables, against the server', async ({ page, request }) => {
    const token = await ensureSessionToken(request)
    const made = await connectPost(request, '/v1.ProjectService/CreateProject', { name: `project-${Date.now()}` }, token)
    const { project } = (await made.json()) as { project: { id: string } }
    await signedIn(page)
    await page.goto(`/projects/${project.id}`)
    await expect(page.getByRole('heading', { name: 'Production is empty' })).toBeVisible()
    await page.getByRole('button', { name: 'Add environment' }).click()
    await page.getByRole('dialog').getByRole('textbox').fill('Staging')
    await page.getByRole('dialog').getByRole('button', { name: 'Create' }).click()
    await expect(page.getByRole('heading', { name: 'Staging is empty' })).toBeVisible()

    await page.goto(`/projects/${project.id}/shared`)
    await page.getByRole('button', { name: 'Add a variable' }).click()
    await page.getByLabel('Name').fill('API_KEY')
    await page.getByLabel('Value').fill('do-not-show')
    await page.getByLabel('Who receives it').click()
    await page.getByRole('option', { name: 'The apps of Staging' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Save' }).click()
    const row = page.getByRole('row', { name: /API_KEY/ })
    await expect(row).toContainText('The apps of Staging')
    await expect(page.getByText('do-not-show')).toHaveCount(0)
    await row.getByRole('button', { name: 'Delete API_KEY' }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
    await expect(row).toHaveCount(0)

    await page.goto(`/projects/${project.id}/danger`)
    await page.getByRole('button', { name: 'Delete Staging' }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
    await expect(page.getByRole('button', { name: 'Delete Staging' })).toHaveCount(0)
    await page.getByRole('button', { name: 'Delete project' }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
    await expect(page).toHaveURL(/\/projects$/)
  })

  test('a project that does not exist says so', async ({ page }) => {
    await signedIn(page)
    await page.goto('/projects/nothing')
    await expect(page.getByRole('alert')).toBeVisible()
    await expect(page.getByRole('main').getByRole('link', { name: 'Projects' })).toBeVisible()
  })
})
