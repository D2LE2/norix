import { expect, test, type Page } from '@playwright/test'
import { looksGood } from './looks'
import { openSample, PAGES } from './sample'

/** The logs (#481) and the audit log (#485) outside of Norix, from the panel. */
const main = (page: Page) => page.locator('#main-content')
const button = (page: Page, name: string) => main(page).getByRole('button', { name, exact: true })
const answer = (page: Page, call: string, json: object) => page.route(`**/v1.${call}`, (route) => route.fulfill({ json }))
const refuse = (page: Page, call: string, message: string) => page.route(`**/v1.${call}`, (route) => route.fulfill({ status: 400, json: { code: 'invalid_argument', message } }))
const sent = (page: Page, call: string) => page.waitForRequest(new RegExp(`${call}$`)).then((request) => request.postDataJSON())
async function open(page: Page, path: string, { role = 1, look = {}, answers = {} }: { role?: number; look?: object; answers?: Record<string, object> } = {}) {
  await page.unrouteAll({ behavior: 'ignoreErrors' })
  await openSample(page, look)
  await page.addInitScript((value) => localStorage.setItem('norix_session_user', JSON.stringify({ id: 'u1', email: 'ana@example.com', name: 'Ana', role: value })), role)
  for (const [call, json] of Object.entries(answers)) await answer(page, call, json)
  await page.goto(path)
  await expect(main(page).getByRole('heading').first()).toBeVisible()
  await expect(main(page).getByRole('status', { name: /Loading|Cargando/ })).toHaveCount(0)
}

test('the metrics and the log of an app lead to the destinations', async ({ page }) => {
  await open(page, PAGES['app-logs'])
  await main(page).getByRole('link', { name: 'Keep them outside' }).click()
  await expect(page).toHaveURL(/\/observability\/outside$/)
  await main(page).getByRole('link', { name: 'Metrics' }).click()
  await main(page).getByRole('link', { name: 'Send the logs outside' }).click()
  await expect(page.getByRole('row', { name: /grafana/ })).toContainText('Arriving')
  await expect(page.getByRole('row', { name: /grafana/ })).toContainText('All')
  const failing = page.getByRole('row', { name: /siem/ })
  await expect(failing).toContainText('Not arriving')
  await expect(failing).toContainText('The server does not answer. 12 MB wait on a-node')
  await expect(failing).toContainText('web')
})

test('a destination of OpenTelemetry is added, after correcting its address', async ({ page }) => {
  await open(page, PAGES.drains, { answers: { 'MetricsService/ListLogDrains': { drains: [] } } })
  await expect(main(page)).toContainText('The logs stay in Norix')
  await button(page, 'Add a destination').click()
  const form = page.getByRole('dialog')
  await form.getByLabel('Name').fill('grafana')
  await form.getByLabel('Address').fill('https://10.0.0.1')
  await form.getByLabel('Key', { exact: true }).fill('secret')
  await expect(form.getByLabel('Traces', { exact: true })).toBeDisabled()
  await form.getByLabel('Which apps').click()
  await page.getByRole('option', { name: 'All of Shop' }).click()
  await form.getByLabel('Traces', { exact: true }).check()
  await form.getByLabel('What the sandboxes do, as traces').check()
  await expect(form).toContainText('receives the address and the key in its variables')
  await refuse(page, 'MetricsService/SaveLogDrain', 'the address cannot be used: host 10.0.0.1 resolves to blocked address 10.0.0.1: private address is not allowed')
  await form.getByRole('button', { name: 'Add', exact: true }).click()
  await expect(form.getByRole('alert')).toContainText('it is of a private network or of the server itself')
  await form.getByLabel('Address').fill('https://otlp.example.com')
  await answer(page, 'MetricsService/SaveLogDrain', {})
  const saved = sent(page, 'SaveLogDrain')
  await form.getByRole('button', { name: 'Add', exact: true }).click()
  expect(await saved).toEqual({ drain: { name: 'grafana', projectId: 'p1', kind: 'otlp', logs: true, traces: true, sandboxTraces: true, enabled: true }, address: 'https://otlp.example.com', headers: { Authorization: 'secret' } })
  await expect(form).toBeHidden()
})

