import { expect, test, type Page } from '@playwright/test'
import { looksGood } from './looks'
import { openSample, PAGES } from './sample'

/** Secrets of Vault or AWS, from the panel (#483). */
const main = (page: Page) => page.locator('#main-content')
const button = (page: Page, name: string) => main(page).getByRole('button', { name, exact: true })
const answer = (page: Page, call: string, json: object) => page.route(`**/v1.${call}`, (route) => route.fulfill({ json }))
const refuse = (page: Page, call: string, message: string) => page.route(`**/v1.${call}`, (route) => route.fulfill({ status: 400, json: { code: 'invalid_argument', message } }))
const sent = (page: Page, call: string) => page.waitForRequest(new RegExp(`${call}$`)).then((request) => request.postDataJSON())
/** The store of AWS does not answer. */
const oneDown = (page: Page) => page.route('**/v1.TeamService/CheckSecretStore', (route) =>
  route.request().postDataJSON().name === 'vault' ? route.fulfill({ json: {} }) : route.fulfill({ status: 400, json: { code: 'invalid_argument', message: 'the store does not accept the credentials (SECRET_DENIED)' } }))
async function open(page: Page, path: string, { role = 1, look = {}, answers = {}, down = false }: { role?: number; look?: object; answers?: Record<string, object>; down?: boolean } = {}) {
  await page.unrouteAll({ behavior: 'ignoreErrors' })
  await openSample(page, look)
  await page.addInitScript((value) => localStorage.setItem('norix_session_user', JSON.stringify({ id: 'u1', email: 'ana@example.com', name: 'Ana', role: value })), role)
  for (const [call, json] of Object.entries(answers)) await answer(page, call, json)
  if (down) await oneDown(page)
  await page.goto(path)
  await expect(main(page).getByRole('heading').first()).toBeVisible()
  await expect(main(page).getByRole('status', { name: /Loading|Cargando/ })).toHaveCount(0)
}

test('the list says which store lets Norix in, and who uses each one', async ({ page }) => {
  await open(page, PAGES.people, { down: true })
  await page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: 'Outside secrets' }).click()
  const vault = page.getByRole('row', { name: /vault/ })
  await expect(vault).toContainText('Answers')
  await expect(vault).toContainText('2 apps')
  const aws = page.getByRole('row', { name: /aws-prod/ })
  await expect(aws).toContainText('Does not let Norix in')
  await expect(aws).toContainText('No app')
  await aws.getByRole('link').click()
  await expect(main(page).getByRole('alert')).toContainText('The store does not accept the credentials. What is running goes on')
  await expect(main(page)).toContainText('Only for Internal tools')
})

test('a store is connected only when it answers', async ({ page }) => {
  await open(page, PAGES['outside-secrets'])
  await button(page, 'Connect a store').click()
  const form = page.getByRole('dialog')
  await form.getByLabel('Name').fill('team')
  await form.getByLabel('Address').fill('https://vault.example.com')
  await form.getByLabel('Role ID').fill('r1')
  await form.getByLabel('Secret ID').fill('hidden')
  await refuse(page, 'TeamService/SaveSecretStore', 'the store does not answer (SECRET_STORE_DOWN)')
  await form.getByRole('button', { name: 'Test and connect' }).click()
  await expect(form.getByRole('alert')).toHaveText('The store does not answer. Check its address.')
  await form.getByLabel('The identity of Norix').check()
  await expect(form.getByLabel('Secret ID')).toHaveCount(0)
  await form.getByLabel('Role in Vault').fill('norix')
  await answer(page, 'TeamService/SaveSecretStore', {})
  const saved = sent(page, 'SaveSecretStore')
  await form.getByRole('button', { name: 'Test and connect' }).click()
  expect(await saved).toEqual({ store: { name: 'team', kind: 'vault' }, address: 'https://vault.example.com', jwtRole: 'norix', jwtAudience: 'vault', check: true })
  await expect(page).toHaveURL(/\/access\/secrets\/team$/)
})

test('the name of another store says that it is replaced, and it stays in its project', async ({ page }) => {
  await open(page, PAGES['outside-secrets'])
  await button(page, 'Connect a store').click()
  const form = page.getByRole('dialog')
  await form.getByLabel('Name').fill('aws-prod')
  await expect(form.getByRole('status')).toContainText('There is already a store called aws-prod')
  await form.getByLabel('Address').fill('https://vault.example.com')
  await form.getByLabel('Role ID').fill('r1')
  await form.getByLabel('Secret ID').fill('hidden')
  await answer(page, 'TeamService/SaveSecretStore', {})
  const saved = sent(page, 'SaveSecretStore')
  await form.getByRole('button', { name: 'Test and replace' }).click()
  expect((await saved).store).toEqual({ name: 'aws-prod', kind: 'vault', projectId: 'p2' })
})

