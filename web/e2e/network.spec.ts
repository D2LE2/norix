import { expect, test, type Page } from '@playwright/test'
import { connectPost, ensureSessionToken, requireE2E, signedIn } from './helpers'

const NODE = { name: 'server-1', status: 'online', wgAddress: '10.88.0.1/32', networkStatus: 'ready' }

test.describe('Networks (#304, #645)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  // Against the real panel: what is saved is what the page shows after a reload.
  test('an app is limited to some addresses, and then it is open again', async ({ page, request }) => {
    const token = await ensureSessionToken(request)
    const name = `red-${Date.now()}`
    const { project } = await (await connectPost(request, '/v1.ProjectService/CreateProject', { name }, token)).json()
    const created = await connectPost(request, '/v1.WorkloadService/CreateWorkload', { workload: { projectId: project.id, name, runtime: 'RUNTIME_TYPE_CONTAINER', imageOrSource: 'nginx:alpine', memoryLimitMb: 64 } }, token)
    expect(created.ok(), await created.text()).toBeTruthy()
    await signedIn(page)
    await page.goto('/network')
    const row = page.getByRole('row', { name: new RegExp(name) })
    await expect(row).toContainText('All the internet', { timeout: 15_000 })
    await expect(row).toContainText('No limit')

    await row.getByRole('button', { name: `Change the internet access of ${name}` }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByRole('radio', { name: /Only some addresses/ }).check()
    await dialog.getByRole('button', { name: 'Save changes' }).click()
    await expect(dialog.getByRole('alert')).toHaveText('Write at least one IP address.')
    await dialog.getByLabel('Allowed IP addresses').fill('203.0.113.10\napi.example.com')
    await dialog.getByRole('button', { name: 'Save changes' }).click()
    await expect(dialog.getByRole('alert')).toContainText('“api.example.com” is not an IP address')
    await dialog.getByLabel('Allowed IP addresses').fill('203.0.113.10\n198.51.100.7/24')
    await dialog.getByRole('button', { name: 'Save changes' }).click()
    await expect(dialog).toHaveCount(0)
    await page.reload()
    await expect(row).toContainText('203.0.113.10, 198.51.100.0/24')
    // Without a node it waits. With one that is not root, as in CI, it says that it is open, and why.
    await expect(row).toContainText(/Limited when it starts|Not limited.*nft/)

    await row.getByRole('button').click()
    await dialog.getByRole('radio', { name: /All the internet/ }).check()
    await dialog.getByRole('button', { name: 'Save changes' }).click()
    await expect(row).toContainText('No limit')
    await connectPost(request, '/v1.WorkloadService/DeleteWorkload', { id: (await created.json()).workload.id }, token)
  })

  const fake = async (page: Page, limits: object[], nodes: object[], applyEnabled = true) => {
    const answer = (path: string, json: object) => page.route(`**/${path}`, (route) => route.fulfill({ json }))
    await answer('v1.ProjectService/ListProjects', { projects: [{ id: 'p1', name: 'shop' }] })
    await answer('v1.WorkloadService/ListWorkloads', { workloads: ['web', 'mailer', 'worker', 'agent-ia'].map((name) => ({ id: name, projectId: 'p1', name, status: 'running', runtime: 'container' })) })
    await answer('v1.AgentService/ListEgressPolicies', { policies: limits })
    await answer('v1.AgentService/GetNetworkStatus', { applyEnabled, nodes })
    await signedIn(page)
    await page.goto('/network')
  }

  test('it says when a node does not apply a limit, and why', async ({ page }) => {
    await fake(page, [
      { workloadId: 'mailer', mode: 'allowlist', allowlist: ['203.0.113.10'], state: 'active' },
      { workloadId: 'worker', mode: 'deny', state: 'failed', message: 'server-1: nft is not installed on this node' },
      { workloadId: 'agent-ia', mode: 'deny', state: 'old_agent' },
    ], [{ ...NODE, nodeId: 'n1' }])
    await expect(page.getByRole('row', { name: /mailer/ })).toContainText('Limited')
    await expect(page.getByRole('row', { name: /worker/ })).toContainText('Not limitedserver-1 does not have the nftables program.')
    await expect(page.getByRole('row', { name: /agent-ia/ })).toContainText('Not limitedThe node has an old version')
    // With one node there is nothing to connect.
    await expect(page.getByText('Connection between your nodes')).toHaveCount(0)
    await page.setViewportSize({ width: 375, height: 800 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0)
  })

  test('with two nodes it shows their connection', async ({ page }) => {
    const second = { ...NODE, nodeId: 'n2', name: 'server-2', wgAddress: '10.88.0.2/32', networkStatus: 'degraded', lastError: 'wg-quick: no route' }
    await fake(page, [], [{ ...NODE, nodeId: 'n1' }, second])
    await expect(page.getByRole('row', { name: /server-1/ })).toContainText('10.88.0.1Ready')
    await expect(page.getByRole('row', { name: /server-2/ })).toContainText('wg-quick: no route')
  })
})
