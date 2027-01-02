import { expect, test, type Page } from '@playwright/test'
import { keyPage, toSsh, usesSsh } from '../src/features/projects/lib/git-address'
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

test('a private repository is read through SSH, and its key has a page (#328)', () => {
  for (const [link, ssh, page] of [
    ['https://github.com/acme/web.git', 'git@github.com:acme/web.git', 'https://github.com/acme/web/settings/keys/new'],
    [' https://github.com/acme/web/ ', 'git@github.com:acme/web.git', 'https://github.com/acme/web/settings/keys/new'],
    ['git@github.com:123/web', 'git@github.com:123/web', 'https://github.com/123/web/settings/keys/new'],
    ['https://gitlab.com/acme/team/web', 'git@gitlab.com:acme/team/web.git', 'https://gitlab.com/acme/team/web/-/settings/repository'],
    ['ssh://git@gitlab.com:22/acme/team/web.git', 'ssh://git@gitlab.com:22/acme/team/web.git', 'https://gitlab.com/acme/team/web/-/settings/repository'],
    ['ssh://git@git.example.com:2222/acme/web.git', 'ssh://git@git.example.com:2222/acme/web.git', undefined],
    ['https://someone:secret@git.example.com/acme/web.git', 'git@git.example.com:acme/web.git', undefined],
    // The port of https:// is not the one of SSH.
    ['https://git.example.com:8443/acme/web.git', '', undefined],
    ['github.com/acme/web', '', undefined],
  ] as const) {
    expect(toSsh(link)).toBe(ssh)
    expect(keyPage(link)?.href).toBe(page)
    if (ssh) expect(usesSsh(ssh)).toBe(true)
  }
  expect(usesSsh('https://git@github.com/acme/web.git')).toBe(false)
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

  const privateRepository = async (page: Page) => {
    await withNode(page)
    // Like the server: it answers with what it saved.
    const created: Record<string, unknown>[] = []
    await page.route('**/v1.WorkloadService/CreateWorkload', (route) => {
      const { workload } = route.request().postDataJSON() as { workload: Record<string, unknown> }
      created.push(workload)
      return route.fulfill({ json: { workload: { ...workload, id: 'w3' } } })
    })
    const built = await answer(page, 'v1.WorkloadService/DeployFromGit', {})
    await signedIn(page)
    await page.goto(`/projects/${projectId}/new/git?source=${encodeURIComponent('https://github.com/acme/web.git')}`)
    await expect(page.locator('#git-access')).toHaveText('Everybody')
    await page.locator('#git-access').click()
    await page.getByRole('option', { name: 'It is private' }).click()
    await page.locator('#git-ref').fill('release')
    return { created, built, deploy: () => page.getByRole('button', { name: 'Deploy', exact: true }).click() }
  }
  const KEY = 'ssh-ed25519 AAAAexample norix-w3'

  test('a private repository waits until its key is added (#328)', async ({ page }) => {
    const { created, built, deploy } = await privateRepository(page)
    const keys = await answer(page, 'api/apps/w3/deploy-key', { public_key: KEY })
    await deploy()
    const dialog = page.getByRole('dialog', { name: 'Let Norix read your repository' })
    await expect(dialog.getByTestId('deploy-key')).toHaveText(KEY)
    await expect(dialog.getByRole('link', { name: 'Open GitHub' })).toHaveAttribute('href', 'https://github.com/acme/web/settings/keys/new')
    await expect(dialog).toContainText('Allow write access')
    expect(created[0]).toMatchObject({ gitUrl: 'git@github.com:acme/web.git', gitRef: 'release' })
    expect(keys).toHaveLength(1)
    expect(built).toHaveLength(0)
    await dialog.getByRole('button', { name: 'I have added it: deploy' }).click()
    await expect(page).toHaveURL(/\/workloads\/w3\/deployments$/)
    expect(built).toHaveLength(1)
    expect(built[0]).toMatchObject({ workloadId: 'w3', gitUrl: 'git@github.com:acme/web.git', gitRef: 'release', dockerfilePath: 'Dockerfile', containerPort: 80 })
  })

  test('“Later” goes to the app and builds nothing (#328)', async ({ page }) => {
    const { built, deploy } = await privateRepository(page)
    await answer(page, 'api/apps/w3/deploy-key', { public_key: KEY })
    await deploy()
    await page.getByRole('button', { name: 'Later' }).click()
    await expect(page).toHaveURL(/\/workloads\/w3$/)
    expect(built).toHaveLength(0)
  })

  test('without its key, the app opens where the key can be created again (#328)', async ({ page }) => {
    const { built, deploy } = await privateRepository(page)
    await page.route('**/api/apps/w3/deploy-key', (route) => route.fulfill({ status: 500, body: 'internal error' }))
    await deploy()
    await expect(page).toHaveURL(/\/workloads\/w3\/configuration$/)
    await expect(page.getByText('internal error').first()).toBeVisible()
    expect(built).toHaveLength(0)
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

  test('Enter waits for a slow page, and the environment stays (#841)', async ({ page }) => {
    await withNode(page)
    await signedIn(page)
    await page.route('**/v1.ProjectService/ListProjects', async (route) => {
      await new Promise((resolve) => setTimeout(resolve, 1000))
      await route.continue()
    })
    await page.goto(`/projects/${projectId}/new?env=production`)
    await page.getByPlaceholder(/Paste a GitHub link/).fill('https://github.com/acme/web')
    await page.keyboard.press('Enter')
    await expect(page.locator('#git-url')).toHaveValue('https://github.com/acme/web.git')
    await expect(page).toHaveURL(/env=production/)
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
    expect(sent[0]).toMatchObject({ projectId, environmentId: expect.any(String), name: 'shop', backupSchedule: '0 3 * * *', memoryLimitMb: '512' })
  })

  test('the services page only has services, and each one opens its form', async ({ page }) => {
    await page.route('**/v1.AgentService/ListNodes', (route) => route.fulfill({ json: { nodes: [] } }))
    await signedIn(page)
    await page.goto('/app-templates')
    await expect(page.getByRole('heading', { name: 'Services', level: 1 })).toBeVisible()
    await expect(page.getByText('Your code')).toHaveCount(0)
    await page.getByRole('link', { name: /Umami/ }).click()
    await expect(page.getByRole('heading', { name: 'Publish Umami' })).toBeVisible()
    await expect(page.getByText('Norix creates a PostgreSQL one for it, with daily backups')).toBeVisible()
    await page.getByText('More options').click()
    await expect(page.getByLabel('DATABASE_URL')).not.toHaveAttribute('required')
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
    expect(sent[0].environmentId).toBeTruthy() // #658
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
