import { expect, test, type Page } from '@playwright/test'
import { connectPost, ensureSessionToken, fullStackEnabled, signedIn } from './helpers'
import { looksGood } from './looks'
import { answer, button, main, open, refuse, SANDBOX, sent, type Options } from './sandbox-page'
import { MODELS, PAGES } from './sample'

/** The models of the sandboxes, their budgets and what they spend (#486). */
const form = (page: Page) => page.getByRole('dialog')
const row = (page: Page, name: RegExp) => main(page).getByRole('row', { name })

test('the list: each state, what it spent, its nearest budget and who uses it', async ({ page }) => {
  await open(page, PAGES.sandboxes)
  await main(page).getByRole('link', { name: 'Models' }).click()
  await expect(row(page, /^Anthropic/)).toContainText('Works')
  await expect(row(page, /^Anthropic/)).toContainText('9.7M tokens')
  await expect(row(page, /^Anthropic/)).toContainText('$14.20')
  await expect(row(page, /^Anthropic/)).toContainText('Each sandbox, each day')
  await expect(row(page, /^Anthropic/)).toContainText('310K of 500K tokens · 62 %')
  await expect(row(page, /^Anthropic/)).toContainText('2 sandboxes')
  await expect(row(page, /^office/)).toContainText('Little left')
  await expect(row(page, /^office/)).not.toContainText('$')
  await expect(row(page, /^OpenAI/)).toContainText('No budget left')
  await expect(row(page, /^old/)).toContainText('Key refused')
  await expect(row(page, /^old/)).toContainText('Without a limit')
  await expect(main(page)).toContainText('A token is a piece of a word.')
})

test('connecting one: it asks for the minimum, and a refused key is said in its page', async ({ page }) => {
  await open(page, PAGES['sandboxes-models'], { answers: { ListSandboxModels: {} } })
  await expect(main(page)).toContainText('There is no model')
  await button(page, 'Connect a model').click()
  await expect(form(page).getByLabel('At most, each day')).toHaveValue('2000000')
  await expect(form(page).getByLabel('Its address')).toHaveCount(0)
  await form(page).getByLabel('At most, each day').fill('no')
  await expect(form(page)).toContainText('Write a number that is more than zero.')
  await expect(form(page).getByRole('button', { name: 'Connect', exact: true })).toBeDisabled()
  await form(page).getByLabel('At most, each day').fill('500.000')
  await form(page).getByLabel('Another compatible one').check()
  await form(page).getByLabel('Its address').fill('http://models.example.com')
  await form(page).getByLabel('Key of the model').fill('sk-hidden')
  await refuse(page, 'ConnectSandboxModel', 'the key would travel without encryption: use https:// outside of a private network')
  await form(page).getByRole('button', { name: 'Connect', exact: true }).click()
  await expect(form(page).getByRole('alert')).toContainText('the address has to start with https://')
  await form(page).getByLabel('Its address').fill('https://models.example.com')
  await answer(page, 'ConnectSandboxModel', { model: MODELS[3] })
  await answer(page, 'ListSandboxModels', { models: MODELS })
  const connected = sent(page, 'ConnectSandboxModel')
  await form(page).getByRole('button', { name: 'Connect', exact: true }).click()
  expect(await connected).toEqual({ provider: 'compatible', address: 'https://models.example.com', key: 'sk-hidden', dailyTokens: '500000' })
  await expect(page).toHaveURL(/models\/m4$/)
  await expect(main(page).getByRole('alert')).toContainText('The provider refuses the key')
  // And the key is changed there.
  await button(page, 'Change the key').click()
  await form(page).getByLabel('Key of the model').fill('sk-other')
  await answer(page, 'ChangeSandboxModel', { model: MODELS[3] })
  await form(page).getByRole('button', { name: 'Save the key' }).click()
  await expect(form(page).getByRole('alert')).toContainText('does not accept this key either')
  await answer(page, 'ChangeSandboxModel', { model: { ...MODELS[3], state: 'works' } })
  const changed = sent(page, 'ChangeSandboxModel')
  await form(page).getByRole('button', { name: 'Save the key' }).click()
  expect(await changed).toEqual({ id: 'm4', key: 'sk-other' })
  await expect(form(page)).toHaveCount(0)
})

