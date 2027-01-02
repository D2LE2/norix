import { expect, test, type Page } from '@playwright/test'
import { requireE2E, signedIn } from './helpers'

const DOMAIN = {
  id: 'd1', hostname: 'shop.example.com', status: 'active', last_error: '', tls_mode: 'acme', url: 'https://shop.example.com',
  app_id: 'a1', app_name: 'shop', app_status: 'running', project_id: 'p1', node: 'fra-1', no_proxy: false,
  address: '203.0.113.9', dns: 'ok', found: ['203.0.113.9'], certificate: 'ok',
}

// The page looks every five seconds.
const soon = { timeout: 15_000 }

test.describe('Domains (#302)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })
  const open = async (page: Page, path: string, domain: () => object) => {
    await page.route('**/api/domains', (route) => route.fulfill({ json: { domains: [domain()] } }))
    await page.route('**/api/domains/d1', (route) => route.fulfill({ json: domain() }))
    await signedIn(page)
    await page.goto(path)
  }
  const step = (page: Page, name: string) => page.getByRole('listitem').filter({ hasText: name })

  test('the list says what a domain needs', async ({ page }) => {
    await open(page, '/domains', () => ({ ...DOMAIN, dns: 'missing', found: [] }))
    const row = page.getByRole('row', { name: /shop\.example\.com/ })
    await expect(row).toContainText('Needs a DNS record')
    await expect(row.getByRole('link', { name: 'shop', exact: true })).toHaveAttribute('href', '/projects/p1/workloads/a1')
  })

  test('a new domain says which record to create, and sees when it is there', async ({ page }) => {
    let domain: object = { ...DOMAIN, dns: 'missing', found: [], certificate: 'waiting' }
    await page.route('**/v1.ProjectService/ListProjects', (route) => route.fulfill({ json: { projects: [{ id: 'p1', name: 'store' }] } }))
    await page.route('**/v1.WorkloadService/ListWorkloads', (route) => route.fulfill({ json: { workloads: [{ id: 'a2', projectId: 'p1', name: 'api' }, { id: 'a1', projectId: 'p1', name: 'shop' }] } }))
    await page.route('**/v1.WorkloadService/AssignDomain', (route) => route.fulfill({ json: { route: { id: 'd1' } } }))
    await open(page, '/domains/new?app=a2', () => domain)
    const name = page.getByLabel('Domain', { exact: true })
    const add = page.getByRole('button', { name: 'Add domain' })
    await name.fill('not a name')
    await add.click()
    await expect(page.getByRole('alert')).toContainText('This is not a domain')
    // Another app has it: Norix does not take it away.
    await name.fill('https://Shop.example.com/cart')
    await add.click()
    await expect(page.getByRole('alert')).toContainText('shop.example.com already opens shop')
    await page.getByLabel('App', { exact: true }).click()
    await page.getByRole('option', { name: 'shop (store)' }).click()
    // So does a port of a sandbox (#828).
    await page.route('**/v1.WorkloadService/AssignDomain', (route) => route.fulfill({ status: 400, json: { code: 'invalid_argument', message: 'shop.example.com is of the sandbox "demo": close its port first' } }), { times: 1 })
    await add.click()
    await expect(page.getByRole('alert')).toHaveText('The sandbox demo already uses it. Close its port first.')
    const sent = page.waitForRequest(/AssignDomain$/)
    await add.click()
    expect((await sent).postDataJSON()).toEqual({ workloadId: 'a1', hostname: 'shop.example.com' })

    await expect(page.getByRole('heading', { name: 'Create this record where you bought the domain' })).toBeVisible()
    await expect(page.getByText('203.0.113.9')).toBeVisible()
    await expect(step(page, 'The DNS points to your node')).toContainText('Fails')
    domain = { ...DOMAIN, certificate: 'waiting' }
    await expect(step(page, 'The DNS points to your node')).toContainText('Ready', soon)
    await expect(step(page, 'HTTPS certificate')).toContainText('Checking', soon)
    domain = DOMAIN
    await expect(page.getByRole('link', { name: 'Open', exact: true })).toHaveAttribute('href', 'https://shop.example.com', soon)
  })

  test('each problem has its own help, on a phone too', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    let domain: object = { ...DOMAIN, hostname: 'a-very-long-name-of-a-shop-that-does-not-fit.example.com', status: 'failed', no_proxy: true, last_error: 'no proxy on server fra-1', certificate: 'closed' }
    await open(page, '/domains/d1', () => domain)
    await expect(page.getByText('docker run -d --name norix-edge')).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
    domain = { ...DOMAIN, certificate: 'closed' }
    await expect(page.getByText('Open the ports 80 and 443')).toBeVisible(soon)
    domain = { ...DOMAIN, status: 'failed', app_status: 'stopped' }
    await expect(page.getByText('shop is not running')).toBeVisible(soon)
    // In front there is a service such as Cloudflare, and everything works.
    domain = { ...DOMAIN, dns: 'other', found: ['198.51.100.1'] }
    await expect(step(page, 'The DNS points to your node')).toContainText('Ready', soon)
  })

  test('the control plane answers', async ({ page }) => {
    await signedIn(page)
    const answers = await page.evaluate(async () => {
      const headers = { Authorization: `Bearer ${localStorage.getItem('norix_session_token')}` }
      return [(await fetch('/api/domains', { headers })).status, (await fetch('/api/domains/nothing', { headers })).status, (await fetch('/api/domains')).status]
    })
    expect(answers).toEqual([200, 404, 401])
  })
})
