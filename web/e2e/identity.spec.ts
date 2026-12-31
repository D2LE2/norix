import { expect, test, type Page } from '@playwright/test'
import { looksGood } from './looks'
import { openSample, PAGES } from './sample'

/** An app enters a cloud without saved keys, from the panel (#491). */
const main = (page: Page) => page.locator('#main-content')
const button = (page: Page, name: string) => main(page).getByRole('button', { name, exact: true })
const answer = (page: Page, call: string, json: object) => page.route(`**/v1.${call}`, (route) => route.fulfill({ json }))
const refuse = (page: Page, call: string, message: string) => page.route(`**/v1.${call}`, (route) => route.fulfill({ status: 400, json: { code: 'failed_precondition', message } }))
const sent = (page: Page, call: string) => page.waitForRequest(new RegExp(`${call}$`)).then((request) => request.postDataJSON())
const ISSUER = 'https://panel.example.com/oidc/o1', SUBJECT = 'org/o1/project/p1/environment/production/app/a1'
const PROVIDER = 'projects/123/locations/global/workloadIdentityPools/norix/providers/panel'
async function open(page: Page, path: string, { role = 1, look = {}, audience = '', refused = '' }: { role?: number; look?: object; audience?: string; refused?: string } = {}) {
  await page.unrouteAll({ behavior: 'ignoreErrors' })
  await openSample(page, look)
  await page.addInitScript((value) => localStorage.setItem('norix_session_user', JSON.stringify({ id: 'u1', email: 'ana@example.com', name: 'Ana', role: value })), role)
  if (refused) await refuse(page, 'WorkloadService/GetWorkloadIdentity', refused)
  else await answer(page, 'WorkloadService/GetWorkloadIdentity', { identity: { issuer: ISSUER, subject: SUBJECT, audience } })
  await answer(page, 'WorkloadService/SetWorkloadIdentity', {})
  await page.goto(path)
  await expect(main(page).getByRole('heading').first()).toBeVisible()
  await expect(main(page).getByRole('status', { name: /Loading|Cargando/ })).toHaveCount(0)
}

test('AWS: the steps are ready to copy, and the role goes to the variables', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await open(page, PAGES['app-settings'])
  await button(page, 'Turn on').click()
  const form = page.getByRole('dialog')
  await expect(form.getByRole('listitem')).toHaveCount(3)
  await expect(form.getByRole('listitem').first()).toContainText(ISSUER)
  await form.getByRole('listitem').nth(1).getByRole('button', { name: 'Copy' }).click()
  const policy = JSON.parse(await page.evaluate(() => navigator.clipboard.readText()))
  expect(policy.Statement[0].Condition.StringEquals).toEqual({ 'panel.example.com/oidc/o1:aud': 'sts.amazonaws.com', 'panel.example.com/oidc/o1:sub': SUBJECT })
  await form.getByLabel('Role').fill('arn:aws:iam::ACCOUNT:role/web')
  await form.getByRole('button', { name: 'Turn on and deploy' }).click()
  await expect(form.getByRole('alert')).toContainText('It starts with arn:aws:iam::')
  await form.getByLabel('Role').fill('arn:aws:iam::123456789012:role/web')
  await answer(page, 'WorkloadService/UpdateWorkload', { workload: { id: 'a1', projectId: 'p1', name: 'web', imageOrSource: 'nginx:1.29' } })
  await answer(page, 'WorkloadService/Deploy', {})
  const turned = sent(page, 'SetWorkloadIdentity'), saved = sent(page, 'UpdateWorkload'), deployed = sent(page, 'WorkloadService/Deploy')
  await form.getByLabel('Role').press('Enter')
  expect(await turned).toEqual({ workloadId: 'a1', audience: 'sts.amazonaws.com' })
  expect((await saved).workload.envVars).toMatchObject({ TOKEN: '********', AWS_ROLE_ARN: 'arn:aws:iam::123456789012:role/web', AWS_WEB_IDENTITY_TOKEN_FILE: '/var/run/norix/identity/token' })
  await deployed
})

