import { createHash } from 'node:crypto'
import { expect, test, type APIRequestContext, type Page } from '@playwright/test'
import { connectPost, ensureSessionToken, requireE2E } from './helpers'

/**
 * Contract of every delete (#292): an error is readable inside the dialog and nothing disappears;
 * a success says what happened. Only the response of the delete itself is faked.
 */
test.describe('Destructive actions', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  async function call<T>(request: APIRequestContext, token: string, path: string, body: object): Promise<T> {
    const response = await connectPost(request, path, { ...body }, token)
    expect(response.ok(), `${path}: ${await response.text()}`).toBeTruthy()
    return await response.json() as T
  }

  async function seed(request: APIRequestContext, appName: string) {
    const token = await ensureSessionToken(request)
    const { project } = await call<{ project: { id: string } }>(request, token, '/v1.ProjectService/CreateProject', {
      name: `destroy-${Date.now()}`,
    })
    const { workload } = await call<{ workload: { id: string } }>(request, token, '/v1.WorkloadService/CreateWorkload', {
      workload: {
        projectId: project.id, name: appName, runtime: 'RUNTIME_TYPE_CONTAINER', imageOrSource: 'nginx:alpine',
        containerPort: 80, sourceKind: 'image', memoryLimitMb: '256', replicaCount: 1,
      },
    })
    const names = async () => {
      const list = await call<{ workloads?: Array<{ name: string; status: string }> }>(
        request, token, '/v1.WorkloadService/ListWorkloads', { projectId: project.id })
      return (list.workloads ?? []).filter((item) => item.status !== 'deleting').map((item) => item.name)
    }
    return { token, projectId: project.id, workloadId: workload.id, names }
  }

  /** Signs in without the form: a full page load right after it can miss the stored session. */
  async function open(page: Page, token: string, path: string) {
    await page.addInitScript((value) => {
      localStorage.setItem('norix_session_token', value)
      localStorage.setItem('norix_session_user', JSON.stringify({ id: 'e2e', email: 'e2e@example.com', name: 'E2E', role: 1 }))
    }, token)
    await page.goto(path)
  }

  test('domain: a network error stays readable in the dialog, and a retry works', async ({ page, request }) => {
    const { token, workloadId } = await seed(request, 'web')
    const hostname = `destroy-${Date.now()}.localhost`
    const { route } = await call<{ route: { id: string } }>(request, token, '/v1.WorkloadService/AssignDomain', {
      workloadId, hostname, tlsMode: 'internal',
    })
    await open(page, token, `/domains/${route.id}`)
    await page.route('**/UnassignDomain', (r) => r.abort('internetdisconnected'))
    await page.getByRole('button', { name: 'Remove', exact: true }).first().click()
    const dialog = page.getByRole('alertdialog')
    await dialog.getByRole('button', { name: 'Remove' }).click()
    await expect(dialog.getByRole('alert')).toContainText('The panel does not answer')
    await expect(dialog.getByRole('alert')).not.toContainText('unknown')

    await page.unroute('**/UnassignDomain')
    await dialog.getByRole('button', { name: 'Remove' }).click()
    await expect(page.getByText(`Removing ${hostname}`)).toBeVisible()
    await expect(page).toHaveURL(/\/domains$/)
  })

  test('application: a server error keeps the application', async ({ page, request }) => {
    const { token, projectId, workloadId, names } = await seed(request, 'web')
    await open(page, token, `/projects/${projectId}/workloads/${workloadId}`)
    await page.route('**/DeleteWorkload', (r) => r.fulfill({
      status: 500, contentType: 'application/json', body: '{"code":"internal","message":"internal error"}',
    }))
    await page.locator('[data-slot=button-group]:visible button').last().click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    const dialog = page.getByRole('alertdialog')
    await dialog.getByRole('button', { name: 'Delete' }).click()
    await expect(dialog.getByRole('alert')).toContainText('The panel failed')
    expect(await names()).toEqual(['web'])

    await page.unroute('**/DeleteWorkload')
    await dialog.getByRole('button', { name: 'Delete' }).click()
    await expect(page.getByText('Deleting web.')).toBeVisible()
    await expect(page).toHaveURL(new RegExp(`/projects/${projectId}(\\?.*)?$`))
    expect(await names()).toEqual([])
  })

  test('preview: destroying it also deletes its application', async ({ page, request }) => {
    const pr = Date.now() % 1_000_000 + 1
    // The name that Norix gives to the application of a preview (#377).
    const code = createHash('sha256').update('acme/web').digest('hex').slice(0, 6)
    const { token, projectId, names } = await seed(request, `pr-${pr}-web-${code}`)
    await call(request, token, '/v1.PreviewService/UpsertPreview', {
      preview: { projectId, repo: 'acme/web', prNumber: pr, status: 'ready' },
    })
    await open(page, token, '/previews')
    const row = page.getByRole('row', { name: new RegExp(`#${pr}\\b`) })
    await expect(row.getByRole('link', { name: 'See the app' })).toHaveAttribute('href', new RegExp(`/projects/${projectId}/workloads/`))
    await row.getByRole('button', { name: /^Delete/ }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
    await expect(page.getByText('Its app is being deleted')).toBeVisible()
    expect(await names()).toEqual([])
  })
})
