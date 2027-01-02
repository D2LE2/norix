import { expect, test, type Page } from '@playwright/test'
import { requireE2E, signedIn } from './helpers'

const minute = (ago: number) => Math.floor(Date.now() / 1000) - ago * 60

test.describe('Metrics (#308)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  const points = Array.from({ length: 50 }, (_, i) => ({ at: minute(55 - i), cpu: i === 20 ? 81 : 20 + (i % 5) * 3, memory_free_mb: 2048 - i * 10 }))
  const node = { id: 'n1', name: 'main', status: 'online', cpu: 23, memory_total_mb: 4096, memory_free_mb: 1536, disk_free_mb: 20480, last_seen: minute(0), points, cpu_peak: { at: minute(35), value: 81 }, memory_peak: { at: minute(6), value: 2538 } }
  const failure = { id: 1, kind: 'deploy.failed', resource_type: 'workload', resource_id: 'w1', project_id: 'p1', name: 'shop', at: new Date().toISOString() }
  const open = async (page: Page, answer: object) => {
    await page.route('**/api/metrics?*', (route) => route.fulfill({ json: { period: 'hour', step: 60, apps: [], ...answer } }))
    await signedIn(page)
    await page.goto('/observability')
  }

  test('each node shows its last hour, and the arrow keys show each minute', async ({ page }) => {
    await open(page, { nodes: [node, { ...node, id: 'n2', name: 'old', status: 'offline', last_seen: minute(95), points: [], cpu_peak: null, memory_peak: null }], failures: [failure, { ...failure, id: 2, kind: 'node.down', resource_type: 'node', name: '' }] })
    const cpu = page.getByRole('img', { name: /Processor\. The last hour\. Now: 23 %\. Highest 81 %/ })
    await expect(cpu).toBeVisible()
    await expect(page.getByText('2.5 GB of 4 GB')).toBeVisible()
    await cpu.focus()
    await page.keyboard.press('ArrowLeft')
    await expect(page.getByText('32 %')).toBeVisible()
    await page.keyboard.press('ArrowLeft')
    await expect(page.getByText('29 %')).toBeVisible()
    await expect(page.getByText('It does not answer. The last time was 1 h ago.')).toBeVisible()
    await expect(page.getByText('It is off. Norix has no data from that time.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'shop' })).toHaveAttribute('href', '/projects/p1/workloads/w1/deployments')
    await expect(page.getByText('A node stopped answering: it no longer exists')).toBeVisible()
  })

  test('the search asks only when it is sent, and says when nothing matches', async ({ page }) => {
    const asked: string[] = []
    await page.route('**/v1.MetricsService/QueryLogs', (route) => {
      const { query } = route.request().postDataJSON() as { query: string }
      asked.push(query)
      return route.fulfill({ json: { segments: query === 'redis' ? [{ id: '1', projectId: 'p1', workloadId: 'w1', body: 'Connected to Redis', timestamp: String(minute(3)) }] : [] } })
    })
    await page.route('**/v1.ProjectService/ListProjects', (route) => route.fulfill({ json: { projects: [{ id: 'p1', name: 'web' }] } }))
    await page.route('**/v1.WorkloadService/ListWorkloads', (route) => route.fulfill({ json: { workloads: [{ id: 'w1', projectId: 'p1', name: 'shop' }] } }))
    await open(page, { nodes: [node], failures: [] })
    await expect(page.getByText('What failed')).toHaveCount(0)
    const box = page.getByLabel('Text to look for')
    await box.pressSequentially('redis')
    expect(asked).toEqual([])
    await box.press('Enter')
    await expect(page.getByText('Connected to Redis')).toBeVisible()
    await expect(page.getByRole('link', { name: 'shop' })).toHaveAttribute('href', '/projects/p1/workloads/w1/logs')
    await box.fill('nothing')
    await page.getByRole('button', { name: 'Search', exact: true }).last().click()
    await expect(page.getByText('No line has that text.')).toBeVisible()
    expect(asked).toEqual(['redis', 'nothing'])
  })

  test('without nodes it says the next step, and an error is not an empty page', async ({ page }) => {
    await open(page, { nodes: [], failures: [] })
    await expect(page.getByRole('link', { name: 'Connect a node' }).last()).toHaveAttribute('href', '/nodes/new')
    await page.unroute('**/api/metrics?*')
    await page.route('**/api/metrics?*', (route) => route.fulfill({ status: 500, body: 'broken' }))
    await page.reload()
    await expect(page.getByRole('alert').getByRole('button')).toBeVisible()
    await expect(page.getByText('No data yet')).toHaveCount(0)
  })
})
