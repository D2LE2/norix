import { expect, test, type Page } from '@playwright/test'
import { looksGood } from './looks'
import { NOW, openSample, PAGES } from './sample'

/** What an app or a database uses, in its page (#820). It needs no control plane. */

const MB = 1048576
const now = Math.floor(NOW.getTime() / 1000)
const HOUR_OF_POINTS = Array.from({ length: 40 }, (_, i) => ({ at: now - 2400 + i * 60, cpu: i === 39 ? 18 : 10, memory: (600 + i) * MB }))
const CURRENT = { cpu: 19, cpu_node: 'nodo-1', memory: 706 * MB, memory_limit: 768 * MB, memory_node: 'nodo-2', node_memory: 8192 * MB }
const USAGE = { now: CURRENT, points: HOUR_OF_POINTS, cpu_peak: { at: now - 300, value: 22 }, memory_peak: { at: now - 300, value: 719 * MB }, old_node: null, room: { node: 'nodo-2', free_mb: 1638 } }

async function open(page: Page, usage: object, { app = {}, role = 1, theme = 'light', locale = 'en', path = PAGES.app as string } = {}) {
  await openSample(page, { theme, locale })
  await page.route('**/api/*/*/usage', (route) => route.fulfill({ json: { ...USAGE, ...usage } }))
  if (role !== 1) await page.addInitScript((role) => localStorage.setItem('norix_session_user', JSON.stringify({ id: 'u1', email: 'ana@example.com', name: 'Ana', role })), role)
  await page.route('**/v1.WorkloadService/ListWorkloads', async (route) => {
    const workload = { id: 'a1', projectId: 'p1', name: 'api', runtime: 'RUNTIME_TYPE_CONTAINER', imageOrSource: 'nginx:1.29', sourceKind: 'image', status: 'running', desiredGeneration: '2', ready: true,
      containerPort: 80, replicaCount: 1, memoryLimitMb: '768', environmentId: 'e1', envVars: { A: '********' }, placements: [{ index: 0, nodeName: 'nodo-2', status: 'running', ready: true }], ...app }
    await route.fulfill({ json: { workloads: [workload] } })
  })
  await page.goto(path)
  await expect(page.getByRole('main').getByRole('heading', { level: 1 })).toBeVisible()
}
const section = (page: Page) => page.getByRole('region', { name: 'Use', exact: true })

test('the summary shows the last hour, and the keys show each minute', async ({ page }) => {
  await open(page, {})
  const use = section(page)
  await expect(use.getByText('19 % of nodo-1')).toBeVisible()
  await expect(use.getByText('706 MB of 768 MB', { exact: true })).toBeVisible()
  await expect(use.getByText('Limit 768 MB')).toBeVisible()
  await expect(use.getByText('25 %')).toBeVisible()
  await expect(use.getByText(/Highest 719 MB, /)).toBeVisible()
  const cpu = use.getByRole('img', { name: /Processor\. The last hour\. Now: 19 % of nodo-1\. Highest 22 %/ })
  await cpu.focus()
  await page.keyboard.press('ArrowLeft')
  await expect(use.getByText(/^.+ 18 %$/)).toBeVisible()
  await expect(use.getByRole('link', { name: 'Compare with the others' })).toHaveAttribute('href', '/observability')
  await expect(use.getByRole('table')).toBeHidden()
  await use.getByText('See the data in a table').click()
  await expect(use.getByRole('row')).toHaveCount(41)
})

test('a minute without data is a gap', async ({ page }) => {
  await open(page, { points: HOUR_OF_POINTS.filter((_, i) => i < 10 || i > 20) })
  await expect(section(page).getByRole('img').first().locator('polyline')).toHaveCount(2)
})