test('Google Cloud, Vault and another one have their own steps', async ({ page }) => {
  await open(page, PAGES['app-settings'])
  await button(page, 'Turn on').click()
  const form = page.getByRole('dialog')
  await form.getByLabel('Google Cloud').check()
  await expect(form.getByRole('listitem')).toHaveCount(3)
  await form.getByLabel('Provider').fill(PROVIDER)
  await expect(form.getByRole('listitem')).toHaveCount(5)
  await expect(form).toContainText('principal://iam.googleapis.com/projects/123/locations/global/workloadIdentityPools/norix/subject/a1')
  await form.getByLabel('Vault').check()
  await expect(form).toContainText(`bound_subject="${SUBJECT}"`)
  await form.getByLabel('Another').check()
  await form.getByLabel('Audience').fill('https://api.example.com')
  await refuse(page, 'WorkloadService/SetWorkloadIdentity', 'the audience is a text without spaces, such as sts.amazonaws.com')
  await form.getByRole('button', { name: 'Turn on and deploy' }).click()
  await expect(form.getByRole('alert')).toBeVisible()
  await expect(form).toBeVisible()
})

test('it says for which cloud it is on, and turning it off cleans what it wrote', async ({ page }) => {
  await open(page, PAGES['app-settings'], { audience: `//iam.googleapis.com/${PROVIDER}` })
  await expect(main(page)).toContainText('On for Google Cloud')
  await button(page, 'Change').click()
  await expect(page.getByRole('dialog').getByLabel('Provider')).toHaveValue(PROVIDER)
  await page.keyboard.press('Escape')
  await button(page, 'Turn off').click()
  await expect(page.getByRole('alertdialog')).toContainText('no new permission after 30 minutes')
  const off = sent(page, 'SetWorkloadIdentity')
  await page.getByRole('alertdialog').getByRole('button', { name: 'Turn off' }).click()
  expect(await off).toEqual({ workloadId: 'a1' })
})

test('without a public address, it says so before starting', async ({ page }) => {
  await open(page, PAGES['app-settings'], { refused: 'the panel needs a public address with https: set NORIX_PUBLIC_URL. The cloud reads there the keys of the tokens' })
  await expect(main(page)).toContainText('The panel needs a public address with https')
  await expect(button(page, 'Turn on')).toHaveCount(0)
})

test('only an owner changes the keys', async ({ page }) => {
  await open(page, PAGES['identity-keys'])
  await button(page, 'Change the keys').click()
  await expect(page.getByRole('alertdialog')).toContainText('For some minutes')
  await answer(page, 'WorkloadService/RotateIdentityKeys', {})
  const rotated = sent(page, 'RotateIdentityKeys')
  await page.getByRole('alertdialog').getByRole('button', { name: 'Change the keys' }).click()
  await rotated
  await expect(page.getByText('The keys are new')).toBeVisible()
  for (const role of [2, 3]) {
    await open(page, PAGES['identity-keys'], { role })
    await expect(main(page)).toContainText('Only owners can change these keys')
    await expect(page.getByRole('link', { name: 'Identity of the apps' })).toHaveCount(0)
  }
  await open(page, PAGES['app-settings'], { role: 3 })
  await expect(main(page).getByRole('heading', { name: 'Enter the cloud without keys' })).toBeVisible()
  await expect(button(page, 'Turn on')).toHaveCount(0)
})

const TURN_ON = /^(Turn on|Activar)$/
const choose = async (page: Page, name: RegExp) => {
  await main(page).getByRole('button', { name: TURN_ON }).click()
  await page.getByRole('dialog').getByLabel(name).check()
}
const STATES: Record<string, { path?: string; audience?: string; refused?: string; role?: number; act?: (page: Page) => Promise<unknown> }> = {
  off: {}, on: { audience: 'sts.amazonaws.com' }, 'no-address': { refused: 'the panel needs a public address with https: set NORIX_PUBLIC_URL' },
  aws: { act: (page) => choose(page, /^AWS$/) }, vault: { act: (page) => choose(page, /^Vault$/) }, other: { act: (page) => choose(page, /^(Another|Otro)$/) },
  google: { act: async (page) => { await choose(page, /^Google Cloud$/); await page.getByRole('dialog').getByLabel(/^(Provider|Proveedor)$/).fill(PROVIDER) } },
  keys: { path: PAGES['identity-keys'] },
}
for (const [name, { act, path = PAGES['app-settings'], ...state }] of Object.entries(STATES)) {
  test(`${name}: it fits in every screen, theme and language, and with large text`, async ({ page }) => {
    await looksGood(page, `identity-${name}`, async (look) => {
      await open(page, path, { ...state, look })
      await act?.(page)
    })
  })
}
