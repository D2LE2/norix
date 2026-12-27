import { expect, test, type Page } from '@playwright/test'
import { detect, portOf } from '../src/features/resources/catalog'
import { connectPost, ensureSessionToken, requireE2E, signedIn } from './helpers'

test('the pasted text says what it is (#321)', () => {
  expect(detect('https://github.com/acme/Web/tree/main/src')).toEqual({ id: 'git', source: 'https://github.com/acme/Web.git' })
  expect(detect('github.com/acme/web')?.source).toBe('https://github.com/acme/web.git')
  expect(detect('https://git.example.com/a/b.git')?.id).toBe('git')
  for (const image of ['nginx', 'nginx:1.29', 'ghcr.io/acme/web:2', 'localhost:5000/web']) expect(detect(image)).toEqual({ id: 'image', source: image })
  for (const text of ['', 'postgres', 'n8n', 'https://example.com', 'a b/c', 'javascript://x/y']) expect(detect(text)).toBeNull()
  expect(portOf('grafana/grafana:11')).toBe(3000)
})

test.describe('New resource (#321, #324, #325, #331, #458)', () => {
  let projectId = ''
  test.beforeAll(async ({ request }) => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
    const token = await ensureSessionToken(request)
    const made = await connectPost(request, '/v1.ProjectService/CreateProject', { name: `create-${Date.now()}` }, token)
    projectId = ((await made.json()) as { project: { id: string } }).project.id
  })

  /** A node that can run apps, so that the buttons work without an agent. */
  const withNode = (page: Page) =>
    page.route('**/v1.AgentService/ListNodes', (route) =>
      route.fulfill({ json: { nodes: [{ id: 'n1', name: 'node-1', status: 'online', memoryFreeMb: '4000', capabilities: { dockerSocket: true } }] } }),
    )
  const answer = async (page: Page, path: string, json: object) => {
    const sent: Record<string, unknown>[] = []
    await page.route(`**/${path}`, (route) => {
      sent.push(route.request().postDataJSON() as Record<string, unknown>)
      return route.fulfill({ json })
    })
    return sent
  }

  test('paste an image, and one button creates and deploys', async ({ page }) => {
    await withNode(page)
    const created = await answer(page, 'v1.WorkloadService/CreateWorkload', { workload: { id: 'w1', projectId, name: 'web' } })
    const deployed = await answer(page, 'v1.WorkloadService/Deploy', {})
    await signedIn(page)
    await page.goto(`/projects/${projectId}/new`)
    await page.getByPlaceholder(/Paste a GitHub link/).fill('ghcr.io/acme/web:2')
    await expect(page.getByText('Docker image', { exact: true })).toBeVisible()
    await page.keyboard.press('Enter')
    await expect(page.locator('#workload-image')).toHaveValue('ghcr.io/acme/web:2')
    await expect(page.locator('#workload-name')).toHaveValue('web')
    await expect(page.locator('#workload-replicas')).toBeHidden()
    await page.getByRole('button', { name: 'Deploy', exact: true }).click()
    await expect(page).toHaveURL(/\/workloads\/w1$/)
    expect(created[0]).toMatchObject({ workload: { name: 'web', imageOrSource: 'ghcr.io/acme/web:2', containerPort: 80 } })
    expect(deployed).toHaveLength(1)
  })

  test('a repository is built with its branch, its file and its variables (#459)', async ({ page }) => {
    await withNode(page)
    const created = await answer(page, 'v1.WorkloadService/CreateWorkload', { workload: { id: 'w2', projectId, name: 'web', gitUrl: 'https://github.com/acme/web.git' } })
    const built = await answer(page, 'v1.WorkloadService/DeployFromGit', {})
    await signedIn(page)
    await page.goto(`/projects/${projectId}/new`)
    await page.getByPlaceholder(/Paste a GitHub link/).fill('https://github.com/acme/web/tree/main')
    await page.keyboard.press('Enter')
    await expect(page.locator('#git-url')).toHaveValue('https://github.com/acme/web.git')
    await page.locator('#git-ref').fill('release')
    await page.locator('#git-port').fill('3000')
    await page.getByText('More options').click()
    await page.locator('#git-dockerfile').fill('api/Dockerfile')
    await page.getByRole('button', { name: 'Add', exact: true }).click()
    await page.locator('#create-git-env-key-0').fill('GREETING')
    await page.locator('#create-git-env-val-0').fill('hello')
    await page.getByRole('button', { name: 'Deploy', exact: true }).click()
    await expect(page).toHaveURL(/\/workloads\/w2\/deployments$/)
    expect(created[0]).toMatchObject({ workload: { sourceKind: 'git', gitRef: 'release', containerPort: 3000, envVars: { GREETING: 'hello' } } })
    expect(built[0]).toMatchObject({ workloadId: 'w2', gitUrl: 'https://github.com/acme/web.git', gitRef: 'release', dockerfilePath: 'api/Dockerfile', containerPort: 3000 })
  })

  test('an error in a hidden field opens "More options"', async ({ page }) => {
    await withNode(page)
    await signedIn(page)
    await page.goto(`/projects/${projectId}/new/image?source=nginx`)
    await page.getByText('More options').click()
    await page.locator('#workload-replicas').fill('99')
    await page.getByText('More options').click()
    await page.getByRole('button', { name: 'Deploy', exact: true }).click()
    await expect(page.locator('#workload-replicas')).toBeVisible()
  })

  test('search a database and create it with its backups', async ({ page }) => {
    await withNode(page)
    const sent = await answer(page, 'v1.DatabaseService/CreateManagedDatabase', { database: { id: 'd1', name: 'shop' } })
    await signedIn(page)
    await page.goto(`/projects/${projectId}/new`)
    await page.getByPlaceholder(/Paste a GitHub link/).fill('postgre')
    await page.keyboard.press('Enter')
    await expect(page.getByRole('heading', { name: 'Create PostgreSQL' })).toBeVisible()
    await page.locator('#db-name').fill('shop')
    await page.getByRole('button', { name: 'Create the database' }).click()
    await expect(page).toHaveURL(/\/databases\/d1$/)
    expect(sent[0]).toMatchObject({ projectId, environmentId: expect.any(String), name: 'shop', backupSchedule: '0 3 * * *' })
  })

  test('the services page only has services, and each one opens its form', async ({ page }) => {
    await page.route('**/v1.AgentService/ListNodes', (route) => route.fulfill({ json: { nodes: [] } }))
    await signedIn(page)
    await page.goto('/app-templates')
    await expect(page.getByRole('heading', { name: 'Services', level: 1 })).toBeVisible()
    await expect(page.getByText('Your code')).toHaveCount(0)
    await page.getByRole('link', { name: /Umami/ }).click()
    await expect(page.getByRole('heading', { name: 'Publish Umami' })).toBeVisible()
    await expect(page.getByLabel('DATABASE_URL')).toHaveAttribute('required', '')
    await expect(page.getByText('There is no connected node to run it.')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Deploy', exact: true })).toBeDisabled()
  })

  test('Compose is a page, and what was written stays after looking at the services', async ({ page }) => {
    await withNode(page)
    await answer(page, 'v1.WorkloadService/AnalyzeComposeFromGit', { composeFile: 'compose.yml', services: [{ name: 'web', image: 'nginx', enabled: true, containerPort: 80 }] })
    const sent = await answer(page, 'v1.WorkloadService/CreateComposeStack', { stack: { id: 's1', name: 'todo' } })
    await signedIn(page)
    await page.goto(`/projects/${projectId}/new/compose`)
    await page.locator('#compose-url').fill('https://github.com/acme/todo.git')
    await expect(page.locator('#compose-name')).toHaveValue('todo')
    await page.getByText('More options').click()
    await page.locator('#compose-domains').fill('web=todo.example.com')
    await page.getByRole('button', { name: 'See its services' }).click()
    await expect(page.getByRole('row', { name: /nginx/ })).toBeVisible()
    await page.getByRole('button', { name: 'Back' }).click()
    await expect(page.locator('#compose-domains')).toHaveValue('web=todo.example.com')
    await page.getByRole('button', { name: 'Deploy', exact: true }).click()
    await expect(page).toHaveURL(new RegExp(`/projects/${projectId}/compose/s1$`))
    expect(sent[0]).toMatchObject({ name: 'todo', domains: { web: 'todo.example.com' } })
  })

  test('the first app makes its project', async ({ page }) => {
    await page.route('**/v1.ProjectService/ListProjects', (route) => route.fulfill({ json: { projects: [] } }))
    const sent = await answer(page, 'v1.ProjectService/CreateProject', { project: { id: projectId, name: 'My project' } })
    await signedIn(page)
    await page.goto('/new')
    await expect(page.getByLabel('Name of your first project')).toBeVisible()
    await page.getByRole('button', { name: /Docker image/ }).click()
    await expect(page).toHaveURL(new RegExp(`/projects/${projectId}/new/image`))
    expect(sent[0]).toMatchObject({ name: 'My project' })
  })
})
