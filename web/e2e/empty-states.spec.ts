import { expect, test, type Page } from '@playwright/test'
import { requireE2E, signedIn } from './helpers'

/** Every page with a list, and the next step that it offers when there is nothing. */
const PAGES: [path: string, step: RegExp][] = [
  ['/projects', /project/i],
  ['/databases', /project|database|new/i],
  ['/domains', /domain|app/i],
  ['/nodes', /node/i],
  ['/ops', /backup/i],
  ['/network', /app|project|new/i],
  ['/observability', /node/i],
  ['/settings/notifications', /destination/i],
  ['/repositories', /connect github/i],
  ['/sandboxes', /project|sandbox/i],
  ['/wasm', /project|function/i],
  ['/assistants', /assistant/i],
]

/** The answers of an organization that has nothing. The session stays real. */
async function answerAll(page: Page, status: number) {
  await page.route(/\/api\/(v1\.(?!AuthService)|v1\.AuthService\/ListPersonalAccessTokens|home|projects|nodes|domains|people|tasks|metrics|git|ops\/)/, (route) =>
    status === 200
      ? route.fulfill({ json: { projects: [], nodes: [], failures: [], domains: [], backups: [], tasks: [], people: [], invitations: [], connections: [], deployments: [], channels: [], emailReady: true, available: true } })
      : route.fulfill({ status, json: { code: 'internal', message: 'internal error' } }))
}

test.describe('Pages without data and with an error (#311)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  test('without data, each page says the next step', async ({ page }) => {
    test.slow()
    await signedIn(page)
    await answerAll(page, 200)
    for (const [path, step] of PAGES) {
      await page.goto(path)
      const main = page.getByRole('main')
      await expect.soft(main.getByRole('heading', { level: 1 }), path).toBeVisible()
      await expect.soft(main.getByRole('button', { name: step }).or(main.getByRole('link', { name: step })).first(), `${path}: next step`).toBeVisible()
      await expect.soft(main.getByRole('alert'), `${path}: no error`).toHaveCount(0)
    }
  })

  test('with an error, each page says it and offers to try again, and does not look empty', async ({ page }) => {
    test.slow()
    await signedIn(page)
    await answerAll(page, 500)
    for (const [path] of [...PAGES, ['/overview'], ['/access']] as [string][]) {
      await page.goto(path)
      const main = page.getByRole('main')
      await expect.soft(main.getByRole('alert').getByRole('button', { name: 'Retry' }).first(), `${path}: retry`).toBeVisible()
      await expect.soft(main.locator('.nx-tile'), `${path}: not empty`).toHaveCount(0)
    }
  })
})
