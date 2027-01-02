import { readFileSync } from 'node:fs'
import { expect, test, type Page } from '@playwright/test'
import { looksGood } from './looks'
import { answer, button, main, open, refuse, sent, type Options } from './sandbox-page'
import { PAGES } from './sample'

/** What the sandboxes used, and the rules of the organization (#451). */
const row = (page: Page, name: RegExp) => main(page).getByRole('row', { name })
const tab = (page: Page, name: string | RegExp) => main(page).getByRole('navigation').getByRole('link', { name })

test('usage: by project, sandbox and day, and the same in a file', async ({ page }) => {
  await open(page, PAGES.sandboxes)
  await tab(page, 'Usage').click()
  await expect(main(page)).toContainText('What they used in the last 30 days.')
  await expect(main(page).getByRole('row')).toHaveCount(3)
  await expect(row(page, /Shop/)).toContainText('12.4 h')
  await expect(row(page, /Shop/)).toContainText('6.2 GB·h')
  await expect(row(page, /A project that was deleted/)).toBeVisible()
  const bySandbox = sent(page, 'ListSandboxUsage')
  await main(page).getByLabel('By sandbox').check()
  expect(await bySandbox).toEqual({ by: 'sandbox' })
  await expect(row(page, /try-script/)).toContainText('Shop')
  const download = page.waitForEvent('download')
  await button(page, 'Download CSV').click()
  const file = await download
  expect(file.suggestedFilename()).toBe('sandboxes-sandbox.csv')
  expect(readFileSync(await file.path(), 'utf8')).toBe('"Sandbox","Project","Running (hours)","Processor (hours)","Memory (GB-hours)","Sent (bytes)","Received (bytes)"\r\n"try-script","Shop",12.4,2.033,6.2,48200000,2100000000\r\n"\'=a-name-that-is-a-formula()","Internal tools",0.59,0.203,3.1,48200000,2100000000\r\n')
  await main(page).getByLabel('By day').check()
  await expect(main(page).getByRole('row').nth(1)).toContainText('Dec 19, 2026')
  await open(page, PAGES['sandboxes-usage'], { answers: { ListSandboxUsage: {} } })
  await expect(main(page)).toContainText('Nothing was used')
  await expect(button(page, 'Download CSV')).toHaveCount(0)
})

test('the requests: who asks, for what, and the answer of an owner', async ({ page }) => {
  await open(page, PAGES.sandboxes)
  await expect(tab(page, /Rules/)).toContainText('1 request')
  await tab(page, /Rules/).click()
  await expect(row(page, /luis@example.com/)).toContainText('Python · Micro-VM or gVisor · all of the internet')
  await expect(row(page, /luis@example.com/)).toContainText('5 min ago')
  await expect(main(page)).not.toContainText('eva@example.com') // it has its answer
  await answer(page, 'AnswerSandboxApproval', {})
  const yes = sent(page, 'AnswerSandboxApproval')
  await button(page, 'Allow luis@example.com for a day').press('Enter')
  expect(await yes).toEqual({ id: 'ap1', approve: true })
  await expect(page.getByText('luis@example.com can create it during a day')).toBeVisible()
  await refuse(page, 'AnswerSandboxApproval', 'this request does not exist, or it is old', 'not_found')
  const no = sent(page, 'AnswerSandboxApproval')
  await button(page, 'Refuse luis@example.com').click()
  expect(await no).toEqual({ id: 'ap1' })
  await expect(page.getByText('This request is old, or somebody answered it.')).toBeVisible()
  await open(page, PAGES['sandboxes-rules'], { answers: { ListSandboxApprovals: {} } })
  await expect(main(page).getByText('Requests', { exact: true })).toHaveCount(0)
  await expect(tab(page, /Rules/)).toHaveText('Rules')
})

