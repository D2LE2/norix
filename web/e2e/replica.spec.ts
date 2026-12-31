import { expect, test, type Page } from '@playwright/test'
import { looksGood } from './looks'
import { NOW, openSample } from './sample'

/** The replica of a PostgreSQL database, from the panel (#738). */
const at = (seconds: number) => String(Math.floor(NOW.getTime() / 1000) - seconds)
const DATABASE = { id: 'd1', projectId: 'p1', environmentId: 'e1', environmentName: 'Production', engine: 'MANAGED_DATABASE_ENGINE_POSTGRES', name: 'orders', status: 'ready', nodeId: 'n1', connectionUri: 'postgres://norix:***@norix-mdb-d1:5432/orders', hostPort: 20001 }
const REPLICA = { id: 're1', nodeId: 'n2', nodeName: 'fra-2', status: 'ready', connected: true, safeUntil: at(8), volumeName: 'norix-mdb-d1-data-x1' }
const OLD = { id: 're1', nodeId: 'n1', nodeName: 'fra-1', status: 'old_primary', stopped: true, volumeName: 'norix-mdb-d1-data' }
const node = (id: string, name: string, more = {}) => ({ id, name, status: 'online', diskFreeMb: '1000', capabilities: { dockerSocket: true }, ...more })
const TWO = [node('n1', 'fra-1'), node('n2', 'fra-2')]
const DOWN = [node('n1', 'fra-1', { status: 'offline' }), node('n2', 'fra-2')]
const APPS = [{ id: 'a1', name: 'web' }, { id: 'a2', name: 'api' }, { id: 'a3', name: 'files', stays: true }]

type State = { database?: object; replicas?: object[]; nodes?: object[]; role?: number; section?: string; apps?: object[] }
async function open(page: Page, { database = {}, replicas = [REPLICA], nodes = TWO, role = 1, section = '/replica', apps = APPS }: State = {}, look = {}) {
  await page.unrouteAll({ behavior: 'ignoreErrors' })
  await openSample(page, look)
  const now = { database: { ...DATABASE, ...database }, replicas, nodes }
  await page.addInitScript((value) => localStorage.setItem('norix_session_user', JSON.stringify({ id: 'u1', email: 'ana@example.com', name: 'Ana', role: value })), role)
  await page.route('**/v1.AgentService/ListNodes', (route) => route.fulfill({ json: { nodes: now.nodes } }))
  await page.route('**/v1.DatabaseService/GetManagedDatabase', (route) => route.fulfill({ json: { database: now.database, operations: [], replicas: now.replicas, ...(route.request().postDataJSON().withApps ? { apps } : {}) } }))
  await page.goto(`/databases/d1${section}`)
  await expect(page.locator('#main-content').getByRole('heading').first()).toBeVisible()
  await expect(page.locator('#main-content').getByRole('status', { name: /Loading|Cargando/ })).toHaveCount(0)
  return now
}
const main = (page: Page) => page.locator('#main-content')
const button = (page: Page, name: string) => main(page).getByRole('button', { name, exact: true })
const sent = (page: Page, call: string) => page.waitForRequest(new RegExp(`DatabaseService/${call}$`)).then((request) => request.postDataJSON())
const refuse = (page: Page, call: string, message: string) => page.route(`**/v1.DatabaseService/${call}`, (route) => route.fulfill({ status: 400, json: { code: 'failed_precondition', message } }))

