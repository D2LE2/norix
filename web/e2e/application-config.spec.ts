import { expect, test, type APIRequestContext } from '@playwright/test'
import { connectPost, ensureSessionToken, requireE2E, signedIn } from './helpers'

async function gitApp(request: APIRequestContext) {
  const token = await ensureSessionToken(request)
  const project = await connectPost(request, '/v1.ProjectService/CreateProject', { name: `e2e-config-${Date.now()}` }, token)
  const projectId = (await project.json()).project.id as string
  const response = await connectPost(request, '/v1.WorkloadService/CreateWorkload', {
    workload: {
      projectId, name: 'config', runtime: 'RUNTIME_TYPE_CONTAINER', imageOrSource: 'nginx:alpine', containerPort: 8123,
      volumeMounts: [{ name: 'config', mountPath: '/config', readOnly: true }],
      sourceKind: 'git', // an address, so that the test needs no DNS
      gitUrl: 'https://1.1.1.1/web.git', gitRef: 'main', envVars: { MODE: 'e2e' },
      cpuShares: 1024, memoryLimitMb: '64', replicaCount: 1,
    },
  }, token)
  expect(response.ok(), await response.text()).toBeTruthy()
  return `/projects/${projectId}/workloads/${(await response.json()).workload.id}`
}

test.describe('Application configuration', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  test('a direct link shows the saved values (#514)', async ({ page, request }) => {
    const path = await gitApp(request)
    await signedIn(page)
    await page.goto(`${path}/configuration`)
    await expect(page.locator('#edit-name')).toHaveValue('config')
    await expect(page.locator('#edit-git')).toHaveValue('https://1.1.1.1/web.git')

    // The page loads the application every 4 seconds: that must not undo what the user types.
    await page.locator('#edit-name').fill('typed')
    await page.waitForTimeout(5000)
    await expect(page.locator('#edit-name')).toHaveValue('typed')
    await page.goto(`${path}/environment-variables`)
    await expect(page.locator('input[value="MODE"]')).toBeVisible()
  })

  test('the memory limit can be changed (#573)', async ({ page, request }) => {
    const path = await gitApp(request)
    await signedIn(page)
    await page.goto(`${path}/configuration`)
    await expect(page.locator('#edit-memory')).toHaveValue('64')
    await page.locator('#edit-memory').fill('128')
    await page.locator('#edit-memory').press('Enter')
    await expect(page.getByText('Details saved.')).toBeVisible()
    // The form starts again when the save ends, with the new value (#300).
    await expect(page.getByRole('button', { name: 'Save changes' })).toBeEnabled()
    await expect(page.locator('#edit-memory')).toHaveValue('128')
    await page.goto(`${path}/configuration`)
    await expect(page.locator('#edit-memory')).toHaveValue('128')
  })

  test('a volume can be added, and a read-only one stays read-only (#583)', async ({ page, request }) => {
    const path = await gitApp(request)
    await signedIn(page)
    await page.goto(`${path}/volumes`)
    await expect(page.getByLabel('Volume name 1')).toHaveValue('config')
    await page.getByRole('button', { name: 'Add volume' }).click()
    await page.getByLabel('Volume name 2').fill('data')
    await page.getByRole('button', { name: 'Save changes' }).click()
    await expect(page.getByText('Each volume needs a name and a mount path.')).toBeVisible()

    await page.getByLabel('Mount path 2').fill('/data')
    const update = page.waitForRequest(/UpdateWorkload$/)
    await page.getByRole('button', { name: 'Save changes' }).click()
    expect((await update).postDataJSON().workload.volumeMounts).toEqual([
      { name: 'config', mountPath: '/config', readOnly: true },
      { name: 'data', mountPath: '/data' },
    ])
    await expect(page.getByText('Details saved.')).toBeVisible()
    await page.goto(`${path}/volumes`)
    await expect(page.getByLabel('Mount path 2')).toHaveValue('/data')
  })

  test('push webhooks: create, show the secret once, revoke (#367)', async ({ page, request }) => {
    const path = await gitApp(request)
    await signedIn(page)
    await page.goto(`${path}/configuration`)
    await page.getByRole('button', { name: 'Create webhook' }).click()
    const url = await page.getByTestId('webhook-url').textContent()
    const secret = await page.getByTestId('webhook-secret').textContent()
    expect(url).toMatch(/^http.*\/hooks\/github\/.+/)
    expect(url).not.toContain(secret)

    await page.reload()
    await expect(page.getByText('never used')).toBeVisible()
    await expect(page.getByTestId('webhook-secret')).toHaveCount(0)
    await page.getByRole('button', { name: 'Revoke' }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Revoke' }).click()
    await expect(page.getByText('No webhooks yet.')).toBeVisible()
  })
})
