import { expect, test } from '@playwright/test'
import { connectPost, ensureSessionToken, fullStackEnabled, requireE2E } from './helpers'

/** Schedule, history and deletion of the backups of a real database (#522). */
test('database backups: a schedule, a backup by hand and its deletion', async ({ page, request }) => {
  const skip = requireE2E()
  test.skip(!!skip, skip ?? undefined)
  test.skip(!fullStackEnabled(), 'needs an agent')
  const token = await ensureSessionToken(request)
  const call = async <T>(path: string, body: object): Promise<T> => {
    const response = await connectPost(request, path, { ...body }, token)
    expect(response.ok(), `${path}: ${await response.text()}`).toBeTruthy()
    return await response.json() as T
  }
  const { project } = await call<{ project: { id: string } }>('/v1.ProjectService/CreateProject', { name: `backups-${Date.now()}` })
  const { database } = await call<{ database: { id: string } }>('/v1.DatabaseService/CreateManagedDatabase', {
    projectId: project.id, name: 'shop', engine: 'MANAGED_DATABASE_ENGINE_POSTGRES',
  })
  await page.addInitScript((value) => {
    localStorage.setItem('norix_session_token', value)
    localStorage.setItem('norix_session_user', JSON.stringify({ id: 'e2e', email: 'e2e@example.com', name: 'E2E', role: 1 }))
  }, token)
  await page.goto(`/databases/${database.id}/backups`)
  await expect(page.getByText('This database has no automatic backups.')).toBeVisible()

  await page.getByRole('button', { name: 'Set a schedule' }).click()
  const form = page.getByRole('dialog')
  await form.getByRole('combobox', { name: 'When' }).click()
  await page.getByRole('option', { name: 'Every week' }).click()
  await form.getByRole('combobox', { name: 'Day' }).click()
  await page.getByRole('option', { name: 'Sunday' }).click()
  await form.getByLabel('Time (UTC)').fill('04:30')
  await form.getByLabel('How many automatic backups to keep').fill('0')
  await form.getByRole('button', { name: 'Save the schedule' }).click()
  await expect(form.getByRole('alert')).toHaveText('Write a number from 1 to 100.')
  await form.getByLabel('How many automatic backups to keep').fill('3')
  await form.getByRole('button', { name: 'Save the schedule' }).click()
  await expect(form).toBeHidden()
  await expect(page.getByText('Backed up every Sunday at 04:30 UTC. The last 3 automatic backups are kept.')).toBeVisible()

  // The first backup can fail while PostgreSQL starts: that is not what this test is about.
  const backUp = page.getByRole('button', { name: 'Back up now' })
  const good = page.getByRole('row').filter({ hasText: 'Backup by hand' }).filter({ has: page.getByRole('button', { name: 'Delete' }) })
  await expect(async () => {
    if (await good.count()) return
    await expect(backUp).toBeEnabled({ timeout: 60_000 })
    await backUp.click()
    await expect(good).toHaveCount(1, { timeout: 15_000 })
  }).toPass({ timeout: 110_000 })

  await good.getByRole('button', { name: 'Delete' }).click()
  const dialog = page.getByRole('alertdialog')
  await expect(dialog).toContainText('It is the only good backup of shop.')
  await dialog.getByRole('button', { name: 'Delete' }).click()
  await expect(dialog).toBeHidden()
  await expect(good).toHaveCount(0)
  await expect(page.getByText('Deleting the file')).toHaveCount(0, { timeout: 30_000 })
})