test('the key of the signature is shown once, and each type asks only for what it needs', async ({ page }) => {
  await open(page, PAGES.drains)
  await button(page, 'Add a destination').click()
  const form = page.getByRole('dialog')
  await form.getByLabel('Syslog').check()
  await expect(form.getByLabel('Server and port')).toBeVisible()
  await expect(form.getByLabel('Key', { exact: true })).toHaveCount(0)
  await expect(form.getByLabel('Metrics')).toHaveCount(0)
  await form.getByLabel('Your server').check()
  await form.getByLabel('What commands write in the sandboxes').check()
  await form.getByLabel('Name').fill('mine')
  await form.getByLabel('Address').fill('https://logs.example.com/in')
  await answer(page, 'MetricsService/SaveLogDrain', { signingSecret: 'norix_sig_EXAMPLE' })
  const saved = sent(page, 'SaveLogDrain')
  await form.getByRole('button', { name: 'Add', exact: true }).click()
  expect((await saved).drain).toEqual({ name: 'mine', kind: 'http', logs: true, sandboxes: true, enabled: true })
  await expect(page.getByTestId('signing-key')).toHaveText('norix_sig_EXAMPLE')
  await page.getByRole('button', { name: 'I have copied it' }).click()
  await expect(page.getByRole('dialog')).toBeHidden()
  await expect(page.getByText('norix_sig_EXAMPLE')).toHaveCount(0)
})

test('a destination says what each node sent, and stops and is deleted only after asking', async ({ page }) => {
  await open(page, PAGES.drain)
  await expect(main(page).getByRole('alert')).toContainText('Your apps go on as always')
  const node = page.getByRole('row', { name: /a-node/ })
  await expect(node).toContainText('31,000')
  await expect(node).toContainText('12 MB')
  await expect(node).toContainText('140')
  await answer(page, 'MetricsService/SaveLogDrain', {})
  await button(page, 'Stop').click()
  const dialog = page.getByRole('alertdialog')
  await expect(dialog).toContainText('What is waiting on the nodes is lost: 12 MB.')
  const stopped = sent(page, 'SaveLogDrain')
  await dialog.getByRole('button', { name: 'Stop' }).click()
  const { drain, address } = await stopped
  expect(drain.enabled ?? false).toBe(false)
  expect(address).toBeUndefined()
  await answer(page, 'MetricsService/DeleteLogDrain', {})
  await button(page, 'Delete').click()
  const deleted = sent(page, 'DeleteLogDrain')
  await dialog.getByRole('button', { name: 'Delete' }).click()
  expect(await deleted).toEqual({ id: 'dr2' })
  await expect(page).toHaveURL(/\/observability\/outside$/)
  await open(page, '/observability/outside/gone')
  await expect(main(page)).toContainText('This destination no longer exists')
})

test('the audit log says who did what, and older things on demand', async ({ page }) => {
  await open(page, PAGES.audit)
  await expect(page.getByRole('row', { name: /Deployed web/ })).toContainText('Ana')
  await expect(page.getByRole('row', { name: /Changed a variable of mailer/ })).toContainText('Luis')
  await expect(page.getByRole('row', { name: /Published the domains/ })).toContainText('Norix')
  await expect(page.getByRole('row', { name: /something.new \(orders\)/ })).toBeVisible()
  await answer(page, 'AuditService/ListAuditEvents', { events: [{ id: '4', at: '1766000000', actorName: 'Ana', action: 'project.created', resourceName: 'Shop' }] })
  const asked = sent(page, 'ListAuditEvents')
  await button(page, 'See older ones').click()
  expect(await asked).toEqual({ beforeId: '5' })
  await expect(page.getByRole('row', { name: /Created the project Shop/ })).toBeVisible()
  await expect(page.getByRole('row', { name: /Deployed web/ })).toBeVisible()
  await expect(button(page, 'See older ones')).toHaveCount(0)
})