test('the rules: what is saved, and what the ones of a project keep', async ({ page }) => {
  await open(page, PAGES['sandboxes-rules'], { answers: { ListSandboxPolicies: { policies: [{ projectId: 'p2', isolation: 'require-microvm' }] } } })
  await expect(main(page)).toContainText('The project Internal tools also has rules of its own')
  await main(page).getByLabel('Micro-VM or gVisor').check()
  await main(page).getByLabel('Only this').check()
  await button(page, 'Save').first().click()
  await expect(main(page).getByRole('alert')).toHaveText('Write at least one.')
  await main(page).getByLabel('What they can start with, one in each line').fill('python\nimage:ghcr.io/acme/*')
  await main(page).getByLabel('Only these addresses').check()
  await main(page).getByLabel('Addresses, one in each line').fill('10.0.0.1')
  await main(page).getByLabel('Who needs something else can ask for permission').check()
  await refuse(page, 'SetSandboxPolicy', 'invalid sandbox: 10.0.0.1 is in a private network: open one address with its port, such as 192.168.1.20:11434')
  await button(page, 'Save').first().click()
  await expect(main(page).getByRole('alert')).toContainText('10.0.0.1 is in a private network')
  await main(page).getByLabel('Addresses, one in each line').fill('*.example.com')
  await answer(page, 'SetSandboxPolicy', {})
  const saved = sent(page, 'SetSandboxPolicy')
  await button(page, 'Save').first().click()
  expect(await saved).toEqual({ policy: { isolation: 'require-gvisor', templates: ['python', 'image:ghcr.io/acme/*'], egressMode: 'restricted', egressAllow: ['*.example.com'], approvals: true } })
  await expect(page.getByText('Saved', { exact: true }).last()).toBeVisible()
  // What is hidden is not sent.
  await main(page).getByLabel('Anything').check()
  await main(page).getByLabel('Nothing').check()
  const closed = sent(page, 'SetSandboxPolicy')
  await button(page, 'Save').first().click()
  expect(await closed).toEqual({ policy: { isolation: 'require-gvisor', egressMode: 'deny', approvals: true } })

  await main(page).getByLabel('Stop it').check()
  await answer(page, 'SetSandboxLimits', {})
  const limits = sent(page, 'SetSandboxLimits')
  await button(page, 'Save').last().click()
  expect(await limits).toEqual({ limits: { mode: 'stop', connections: 1000, destinations: 300 } }) // the numbers of the CLI stay
})

test('each person sees their tabs', async ({ page }) => {
  await open(page, PAGES.sandboxes, { role: 2 })
  await expect(main(page).getByRole('navigation').getByRole('link')).toHaveText(['In use', 'Saved', 'Models', 'Usage'])
  await open(page, PAGES.sandboxes, { role: 3 })
  await expect(main(page).getByRole('navigation').getByRole('link')).toHaveText(['In use', 'Models', 'Usage'])
  await open(page, PAGES['sandboxes-rules'], { role: 2 })
  await expect(page).toHaveURL(/\/sandboxes$/)
})

const STATES: Record<string, Options & { path: string; act?: (page: Page) => Promise<unknown> }> = {
  usage: { path: PAGES['sandboxes-usage'] }, 'usage-sandbox': { path: PAGES['sandboxes-usage'], act: (page) => main(page).getByLabel(/^(By sandbox|Por sandbox)$/).check() },
  rules: { path: PAGES['sandboxes-rules'] },
  'rules-full': { path: PAGES['sandboxes-rules'], answers: { ListSandboxPolicies: { policies: [{ isolation: 'require-gvisor', templates: ['python', 'image:ghcr.io/acme/*'], egressMode: 'restricted', egressAllow: ['*.example.com'], approvals: true }, { projectId: 'p1', egressMode: 'deny' }, { projectId: 'p2', egressMode: 'deny' }] } } },
}
for (const [name, { path, act, ...state }] of Object.entries(STATES)) {
  test(`${name}: it fits in every screen, theme and language, and with large text`, async ({ page }) => {
    await looksGood(page, `org-${name}`, async (look) => {
      await open(page, path, { ...state, look })
      await act?.(page)
    })
  })
}
