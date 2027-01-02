import { expect, type Page } from '@playwright/test'
import { NOW, openSample } from './sample'

/** What the tests of the sandboxes share. */
export const main = (page: Page) => page.locator('#main-content')
export const button = (page: Page, name: string) => main(page).getByRole('button', { name, exact: true })
export const top = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: true }).locator('visible=true').first()
export const answer = (page: Page, call: string, json: object) => page.route(`**/v1.SandboxService/${call}`, (route) => route.fulfill({ json }))
export const refuse = (page: Page, call: string, message: string, code = 'invalid_argument') => page.route(`**/v1.SandboxService/${call}`, (route) => route.fulfill({ status: 400, json: { code, message } }))
export const sent = (page: Page, call: string) => page.waitForRequest(new RegExp(`SandboxService/${call}$`)).then((request) => request.postDataJSON())
export const SANDBOX = {
  id: 'sb1', name: 'lab', projectId: 'p1', template: 'python', state: 'SANDBOX_STATE_RUNNING', status: 'ready', memoryMb: 512, cpu: 1, egressMode: 'restricted', tier: 'gvisor', nodeId: 'n1', nodeName: 'fra-1',
  expiresAt: String(NOW.getTime() / 1000 + 2460),
}
export type Options = { role?: number; look?: object; sandbox?: object; answers?: Record<string, object>; ports?: boolean }
export async function open(page: Page, path: string, { role = 1, look = {}, sandbox, answers = {}, ports = true }: Options = {}) {
  await page.unrouteAll({ behavior: 'ignoreErrors' })
  await openSample(page, look)
  await page.addInitScript((value) => localStorage.setItem('norix_session_user', JSON.stringify({ id: 'u1', email: 'ana@example.com', name: 'Ana', role: value })), role)
  if (sandbox) await answer(page, 'GetSandbox', { sandbox: { ...SANDBOX, ...sandbox }, portsAvailable: ports })
  for (const [call, json] of Object.entries(answers)) await answer(page, call, json)
  await page.goto(path)
  await expect(main(page).getByRole('heading').first()).toBeVisible()
  await expect(main(page).getByRole('status', { name: /Loading|Cargando/ })).toHaveCount(0)
}
export const VM = { tier: 'microvm' }
/** Something of the menu next to the main button. */
export const more = async (page: Page, item: string | RegExp) => {
  await top(page, /^(More actions|Más acciones)$/).click()
  await page.getByRole('menuitem', { name: item, exact: true }).click()
}
/** Types in the terminal of a sandbox that has just opened. The shell of BusyBox asks the terminal where the cursor is, and loses the keys that arrive before the answer. */
export async function typeInShell(page: Page, name: string, text: string) {
  await expect(page.getByTestId('sandbox-terminal')).toContainText('#', { timeout: 120_000 })
  await page.waitForTimeout(500)
  await page.getByRole('textbox', { name: `Terminal of ${name}` }).focus()
  await page.keyboard.type(text)
}
