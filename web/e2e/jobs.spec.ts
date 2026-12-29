import { expect, test, type Page } from '@playwright/test'
import { connectPost, ensureSessionToken, fullStackEnabled, signedIn } from './helpers'
import { openSample } from './sample'

const JOB = '/projects/p1/jobs/j1'

/** Answers one call of the API, and keeps what the page sent. */
async function answer(page: Page, method: string, json: unknown, status = 200) {
  const sent: Record<string, unknown>[] = []
  await page.route(`**/v1.JobService/${method}`, (route) => {
    sent.push(route.request().postDataJSON())
    return route.fulfill({ status, json })
  })
  return sent
}

test.describe('Scheduled jobs (#482)', () => {
  test('is created from an app, with its hour and the next three times', async ({ page }) => {
    await page.addInitScript(() => {
      const real = Intl.DateTimeFormat.prototype.resolvedOptions
      Intl.DateTimeFormat.prototype.resolvedOptions = function () { return { ...real.call(this), timeZone: 'America/Bogota' } }
    })
    await openSample(page)
    const sent = await answer(page, 'CreateJob', { job: { id: 'j1' } })
    await page.goto('/projects/p1/new')
    await page.getByRole('link', { name: /Scheduled job/ }).click()
    await expect(page.getByRole('heading', { level: 1, name: 'Scheduled job' })).toBeVisible()
    await expect(page.getByLabel('What it uses')).toHaveText('web')
    await page.getByLabel('Command').fill('bin/report')
    await page.getByLabel('How often').click()
    await page.getByRole('option', { name: 'Every week' }).click()
    await page.getByLabel('Day').click()
    await page.getByRole('option', { name: 'Friday' }).click()
    await page.getByLabel('Time', { exact: true }).fill('18:30')
    await expect(page.getByText('The next three times')).toBeVisible()
    await expect(page.locator('form li')).toHaveCount(3)
    await expect(page.getByText('Time of America/Bogota')).toBeVisible()
    await page.getByLabel('Name').fill('report')
    await page.getByText('More options').click()
    await page.getByLabel('If it fails').click()
    await page.getByRole('option', { name: 'Repeat it up to 3 times' }).click()
    await page.getByLabel('Maximum time, in minutes').fill('5')
    await page.getByRole('button', { name: 'Create the job' }).click()
    await expect(page).toHaveURL(new RegExp(`${JOB}$`))
    expect(sent).toEqual([{ job: {
      projectId: 'p1', environmentId: 'e1', name: 'report', workloadId: 'a1', command: 'bin/report', schedule: '30 18 * * 5', timeZone: 'America/Bogota',
      concurrencyPolicy: 'forbid', maxRetries: 3, timeoutSeconds: 300,
    } }])
  })

  test('with another image, and a schedule that never comes or is wrong', async ({ page }) => {
    await openSample(page)
    await page.goto('/projects/p1/new/job')
    await page.getByLabel('What it uses').click()
    await page.getByRole('option', { name: 'Another Docker image' }).click()
    await expect(page.getByLabel('Image')).toBeVisible()
    await page.getByLabel('How often').click()
    await page.getByRole('option', { name: 'Another schedule' }).click()
    await answer(page, 'GetJobTimes', {})
    await page.getByLabel('Schedule in cron format').fill('0 0 31 2 *')
    await expect(page.getByText('it would never run')).toBeVisible()
    await answer(page, 'GetJobTimes', { code: 'invalid_argument', message: 'minute "99" is not valid: use numbers from 0 to 59' }, 400)
    await page.getByLabel('Schedule in cron format').fill('99 0 * * *')
    await expect(page.getByText('This part of the schedule is not valid: 99.')).toBeVisible()
    await answer(page, 'CreateJob', { code: 'failed_precondition', message: 'this environment already has a job called "x"' }, 400)
    await page.getByLabel('Image').fill('alpine')
    await page.getByLabel('Name').fill('x')
    await page.getByRole('button', { name: 'Create the job' }).click()
    await expect(page.getByRole('alert')).toHaveText('This environment already has a job with this name.')
  })

  test('says that the last run failed, why, and runs it again', async ({ page }) => {
    await openSample(page)
    const sent = await answer(page, 'RunJob', { run: { id: 'r4', status: 'pending' } })
    await page.goto(JOB)
    const alert = page.getByRole('alert')
    await expect(alert).toContainText('It ended with the error code 3.')
    await expect(page.locator('#main-content')).toContainText('Every day at 03:00')
    await alert.getByRole('button', { name: 'See what happened' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog).toContainText('no connection to the mail server')
    await expect(dialog).toContainText('attempt 2')
    await page.keyboard.press('Escape')
    await alert.getByRole('button', { name: 'Run again' }).click()
    await expect(page.getByText('The job is starting')).toBeVisible()
    expect(sent).toEqual([{ id: 'j1' }])
  })

  test('is paused, and its hour changes from the summary', async ({ page }) => {
    await openSample(page)
    const sent = await answer(page, 'UpdateJob', { job: { id: 'j1' } })
    await page.goto(JOB)
    await page.getByRole('button', { name: 'Pause', exact: true }).first().click()
    await expect(page.getByText('It does not run until you activate it')).toBeVisible()
    await page.getByRole('button', { name: 'Change when' }).click()
    await page.getByLabel('Time', { exact: true }).fill('04:15')
    await page.getByRole('button', { name: 'Save changes' }).click()
    await expect(page.getByRole('dialog')).toBeHidden()
    expect(sent.map((item) => item.job)).toMatchObject([
      { id: 'j1', paused: true, schedule: '0 3 * * *', command: 'bin/report --send', timeZone: 'Europe/Madrid' },
      { id: 'j1', schedule: '15 4 * * *', timeZone: 'Europe/Madrid' },
    ])
  })

  test('its variables: a new one, one that goes, and the values are not asked for', async ({ page }) => {
    await openSample(page)
    const sent = await answer(page, 'UpdateJob', { job: { id: 'j1' } })
    await page.goto(`${JOB}/variables`)
    await expect(page.getByText('also receives the variables of web')).toBeVisible()
    const save = page.getByRole('button', { name: 'Save changes' })
    await save.click()
    await expect.poll(() => sent.length).toBe(1)
    expect(sent[0].variables).toBeUndefined()
    await page.getByRole('button', { name: /Remove|Delete/ }).first().click()
    await page.getByRole('button', { name: 'Add' }).click()
    const fields = page.getByRole('main').getByRole('textbox')
    await fields.nth(0).fill('MODE')
    await fields.nth(1).fill('night')
    await save.click()
    await expect.poll(() => sent.length).toBe(2)
    expect(sent[1].variables).toEqual({ REPORT_TO: '', MODE: 'night' })
  })

  test('a member looks and does not change', async ({ page }) => {
    await openSample(page)
    await page.addInitScript(() => localStorage.setItem('norix_session_user', JSON.stringify({ id: 'u2', email: 'luis@example.com', name: 'Luis', role: 3 })))
    await page.goto(JOB)
    await expect(page.getByRole('alert')).toContainText('The last run failed')
    await expect(page.getByRole('button', { name: /Run now|Run again|Pause|Change when/ })).toHaveCount(0)
    await page.goto(`${JOB}/settings`)
    await expect(page.getByLabel('Command')).toBeDisabled()
    await expect(page.getByRole('button', { name: 'Save changes' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Delete the job' })).toBeDisabled()
    await page.goto(`${JOB}/variables`)
    await expect(page.getByText('REPORT_TO')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Add' })).toHaveCount(0)
  })

  test('with an error, the page says it and offers to try again', async ({ page }) => {
    await openSample(page)
    await answer(page, 'GetJob', { code: 'internal', message: 'internal error' }, 500)
    await page.goto(JOB)
    await expect(page.getByRole('main').getByRole('alert').getByRole('button', { name: 'Retry' })).toBeVisible()
  })

  test('with a real node: create, run, see what it wrote, and delete', async ({ page, request }) => {
    test.skip(!fullStackEnabled(), 'needs an agent with Docker')
    const token = await ensureSessionToken(request)
    const project = await (await connectPost(request, '/v1.ProjectService/CreateProject', { name: `jobs-${Date.now()}` }, token)).json()
    await signedIn(page)
    await page.goto(`/projects/${project.project.id}/new/job`)
    await page.getByLabel('Image').fill('alpine:3.20')
    await page.getByLabel('Command').fill('echo "hola $((40 + 2))"; exit 3')
    await page.getByLabel('Name').fill('hello')
    await page.getByRole('button', { name: 'Create the job' }).click()
    await page.getByRole('button', { name: 'Run now' }).first().click()
    await expect(page.getByRole('button', { name: /in progress/ })).toBeVisible()
    await expect(page.getByRole('alert')).toContainText('It ended with the error code 3.', { timeout: 60_000 })
    await page.getByRole('button', { name: 'See what happened' }).click()
    await expect(page.getByRole('dialog')).toContainText('hola 42')
    await page.keyboard.press('Escape')
    // Home says it too.
    await page.goto('/overview')
    await expect(page.getByRole('link', { name: 'See hello' })).toBeVisible()
    await page.getByRole('link', { name: 'See hello' }).click()
    await page.getByRole('navigation', { name: 'Navigation of hello' }).or(page.getByRole('navigation')).getByRole('link', { name: 'Settings' }).first().click()
    await page.getByRole('button', { name: 'Delete the job' }).click()
    await page.getByRole('alertdialog').getByRole('textbox').fill('hello')
    await page.getByRole('alertdialog').getByRole('button', { name: 'Delete the job' }).click()
    await expect(page).toHaveURL(new RegExp(`/projects/${project.project.id}$`))
  })
})