test('the page of a model: its spending, who spends, and what nobody could count', async ({ page }) => {
  await open(page, PAGES['sandbox-model'])
  await expect(main(page)).toContainText('The provider did not say what 2 requests spent.')
  await main(page).getByText('See the data in a table').click()
  await expect(main(page).getByRole('region').getByRole('row')).toHaveCount(15)
  await expect(row(page, /^helper/)).toContainText('7,000,000')
  await expect(row(page, /^helper/)).toContainText('and 2 requests that nobody could count')
  await expect(row(page, /^last-week/)).toContainText('A project that was deleted')
  const asked = page.waitForRequest((request) => request.url().endsWith('/ListSandboxModelUsage') && request.postDataJSON().by === 'model')
  await main(page).getByLabel('By model').check()
  await asked
  await expect(row(page, /^large-model/).first()).toContainText('8,100,000')
})

test('budgets: a new one, in dollars only with prices, raise one and delete one', async ({ page }) => {
  await open(page, '/sandboxes/models/m2')
  await expect(main(page)).toContainText('There is little left')
  await button(page, 'New budget').click()
  await form(page).getByLabel('Dollars').check()
  await expect(form(page)).toContainText('write first what you pay for each model')
  await form(page).getByLabel('At most').fill('50')
  await expect(form(page).getByRole('button', { name: 'Save the budget' })).toBeDisabled()
  await form(page).getByLabel('Tokens').check()
  await form(page).getByLabel('A project').check()
  await form(page).getByLabel('Each month').check()
  await answer(page, 'SetSandboxModelBudget', {})
  let saved = sent(page, 'SetSandboxModelBudget')
  await form(page).getByRole('button', { name: 'Save the budget' }).click()
  expect(await saved).toEqual({ modelId: 'm2', budget: { scope: 'project', projectId: 'p1', unit: 'tokens', period: 'month', limit: 50 } })
  await expect(form(page)).toHaveCount(0)
  await button(page, 'Raise the budget').click()
  await expect(form(page).getByLabel('At most')).toHaveValue('2000000')
  await form(page).getByLabel('At most').fill('3000000')
  saved = sent(page, 'SetSandboxModelBudget')
  await form(page).getByRole('button', { name: 'Save the budget' }).click()
  expect(await saved).toEqual({ modelId: 'm2', budget: { id: 'b4', scope: 'organization', unit: 'tokens', period: 'day', limit: 3000000 } })
  await expect(form(page)).toHaveCount(0)
  await button(page, 'Delete All the team, each day').click()
  saved = sent(page, 'SetSandboxModelBudget')
  await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
  expect(await saved).toEqual({ modelId: 'm2', budget: { id: 'b4' } })
})

test('prices: they are written by a person, and the others stay', async ({ page }) => {
  await open(page, PAGES['sandbox-model'])
  await button(page, 'New price').click()
  await form(page).getByLabel('Model', { exact: true }).fill('small-model')
  await form(page).getByLabel('Sent').fill('0,8')
  await form(page).getByLabel('Repeated').fill('x')
  await expect(form(page).getByRole('button', { name: 'Save the price' })).toBeDisabled()
  await form(page).getByLabel('Repeated').fill('0.08')
  await form(page).getByLabel('Received').fill('4')
  await answer(page, 'SetSandboxModelPrices', {})
  let saved = sent(page, 'SetSandboxModelPrices')
  await form(page).getByRole('button', { name: 'Save the price' }).click()
  expect(await saved).toEqual({ modelId: 'm1', prices: [MODELS[0].prices![0], { model: 'small-model', input: 0.8, cached: 0.08, output: 4 }] })
  await button(page, 'Change large-model').click()
  saved = sent(page, 'SetSandboxModelPrices')
  await form(page).getByRole('button', { name: 'Delete this price' }).click()
  expect(await saved).toEqual({ modelId: 'm1' })
})

