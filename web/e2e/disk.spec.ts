import { expect, test, type Page } from '@playwright/test'
import { fullStackEnabled, signedIn } from './helpers'
import { openSample, PAGES } from './sample'

/** The disk of the nodes and the light that goes with it (#732, #733). */
const NODE = {
  id: 'n1', name: 'fra-1', status: 'online', lastSeenAt: '2026-12-20T10:00:00Z', cpuUsagePercent: 20, memoryFreeMb: '2400',
  capabilities: { dockerSocket: true, memoryTotalMb: '4000', cpuCores: 2, hostname: 'fra-1', agentVersion: '1.0.0' },
}
const FULL = { diskFreeMb: '2970', diskTotalMb: '81920', diskAlert: 'critical', diskUse: { dataMb: '21400', imagesMb: '16900', removableMb: '17600' } }
const FINE = { diskFreeMb: '40960', diskTotalMb: '81920', diskUse: { dataMb: '100', imagesMb: '100' } }
const HOME = { projects: [{ id: 'p1', name: 'Shop', environments: 1, resources: 1, failing: 0, busy: 0, running: 1 }], attention: [], deployments: [] }
const image = (name: string, app = '') => ({ name, sizeBytes: '2147483648', freesBytes: '1073741824', ...(app ? { appId: app, appName: app } : {}) })
const LIST = { id: 'list', nodeId: 'n1', status: 'done', listOnly: true, images: [image('norix/web:1', 'web'), image('norix/web:2', 'web'), image('old:3')] }

const answer = (page: Page, call: string, json: object | (() => object)) =>
  page.route(`**/v1.AgentService/${call}`, (route) => route.fulfill({ json: typeof json === 'function' ? (json as () => object)() : json }))
async function open(page: Page, path: string, node: object, { role = 1, home = HOME }: { role?: number; home?: object } = {}) {
  await openSample(page)
  await page.addInitScript((value) => localStorage.setItem('norix_session_user', JSON.stringify({ id: 'u1', email: 'ana@example.com', name: 'Ana', role: value })), role)
  await answer(page, 'ListNodes', { nodes: [{ ...NODE, ...node }] })
  await page.route('**/api/home', (route) => route.fulfill({ json: home }))
  await page.goto(path)
}
const light = (page: Page) => page.locator('.nx-light')
const mainButtons = (page: Page) => page.locator('[data-slot=button][data-variant=default]:visible')

test('Home says first which node has no space, with the only main button', async ({ page }) => {
  await open(page, '/', FULL, { home: { ...HOME, attention: [{ kind: 'app', id: 'a2', project_id: 'p1', name: 'mail', detail: '', answers: false, since: '2026-12-20T09:00:00Z' }] } })
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('fra-1 is running out of space')
  await expect(page.getByText('2.9 GB of disk are left.')).toBeVisible()
  await expect(page.getByRole('heading', { name: '1 more thing needs your attention' })).toBeVisible()
  await expect(light(page)).toHaveAttribute('data-level', 'urgent')
  await expect(mainButtons(page)).toHaveCount(1)
  await expect(page.getByRole('row', { name: /fra-1/ })).toContainText('96 %')
  await mainButtons(page).click()
  await expect(page).toHaveURL(/\/nodes\/n1\/clean$/)
})

test('the light says the same as a text', async ({ page }) => {
  await open(page, '/', FINE)
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Everything works')
  await expect(light(page)).toHaveAttribute('data-level', 'ok')
  await answer(page, 'ListNodes', { nodes: [{ ...NODE, ...FULL, diskAlert: 'low', diskFreeMb: '9000' }] })
  await page.reload()
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('fra-1 has little space left')
  await expect(light(page)).toHaveAttribute('data-level', 'warn')
  await page.goto('/nodes/n1')
  await expect(page.getByRole('heading', { name: 'Little space left' })).toBeVisible()
  await expect(light(page)).toHaveAttribute('data-level', 'warn')
  for (const path of [PAGES.projects, PAGES['app-logs'], '/nodes/n1/clean']) {
    await page.goto(path)
    await expect(page.getByRole('main').getByRole('heading').first()).toBeVisible()
    await expect(light(page), path).toHaveCount(0)
  }
})

test('without the disk of an old agent, there is no warning of 0 free', async ({ page }) => {
  await open(page, '/', { diskFreeMb: '0' })
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Everything works')
  await expect(page.getByRole('row', { name: /fra-1/ })).not.toContainText('Disk')
  await page.goto('/nodes/n1')
  await expect(page.getByRole('heading', { name: 'Use' })).toBeVisible()
  await expect(page.getByText(/free of/)).toHaveCount(0)
})

test('the page of the node says what fills the disk, and turns on the automatic cleanup', async ({ page }) => {
  let automatic = false
  await open(page, '/nodes/n1', FULL)
  await answer(page, 'ListNodes', () => ({ nodes: [{ ...NODE, ...FULL, automaticImageCleanup: automatic }] }))
  await expect(page.getByText('GB free of 80 GB')).toBeVisible()
  for (const [part, size] of [['Data of your apps and databases', '20.9 GB'], ['It can be removed', '17.2 GB'], ['The rest of the server', '22.5 GB'], ['Free', '2.9 GB']])
    await expect(page.getByRole('term').filter({ hasText: new RegExp(`^${part}$`) }).locator('xpath=..')).toContainText(size)
  await expect(page.getByText('The automatic cleanup is off')).toBeVisible()
  await page.route('**/v1.AgentService/SetNodeImageCleanup', (route) => {
    automatic = !!route.request().postDataJSON().automatic
    return route.fulfill({ json: { node: { ...NODE, ...FULL } } })
  })
  await page.getByRole('button', { name: 'Turn on' }).click()
  await expect(page.getByRole('button', { name: 'Turn off' })).toBeVisible()
  await expect(mainButtons(page)).toHaveCount(1)
})

