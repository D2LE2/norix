import { expect, test, type Page } from '@playwright/test'
import { openSample } from './sample'

const BACKUPS = '/projects/p1/workloads/a1/backups'
const PLACE = { source: 'panel', service: 'r2', endpoint: 'https://abc.r2.cloudflarestorage.com', bucket: 'copies', access_key_id: 'AK1', problem: '' }

/** What the page sends to a call. `answer` changes what it gets. */
async function listen(page: Page, name: string, answer: { status?: number; json?: object; body?: string } = { json: {} }) {
  const sent: Record<string, unknown>[] = []
  await page.route(new RegExp(`${name}$`), (route) => {
    sent.push(route.request().postDataJSON() ?? {})
    return route.fulfill(answer)
  })
  return sent
}

test.describe('Backups of the volumes and their place (#484)', () => {
  test('an app says when, what and where, and backs up now', async ({ page }) => {
    await openSample(page)
    const sent = await listen(page, 'BackupWorkloadVolume', { json: { opId: 'v9', status: 'pending' } })
    await page.goto('/projects/p1/workloads/a1/volumes')
    await expect(page.getByRole('row', { name: /files/ })).toContainText('There is no good backup.')
    await page.getByRole('link', { name: 'See the backups' }).click()
    await expect(page).toHaveURL(new RegExp(`${BACKUPS}$`))
    await expect(page.locator('#main-content')).toContainText('Backed up every day at 03:00 UTC. The last 7 automatic backups are kept.')
    await expect(page.getByRole('row', { name: /Failed/ })).toContainText('There is no space left on the disk.')
    await expect(page.getByRole('row', { name: /Failed/ }).getByRole('button')).toHaveCount(0)
    await expect(page.getByRole('row', { name: /by hand/ })).toContainText('Outside of the node')
    await expect(page.getByRole('row', { name: /Done.*Only on the node/ })).toContainText('7.0 MB')
    await page.getByRole('button', { name: 'Back up now' }).click()
    await expect(page.getByText('Backup started')).toBeVisible()
    expect(sent).toEqual([{ workloadId: 'a1', volumeName: 'files' }])
  })

  test('with two volumes, the schedule is for the chosen ones', async ({ page }) => {
    await openSample(page)
    await page.route(/ListWorkloads$/, (route) => route.fulfill({ json: { workloads: [
      { id: 'a1', projectId: 'p1', name: 'web', status: 'running', assignedNodeId: 'n1', volumeMounts: [{ name: 'files', mountPath: '/files' }, { name: 'cache', mountPath: '/cache' }] },
    ] } }))
    const sent = await listen(page, 'SetWorkloadVolumeBackups')
    await page.goto(BACKUPS)
    await expect(page.getByRole('listitem').filter({ hasText: '/cache' })).toContainText('This volume has no automatic backups.')
    await page.getByRole('button', { name: 'Change the schedule' }).click()
    const form = page.getByRole('dialog')
    await form.getByRole('switch', { name: 'files' }).uncheck()
    await form.getByRole('button', { name: 'Save the schedule' }).click()
    await expect(form.getByRole('alert')).toHaveText('Choose at least one volume.')
    await form.getByRole('switch', { name: 'cache' }).check()
    await form.getByRole('button', { name: 'Save the schedule' }).click()
    await expect(form).toBeHidden()
    expect(sent).toEqual([{ workloadId: 'a1', volumeName: 'files' }, { workloadId: 'a1', volumeName: 'cache', schedule: '0 3 * * *', keep: 7 }])
  })

  test('a backup goes back in its place or in a new volume, and an error stays in the dialog', async ({ page }) => {
    await openSample(page)
    await page.goto(BACKUPS)
    const restore = page.getByRole('row', { name: /by hand/ }).getByRole('button', { name: 'Restore' })
    const dialog = page.getByRole('alertdialog')
    let sent = await listen(page, 'RestoreWorkloadVolume', { status: 400, json: { code: 'failed_precondition', message: 'another operation with the volumes of this app is running' } })
    await restore.click()
    await expect(dialog.getByRole('radio', { name: /In its place/ })).toBeChecked()
    await expect(dialog).toContainText('First Norix saves a backup of what is there now.')
    await expect(dialog).toContainText('9f86d081884c')
    await dialog.getByRole('button', { name: 'Restore' }).click()
    await expect(dialog.getByRole('alert')).toHaveText('Wait: something else is using the volumes of this app.')
    expect(sent).toEqual([{ workloadId: 'a1', backupId: 'v3', volumeName: 'files', stopApp: true, confirm: true }])

    sent = await listen(page, 'RestoreWorkloadVolume')
    await dialog.getByRole('radio', { name: /In a new volume/ }).check()
    await expect(dialog.getByLabel('Name of the new volume')).toHaveValue('files-2026-12-19')
    await dialog.getByRole('button', { name: 'Restore' }).click()
    await expect(dialog).toBeHidden()
    expect(sent).toEqual([{ workloadId: 'a1', backupId: 'v3', volumeName: 'files-2026-12-19', newVolume: true, confirm: true }])
  })

  test('the notice of an app and of a database opens the form of the place, and the key only goes in', async ({ page }) => {
    await openSample(page)
    await page.goto('/databases/d1/backups')
    await expect(page.getByRole('heading', { name: 'The backups are on the same server as the data' })).toBeVisible()
    await page.goto(BACKUPS)
    await page.getByRole('link', { name: 'Save them outside too' }).click()
    const form = page.getByRole('dialog')
    const save = form.getByRole('button', { name: 'Check and save' })
    await save.click()
    await expect(form.getByRole('alert')).toHaveCount(4)
    await form.getByLabel('Bucket').fill('copies')
    await form.getByLabel('Address').fill(PLACE.endpoint)
    await form.getByLabel('Id of the key').fill('AK1')
    await form.getByLabel('Secret key').fill('very-secret')
    await listen(page, 'ops/destination', { status: 400, body: 'the bucket "copies" does not exist there' })
    await save.click()
    await expect(form.getByRole('alert')).toHaveText('There is no bucket copies at that address.')
    const sent = await listen(page, 'ops/destination', { json: PLACE })
    await save.click()
    await expect(form).toBeHidden()
    expect(sent[0]).toEqual({ service: 'r2', endpoint: PLACE.endpoint, bucket: 'copies', access_key_id: 'AK1', secret_key: 'very-secret' })
    const card = page.locator('.nx-card').filter({ hasText: 'Where they are saved' })
    await expect(card).toContainText('Cloudflare R2')

    await listen(page, 'ops/destination/check', { status: 400, body: 'the key cannot delete files in the bucket "copies"' })
    await card.getByRole('button', { name: 'Check' }).click()
    await expect(card.getByRole('alert')).toContainText('The key needs permission to write, read and delete files in copies.')
    await card.getByRole('button', { name: 'Change' }).click()
    await expect(form.getByLabel('Secret key')).toHaveValue('')
    await expect(form).toContainText('Leave it empty to keep the one that is saved.')

    // With a place outside there is nothing to warn about.
    await page.goto(BACKUPS)
    await expect(page.getByRole('row', { name: /by hand/ })).toBeVisible()
    await expect(page.getByRole('heading', { name: 'The backups are on the same server as the data' })).toHaveCount(0)
  })

  test('the settings of the server still work, and the page says so', async ({ page }) => {
    await openSample(page)
    await listen(page, 'ops/destination', { json: { ...PLACE, source: 'settings', service: '' } })
    await page.goto('/ops')
    await expect(page.getByText('It comes from the settings of the server of the panel (NORIX_BACKUP_S3_BUCKET).')).toBeVisible()
  })

  test('a member sees the backups and changes nothing', async ({ page }) => {
    await openSample(page)
    await page.addInitScript(() => localStorage.setItem('norix_session_user', JSON.stringify({ id: 'u2', email: 'luis@example.com', name: 'Luis', role: 3 })))
    await page.goto(BACKUPS)
    await expect(page.getByRole('row', { name: /by hand/ })).toBeVisible()
    await expect(page.getByRole('heading', { name: 'The backups are on the same server as the data' })).toBeVisible()
    for (const name of ['Restore', 'Back up now', 'Change the schedule']) await expect(page.getByRole('button', { name })).toHaveCount(0)
    await expect(page.getByRole('link', { name: 'Save them outside too' })).toHaveCount(0)
    await page.goto('/ops?destination=1')
    await expect(page.getByText('Now they are only on your own servers')).toBeVisible()
    await expect(page.getByRole('dialog')).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Save them outside too' })).toHaveCount(0)
  })

  test('an app without volumes says what to do, and the tasks say what a restore does', async ({ page }) => {
    await openSample(page)
    await page.route(/ListWorkloadVolumeBackups$/, (route) => route.fulfill({ json: {} }))
    await page.route(/\/api\/tasks$/, (route) => route.fulfill({ json: { tasks: [
      { id: 'volume_restore:1', kind: 'volume_restore', step: 'saving', failed: false, name: 'web', target_id: 'a1', project_id: 'p1', place: 'Shop / Production', from: '', to: '', done: 0, total: 0, detail: 'files', started_at: '2026-12-20T09:59:00Z' },
    ] } }))
    await page.goto('/projects/p1/workloads/a2/backups')
    await expect(page.getByText('This app has no volumes')).toBeVisible()
    await page.getByRole('button', { name: /task/i }).click()
    await expect(page.getByText('Restore a volume of web')).toBeVisible()
    await expect(page.getByText('Saving the data that is there now')).toBeVisible()
  })
})