test('disconnecting says who uses it, and a member only looks', async ({ page }) => {
  await open(page, PAGES['sandbox-model'])
  await button(page, 'Disconnect').click()
  const asks = page.getByRole('alertdialog')
  await expect(asks).toContainText('2 sandboxes use it: they go on with their files, and without a model.')
  await answer(page, 'DisconnectSandboxModel', {})
  await asks.getByRole('button', { name: 'Disconnect' }).click()
  await expect(page).toHaveURL(/\/sandboxes\/models$/)

  await open(page, '/sandboxes/models/m3', { role: 3 })
  await expect(main(page).getByRole('alert')).toContainText('The budget is used up')
  for (const name of ['Raise the budget', 'New budget', 'New price', 'Change the key', 'Disconnect']) await expect(button(page, name)).toHaveCount(0)
  await open(page, PAGES['sandboxes-models'], { role: 3 })
  await expect(row(page, /^Anthropic/)).toBeVisible()
  await expect(button(page, 'Connect a model')).toHaveCount(0)
})

test('a new agent connects its model in the same form, once', async ({ page }) => {
  await open(page, PAGES.sandboxes, { sandbox: {}, answers: { ListSandboxModels: {} } })
  await button(page, 'New sandbox').click()
  await form(page).getByLabel('Name', { exact: true }).first().fill('helper')
  await form(page).getByLabel('A coding agent').check()
  await form(page).getByLabel('OpenAI', { exact: true }).check()
  await form(page).getByLabel('Key of the model').fill('sk-hidden')
  await answer(page, 'ConnectSandboxModel', { model: { ...MODELS[2], state: 'works' } })
  // The sandbox cannot start the first time.
  await refuse(page, 'CreateSandbox', 'no node can use a model for a sandbox: update its agent in Nodes', 'failed_precondition')
  const connected = sent(page, 'ConnectSandboxModel')
  await form(page).getByRole('button', { name: 'Create and open' }).click()
  expect(await connected).toEqual({ provider: 'openai', key: 'sk-hidden', dailyTokens: '2000000' })
  await expect(form(page).getByRole('alert')).toContainText('Update its agent in Nodes.')
  await refuse(page, 'ConnectSandboxModel', 'it was connected twice')
  await answer(page, 'CreateSandbox', { sandbox: SANDBOX })
  const created = sent(page, 'CreateSandbox')
  await form(page).getByRole('button', { name: 'Create and open' }).click()
  const body = await created
  expect([body.modelId, body.secrets]).toEqual(['m3', undefined])
  await expect(page).toHaveURL(/sandboxes\/sb1$/)
})

const STOPPED = { model: { id: 'm1', name: 'Anthropic', provider: 'anthropic', month: { input: '400000', output: '110000' }, usedUp: { ...MODELS[0].budgets![1], used: 510_000 } } }
test('a sandbox says why its model does not answer', async ({ page }) => {
  await open(page, PAGES['sandbox-summary'], { sandbox: STOPPED })
  await expect(main(page)).toContainText('The model does not answer: the budget is used up')
  await expect(main(page)).toContainText('Each sandbox, each day: 510K of 500K tokens.')
  await expect(main(page)).toContainText('The work is still there.')
  await expect(main(page)).toContainText('510K tokens')
  await main(page).getByRole('link', { name: 'Raise the budget' }).click()
  await expect(form(page).getByLabel('At most')).toHaveValue('500000')
  await open(page, PAGES['sandbox-summary'], { sandbox: { model: { id: 'gone' } } })
  await expect(main(page)).toContainText('This sandbox has no model')
})

