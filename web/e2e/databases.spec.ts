import { expect, test, type Page } from '@playwright/test'
import { requireE2E, signedIn } from './helpers'

const HIDDEN = 'postgres://norix:***@norix-mdb-d1:5432/orders'
const COMPLETE = 'postgres://norix:s3cret@norix-mdb-d1:5432/orders'
const DATABASE = {
  id: 'd1', projectId: 'p1', environmentId: 'e1', environmentName: 'Production', engine: 'MANAGED_DATABASE_ENGINE_POSTGRES', name: 'orders', status: 'ready', nodeId: 'n1',
  connectionUri: HIDDEN, hostPort: 20001, backupSchedule: '0 3 * * *', backupKeep: 7, containerId: 'abc',
}
const APP = { id: 'a1', projectId: 'p1', environmentId: 'e1', name: 'shop', imageOrSource: 'nginx:alpine', status: 'running', assignedNodeId: 'n2', replicaCount: 1, containerPort: 80, envVars: { KEY: '••••' } }

test.describe('Databases (#303)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })
  const open = async (page: Page, path: string, { database = {}, operations = [], apps = [APP] }: { database?: object; operations?: object[]; apps?: object[] } = {}) => {
    const answers: Record<string, object> = {
      'DatabaseService/ListManagedDatabases': { databases: [{ ...DATABASE, ...database }] },
      'DatabaseService/GetManagedDatabase': { database: { ...DATABASE, ...database }, operations },
      'DatabaseService/RevealManagedDatabaseUri': { connectionUri: COMPLETE },
      'ProjectService/ListProjects': { projects: [{ id: 'p1', name: 'store' }] },
      'ProjectService/ListEnvironments': { environments: [{ id: 'e1', name: 'Production' }, { id: 'e2', name: 'Staging', isolated: true }] },
      'WorkloadService/ListWorkloads': { workloads: apps },
      'AgentService/ListNodes': { nodes: [{ id: 'n1', name: 'fra-1', status: 'online' }, { id: 'n2', name: 'fra-2', status: 'online' }] },
    }
    for (const [name, json] of Object.entries(answers)) await page.route(`**/v1.${name}`, (route) => route.fulfill({ json }))
    await signedIn(page)
    await page.goto(path)
  }

  test('the list says the state, the project and the last backup', async ({ page }) => {
    await open(page, '/databases')
    const row = page.getByRole('row', { name: /orders/ })
    await expect(row).toContainText('PostgreSQL 16')
    await expect(row).toContainText('Running')
    await expect(row).toContainText('Never')
    await expect(row.getByRole('link', { name: 'store' })).toHaveAttribute('href', '/projects/p1')
  })

  test('the password is hidden until someone asks for it', async ({ page }) => {
    await open(page, '/databases/d1')
    const address = page.getByTestId('database-address')
    await expect(address).toHaveText(HIDDEN)
    await page.getByRole('button', { name: 'Show the password' }).click()
    await expect(address).toHaveText(COMPLETE)
    await page.getByRole('button', { name: 'Hide the password' }).click()
    await expect(address).toHaveText(HIDDEN)
  })

  test('connecting saves the address in the app, and takes it to the node of the database', async ({ page }) => {
    await open(page, '/databases/d1')
    await page.route('**/v1.WorkloadService/UpdateWorkload', (route) => route.fulfill({ json: { workload: APP } }))
    await page.route('**/v1.WorkloadService/Deploy', (route) => route.fulfill({ json: { workload: APP } }))
    await page.getByRole('button', { name: 'Connect to an app' }).locator('visible=true').first().click()
    const form = page.getByRole('dialog')
    await expect(form).toContainText('Norix deploys it on fra-1.')
    await form.getByLabel('Name of the variable').fill('1 BAD')
    await form.getByRole('button', { name: 'Connect and deploy' }).click()
    await expect(form.getByRole('alert')).toContainText('Use only letters')
    await form.getByLabel('Name of the variable').fill('KEY')
    await expect(form).toContainText('The value of KEY is replaced.')
    await form.getByLabel('Name of the variable').fill('DATABASE_URL')
    const saved = page.waitForRequest(/UpdateWorkload$/)
    const deployed = page.waitForRequest(/WorkloadService\/Deploy$/)
    await form.getByRole('button', { name: 'Connect and deploy' }).click()
    const { workload } = (await saved).postDataJSON() as { workload: { envVars: object; preferredNodeId: string; imageOrSource: string } }
    expect(workload.envVars).toEqual({ KEY: '••••', DATABASE_URL: COMPLETE })
    expect(workload.preferredNodeId).toBe('n1')
    expect(workload.imageOrSource).toBe('nginx:alpine')
    await deployed
    await expect(page).toHaveURL(/\/projects\/p1\/workloads\/a1$/)
  })

  test('only the apps of its environment can use a database (#616)', async ({ page }) => {
    await open(page, '/databases/d1', { apps: [{ ...APP, environmentId: 'e2' }] })
    await page.getByRole('button', { name: 'Connect to an app' }).locator('visible=true').first().click()
    await expect(page.getByRole('dialog')).toContainText('This environment has no apps yet.')
  })

  test('an app that cannot move does not pretend to work', async ({ page }) => {
    await open(page, '/databases/d1', { apps: [{ ...APP, volumeMounts: [{ name: 'data', mountPath: '/data' }] }] })
    await page.getByRole('button', { name: 'Connect to an app' }).locator('visible=true').first().click()
    const form = page.getByRole('dialog')
    await expect(form.getByRole('alert')).toContainText('shop has its data on another node')
    await expect(form.getByRole('button', { name: 'Connect and deploy' })).toBeDisabled()
  })

  test('a failed backup is seen from the summary, on a phone too', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    const operations = [{ id: 'b1', kind: 'backup', status: 'failed', scheduled: true, error: 'no space left on device', createdAt: '1766700000' }]
    await open(page, '/databases/d1', { database: { name: 'a-very-long-name-of-a-database-that-does-not-fit' }, operations })
    await expect(page.getByText('The last backup failed.')).toBeVisible()
    await page.getByRole('link', { name: 'See the backups' }).click()
    await expect(page.getByText('no space left on device').first()).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  })
})
