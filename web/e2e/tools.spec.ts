import { expect, test, type Page } from '@playwright/test'
import { connectPost, ensureSessionToken, requireE2E, signedIn } from './helpers'

const inMinutes = (minutes: number) => String(Math.floor(Date.now() / 1000) + minutes * 60)

test.describe('Sandboxes, previews and functions (#307)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  const fake = async (page: Page, answers: Record<string, object>) => {
    for (const [path, json] of Object.entries(answers)) await page.route(`**/v1.${path}`, (route) => route.fulfill({ json }))
    await signedIn(page)
  }
  const project = { 'ProjectService/ListProjects': { projects: [{ id: 'p1', name: 'shop' }] } }
  const sandbox = { id: 'abc', projectId: 'p1', name: 'try-script', template: 'python', status: 'ready', memoryMb: 512, egressMode: 'restricted', expiresAt: inMinutes(41) }

  test('a panel that runs nothing on its own server says so (#677)', async ({ page }) => {
    await page.route('**/status', (route) => route.fulfill({ json: { status: 'ok', version: '1.0.0', features: { hosted: true } } }))
    await page.route('**/api/home', (route) => route.fulfill({ json: { projects: [], deployments: [], attention: [{ kind: 'panel_server', id: 'n1', project_id: '', name: 'norix-1', detail: '', answers: false, since: new Date().toISOString() }] } }))
    await fake(page, { ...project, 'SandboxService/ListSandboxes': { sandboxes: [], available: false } })
    await expect(page.getByText('Norix did not delete them.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'See norix-1' })).toHaveAttribute('href', '/nodes')
    await page.goto('/sandboxes')
    await expect(page.getByRole('heading', { name: 'Sandboxes are off' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'New sandbox' })).toHaveCount(0)
    await page.goto('/nodes')
    await expect(page.getByText('This panel runs nothing on its own server.')).toBeVisible()
  })

  test('the list only has what still exists, and deleting asks first', async ({ page }) => {
    await fake(page, { ...project, 'SandboxService/ListSandboxes': { available: true, sandboxes: [
      sandbox,
      { ...sandbox, id: 'old', name: 'old-one', status: 'expired' },
      { ...sandbox, id: 'pool', name: 'warm-1' },
    ] }, 'SandboxService/GetSandbox': { sandbox }, 'SandboxService/DestroySandbox': {} })
    await page.goto('/sandboxes')
    await expect(page.getByRole('row')).toHaveCount(2)
    await page.getByRole('link', { name: /try-script/ }).click()
    await page.getByRole('button', { name: 'Delete' }).locator('visible=true').click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
    await expect(page.getByText('Sandbox try-script deleted')).toBeVisible()
    await expect(page).toHaveURL(/\/sandboxes$/)
    await page.route('**/v1.SandboxService/GetSandbox', (route) => route.fulfill({ json: { sandbox: { ...sandbox, status: 'expired' } } }))
    await page.goto('/sandboxes/old')
    await expect(page.getByText('This sandbox does not exist')).toBeVisible()
  })

  test('a server without Docker says so before anyone fills a form', async ({ page }) => {
    await fake(page, { ...project, 'SandboxService/ListSandboxes': {} })
    await page.goto('/sandboxes')
    await expect(page.getByText('No node can run sandboxes')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Connect a node' })).toHaveAttribute('href', '/nodes/new')
    await expect(page.getByRole('button', { name: 'New sandbox' })).toHaveCount(0)
  })

  test('without configuration, the previews page gives the exact lines', async ({ page }) => {
    await fake(page, { ...project, 'PreviewService/ListPreviews': { organizationId: 'org-1' } })
    await page.goto('/previews')
    await expect(page.getByText(/NORIX_GITHUB_WEBHOOK_SECRET=[0-9a-f]{48}\s+NORIX_PREVIEW_ORG_ID=org-1\s+NORIX_PREVIEW_PROJECT_ID=p1/)).toBeVisible()
    await expect(page.getByText(/^https?:\/\/.+\/api\/webhooks\/github$/)).toBeVisible()
  })

  test('each preview opens its pull request, its app and its address, on a phone too', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 800 })
    await fake(page, { 'PreviewService/ListPreviews': { configured: true, previews: [
      { id: '1', projectId: 'p1', repo: 'acme/shop', prNumber: 128, status: 'ready', previewUrl: 'https://pr-128.preview.example.com', appId: 'app-1' },
      { id: '2', projectId: 'p1', repo: 'acme/shop', prNumber: 127, status: 'destroyed' },
      { id: '3', projectId: 'p1', repo: 'acme/a-very-long-repository-name-for-a-phone', prNumber: 131, status: 'failed' },
    ] } })
    await page.goto('/previews')
    const row = page.getByRole('row', { name: /128/ })
    await expect(row.getByRole('link', { name: /#128/ })).toHaveAttribute('href', 'https://github.com/acme/shop/pull/128')
    await expect(row.getByRole('link', { name: 'See the app' })).toHaveAttribute('href', '/projects/p1/workloads/app-1')
    await expect(row.getByRole('link', { name: /pr-128\.preview/ })).toHaveAttribute('href', 'https://pr-128.preview.example.com')
    await expect(page.getByText('#127')).toHaveCount(0)
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  })

  // Against the real panel.
  test('a function waits for a node, and can be deleted', async ({ page, request }) => {
    const token = await ensureSessionToken(request)
    const name = `fn-${Date.now()}`
    const { project: made } = await (await connectPost(request, '/v1.ProjectService/CreateProject', { name }, token)).json()
    await connectPost(request, '/v1.WasmService/CreateWasmFunction', { projectId: made.id, name, imageRef: 'https://127.0.0.1:1/api.wasm' }, token)
    await signedIn(page)
    await page.goto('/wasm')
    const row = page.getByRole('row', { name: new RegExp(name) })
    // Without a node it waits; with one, as in CI, the address does not answer.
    await expect(row).toContainText(/Pending|Failed/)
    await row.getByRole('button', { name: `Delete ${name}` }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Delete' }).click()
    await expect(page.getByText(`Function ${name} deleted`)).toBeVisible()
    await expect(row).toHaveCount(0)
    const list = await (await connectPost(request, '/v1.WasmService/ListWasmFunctions', {}, token)).json()
    expect((list.functions ?? []).map((item: { name: string }) => item.name)).not.toContain(name)
  })

  test('a file that no program can run does not look healthy', async ({ page }) => {
    await fake(page, { ...project, 'WasmService/ListWasmFunctions': { functions: [{ id: 'f', projectId: 'p1', name: 'hash', imageRef: 'ghcr.io/acme/hash:v1', status: 'ready' }, { id: 'g', projectId: 'p1', name: 'crash', imageRef: 'ghcr.io/acme/crash:v1', status: 'degraded' }] } })
    await page.goto('/wasm')
    await expect(page.getByRole('row', { name: /hash/ })).toContainText('Does not answer')
    await expect(page.getByText(/install wasmtime there/)).toBeVisible()
    await expect(page.getByRole('row', { name: /crash/ })).toContainText('Norix starts it again')
  })
})