const STATES: Record<string, Options & { path: string; act?: (page: Page) => Promise<unknown> }> = {
  list: { path: PAGES['sandboxes-models'] }, empty: { path: PAGES['sandboxes-models'], answers: { ListSandboxModels: {} } },
  connect: { path: PAGES['sandboxes-models'], act: async (page) => { await main(page).getByRole('button', { name: /^(Connect a model|Conectar un modelo)$/ }).click(); await form(page).getByLabel(/^(Another compatible one|Otro compatible)$/).check(); await form(page).locator('summary').click() } },
  page: { path: PAGES['sandbox-model'], act: (page) => main(page).locator('summary').click() }, low: { path: '/sandboxes/models/m2' }, 'used-up': { path: '/sandboxes/models/m3' }, refused: { path: '/sandboxes/models/m4', answers: { ListSandboxModelUsage: {} } },
  budget: { path: PAGES['sandbox-model'], act: (page) => main(page).getByRole('button', { name: /^(New budget|Nuevo presupuesto)$/ }).click() },
  price: { path: PAGES['sandbox-model'], act: (page) => main(page).getByRole('button', { name: /^(New price|Nuevo precio)$/ }).click() },
  stopped: { path: PAGES['sandbox-summary'], sandbox: STOPPED },
  agent: { path: PAGES.sandboxes, answers: { ListSandboxModels: {} }, act: async (page) => { await main(page).getByRole('button', { name: /^(New sandbox|Nuevo sandbox)$/ }).click(); await form(page).getByLabel(/^(A coding agent|Un agente de programación)$/).check() } },
}
for (const [name, { path, act, ...state }] of Object.entries(STATES)) {
  test(`${name}: it fits in every screen, theme and language, and with large text`, async ({ page }) => {
    await looksGood(page, `models-${name}`, async (look) => {
      await open(page, path, { ...state, look })
      await act?.(page)
    })
  })
}

test('with a real panel: a model, its budget and its price', async ({ page }) => {
  test.skip(!fullStackEnabled(), 'Set NORIX_E2E_FULL=1 with a control plane')
  const token = await ensureSessionToken(page.request)
  await connectPost(page.request, '/v1.ProjectService/CreateProject', { name: `models-${Date.now()}` }, token)
  await signedIn(page)
  await page.goto('/sandboxes/models')
  await button(page, 'Connect a model').click()
  const name = `office-${Date.now()}`
  await form(page).getByLabel('Another compatible one').check()
  // Nobody is there: it is saved, and it waits for the first request.
  await form(page).getByLabel('Its address').fill('http://192.168.177.20:11434')
  await form(page).locator('summary').click()
  await form(page).getByLabel('Name', { exact: true }).fill(name)
  await form(page).getByRole('button', { name: 'Connect', exact: true }).click()
  await expect(main(page).getByRole('heading', { name })).toBeVisible({ timeout: 30_000 })
  await expect(main(page)).toContainText('Checking')
  await button(page, 'New price').click()
  await form(page).getByLabel('Model', { exact: true }).fill('small')
  for (const label of ['Sent', 'Repeated', 'Received']) await form(page).getByLabel(label).fill('1')
  await form(page).getByRole('button', { name: 'Save the price' }).click()
  await expect(row(page, /^small/)).toContainText('$1.00')
  await button(page, 'New budget').click()
  await form(page).getByLabel('Dollars').check()
  await form(page).getByLabel('Each month').check()
  await form(page).getByLabel('At most').fill('5')
  await form(page).getByRole('button', { name: 'Save the budget' }).click()
  await expect(main(page)).toContainText('$0.00 of $5.00 · 0 %')
  await button(page, 'Disconnect').click()
  await page.getByRole('alertdialog').getByRole('button', { name: 'Disconnect' }).click()
  await expect(page).toHaveURL(/\/sandboxes\/models$/)
})
