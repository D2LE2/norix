import { expect, test } from '@playwright/test'
import { connectPost, ensureSessionToken, requireE2E, signedIn } from './helpers'

test.describe('Duplicate an app (#617)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  // Against the real panel: without another environment it offers to create one.
  test('an app goes to another environment, without the variable that must change', async ({ page, request }) => {
    test.setTimeout(90_000)
    const token = await ensureSessionToken(request)
    const post = async (path: string, data: object) => (await connectPost(request, path, data, token)).json()
    const { project } = await post('/v1.ProjectService/CreateProject', { name: `copy-${Date.now()}` }) as { project: { id: string } }
    const { workload } = await post('/v1.WorkloadService/CreateWorkload', {
      workload: { projectId: project.id, name: 'web', imageOrSource: 'nginx:alpine', containerPort: 80, envVars: { API_KEY: 'one', DATABASE_URL: 'postgres://production' } },
    }) as { workload: { id: string } }
    await signedIn(page)
    const menu = async () => {
      await page.goto(`/projects/${project.id}/workloads/${workload.id}`)
      await page.getByRole('button', { name: 'More actions' }).locator('visible=true').click()
      await page.getByRole('menuitem', { name: 'Duplicate in another environment' }).click()
    }
    await menu()
    await page.getByRole('dialog').getByRole('textbox').fill('Staging')
    await page.getByRole('dialog').getByRole('button', { name: 'Create' }).click()
    await expect(page.getByRole('heading', { name: 'Staging is empty' })).toBeVisible()

    await menu()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByLabel('Name')).toHaveValue('web')
    await dialog.getByLabel('DATABASE_URL').uncheck()
    await dialog.getByRole('button', { name: 'Duplicate', exact: true }).click()
    await expect(page).toHaveURL(/environment-variables$/)
    await expect(page).not.toHaveURL(new RegExp(workload.id))
    await expect(page.locator('input[value="API_KEY"]')).toBeVisible()
    await expect(page.locator('input[value="DATABASE_URL"]')).toHaveCount(0)

    await menu()
    await dialog.getByRole('button', { name: 'Duplicate', exact: true }).click()
    await expect(dialog.getByRole('alert')).toContainText('already in use')
  })
})
