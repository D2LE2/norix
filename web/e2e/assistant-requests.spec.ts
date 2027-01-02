import { expect, test, type Page } from '@playwright/test'
import { looksGood } from './looks'
import { openSample, PAGES } from './sample'

/** What to ask an assistant (#822). It needs no control plane. */

const app = (name: string, more = {}) => ({ name, status: 'running', replicas: 1, scale: true, sleep: true, previous: true, ...more })
const assistant = (scope: string) => ({ id: scope, name: 'Claude Code', scopes: [scope, 'assistant'], createdAt: '2026-12-01T10:00:00Z' })

async function open(page: Page, { apps = [app('api-pedidos', { status: 'failed', sleep: false }), app('web')] as object[], tokens = [assistant('read')], theme = 'light', locale = 'en' } = {}) {
  await openSample(page, { theme, locale })
  await page.route('**/api/assistants/examples', (route) => route.fulfill({ json: { apps } }))
  await page.route('**/v1.AuthService/ListPersonalAccessTokens', (route) => route.fulfill({ json: { tokens } }))
  await page.goto(PAGES.assistants)
  await expect(page.getByText(/^(To look|Para mirar)$/)).toBeVisible()
}

test('the questions have the names of the apps, and the exact text goes to the clipboard', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await open(page)
  const items = page.getByRole('listitem').filter({ has: page.getByRole('button', { name: /^Copy: / }) })
  await expect(items.first()).toContainText('Which app uses the most memory?')
  await expect(items).toHaveCount(9)
  await page.getByRole('button', { name: 'Copy: Why does api-pedidos fail?' }).press('Enter')
  await expect(page.getByText('Copied', { exact: true })).toBeVisible()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('Why does api-pedidos fail?')
  await expect(page.getByText('Stop web when nobody visits it')).toBeVisible()
  // None of them can change anything.
  await expect(page.getByText('Only with an assistant that can “Look and change”.')).toBeVisible()
})

test('with one that can change things, it says to review each action', async ({ page }) => {
  await open(page, { tokens: [assistant('read'), assistant('*')] })
  await expect(page.getByText('Review each action before you accept it in your assistant.')).toBeVisible()
  await expect(page.getByText('Only with an assistant that can')).toHaveCount(0)
})

test('without assistants and without apps there are still questions', async ({ page }) => {
  await open(page, { apps: [], tokens: [] })
  await expect(page.getByText('No assistant is connected')).toBeVisible()
  await expect(page.getByRole('listitem').filter({ has: page.getByRole('button', { name: /^Copy: / }) })).toHaveText([/Is there something that does not work\?/, /Do all my servers answer\?/])
  await expect(page.getByText('To change something')).toHaveCount(0)
})

test('a browser that does not copy says so', async ({ page }) => {
  await page.addInitScript(() => Object.defineProperty(navigator, 'clipboard', { value: undefined }))
  await open(page)
  await page.getByRole('button', { name: 'Copy: Deploy web again' }).click()
  await expect(page.getByText('Your browser does not let Norix copy.')).toBeVisible()
})

test('it looks good', async ({ page }) => {
  test.setTimeout(90_000)
  await looksGood(page, 'assistant-requests', (look) => open(page, look))
})