test('a replica is added on the node with more space, and its first copy is followed', async ({ page }) => {
  const now = await open(page, { replicas: [], nodes: [...TWO, node('n3', 'fra-3', { diskFreeMb: '9000' }), node('n4', 'paused', { cordoned: true, diskFreeMb: '99999' })] })
  await expect(main(page)).toContainText('orders is only on fra-1')
  await expect(main(page)).toContainText('It does not replace the backups')
  await button(page, 'Add a replica').click()
  const form = page.getByRole('dialog')
  await expect(form.getByLabel('On which node')).toHaveText('fra-3')
  await form.getByLabel('On which node').click()
  await expect(page.getByRole('option')).toHaveText(['fra-3', 'fra-2'])
  await page.getByRole('option', { name: 'fra-2' }).click()
  await refuse(page, 'AddManagedDatabaseReplica', 'fra-2 is not in the private network of the servers, and the copy goes through it. Networks says what is missing')
  await form.getByRole('button', { name: 'Add a replica' }).click()
  await expect(form.getByRole('alert')).toHaveText('fra-2 is not in the private network, and the copy goes through it. Networks says what is missing.')
  await page.unroute('**/v1.DatabaseService/AddManagedDatabaseReplica')
  now.replicas = [{ ...REPLICA, status: 'creating', connected: false, safeUntil: '0' }]
  const added = sent(page, 'AddManagedDatabaseReplica')
  await form.getByRole('button', { name: 'Add a replica' }).click()
  expect(await added).toEqual({ id: 'd1', nodeId: 'n2' })
  await expect(form).toBeHidden()
  await expect(main(page)).toContainText('Copying the data')
  await expect(button(page, 'Make it the main one')).toHaveCount(0)
  now.replicas = [REPLICA]
  await expect(main(page)).toContainText('Up to date', { timeout: 8000 })
  await expect(main(page)).toContainText('It has everything that was written until: 8 s ago.')
})

test('with only one node, it asks for another one', async ({ page }) => {
  await open(page, { replicas: [], nodes: [TWO[0]] })
  await expect(main(page)).toContainText('A replica needs another node')
  await expect(main(page).getByRole('link', { name: 'Connect a node' })).toHaveAttribute('href', '/nodes/new')
})

test('with both nodes working, the change says which apps go with it, only with the keyboard', async ({ page }) => {
  const now = await open(page)
  await button(page, 'Make it the main one').focus()
  await page.keyboard.press('Enter')
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('Move orders to fra-2?')
  await expect(dialog).toContainText('Nothing is lost.')
  await expect(dialog).toContainText('Norix deploys these apps on the same node: web, api.')
  await expect(dialog).toContainText('These stay on fra-1, because they have volumes or are of a Compose file: files.')
  await dialog.getByRole('button', { name: 'Move to fra-2' }).focus()
  now.replicas = [{ ...REPLICA, status: 'stopping_primary' }]
  const promoted = sent(page, 'PromoteManagedDatabaseReplica')
  await page.keyboard.press('Enter')
  expect(await promoted).toEqual({ id: 'd1' })
  await expect(main(page)).toContainText('The database is stopping on fra-1')
  now.replicas = [{ ...REPLICA, switchError: 'the replica did not receive all the data, so the main database started again. 50 bytes are missing' }]
  await expect(main(page).getByRole('alert')).toContainText('The last change did not end. The replica did not receive all the data', { timeout: 8000 })
})

test('when the node of the database is lost, a person says so before anything changes', async ({ page }) => {
  const now = await open(page, { nodes: DOWN, section: '' })
  await expect(page.getByText('Not answering').first()).toBeVisible()
  const alarm = main(page).getByRole('alert')
  await expect(alarm).toContainText('fra-1 does not answer')
  await expect(alarm).toContainText('The replica on fra-2 can take its place.')
  await expect(page.locator('[data-slot=button][data-variant=default]:visible')).toHaveText(['Make it the main one'])
  await alarm.getByRole('button').click()
  const dialog = page.getByRole('alertdialog')
  await expect(dialog).toContainText('What was written after this moment can be lost: 12/20/2026, 9:59:52 AM')
  const go = dialog.getByRole('button', { name: 'Change anyway' })
  await dialog.getByRole('textbox').fill('orders')
  await expect(go).toBeDisabled()
  await dialog.getByRole('checkbox', { name: /fra-1 is off, or I have lost it/ }).check()
  await expect(go).toBeEnabled()
  await dialog.getByRole('textbox').fill('order')
  await expect(go).toBeDisabled()
  await dialog.getByRole('textbox').fill('orders')
  await refuse(page, 'PromoteManagedDatabaseReplica', 'fra-2, the server of the replica, does not answer')
  await go.click()
  await expect(dialog.getByRole('alert')).toHaveText('fra-2, the node of the replica, does not answer.')
  await page.unroute('**/v1.DatabaseService/PromoteManagedDatabaseReplica')
  const promoted = sent(page, 'PromoteManagedDatabaseReplica')
  await go.click()
  expect(await promoted).toEqual({ id: 'd1', primaryIsLost: true })

  // The replica took its place, and the old node comes back.
  now.database = { ...now.database, nodeId: 'n2' }
  now.replicas = [{ ...OLD, stopped: false, lastError: 'files has volumes or is of a Compose file, so it cannot move alone' }]
  await page.goto('/databases/d1/replica')
  await expect(main(page)).toContainText('When that node answers, Norix stops it there')
  await expect(main(page)).toContainText('files did not move')
  await expect(button(page, 'Forget it')).toHaveCount(0)
  now.nodes = TWO
  now.replicas = [OLD]
  await expect(button(page, 'Add a replica on fra-1')).toBeVisible({ timeout: 8000 })
  await expect(main(page)).toContainText('in the volume norix-mdb-d1-data')
  const forgotten = sent(page, 'RemoveManagedDatabaseReplica')
  await button(page, 'Forget it').click()
  await page.getByRole('alertdialog').getByRole('button', { name: 'Forget it' }).click()
  expect(await forgotten).toEqual({ id: 'd1', replicaId: 're1' })
})

