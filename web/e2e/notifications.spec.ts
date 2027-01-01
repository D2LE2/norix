import { expect, test, type Page } from '@playwright/test'
import { requireE2E, signedIn } from './helpers'

const FAILURES = ['deploy.failed', 'node.down', 'backup.failed', 'job.failed', 'node.disk_low', 'export.late', 'replica.late', 'wake.failed']
const TOKEN = '123456:ABCdefGhIJKlmNoPQRsTUVwxyZ_-12'

test.describe('Notifications (#310)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  const guard = { id: 'c1', name: 'Guard', kind: 'slack', targetHint: 'https://hooks.slack.com/…', events: FAILURES, enabled: true }
  /** A panel with these channels. `sent` has what the page saves, and `tests` answers the test messages. */
  const open = async (page: Page, channels: object[], { projects = 1, emailReady = true, testError = '' } = {}) => {
    const sent: Record<string, unknown>[] = []
    const tested: string[] = []
    await page.route('**/v1.ProjectService/ListProjects', (route) => route.fulfill({ json: { projects: [{ id: 'p1', name: 'shop' }, { id: 'p2', name: 'blog' }].slice(0, projects) } }))
    await page.route('**/v1.ProjectService/ListNotificationChannels', (route) => route.fulfill({ json: { channels, emailReady } }))
    await page.route('**/v1.ProjectService/UpsertNotificationChannel', (route) => {
      sent.push(route.request().postDataJSON())
      const channel = { ...guard, id: 'new', ...route.request().postDataJSON() }
      channels.push(channel)
      return route.fulfill({ json: { channel } })
    })
    await page.route('**/v1.ProjectService/TestNotificationChannel', (route) => {
      tested.push(route.request().postDataJSON().id)
      return testError ? route.fulfill({ status: 400, json: { code: 'failed_precondition', message: testError } }) : route.fulfill({ json: {} })
    })
    await signedIn(page)
    await page.goto('/settings/notifications')
    return { sent, tested }
  }

  test('a link is enough: every project, when something fails, and a test at once', async ({ page }) => {
    const { sent, tested } = await open(page, [], { projects: 2 })
    await expect(page.getByText('Nobody gets a message')).toBeVisible()
    await page.getByRole('button', { name: 'Add a destination' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByLabel('About')).toHaveText('All the projects, also the new ones')
    await dialog.getByLabel('Link').fill('https://hooks.slack.com/services/x')
    await dialog.getByRole('button', { name: 'Add and send a test' }).click()
    await expect(page.getByText('Saved. A test message is in Slack.')).toBeVisible()
    expect(sent).toEqual([{ name: 'Slack', kind: 'slack', target: 'https://hooks.slack.com/services/x', events: FAILURES, enabled: true }])
    expect(tested).toEqual(['new'])
    await expect(page.getByRole('cell', { name: 'When something fails' })).toBeVisible()
  })

  test('Telegram asks for the bot and the chat, and says why the test did not arrive', async ({ page }) => {
    const { sent } = await open(page, [], { testError: 'the destination answered 401' })
    await page.getByRole('button', { name: 'Add a destination' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByLabel('About')).toHaveCount(0) // there is one project
    await dialog.getByLabel('Where').click()
    await page.getByRole('option', { name: 'Telegram' }).click()
    await dialog.getByLabel('Token of the bot').fill(TOKEN)
    await expect(dialog.getByRole('button', { name: 'Add and send a test' })).toBeDisabled()
    await dialog.getByLabel('Chat', { exact: true }).fill('@alerts')
    await dialog.getByRole('button', { name: 'Add and send a test' }).click()
    await expect(page.getByText(/Saved, but the test did not arrive. The destination answered with the error 401/)).toBeVisible()
    expect(sent[0].target).toBe(`${TOKEN} @alerts`)
  })

  test('the table says what did not arrive, tests again, and keeps the address on a change', async ({ page }) => {
    const { sent, tested } = await open(page, [
      { ...guard, lastError: 'the destination does not answer' },
      { ...guard, id: 'c2', name: 'Blog', kind: 'email', targetHint: 'blog@example.com', projectId: 'p2', events: ['deploy.succeeded'], enabled: true },
    ], { projects: 2 })
    await expect(page.getByText('The last message did not arrive. The destination does not answer.')).toBeVisible()
    await expect(page.getByRole('row', { name: /Blog/ })).toContainText('An app was deployed')
    await expect(page.getByRole('row', { name: /Blog/ })).toContainText('Only blog')
    await page.getByRole('button', { name: 'Send a test to Guard' }).click()
    await expect(page.getByText('A test message is in Guard.')).toBeVisible()
    await page.getByRole('button', { name: 'Change Blog' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('An app could not be deployed').check()
    await dialog.getByLabel('Pause: do not write here for now').check()
    await dialog.getByRole('button', { name: 'Save changes' }).click()
    await expect(page.getByText('Saved.', { exact: true })).toBeVisible()
    expect(sent).toEqual([{ id: 'c2', projectId: 'p2', name: 'Blog', kind: 'email', events: ['deploy.succeeded', 'deploy.failed'] }])
    expect(tested).toEqual(['c1']) // the address is the same, so there is no new test
  })

  test('without a mail server it says so before the person writes', async ({ page }) => {
    await open(page, [], { emailReady: false })
    await page.getByRole('button', { name: 'Add a destination' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Where').click()
    await page.getByRole('option', { name: 'Email' }).click()
    await expect(dialog.getByRole('alert')).toContainText('NORIX_SMTP_ADDR')
    await expect(dialog.getByRole('button', { name: 'Add and send a test' })).toBeDisabled()
  })
})
