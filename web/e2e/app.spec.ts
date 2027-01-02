import { expect, test, type Page } from '@playwright/test'
import { requireE2E, signedIn } from './helpers'

const APP = {
  id: 'a1', projectId: 'p1', name: 'web', runtime: 'RUNTIME_TYPE_CONTAINER', imageOrSource: 'nginx:1.29', sourceKind: 'image', status: 'running',
  desiredGeneration: '2', ready: true, endpoint: 'http://10.0.0.4:30001', containerPort: 80, preferredHostPort: 0, replicaCount: 2, memoryLimitMb: '256', cpuShares: 1024,
  maxSurge: 0, maxUnavailable: 2, updateStrategy: 'rolling', scheduleStrategy: 'binpack', preferredZone: 'eu', preferredNodeId: 'n1', assignedNodeId: 'n1',
  requireKvm: true, affinityLabels: { disk: 'ssd' }, environmentId: 'e1',
  envVars: { TOKEN: '********', NORIX_AUTOSCALE: '1', NORIX_AUTOSCALE_MAX: '4' },
  probeSpecJson: '{"readiness":{"type":"http","path":"/ok","period_seconds":25},"liveness":{"type":"none"}}',
  volumeMounts: [{ name: 'files', mountPath: '/files' }],
  volumeBackupsJson: JSON.stringify([{ id: 'b1', name: 'files', status: 'failed', error: 'no space left', created_at: new Date().toISOString() }]),
  placements: [{ index: 0, nodeName: 'fra-1', status: 'running', ready: true }, { index: 1, nodeName: 'fra-2', status: 'running', ready: true }],
}
const deployment = (id: string, version: number, status: string, more = {}) => ({
  id, version, status, live: false, source: 'deploy', image: `nginx:1.${version}`, release_id: `r${version}`, at: new Date().toISOString(), ...more,
})
const DEPLOYMENTS = [deployment('d3', 3, 'failed'), deployment('d2', 2, 'running', { live: true }), deployment('d1', 1, 'running'), deployment('d0', 0, 'running', { release_id: '' })]

