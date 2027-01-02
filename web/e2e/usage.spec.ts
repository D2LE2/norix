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

const UNLIMITED = { now: { ...CURRENT, memory: 342 * MB, memory_limit: 0 }, room: { node: 'nodo-2', free_mb: 5018 } }
/** The panel with one database, and what it gets when somebody saves its memory. */
async function openDatabase(page: Page, memoryLimitMb: string, usage: object, { path = PAGES.database as string, answer = { json: { database: {} } } as object, ...more } = {}) {
  await open(page, usage, { path: '/', ...more })
  await page.route('**/v1.DatabaseService/SetManagedDatabaseMemory', (route) => route.fulfill(answer))
  await page.route('**/v1.DatabaseService/GetManagedDatabase', (route) => route.fulfill({ json: { database: { id: 'd1', projectId: 'p1', environmentId: 'e1', engine: 'MANAGED_DATABASE_ENGINE_POSTGRES', name: 'orders', status: 'ready', nodeId: 'n1', connectionUri: 'postgres://x', memoryLimitMb } } }))
  await page.goto(path)
  await expect(page.getByRole('main').getByRole('heading', { level: 1 })).toBeVisible()
}

test('a database without a limit gets one in the same place', async ({ page }) => {
  await openDatabase(page, '0', UNLIMITED)
  await expect(section(page).getByText('342 MB with no limit')).toBeVisible()
  await expect(section(page).getByText('It has no memory limit. If it grows a lot, it can leave the other apps of nodo-2 without memory.')).toBeVisible()
  await section(page).getByRole('button', { name: 'Set a limit' }).click()
  const window = page.getByRole('dialog', { name: 'Set a limit for orders' })
  await expect(window.getByText('It uses 342 MB now. The change applies at once, without stopping the database.')).toBeVisible()
  await expect(window.getByText('nodo-2 has 4.9 GB that nobody reserved.')).toBeVisible()
  const size = window.getByLabel('Memory, at most')
  await expect(size).toContainText('512 MB')
  await size.click()
  await page.getByRole('option', { name: '256 MB' }).click()
  await window.getByRole('button', { name: 'Save' }).click()
  await expect(window.getByRole('alert')).toHaveText('It uses 342 MB now. Choose more, or it would restart.')
  await size.click()
  await page.getByRole('option', { name: '1 GB' }).click()
  const sent = page.waitForRequest(/SetManagedDatabaseMemory$/)
  await window.getByRole('button', { name: 'Save' }).click()
  expect((await sent).postDataJSON()).toEqual({ id: 'd1', memoryLimitMb: '1024' })
  await expect(window).toHaveCount(0)
})

test('a database with a limit has the same warning as an app, and its settings change it', async ({ page }) => {
  await openDatabase(page, '768', {})
  await expect(page.getByText('It has little memory left')).toBeVisible()
  await expect(page.getByText('It has no memory limit')).toHaveCount(0)
  await page.getByRole('button', { name: 'Give it more memory' }).click()
  await expect(page.getByRole('dialog', { name: 'Memory of orders' }).getByLabel('Memory, at most')).toContainText('1 GB')
  // The panel knows better than this page.
  await openDatabase(page, '512', UNLIMITED, { path: PAGES['database-settings'], answer: { status: 400, json: { code: 'failed_precondition', message: 'orders uses 700 MB now: choose more, or it would start again' } } })
  await expect(page.getByLabel('Memory, at most')).toContainText('512 MB')
  await expect(page.getByRole('button', { name: 'Save' })).toBeDisabled()
  await page.getByLabel('Memory, at most').click()
  await page.getByRole('option', { name: 'No limit' }).click()
  const sent = page.waitForRequest(/SetManagedDatabaseMemory$/)
  await page.getByRole('button', { name: 'Save' }).click()
  expect((await sent).postDataJSON()).toEqual({ id: 'd1' })
  await expect(page.getByRole('alert')).toHaveText('It uses 700 MB now. Choose more, or it would restart.')
  await openDatabase(page, '0', { now: null, points: [], old_node: { id: 'n1', name: 'nodo-2' } }, { path: PAGES['database-settings'] })
  await expect(page.getByText('The agent of nodo-2 is older and cannot limit the memory of a database. Update it.')).toBeVisible()
})

const COMPOSE = { now: { ...CURRENT, memory: 432 * MB, memory_limit: 0, node_memory: 4096 * MB }, services: [{ name: 'web', cpu: 9, memory: 214 * MB, memory_limit: 0 }, { name: 'cache', cpu: 0.4, memory: 60 * MB, memory_limit: 64 * MB }] }

test('a Compose app has its total, and what each service uses', async ({ page }) => {
  await open(page, COMPOSE, { path: PAGES.compose })
  await expect(section(page).getByText('The last hour, with all its services together.')).toBeVisible()
  await expect(section(page).getByText('432 MB of 4 GB')).toBeVisible()
  await expect(section(page).getByText('All of nodo-2: 4 GB')).toBeVisible()
  await expect(section(page).getByRole('status')).toHaveText('cache has little memory leftIt uses 60 MB of 64 MB. That limit is in your Compose file: raise `mem_limit` in cache and deploy again.')
  await expect(section(page).getByRole('button')).toHaveCount(0)
  const row = (name: string) => page.getByRole('row', { name: new RegExp(`^${name}`) })
  await expect(row('web')).toContainText('214 MB, no limit')
  await expect(row('cache')).toContainText('60 MB of 64 MB')
  await expect(row('cache')).toContainText('Little memory')
  // It ended: there is nothing to say, and not a zero.
  await expect(row('migrate').getByRole('cell')).toHaveText(['migrate', 'Completed', '—', '—', '—'])
  await expect(page.getByText('To keep a service from using too much, write mem_limit: 512m in your Compose file.')).toBeVisible()
  await open(page, { now: null, points: [], old_node: { id: 'n1', name: 'nodo-2' } }, { path: PAGES.compose })
  await expect(section(page).getByText('nodo-2 does not say yet what its apps use. Update its agent.')).toBeVisible()
})

test('it looks good', async ({ page }) => {
  test.setTimeout(180_000)
  await looksGood(page, 'usage-app', (look) => open(page, {}, look))
  await looksGood(page, 'usage-raise', async (look) => {
    await open(page, {}, look)
    await page.getByRole('button', { name: /Give it more memory|Subir la memoria/ }).click()
    await expect(page.getByRole('dialog')).toBeVisible()
  })
  await looksGood(page, 'usage-database', (look) => openDatabase(page, '0', UNLIMITED, look))
  await looksGood(page, 'usage-database-limit', async (look) => {
    await openDatabase(page, '0', UNLIMITED, look)
    await page.getByRole('button', { name: /Set a limit|Poner un límite/ }).click()
    await expect(page.getByRole('dialog').getByRole('combobox')).toBeVisible()
  })
  await looksGood(page, 'usage-compose', (look) => open(page, COMPOSE, { ...look, path: PAGES.compose }))
  await looksGood(page, 'usage-database-settings', (look) => openDatabase(page, '512', UNLIMITED, { ...look, path: PAGES['database-settings'] }))
})
