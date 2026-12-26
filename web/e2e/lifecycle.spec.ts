import { expect, test } from '@playwright/test'
import {
  apiURL,
  connectPost,
  ensureSessionToken,
  fullStackEnabled,
  requireE2E,
  uiLogin,
} from './helpers'

/**
 * Bootstrap → project → image app → domain → logs → delete.
 *
 * UI steps that need an online Docker agent (Deploy → running) are skipped unless
 * NORIX_E2E_FULL=1. API-level CreateWorkload / AssignDomain / GetWorkloadLogs /
 * DeleteWorkload always run when NORIX_E2E=1.
 */
test.describe('Norix lifecycle', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  test('API: create project, image workload, domain, logs, delete', async ({ request }) => {
    const token = await ensureSessionToken(request)
    const suffix = Date.now()

    const projectRes = await connectPost(request, '/v1.ProjectService/CreateProject', {
      name: `e2e-api-${suffix}`,
    }, token)
    expect(projectRes.ok()).toBeTruthy()
    const projectBody = await projectRes.json() as { project?: { id?: string; name?: string } }
    const projectId = projectBody.project?.id
    expect(projectId).toBeTruthy()

    const workloadRes = await connectPost(request, '/v1.WorkloadService/CreateWorkload', {
      workload: {
        projectId,
        name: `web-${suffix}`,
        runtime: 'RUNTIME_TYPE_CONTAINER',
        imageOrSource: 'nginx:alpine',
        containerPort: 80,
        sourceKind: 'image',
        cpuShares: 1024,
        memoryLimitMb: '512',
        replicaCount: 1,
        scheduleStrategy: 'spread',
        preferredZone: 'default',
      },
    }, token)
    expect(workloadRes.ok()).toBeTruthy()
    const workloadBody = await workloadRes.json() as { workload?: { id?: string; name?: string } }
    const workloadId = workloadBody.workload?.id
    expect(workloadId).toBeTruthy()

    if (fullStackEnabled()) {
      const deploy = await connectPost(request, '/v1.WorkloadService/Deploy', {
        workload: { id: workloadId },
        containerPort: 80,
      }, token)
      // Agent required for 200; surface status for debugging when FULL=1.
      expect([200, 400, 409, 503]).toContain(deploy.status())
    }

    const hostname = `e2e-${suffix}.localhost`
    const domainRes = await connectPost(request, '/v1.WorkloadService/AssignDomain', {
      workloadId,
      hostname,
      tlsMode: 'internal',
    }, token)
    expect(domainRes.ok()).toBeTruthy()
    const domainBody = await domainRes.json() as { route?: { hostname?: string } }
    expect(domainBody.route?.hostname).toBe(hostname)

    const logsRes = await connectPost(request, '/v1.WorkloadService/GetWorkloadLogs', {
      workloadId,
      tailLines: 40,
    }, token)
    expect(logsRes.ok()).toBeTruthy()

    const del = await connectPost(request, '/v1.WorkloadService/DeleteWorkload', {
      id: workloadId,
    }, token)
    expect(del.ok()).toBeTruthy()

    const list = await connectPost(request, '/v1.WorkloadService/ListWorkloads', {
      projectId,
    }, token)
    expect(list.ok()).toBeTruthy()
    const listBody = await list.json() as { workloads?: Array<{ id?: string; status?: string }> }
    const stillThere = (listBody.workloads || []).find((w) => w.id === workloadId && w.status !== 'deleting')
    expect(stillThere).toBeFalsy()
  })

  // Everything through the web, with a real agent: what a person does the first day.
  test('UI: create, deploy, open, change, roll back, assign a domain and delete an application', async ({ page, request }) => {
    test.skip(!fullStackEnabled(), 'NORIX_E2E_FULL=1 and an online agent required')
    test.setTimeout(420_000)
    const stamp = Date.now()
    const project = `e2e-ui-${stamp}`
    const app = `web-${stamp}`
    const hostname = `ui-${stamp}.localhost`
    const token = await ensureSessionToken(request)
    const find = async () => {
      const projects = await (await connectPost(request, '/v1.ProjectService/ListProjects', {}, token)).json()
      const projectId = projects.projects.find((item: { name: string }) => item.name === project).id
      const list = await (await connectPost(request, '/v1.WorkloadService/ListWorkloads', { projectId }, token)).json()
      return (list.workloads ?? []).find((item: { name: string }) => item.name === app)
    }
    await uiLogin(page)

    await page.getByRole('navigation', { name: 'Main navigation' }).getByRole('link', { name: 'Projects', exact: true }).click()
    await page.getByRole('button', { name: 'New project' }).click()
    await page.getByLabel('Name').fill(project)
    await page.getByRole('button', { name: 'Create project' }).click()
    await expect(page.getByRole('heading', { name: project, level: 1 })).toBeVisible()
    await page.goto(`${page.url().replace(/[?#].*/, '')}/new/application?source=image`)

    await page.locator('#workload-name').fill(app)
    await page.locator('#workload-image').fill('nginx:alpine')
    await page.locator('#workload-port').fill('80')
    await page.locator('button[type=submit]:visible').click()
    await expect(page.getByRole('heading', { name: app, level: 1 })).toBeVisible()

    if ((await find()).status !== 'running') {
      const deploy = page.getByRole('button', { name: /^(Deploy|Start)$/ }).first()
      if (await deploy.isVisible()) await deploy.click()
    }
    await expect.poll(async () => (await find()).status, { timeout: 90_000 }).toBe('running')
    const { hostPort } = await find()
    expect((await request.get(`http://127.0.0.1:${hostPort}/`)).ok()).toBeTruthy()

    // A new version, and back to the first one (docs/user/walkthrough.md, step 5).
    const running = async () => {
      const app = await find()
      return app.status === 'running' && app.observedGeneration === app.desiredGeneration ? app.imageOrSource : app.status
    }
    await page.getByRole('link', { name: 'Configuration' }).click()
    await page.locator('#edit-image').fill('nginx:stable-alpine')
    await page.getByRole('button', { name: 'Save changes' }).click()
    await expect(page.getByText('Details saved.')).toBeVisible()
    await page.getByRole('button', { name: 'Deploy', exact: true }).first().click()
    await expect.poll(running, { timeout: 120_000 }).toBe('nginx:stable-alpine')
    await page.getByRole('link', { name: 'Deployments' }).click()
    await page.getByRole('button', { name: 'Go back to this version' }).nth(1).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Go back to this version' }).click()
    await expect.poll(running, { timeout: 120_000 }).toBe('nginx:alpine')

    await page.goto('/domains')
    // While the list loads, the empty page has the same button.
    await page.getByRole('button', { name: 'Add domain' }).first().click()
    await page.locator('#domain-project').selectOption({ label: project })
    await page.locator('#domain-workload').selectOption({ index: 1 })
    await page.locator('#hostname').fill(hostname)
    await page.getByRole('dialog').locator('button[type=submit]').click()
    // Norix opens the page of the new domain.
    await expect(page.getByRole('heading', { name: hostname })).toBeVisible()

    // The application is shown as "deleting" until the agent removes its container (#293).
    const { id, projectId } = await find()
    await page.goto(`/projects/${projectId}/workloads/${id}`)
    await page.locator('[data-slot=button-group]:visible button').last().click()
    await page.getByRole('menuitem', { name: 'Delete' }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
    await expect(page.getByText(`Deleting ${app}.`)).toBeVisible()
    // Without a proxy that confirms the removal of the domain, Norix waits two minutes.
    await expect.poll(find, { timeout: 150_000 }).toBeUndefined()
    await expect(page.getByText(app, { exact: true })).toHaveCount(0, { timeout: 15_000 })
    await expect(request.get(`http://127.0.0.1:${hostPort}/`)).rejects.toThrow()
    await page.goto('/domains')
    await expect(page.getByRole('heading', { name: 'Domains', level: 1 })).toBeVisible()
    await expect(page.getByText(hostname)).toHaveCount(0)
  })

  test('healthz still ok after lifecycle', async ({ request }) => {
    const response = await request.get(`${apiURL}/healthz`)
    expect(response.ok()).toBeTruthy()
  })
})