test('it shows the exact list, removes only that one, and says how much it freed', async ({ page }) => {
  const asked: object[] = []
  let done = false
  await open(page, '/nodes', FULL)
  await answer(page, 'ListNodeImageCleanups', { cleanups: [] })
  await page.route('**/v1.AgentService/CleanNodeImages', (route) => {
    asked.push(route.request().postDataJSON())
    const cleanup = asked.length === 1 ? { ...LIST, status: 'pending', images: [] } : { id: 'clean', nodeId: 'n1', status: 'pending' }
    return route.fulfill({ json: { cleanup } })
  })
  await page.route('**/v1.AgentService/GetNodeImageCleanup', (route) => {
    const { id } = route.request().postDataJSON()
    const clean = done ? { id, status: 'done', freedBytes: '5368709120', images: [{ ...image('norix/web:1', 'web'), removed: true }, { ...image('old:3'), error: 'an app has just used it' }] } : { id, status: 'pending' }
    return route.fulfill({ json: { cleanup: id === 'list' ? LIST : clean } })
  })
  await page.goto('/nodes/n1/clean')
  await expect(page.getByText('The node answers in about 10 seconds.')).toBeVisible()
  await expect(page.getByText('Old versions of web')).toBeVisible()
  await expect(page.getByText('norix/web:2')).toBeHidden()
  await page.getByText('Old versions of web').click()
  await expect(page.getByText('norix/web:2')).toBeVisible()
  await expect(page.getByText('The volumes of your apps.')).toBeVisible()
  await expect(mainButtons(page)).toHaveCount(1)
  await page.getByRole('button', { name: 'Remove and free up 17.2 GB' }).click()
  await expect(page.getByRole('heading', { name: 'Freeing up space' })).toBeVisible()
  expect(asked).toEqual([{ nodeId: 'n1', listOnly: true }, { nodeId: 'n1', listId: 'list' }])
  done = true
  await expect(page.getByRole('heading', { name: '5 GB freed' })).toBeVisible()
  await expect(page.getByText('old:3')).toBeVisible()
  await expect(page.getByText('norix/web:1')).toHaveCount(0)
})

test('with nothing to remove it says what else can be done', async ({ page }) => {
  await open(page, '/', { ...FULL, diskUse: { dataMb: '70000' } })
  await expect(page.getByText(/give the server a larger disk, or empty this node/)).toBeVisible()
  await expect(mainButtons(page)).toHaveCount(0)
  await answer(page, 'CleanNodeImages', { cleanup: { ...LIST, images: [] } })
  await page.goto('/nodes/n1/clean')
  await expect(page.getByRole('heading', { name: 'There is nothing to remove' })).toBeVisible()
  await expect(page.getByText(/Last cleanup: .* It freed 4.1 GB/)).toBeVisible()
  await expect(page.getByRole('button', { name: /Remove and free/ })).toHaveCount(0)
})

test('an error says what happened, and offers to try again', async ({ page }) => {
  let fail = true
  await open(page, '/nodes', FULL)
  await page.route('**/v1.AgentService/CleanNodeImages', (route) =>
    fail ? route.fulfill({ status: 400, json: { code: 'failed_precondition', message: 'the images of this node cannot be removed now: ask for the list again' } }) : route.fulfill({ json: { cleanup: LIST } }))
  await page.goto('/nodes/n1/clean')
  await expect(page.getByRole('alert')).toContainText('This list is old. Ask for it again.')
  fail = false
  await page.getByRole('button', { name: 'Retry' }).click()
  await expect(page.getByText('Old versions of web')).toBeVisible()
})

test('a member sees the state, and not the buttons', async ({ page }) => {
  let asked = 0
  await open(page, '/', FULL, { role: 3 })
  await page.route('**/v1.AgentService/CleanNodeImages', (route) => { asked++; return route.fulfill({ status: 403, json: { code: 'permission_denied', message: 'no' } }) })
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('fra-1 is running out of space')
  await expect(page.getByRole('link', { name: 'See what can be removed' })).toHaveCount(0)
  await page.goto('/nodes/n1')
  await expect(page.getByText('The automatic cleanup is off')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Turn on' })).toHaveCount(0)
  await expect(page.getByRole('link', { name: 'Free up space' })).toHaveCount(0)
  await page.goto('/nodes/n1/clean')
  await expect(page.getByText('Only an owner or an administrator can free up space.')).toBeVisible()
  expect(asked).toBe(0)
})

test('with less motion, the light changes at once', async ({ page }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await open(page, '/', FULL)
  expect(await light(page).evaluate((item) => parseFloat(getComputedStyle(item, '::after').transitionDuration))).toBeLessThan(0.01)
})

test('with a real node: its disk, and the list that it answers', async ({ page }) => {
  test.skip(!fullStackEnabled(), 'NORIX_E2E_FULL=1 and an online agent required')
  await signedIn(page)
  await page.goto('/nodes')
  await page.getByRole('link', { name: 'browser' }).click()
  await expect(page.getByText(/GB free of [\d.,]+ GB/)).toBeVisible({ timeout: 90_000 })
  await expect(page.getByText('The automatic cleanup is off')).toBeVisible()
  await expect(page.getByRole('term').filter({ hasText: 'Your apps, and the versions to go back to' })).toBeVisible({ timeout: 60_000 })
  await page.getByRole('link', { name: /^(Free up space|See what can be removed)$/ }).first().click()
  await expect(page.getByRole('heading', { name: /^(There is nothing to remove|This will be removed)$/ })).toBeVisible({ timeout: 60_000 })
})