test('with little memory left, the person gives it more in the same place', async ({ page }) => {
  await open(page, {})
  await expect(page.getByText('It uses 706 MB of 768 MB.')).toBeVisible()
  await page.getByRole('button', { name: 'Give it more memory' }).click()
  const window = page.getByRole('dialog', { name: 'Give more memory to api' })
  await expect(window.getByText('It can use 768 MB now.')).toBeVisible()
  await expect(window.getByLabel('Memory, at most')).toContainText('1 GB')
  await expect(window.getByText('nodo-2 has 1.6 GB that nobody reserved.')).toBeVisible()
  const update = page.waitForRequest(/UpdateWorkload$/)
  const deploy = page.waitForRequest(/WorkloadService\/Deploy$/)
  await page.route('**/v1.WorkloadService/UpdateWorkload', (route) => route.fulfill({ json: { workload: { ...(route.request().postDataJSON() as { workload: object }).workload } } }))
  await page.route('**/v1.WorkloadService/Deploy', (route) => route.fulfill({ json: {} }))
  await window.getByRole('button', { name: 'Save and deploy' }).click()
  expect((await update).postDataJSON().workload).toMatchObject({ id: 'a1', memoryLimitMb: '1024', containerPort: 80, envVars: { A: '********' } })
  await deploy
  await expect(window).toHaveCount(0)
})

test('the warning starts at 90 %, and an app without a limit has none', async ({ page }) => {
  await open(page, { now: { ...CURRENT, memory: 768 * 0.89 * MB } })
  await expect(section(page).getByRole('img')).toHaveCount(2)
  await expect(page.getByText('It has little memory left')).toHaveCount(0)
  await open(page, { now: { ...CURRENT, memory: 768 * 0.9 * MB } })
  await expect(page.getByText('It has little memory left')).toBeVisible()
  await open(page, { now: { ...CURRENT, memory: 8000 * MB, memory_limit: 0 } })
  await expect(section(page).getByText('All of nodo-2: 8 GB')).toBeVisible()
  await expect(page.getByText('It has little memory left')).toHaveCount(0)
})

test('who can only look sees the use, and not the button', async ({ page }) => {
  await open(page, {}, { role: 3 })
  await expect(page.getByText('It has little memory left')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Give it more memory' })).toHaveCount(0)
})

test('without data it says why, and never a zero', async ({ page }) => {
  const nothing = { now: null, points: [], cpu_peak: null, memory_peak: null }
  await open(page, { ...nothing, old_node: { id: 'n1', name: 'nodo-2' } })
  await expect(section(page).getByText('nodo-2 does not say yet what its apps use. Update its agent.')).toBeVisible()
  await expect(section(page).getByRole('link', { name: 'See nodo-2' })).toHaveAttribute('href', '/nodes/n1')
  await open(page, nothing)
  await expect(section(page).getByText('You will see it a minute after it starts.')).toBeVisible()
  await open(page, {}, { app: { status: 'stopped' } })
  await expect(section(page).getByText('It is stopped: it uses nothing.')).toBeVisible()
  await open(page, {}, { app: { status: 'asleep', idle: { seconds: 900, state: 'asleep' } } })
  await expect(section(page).getByText('It is asleep: it uses no processor and no memory.')).toBeVisible()
  await expect(section(page).getByRole('img')).toHaveCount(0)
  await open(page, { now: null }, { app: { replicaCount: 2 } })
  await expect(section(page).getByText('No data now')).toHaveCount(2)
  await expect(section(page).getByText('It has 2 replicas: you see the one that uses most.')).toBeVisible()
})

test('a database shows it before its backups', async ({ page }) => {
  await open(page, { now: { ...CURRENT, memory_limit: 0 }, room: null }, { path: PAGES.database })
  await expect(section(page).getByText('All of nodo-2: 8 GB')).toBeVisible()
  await expect(page.getByRole('main').getByRole('heading', { name: /^(Use|Backups)$/ })).toHaveText(['Use', 'Backups'])
})

test('it looks good', async ({ page }) => {
  test.setTimeout(180_000)
  await looksGood(page, 'usage-app', (look) => open(page, {}, look))
  await looksGood(page, 'usage-raise', async (look) => {
    await open(page, {}, look)
    await page.getByRole('button', { name: /Give it more memory|Subir la memoria/ }).click()
    await expect(page.getByRole('dialog')).toBeVisible()
  })
  await looksGood(page, 'usage-database', (look) => open(page, { now: { ...CURRENT, memory_limit: 0 }, room: null }, { ...look, path: PAGES.database }))
})
