import { expect, test, type Page } from '@playwright/test'
import { requireE2E, signedIn } from './helpers'

const NODE = {
  id: 'n1', name: 'fra-1', status: 'online', lastSeenAt: new Date().toISOString(), role: 'worker', zone: 'eu', labels: { disk: 'ssd' }, cpuUsagePercent: 20, memoryFreeMb: '900',
  capabilities: { dockerSocket: true, memoryTotalMb: '2000', cpuCores: 2, hostname: 'fra-1', agentVersion: '1.0.0' },
}
const resource = (kind: string, name: string, stays: boolean) => ({ kind, id: name, project_id: 'p1', name, status: 'running', replicas: 1, memory_mb: kind === 'app' ? 256 : 0, stays })

test.describe('Nodes (#301)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })
  const answer = async (page: Page, nodes: () => object[], resources: object[] = []) => {
    await page.route('**/v1.AgentService/ListNodes', (route) => route.fulfill({ json: { nodes: nodes() } }))
    await page.route('**/api/nodes/n1/resources', (route) => route.fulfill({ json: { resources } }))
    await page.route('**/status', (route) => route.fulfill({ json: { status: 'ok', version: '1.1.0', public_url: 'https://panel.example.com' } }))
    await signedIn(page)
  }

  test('one command connects a node, and the page says when it arrives', async ({ page }) => {
    const nodes: object[] = []
    let keys = 0
    await page.route('**/v1.AgentService/CreateJoinToken', (route) => {
      keys += 1
      return route.fulfill({ json: { token: `key-${keys}`, expiresAt: new Date().toISOString() } })
    })
    await answer(page, () => nodes)
    await page.goto('/nodes')
    await page.getByRole('link', { name: 'Connect a node' }).click()
    const command = page.getByTestId('join-command')
    await expect(command).toContainText("--control-plane 'https://panel.example.com'")
    await expect(command).toContainText('--version v1.1.0')
    await expect(command).toContainText("--token 'key-1'")
    expect(keys).toBe(1) // one visit, one key
    await expect(page.getByText('Waiting for your server')).toBeVisible()

    nodes.push(NODE)
    await expect(page.getByRole('heading', { name: 'fra-1 is connected' })).toBeVisible()
    await page.getByRole('link', { name: 'See the node' }).click()
    await expect(page).toHaveURL(/\/nodes\/n1$/)
  })

  test('before it empties a node, it says what stays', async ({ page }) => {
    let node: object = NODE
    await answer(page, () => [node], [resource('app', 'web', false), resource('database', 'orders', true)])
    await page.goto('/nodes/n1')
    await expect(page.getByRole('row', { name: /web/ })).toContainText('Moves to another node')
    await expect(page.getByRole('row', { name: /orders/ })).toContainText('its data is here')
    await expect(page.getByRole('link', { name: 'orders' })).toHaveAttribute('href', '/databases/orders')
    await page.route('**/v1.AgentService/DrainNode', (route) => {
      const { draining = false } = route.request().postDataJSON() as { draining?: boolean }
      node = { ...NODE, draining }
      return route.fulfill({ json: { node } })
    })
    await page.getByRole('button', { name: 'Empty', exact: true }).locator('visible=true').click()
    const dialog = page.getByRole('alertdialog')
    await expect(dialog).toContainText('The data is on this node: orders')
    await dialog.getByRole('button', { name: 'Empty' }).click()
    await expect(page.getByText('Still here: web')).toBeVisible()
    await page.getByRole('button', { name: 'Use again' }).locator('visible=true').click()
    await expect(page.getByText('Still here: web')).toHaveCount(0)

    await page.goto('/nodes/n1/settings')
    await expect(page.getByText('First empty it, or delete what stays: web, orders')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Remove node' })).toBeDisabled()
    const saved = page.waitForRequest(/UpdateNodeSchedule$/)
    await page.route('**/v1.AgentService/UpdateNodeSchedule', (route) => route.fulfill({ json: { node } }))
    await page.getByLabel('Zone').fill('us')
    await page.getByRole('button', { name: 'Save changes' }).click()
    expect((await saved).postDataJSON()).toEqual({ nodeId: 'n1', role: 'worker', zone: 'us', labels: { disk: 'ssd' } })
  })

  test('a node that does not answer says what to check, on a phone too', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await answer(page, () => [{ ...NODE, status: 'offline' }], [resource('app', 'a-very-long-name-of-an-application-that-does-not-fit', true)])
    await page.goto('/nodes/n1')
    await expect(page.getByText('systemctl status norix-agent')).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  })

  test('the control plane answers with what a node runs', async ({ page }) => {
    await signedIn(page)
    const answer = await page.evaluate(async () => {
      const response = await fetch('/api/nodes/nothing/resources', { headers: { Authorization: `Bearer ${localStorage.getItem('norix_session_token')}` } })
      return { status: response.status, body: await response.json() }
    })
    expect(answer).toEqual({ status: 200, body: { resources: [] } })
  })
})
