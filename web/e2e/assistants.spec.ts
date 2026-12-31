import { expect, test } from '@playwright/test'
import { connectPost, ensureSessionToken, requireE2E, signedIn } from './helpers'

test.describe('AI assistants (#603)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  // Against the real panel: what the page gives is what the assistant uses.
  test('an assistant that can only look says which apps there are, until it is disconnected', async ({ page, request }) => {
    test.setTimeout(90_000)
    const session = await ensureSessionToken(request)
    const name = `shop-${Date.now()}`
    const { project } = await (await connectPost(request, '/v1.ProjectService/CreateProject', { name }, session)).json() as { project: { id: string } }
    await connectPost(request, '/v1.WorkloadService/CreateWorkload', { workload: { projectId: project.id, name, imageOrSource: 'nginx:alpine', containerPort: 80 } }, session)

    await signedIn(page)
    await page.goto('/assistants')
    await page.getByRole('button', { name: 'Connect an assistant' }).click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByLabel('What it can do')).toHaveText(/Only look/)
    await dialog.getByRole('button', { name: 'Connect', exact: true }).click()
    const command = await page.getByTestId('assistant-config').innerText()
    const [, url, key] = /^claude mcp add --transport http norix (\S+) --header "Authorization: Bearer (norix_pat_\S+)"$/.exec(command.trim()) ?? []
    expect(url).toBe(new URL('/mcp', page.url()).href)
    await dialog.getByRole('button', { name: 'Close', exact: true }).first().click()

    const use = (tool: string, args: object) => request.post(url, {
      headers: { Authorization: `Bearer ${key}` },
      data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: tool, arguments: args } },
    })
    expect(await (await use('norix_status', { app: name })).text()).toContain(name)
    expect(await (await use('norix_scale', { app: name, replicas: 2 })).text()).toContain('can only look')

    await page.reload()
    // A key that is saved is never shown again.
    await expect(page.getByText(key.slice(0, 16))).toHaveCount(0)
    const rows = page.getByRole('row', { name: /Claude Code/ })
    await expect(rows.first()).toBeVisible()
    const before = await rows.count()
    await rows.first().getByRole('button', { name: 'Disconnect' }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Disconnect' }).click()
    // While the dialog is open the rows behind it do not count, and the key may still be there.
    await expect(page.getByRole('alertdialog')).toHaveCount(0)
    await expect(rows).toHaveCount(before - 1)
    expect((await use('norix_list', {})).status()).toBe(401)
  })
})