test.describe('App (#300)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })
  const open = async (page: Page, section = '', app: object = {}, domains: object[] = []) => {
    const answers: Record<string, unknown> = {
      'WorkloadService/ListWorkloads': { workloads: [{ ...APP, ...app }] },
      'WorkloadService/ListDomains': { routes: domains },
      'AgentService/ListNodes': { nodes: [{ id: 'n1', name: 'fra-1', status: 'online', capabilities: { dockerSocket: true }, memoryFreeMb: '900' }] },
      'WorkloadService/GetWorkloadLogs': { lines: ['GET / 200', 'POST /cart 500'] },
    }
    for (const [name, json] of Object.entries(answers)) await page.route(`**/v1.${name}`, (route) => route.fulfill({ json }))
    await page.route('**/api/apps/a1/deployments', (route) => route.fulfill({ json: { deployments: DEPLOYMENTS } }))
    await page.route('**/api/apps/*/usage', (route) => route.fulfill({ json: { now: null, points: [], cpu_peak: null, memory_peak: null, old_node: null, room: null } }))
    await page.route('**/v1.WorkloadService/UpdateWorkload', (route) => route.fulfill({ json: { workload: route.request().postDataJSON().workload } }))
    await page.route('**/v1.WorkloadService/Deploy', (route) => route.fulfill({ json: {} }))
    await signedIn(page)
    await page.goto(`/projects/p1/workloads/a1${section}`)
    await expect(page.getByRole('heading', { name: 'web', level: 1 })).toBeVisible()
  }
  const update = (page: Page) => page.waitForRequest(/UpdateWorkload$/).then((request) => request.postDataJSON().workload)

  test('the summary says where it opens, where it runs and what is next', async ({ page }) => {
    await open(page)
    await expect(page.getByRole('link', { name: 'Open', exact: true })).toHaveAttribute('href', 'http://10.0.0.4:30001')
    await expect(page.getByText('fra-2')).toBeVisible()
    await expect(page.getByRole('row')).toHaveCount(4) // the header and the last three
    // It has variables already: only the domain is missing.
    await expect(page.getByRole('link', { name: 'Add its variables' })).toHaveCount(0)
    await page.getByRole('button', { name: 'Hide' }).click()
    await page.reload()
    await expect(page.getByText('fra-2')).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Next steps' })).toHaveCount(0)

    await page.setViewportSize({ width: 390, height: 844 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  })

  test('a deployment that failed can be corrected in the same place', async ({ page }) => {
    await open(page, '', { status: 'failed', lastError: 'nginx:1.2999: not found' })
    const box = page.getByRole('alert').filter({ hasText: 'not found' })
    await expect(box).toContainText('The previous version is still running')
    await box.getByLabel('Image').fill('nginx:1.30')
    const saved = update(page)
    const deployed = page.waitForRequest(/WorkloadService\/Deploy$/)
    await box.getByRole('button', { name: 'Correct and deploy' }).click()
    // It keeps everything that the form does not show.
    expect(await saved).toMatchObject({ imageOrSource: 'nginx:1.30', replicaCount: 2, maxUnavailable: 2, requireKvm: true, affinityLabels: { disk: 'ssd' }, volumeMounts: APP.volumeMounts })
    expect((await deployed).postDataJSON()).toMatchObject({ workload: { id: 'a1' } })
  })

  test('only a version that worked and is not in use can come back', async ({ page }) => {
    await open(page, '/deployments')
    await expect(page.getByRole('row', { name: /Version 2/ })).toContainText('In use')
    await expect(page.getByRole('button', { name: 'Go back to this version' })).toHaveCount(1)
    const back = page.waitForRequest(/RollbackWorkload$/)
    await page.route('**/v1.WorkloadService/RollbackWorkload', (route) => route.fulfill({ json: {} }))
    await page.getByRole('row', { name: /Version 1/ }).getByRole('button').click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Go back to this version' }).click()
    expect((await back).postDataJSON()).toEqual({ workloadId: 'a1', releaseId: 'r1' })
  })

  test('the settings keep what they do not show', async ({ page }) => {
    await open(page, '/configuration')
    await expect(page.getByLabel('Page to open')).toHaveValue('/ok')
    await page.getByLabel('Page to open').fill('/health')
    let saved = update(page)
    await page.getByRole('button', { name: 'Save changes' }).click()
    const app = await saved
    expect(JSON.parse(app.probeSpecJson).readiness).toEqual({ type: 'http', path: '/health', period_seconds: 25 })
    expect(app).toMatchObject({ maxUnavailable: 2, scheduleStrategy: 'binpack', preferredZone: 'eu', preferredNodeId: 'n1', envVars: { TOKEN: '********', NORIX_AUTOSCALE: '1', NORIX_AUTOSCALE_MAX: '4' } })

    // The variables do not show the settings of the automatic replicas, and do not delete them.
    await page.goto('/projects/p1/workloads/a1/environment-variables')
    await expect(page.locator('input[value="TOKEN"]')).toBeVisible()
    await expect(page.locator('input[value="NORIX_AUTOSCALE"]')).toHaveCount(0)
    saved = update(page)
    await page.getByRole('button', { name: 'Save changes' }).click()
    expect((await saved).envVars).toEqual(APP.envVars)
  })

  const GIT = { sourceKind: 'git', gitUrl: 'https://github.com/acme/web.git', gitRef: 'main', dockerfilePath: 'Dockerfile' }
  /** The deploy key of the app in a server that has `key`. */
  const keyServer = async (page: Page, key: string) => {
    const calls: string[] = []
    await page.route('**/api/webhooks/workloads/a1', (route) => route.fulfill({ json: { webhooks: [] } }))
    await page.route('**/api/apps/a1/deploy-key', (route) => {
      const method = route.request().method()
      if (method !== 'GET') calls.push(method)
      if (method === 'POST') key = `ssh-ed25519 made-${calls.length}`
      if (method === 'DELETE') key = ''
      return key || method === 'DELETE' ? route.fulfill({ json: { public_key: key } }) : route.fulfill({ status: 404, body: 'not found' })
    })
    return calls
  }

  test('an app of a connected account shows its old webhooks, to revoke them (#678)', async ({ page }) => {
    let webhooks = [{ id: 'w1', created_at: new Date().toISOString() }]
    await page.route('**/api/webhooks/workloads/a1', (route) => route.fulfill({ json: { webhooks } }))
    await page.route('**/api/webhooks/workloads/a1/w1', (route) => { webhooks = []; return route.fulfill({ json: {} }) })
    await page.route('**/api/apps/a1/git', (route) => route.fulfill({ json: { link: { connection_id: 'c1', provider: 'github', account: 'acme', repository_id: 1, repository: 'acme/web', on_push: false, on_pull_request: false } } }))
    await open(page, '/configuration', GIT)
    await expect(page.getByText('Webhooks from before')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Create webhook' })).toHaveCount(0)
    await page.getByRole('button', { name: 'Revoke' }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Revoke' }).click()
    await expect(page.getByText('Webhooks from before')).toHaveCount(0)
  })

  test('an app gets a key, and then its link uses it (#328)', async ({ page }) => {
    const calls = await keyServer(page, '')
    await open(page, '/configuration', GIT)
    await page.getByRole('button', { name: 'Create a key' }).click()
    const dialog = page.getByRole('dialog', { name: 'Let Norix read your repository' })
    await expect(dialog.getByTestId('deploy-key')).toHaveText('ssh-ed25519 made-1')
    // Until it is added, the app keeps the link that works now.
    await dialog.getByRole('button', { name: 'Later' }).click()
    await expect(page.getByText('This key is not used yet')).toBeVisible()
    const saved = update(page)
    await page.getByRole('button', { name: 'Use the key' }).click()
    expect(await saved).toMatchObject({ gitUrl: 'git@github.com:acme/web.git', gitRef: 'main', replicaCount: 2 })
    expect(calls).toEqual(['POST'])
  })

  test('changing and removing a key ask first (#328)', async ({ page }) => {
    const calls = await keyServer(page, 'ssh-ed25519 first')
    await open(page, '/configuration', { ...GIT, gitUrl: 'git@github.com:acme/web.git' })
    await expect(page.getByTestId('deploy-key-saved')).toHaveText('ssh-ed25519 first')
    const question = page.getByRole('alertdialog')
    for (const name of ['Change the key', 'Remove the key']) {
      await page.getByRole('button', { name }).click()
      await question.getByRole('button', { name: 'Cancel' }).click()
    }
    expect(calls).toEqual([])

    await page.getByRole('button', { name: 'Change the key' }).click()
    await question.getByRole('button', { name: 'Change the key' }).click()
    await expect(page.getByTestId('deploy-key')).toHaveText('ssh-ed25519 made-1')
    await page.getByRole('button', { name: 'I have added it' }).click()
    await expect(page.getByTestId('deploy-key-saved')).toHaveText('ssh-ed25519 made-1')

    await page.getByRole('button', { name: 'Remove the key' }).click()
    await question.getByRole('button', { name: 'Remove the key' }).click()
    await expect(page.getByRole('button', { name: 'Create a key' })).toBeVisible()
    expect(calls).toEqual(['POST', 'DELETE'])
  })

  test('a Compose app has the key when its link is SSH (#328)', async ({ page }) => {
    let gitUrl = 'https://github.com/acme/todo.git'
    const stack = () => ({ id: 's1', projectId: 'p1', name: 'todo', gitUrl, gitRef: 'main', composePath: 'compose.yml', desiredAction: 'up', status: 'failed', services: [] })
    await page.route('**/v1.WorkloadService/GetComposeStack', (route) => route.fulfill({ json: { stack: stack(), logs: [] } }))
    await page.route('**/api/compose/s1/deploy-key', (route) => route.fulfill({ json: { public_key: 'ssh-ed25519 of-compose' } }))
    await signedIn(page)
    await page.goto('/projects/p1/compose/s1/settings')
    await expect(page.getByRole('heading', { name: 'Settings' })).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Private repository' })).toHaveCount(0)
    gitUrl = 'git@github.com:acme/todo.git'
    await page.reload()
    await expect(page.getByTestId('deploy-key-saved')).toHaveText('ssh-ed25519 of-compose')
  })

  test('a member sees the key and cannot change it (#328)', async ({ page }) => {
    await keyServer(page, 'ssh-ed25519 first')
    await open(page, '/configuration', GIT)
    await page.addInitScript(() => localStorage.setItem('norix_session_user', JSON.stringify({ id: 'e2e', email: 'e2e@example.com', name: 'Member', role: 3 })))
    await page.reload()
    await expect(page.getByTestId('deploy-key-saved')).toHaveText('ssh-ed25519 first')
    await expect(page.getByText('Only an owner or an administrator can create, change or remove the key.')).toBeVisible()
    await expect(page.getByRole('button', { name: /the key$/ })).toHaveCount(0)
  })

  test('the logs are what the app writes, and a failed backup says why', async ({ page }) => {
    await open(page, '/logs')
    await expect(page.getByText('POST /cart 500')).toBeVisible()
    await page.goto('/projects/p1/workloads/a1/volumes')
    await expect(page.getByText('no space left')).toBeVisible()
  })

  test('a domain is added from the app', async ({ page }) => {
    await open(page, '/domains')
    await page.route('**/api/domains', (route) => route.fulfill({ json: { domains: [] } }))
    await page.route('**/v1.WorkloadService/AssignDomain', (route) => route.fulfill({ json: { route: { id: 'dom1', workloadId: 'a1', hostname: 'shop.example.com' } } }))
    await page.getByLabel('Domain', { exact: true }).fill('shop.example.com')
    await page.getByRole('button', { name: 'Add domain' }).click()
    await expect(page).toHaveURL(/\/domains\/dom1$/)
  })
})
