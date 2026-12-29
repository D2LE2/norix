import { expect, test, type Page } from '@playwright/test'
import { connectPost, ensureSessionToken, fullStackEnabled, signedIn } from './helpers'

/** The web terminal with a real panel, a real agent and a real container (#698). */
test.describe('Web terminal', () => {
  test.skip(!fullStackEnabled(), 'needs an agent with Docker')

  let app = ''
  let project = ''

  test.beforeAll(async ({ request }) => {
    const token = await ensureSessionToken(request)
    const post = async (path: string, body: Record<string, unknown>) => {
      const answer = await connectPost(request, `/v1.${path}`, body, token)
      expect(answer.ok(), await answer.text()).toBeTruthy()
      return answer.json()
    }
    project = (await post('ProjectService/CreateProject', { name: `terminal-${Date.now()}` })).project.id
    const workload = {
      projectId: project, name: 'web', runtime: 'RUNTIME_TYPE_CONTAINER', imageOrSource: 'nginx:alpine', containerPort: 80,
      sourceKind: 'image', cpuShares: 1024, memoryLimitMb: '128', replicaCount: 1, scheduleStrategy: 'spread', preferredZone: 'default',
    }
    app = (await post('WorkloadService/CreateWorkload', { workload })).workload.id
    await post('WorkloadService/Deploy', { workload: { id: app }, containerPort: 80 })
    await expect.poll(async () => (await post('WorkloadService/ListWorkloads', { projectId: project })).workloads[0].status, { timeout: 90_000 })
      .toBe('running')
  })

  test.afterAll(async ({ request }) => {
    await connectPost(request, '/v1.WorkloadService/DeleteWorkload', { id: app }, await ensureSessionToken(request))
  })

  const rows = (page: Page) => page.locator('.xterm-rows')

  async function open(page: Page) {
    await signedIn(page)
    await page.goto(`/projects/${project}/workloads/${app}/terminal`)
    await page.getByRole('button', { name: 'Connect' }).click()
    await expect(rows(page)).toContainText(/[#$]/, { timeout: 20_000 })
    // The shell of Alpine asks where the cursor is, and the answer cannot arrive between two keys.
    await page.waitForTimeout(300)
  }

  async function run(page: Page, command: string) {
    await page.keyboard.type(command)
    await page.keyboard.press('Enter')
  }

  test('runs a command with accents, and follows the size of the window', async ({ page }) => {
    await open(page)
    await run(page, 'echo "<áé$((20 + 3))>"')
    await expect(rows(page)).toContainText('<áé23>')

    await run(page, 'stty size')
    const size = () => rows(page).textContent().then((text) => [...text!.matchAll(/(\d+) (\d+)/g)].pop()?.slice(1).map(Number))
    await expect.poll(size).toBeTruthy()
    const [, wide] = (await size())!
    await page.setViewportSize({ width: 390, height: 800 })
    await run(page, 'clear; stty size')
    await expect.poll(async () => (await size())?.[1]).toBeLessThan(wide)
  })

  test('two at the same time, and closing a page ends its programs', async ({ page, context }) => {
    await open(page)
    const second = await context.newPage()
    await open(second)
    await run(second, 'sleep 4242')
    await run(page, 'ps | grep -c "[s]leep 4242"')
    await expect(rows(page)).toContainText(/4242"\s*1/)

    await second.close()
    await run(page, 'clear; sleep 2; echo "left: $(ps | grep -c "[s]leep 4242")"')
    await expect(rows(page)).toContainText('left: 0')

    await run(page, 'exit')
    await expect(rows(page)).toContainText('The terminal is closed.')
    await expect(page.getByRole('button', { name: 'Connect' })).toBeVisible()
  })

  test('the terminal of the node, after a warning', async ({ page, request }) => {
    const nodes = await (await connectPost(request, '/v1.AgentService/ListNodes', {}, await ensureSessionToken(request))).json()
    await signedIn(page)
    await page.goto(`/nodes/${nodes.nodes.find((node: { name: string }) => node.name === 'browser').id}/shell`)
    await page.getByRole('button', { name: 'Connect' }).click()
    await page.getByRole('button', { name: 'Open the terminal' }).click()
    await expect(rows(page)).toContainText(/[#$]/, { timeout: 20_000 })
    await page.waitForTimeout(500) // the dialog has gone, and what is typed goes to the terminal
    await run(page, 'echo "on $((40 + 2)) $TERM"')
    await expect(rows(page)).toContainText('on 42 xterm-256color')
  })
})
