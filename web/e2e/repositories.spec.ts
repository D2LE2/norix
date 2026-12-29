import { expect, test, type Page } from '@playwright/test'
import { openSample } from './sample'

const LINK = { connection_id: 'g1', provider: 'github', account: 'acme', repository_id: 1, repository: 'acme/web', on_push: true, on_pull_request: false }

/** What the page sends. `answer` is what it gets. */
async function listen(page: Page, path: RegExp, answer: { status?: number; json?: object; body?: string } = { json: {} }, method = '') {
  const sent: Record<string, unknown>[] = []
  await page.route(path, (route) => {
    if (method && route.request().method() !== method) return route.fallback()
    sent.push(route.request().postDataJSON() ?? {})
    return route.fulfill(answer)
  })
  return sent
}

test.describe('Connected accounts of GitHub, GitLab and Gitea (#327)', () => {
  test('the page says what is connected and what Norix can do, and disconnects', async ({ page }) => {
    await openSample(page)
    await page.goto('/repositories')
    const github = page.getByRole('row', { name: /acme/ })
    await expect(github).toContainText('3 repositories')
    await expect(github.getByRole('link', { name: 'Choose repositories' })).toHaveAttribute('href', /github\.com\/apps\/norix-ab12/)
    await expect(page.getByRole('row', { name: /ana/ })).toContainText('Gitea, git.example.com')
    await expect(page.getByText('In GitHub, Norix does not ask for permission to change the code.')).toBeVisible()
    await expect(page.getByText(/the ones that they need also let a program change the code/)).toBeVisible()
    await github.getByRole('button', { name: 'Disconnect' }).click()
    const dialog = page.getByRole('alertdialog')
    await expect(dialog).toContainText('Its apps keep working, but they stop deploying alone')
    await listen(page, /git\/connections\/g1$/, { json: { clean: false } }, 'DELETE')
    await dialog.getByRole('button', { name: 'Disconnect' }).click()
    await expect(dialog).toBeHidden()
    await expect(page.getByText(/Norix could not remove everything of its own in github.com/)).toBeVisible()
  })

  test('GitHub: the browser takes the settings of the App there, and comes back with a code that works once', async ({ page }) => {
    await openSample(page)
    await page.route(/git\/connections$/, (route) => route.fulfill({ json: { connections: [] } }))
    const start = await listen(page, /git\/github\/start$/, { json: { url: 'https://github.test/settings/apps/new?state=s1', manifest: { public: false } } })
    let posted: unknown
    await page.route('https://github.test/**', (route) => route.fulfill({ contentType: 'text/html', body: '<h1>GitHub</h1>' }))
    await page.exposeFunction('sentForm', (form: unknown) => { posted = form })
    await page.addInitScript(() => {
      const submit = HTMLFormElement.prototype.submit
      HTMLFormElement.prototype.submit = async function () {
        await (window as never as { sentForm: (form: unknown) => Promise<void> }).sentForm([this.method, this.action, Object.fromEntries(new FormData(this))])
        submit.call(this)
      }
    })
    await page.goto('/repositories')
    await page.getByRole('button', { name: 'Connect GitHub' }).click()
    await page.getByLabel('Organization of GitHub').fill('acme')
    await page.getByRole('button', { name: 'Go to GitHub' }).click()
    await expect(page).toHaveURL('https://github.test/settings/apps/new?state=s1')
    expect(start).toEqual([{ organization: 'acme' }])
    expect(posted).toEqual(['post', 'https://github.test/settings/apps/new?state=s1', { manifest: '{"public":false}' }])

    // An address that somebody else made.
    await listen(page, /git\/github\/finish$/, { status: 400, body: 'this link is not valid any more: start again from Repositories' })
    await page.goto('/repositories?code=c1&state=wrong')
    await expect(page.getByRole('alert')).toHaveText('This link no longer works: start again.')
    await expect(page).toHaveURL(/\/repositories$/)

    const finish = await listen(page, /git\/github\/finish$/, { json: { id: 'g1', choose_url: 'https://github.test/apps/norix/installations/new' } })
    await page.goto('/repositories?code=c1&state=s1')
    await expect(page).toHaveURL('https://github.test/apps/norix/installations/new')
    expect(finish).toEqual([{ state: 's1', code: 'c1' }])
  })

  test('GitLab: the key only goes in, and an error stays in the form', async ({ page }) => {
    await openSample(page)
    await page.goto('/repositories')
    await page.getByRole('button', { name: 'Connect GitLab' }).click()
    const form = page.getByRole('dialog')
    await expect(form.getByLabel('Address')).toHaveValue('https://gitlab.com')
    await form.getByLabel('Address').fill('https://10.0.0.5')
    await expect(form.getByRole('link', { name: 'Make the key in GitLab' })).toHaveAttribute('href', 'https://10.0.0.5/-/user_settings/personal_access_tokens')
    await form.getByLabel('Access key').fill('glpat-secret')
    await listen(page, /git\/connections$/, { status: 400, body: 'Norix cannot use the address 10.0.0.5: it does not exist, or it is inside a private network' }, 'POST')
    await form.getByRole('button', { name: 'Connect' }).click()
    await expect(form.getByRole('alert')).toContainText('The one who runs the server of the panel can allow it')
    await form.getByLabel('Address').fill('https://gitlab.com')
    const sent = await listen(page, /git\/connections$/, { json: { id: 'g3' } }, 'POST')
    await form.getByRole('button', { name: 'Connect' }).click()
    await expect(form).toBeHidden()
    expect(sent).toEqual([{ provider: 'gitlab', address: 'https://gitlab.com', key: 'glpat-secret' }])
    await expect(page.locator('body')).not.toContainText('glpat-secret')
  })

  test('a new app: a repository and a branch from the lists, and what happens with its changes', async ({ page }) => {
    await openSample(page)
    await page.goto('/projects/p1/new/git')
    const created = await listen(page, /CreateWorkload$/, { json: { workload: { id: 'a1', projectId: 'p1', name: 'web', gitUrl: 'https://github.com/acme/web.git' } } })
    const linked = await listen(page, /apps\/a1\/git$/, { json: { link: LINK } }, 'PUT')
    const built = await listen(page, /WorkloadService\/(DeployFromGit|CreateBuild)$/, { json: { build: { id: 'b1', workloadId: 'a1' } } })
    const deploy = page.getByRole('button', { name: 'Deploy' })
    await page.locator('#git-name').fill('web')
    await deploy.click()
    await expect(page.getByRole('alert')).toHaveText('Choose a repository.')
    await expect(page.getByRole('radio', { name: /acme\/web/ })).toBeVisible()
    await expect(page.locator('label').filter({ hasText: 'acme/web' })).toContainText('Private')
    await expect(page.locator('label').filter({ hasText: 'acme/docs' })).not.toContainText('Private')
    await page.getByRole('radio', { name: /acme\/web/ }).check()
    await page.getByRole('combobox', { name: 'Branch', exact: true }).click()
    await page.getByRole('option', { name: 'dev' }).click()
    await expect(page.getByRole('combobox', { name: 'When you push changes to that branch' })).toContainText('Deploy alone')
    await page.getByRole('combobox', { name: 'When you open a pull request' }).click()
    await page.getByRole('option', { name: 'Create a preview' }).click()
    await expect(page.getByText(/A pull request from a fork never has one/)).toBeVisible()
    await deploy.click()
    await expect(page).toHaveURL(/workloads\/a1\/deployments$/)
    expect((created[0] as { workload: object }).workload).toMatchObject({ name: 'web', gitUrl: 'https://github.com/acme/web.git', gitRef: 'dev' })
    expect(linked).toEqual([{ connection_id: 'g1', repository_id: 1, on_push: true, on_pull_request: true }])
    expect(built).toHaveLength(1)
  })

  test('another account, and the form to paste a link', async ({ page }) => {
    await openSample(page)
    await page.goto('/projects/p1/new/git')
    await page.getByRole('combobox', { name: 'Account' }).click()
    await page.getByRole('option', { name: /ana/ }).click()
    await expect(page.getByRole('radio', { name: 'ana/tools' })).toBeVisible()
    await page.getByRole('button', { name: 'Paste a link' }).click()
    await expect(page.locator('#git-url')).toBeVisible()
    await page.getByRole('button', { name: 'Choose from my list' }).click()
    await expect(page.locator('#git-url')).toHaveCount(0)
  })

  test('without an account, the form is the one of always and offers to connect one', async ({ page }) => {
    await openSample(page)
    await page.route(/git\/connections$/, (route) => route.fulfill({ json: { connections: null } }))
    await page.goto('/projects/p1/new/git')
    await expect(page.locator('#git-url')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Connect an account' })).toHaveAttribute('href', '/repositories')
    // The list is a help: the form also works without the answer.
    await page.route(/git\/connections$/, (route) => route.fulfill({ status: 500, json: {} }))
    await page.reload()
    await expect(page.locator('#git-url')).toBeVisible()
  })

  test('the settings of an app from an account change what happens with its changes', async ({ page }) => {
    await openSample(page)
    await page.route(/ListWorkloads$/, (route) => route.fulfill({ json: { workloads: [{ id: 'a1', projectId: 'p1', name: 'web', status: 'running', sourceKind: 'git', gitUrl: 'https://github.com/acme/web.git', gitRef: 'main', assignedNodeId: 'n1' }] } }))
    await page.route(/apps\/a1\/git$/, (route) => route.fulfill({ json: { link: LINK } }))
    await page.goto('/projects/p1/workloads/a1/configuration')
    await expect(page.getByText('It comes from acme/web, of the account acme of GitHub.')).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Private repository' })).toHaveCount(0)
    const card = page.locator('.nx-card').filter({ hasText: 'It comes from acme/web' })
    await card.getByRole('combobox', { name: 'When you open a pull request' }).click()
    await page.getByRole('option', { name: 'Create a preview' }).click()
    await listen(page, /apps\/a1\/git$/, { status: 400, body: 'another app already makes the previews of this repository' }, 'PUT')
    await card.getByRole('button', { name: 'Save changes' }).click()
    await expect(card.getByRole('alert')).toHaveText('Another app already makes the previews of this repository.')
    const sent = await listen(page, /apps\/a1\/git$/, { json: { link: LINK } }, 'PUT')
    await card.getByRole('combobox', { name: 'When you push changes to that branch' }).click()
    await page.getByRole('option', { name: 'Nothing' }).click()
    await card.getByRole('button', { name: 'Save changes' }).click()
    await expect(card.getByRole('alert')).toHaveCount(0)
    expect(sent).toEqual([{ connection_id: 'g1', repository_id: 1, on_push: false, on_pull_request: true }])
  })

  test('a member looks and changes nothing', async ({ page }) => {
    await openSample(page)
    await page.addInitScript(() => localStorage.setItem('norix_session_user', JSON.stringify({ id: 'u2', email: 'luis@example.com', name: 'Luis', role: 3 })))
    await page.goto('/repositories')
    await expect(page.getByRole('row', { name: /acme/ })).toBeVisible()
    await expect(page.getByRole('button', { name: /Connect|Disconnect/ })).toHaveCount(0)
    await expect(page.getByRole('link', { name: 'Choose repositories' })).toHaveCount(0)
  })
})