test('a store shows its apps without values, deploys them, and says which ones it leaves without secrets', async ({ page }) => {
  await open(page, PAGES['outside-secret'])
  await expect(page.getByRole('row', { name: /web/ })).toContainText('vault · kv/web · DB_PASSWORD')
  await button(page, 'Try').click()
  await expect(page.getByText('vault answers')).toBeVisible()
  await answer(page, 'TeamService/RedeploySecretStoreApps', { deployed: ['web'], failed: ['mailer: no node has enough memory'] })
  await button(page, 'Deploy them again').click()
  await expect(page.getByText('Norix is deploying: web')).toBeVisible()
  await expect(main(page).getByRole('alert')).toContainText('Not deployed: mailer: no node has enough memory')
  await button(page, 'Disconnect').click()
  const dialog = page.getByRole('alertdialog')
  await expect(dialog).toContainText('they cannot be deployed until you change their variables: web, mailer.')
  await answer(page, 'TeamService/DeleteSecretStore', {})
  const deleted = sent(page, 'DeleteSecretStore')
  await dialog.getByRole('button', { name: 'Disconnect' }).click()
  expect(await deleted).toEqual({ name: 'vault', force: true })
  await expect(page).toHaveURL(/\/access\/secrets$/)
})

test('a variable comes from a store, chosen in the same window as the others', async ({ page }) => {
  await open(page, PAGES['app-variables'])
  await expect(main(page)).toContainText('vault · kv/web · DB_PASSWORD')
  await button(page, 'Add').click()
  const form = page.getByRole('dialog')
  await form.getByLabel('Name').fill('1 BAD')
  await form.getByLabel('From an outside secret').check()
  // The store of another project cannot be chosen.
  await form.getByLabel('Store').click()
  await expect(page.getByRole('option')).toHaveText(['vault'])
  await page.getByRole('option', { name: 'vault' }).click()
  await form.getByLabel('Path').fill('kv')
  await form.getByLabel('Key').fill('TOKEN')
  await form.getByRole('button', { name: 'Use it' }).click()
  await expect(form.getByRole('alert')).toHaveCount(2)
  await expect(form).toContainText('A path of Vault has the engine first')
  await form.getByLabel('Name').fill('PAYMENTS')
  await form.getByLabel('Path').fill('kv/web')
  await form.getByLabel('Key').press('Enter')
  await expect(form).toBeHidden()
  await expect(main(page)).toContainText('vault · kv/web · TOKEN')

  await button(page, 'Change DB_PASSWORD').click()
  await expect(form.getByLabel('Path')).toHaveValue('kv/web')
  await form.getByLabel('I write it here').check()
  await form.getByLabel('Value').fill('by-hand')
  await form.getByRole('button', { name: 'Use it' }).click()

  await answer(page, 'WorkloadService/UpdateWorkload', { workload: { id: 'a1', projectId: 'p1', name: 'web' } })
  const saved = sent(page, 'UpdateWorkload')
  await button(page, 'Save changes').click()
  expect((await saved).workload.envVars).toEqual({ TOKEN: '********', GREETING: 'hello', DB_PASSWORD: 'by-hand', PAYMENTS: '${secret:vault:kv/web#TOKEN}' })
})

test('without a store, a variable is added in the list as before', async ({ page }) => {
  await open(page, PAGES['app-variables'], { answers: { 'TeamService/ListSecretStores': {} } })
  await button(page, 'Add').click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.locator('#edit-env-key-3')).toBeVisible()
})

test('a member does not see the stores', async ({ page }) => {
  await open(page, PAGES.people, { role: 3 })
  await expect(page.getByRole('link', { name: 'Outside secrets' })).toHaveCount(0)
  await open(page, PAGES['outside-secrets'], { role: 3 })
  await expect(main(page)).toContainText('Only owners and admins can see the stores')
})

const press = (page: Page, name: RegExp) => main(page).getByRole('button', { name }).click()
const CONNECT = /^(Connect a store|Conectar un almacén)$/
const STATES: Record<string, { path: string; answers?: Record<string, object>; role?: number; down?: boolean; act?: (page: Page) => Promise<unknown> }> = {
  list: { path: PAGES['outside-secrets'], down: true }, store: { path: PAGES['outside-secret'] }, 'store-down': { path: '/access/secrets/aws-prod', down: true },
  empty: { path: PAGES['outside-secrets'], answers: { 'TeamService/ListSecretStores': {} } }, member: { path: PAGES['outside-secrets'], role: 3 },
  connect: { path: PAGES['outside-secrets'], act: (page) => press(page, CONNECT) },
  'connect-aws': { path: PAGES['outside-secrets'], act: async (page) => { await press(page, CONNECT); await page.getByRole('dialog').getByLabel('AWS Secrets Manager').check() } },
  variables: { path: PAGES['app-variables'] },
  variable: { path: PAGES['app-variables'], act: (page) => press(page, /^(Change|Cambiar) DB_PASSWORD$/) },
}
for (const [name, { act, path, ...state }] of Object.entries(STATES)) {
  test(`${name}: it fits in every screen, theme and language, and with large text`, async ({ page }) => {
    await looksGood(page, `secrets-${name}`, async (look) => {
      await open(page, path, { ...state, look })
      await expect(main(page).getByText(/^(Checking|Comprobando)$/)).toHaveCount(0)
      await act?.(page)
    })
  })
}