test('without a replica, or with both nodes away, nothing is promised', async ({ page }) => {
  await open(page, { nodes: DOWN, replicas: [], section: '' })
  await expect(main(page).getByRole('alert')).toContainText('you need a backup that is saved outside of it')
  await expect(button(page, 'Make it the main one')).toHaveCount(0)
  await open(page, { nodes: DOWN.map((item) => ({ ...item, status: 'offline' })) })
  await expect(main(page).getByRole('alert')).toContainText('The node of its replica does not answer either.')
  await expect(button(page, 'Make it the main one')).toHaveCount(0)
})

test('a member sees the replica and cannot change it, and MySQL has no replica', async ({ page }) => {
  await open(page, { role: 3 })
  await expect(main(page)).toContainText('Up to date')
  await expect(main(page).getByRole('button')).toHaveCount(0)
  await open(page, { role: 3, replicas: [] })
  await expect(main(page)).toContainText('Only an owner or an admin can add it.')
  await expect(button(page, 'Add a replica')).toHaveCount(0)
  await open(page, { database: { engine: 'MANAGED_DATABASE_ENGINE_MYSQL' } })
  await expect(page).toHaveURL(/\/databases\/d1$/)
  await expect(page.getByRole('link', { name: 'Replica' })).toHaveCount(0)
})

const STATES: Record<string, State & { press?: RegExp }> = {
  empty: { replicas: [] }, 'one-node': { replicas: [], nodes: [TWO[0]] }, ready: {}, copying: { replicas: [{ ...REPLICA, status: 'creating', connected: false, safeUntil: '0' }] },
  late: { replicas: [{ ...REPLICA, safeUntil: at(400) }] }, stopped: { replicas: [{ ...REPLICA, connected: false }] },
  failed: { replicas: [{ ...REPLICA, status: 'failed', connected: false, lastError: 'the replica was away for too long, and the main database already deleted what it needs. Remove it and add it again' }] },
  switching: { replicas: [{ ...REPLICA, status: 'promoting' }] }, lost: { nodes: DOWN }, before: { database: { nodeId: 'n2' }, replicas: [{ ...OLD, lastError: 'files has volumes or is of a Compose file, so it cannot move alone' }] },
  member: { replicas: [], role: 3 }, add: { replicas: [], press: /^(Add a replica|Añadir una réplica)$/ }, move: { press: /^(Make it the main one|Pasar a principal)$/ }, 'move-lost': { nodes: DOWN, press: /^(Make it the main one|Pasar a principal)$/ },
}
for (const [name, { press, ...state }] of Object.entries(STATES)) {
  test(`${name}: it fits in every screen, theme and language, and with large text`, async ({ page }) => {
    await looksGood(page, `replica-${name}`, async (look) => {
      await open(page, state, look)
      if (!press) return
      await main(page).getByRole('button', { name: press }).click()
      await expect(page.getByRole('dialog').or(page.getByRole('alertdialog'))).toBeVisible()
      await expect(page.getByRole('status', { name: /^(Loading|Cargando)/ })).toHaveCount(0)
    })
  })
}