test('the audit log goes to S3 after a test, and a destination that fails is tried again', async ({ page }) => {
  await open(page, PAGES.audit)
  await main(page).getByRole('link', { name: 'Send outside' }).click()
  await expect(page.getByRole('row', { name: /siem/ })).toContainText('Up to date')
  const failing = page.getByRole('row', { name: /archive/ })
  await expect(failing).toContainText('340 events are missing')
  await expect(failing).toContainText('They are not lost: they wait in Norix.')
  await answer(page, 'AuditService/SaveAuditSink', {})
  const again = sent(page, 'SaveAuditSink')
  await failing.getByRole('button', { name: 'Try archive again' }).click()
  expect((await again).sink).toMatchObject({ id: 'si2', enabled: true })

  await button(page, 'Add a destination').click()
  const form = page.getByRole('dialog')
  await expect(form).toContainText('It receives what happens from now on.')
  await form.getByLabel('S3').check()
  await form.getByLabel('Name').fill('cold')
  await form.getByLabel('Address').fill('https://s3.example.com')
  await form.getByLabel('Bucket').fill('my-audit')
  await form.getByLabel('Id of the key').fill('AKIA1')
  await form.getByLabel('Secret key').fill('hidden')
  await refuse(page, 'AuditService/SaveAuditSink', 'the bucket "my-audit" does not exist there')
  await form.getByRole('button', { name: 'Test and add' }).click()
  await expect(form.getByRole('alert')).toContainText('my-audit')
  await answer(page, 'AuditService/SaveAuditSink', {})
  const saved = sent(page, 'SaveAuditSink')
  await form.getByRole('button', { name: 'Test and add' }).press('Enter')
  expect(await saved).toEqual({ sink: { name: 'cold', kind: 's3', enabled: true }, address: 'https://s3.example.com', bucket: 'my-audit', accessKeyId: 'AKIA1', secretAccessKey: 'hidden' })
  await expect(form).toBeHidden()
})

test('a member sees where the logs go and changes nothing, and does not see the audit log', async ({ page }) => {
  await open(page, PAGES.drains, { role: 3 })
  await expect(page.getByRole('row', { name: /grafana/ })).toBeVisible()
  await expect(button(page, 'Add a destination')).toHaveCount(0)
  await open(page, PAGES.drain, { role: 3 })
  await expect(main(page).getByRole('button')).toHaveCount(0)
  await expect(page.getByRole('navigation').getByRole('link', { name: 'Audit log' })).toHaveCount(0)
  for (const path of [PAGES.audit, PAGES['audit-outside']]) {
    await open(page, path, { role: 3 })
    await expect(main(page)).toContainText('Only owners and admins can see the audit log')
    await expect(main(page).getByRole('button')).toHaveCount(0)
  }
})

const ADD = /^(Add a destination|Añadir destino)$/
const STATES: Record<string, { path: string; answers?: Record<string, object>; role?: number; act?: (page: Page) => Promise<unknown> }> = {
  drains: { path: PAGES.drains }, drain: { path: PAGES.drain }, audit: { path: PAGES.audit }, sinks: { path: PAGES['audit-outside'] },
  'drains-empty': { path: PAGES.drains, answers: { 'MetricsService/ListLogDrains': {} } }, 'sinks-empty': { path: PAGES['audit-outside'], answers: { 'AuditService/ListAuditSinks': {} } },
  'audit-member': { path: PAGES.audit, role: 3 },
  'drain-add': { path: PAGES.drains, act: (page) => main(page).getByRole('button', { name: ADD }).click() },
  'sink-add-s3': { path: PAGES['audit-outside'], act: async (page) => { await main(page).getByRole('button', { name: ADD }).click(); await page.getByRole('dialog').getByLabel('S3').check() } },
  'drain-key': { path: PAGES.drains, answers: { 'MetricsService/SaveLogDrain': { signingSecret: 'norix_sig_ABCDEFGHIJKLMNOPQRSTUVWXYZ' } }, act: async (page) => {
    await main(page).getByRole('button', { name: ADD }).click()
    await page.getByRole('dialog').getByLabel(/^(Your server|Tu servidor)$/).check()
    await page.getByRole('dialog').getByLabel(/^(Name|Nombre)$/).fill('mine')
    await page.getByRole('dialog').getByLabel(/^(Address|Dirección)$/).fill('https://logs.example.com')
    await page.getByRole('dialog').getByRole('button', { name: /^(Add|Añadir)$/ }).click()
    await expect(page.getByTestId('signing-key')).toBeVisible()
  } },
}
for (const [name, { path, answers, role, act }] of Object.entries(STATES)) {
  test(`${name}: it fits in every screen, theme and language, and with large text`, async ({ page }) => {
    await looksGood(page, `outside-${name}`, async (look) => {
      await open(page, path, { look, answers, role })
      await act?.(page)
    })
  })
}
