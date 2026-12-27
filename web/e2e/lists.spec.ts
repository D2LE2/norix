import { expect, test, type Page } from '@playwright/test'
import { requireE2E, signedIn } from './helpers'

const many = <T,>(make: (n: string) => T) => Array.from({ length: 200 }, (_, i) => make(String(i + 1).padStart(3, '0')))

const PROJECTS = many((n) => ({ id: `p${n}`, name: `Tienda ${n === '150' ? 'Málaga' : n}`, environments: 1, resources: 1, failing: 0, busy: 0, running: 1 }))
const LISTS = [
  { path: '/projects', search: 'Search projects…', first: 'Tienda 001', find: 'malaga', found: 'Tienda Málaga' },
  { path: '/nodes', search: 'Search by name or host name…', first: 'node-001', find: 'host-150', found: 'node-150' },
  { path: '/domains', search: 'Search by domain or app…', first: 'site-001.example.com', find: 'app-150', found: 'site-150.example.com' },
  { path: '/databases', search: 'Search by name, engine or project…', first: 'data-001', find: 'Málaga', found: 'data-150' },
]

test.describe('Long lists (#316)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })

  const fill = async (page: Page) => {
    await page.route('**/api/home', async (route) => {
      const home = (await (await route.fetch()).json()) as object
      await route.fulfill({ json: { ...home, projects: PROJECTS } })
    })
    await page.route('**/v1.ProjectService/ListProjects', (route) => route.fulfill({ json: { projects: PROJECTS.map(({ id, name }) => ({ id, name })) } }))
    await page.route('**/v1.AgentService/ListNodes', (route) =>
      route.fulfill({ json: { nodes: many((n) => ({ id: `n${n}`, name: `node-${n}`, status: 'online', capabilities: { hostname: `host-${n}`, dockerSocket: true } })) } }))
    await page.route('**/api/domains', (route) =>
      route.fulfill({ json: { domains: many((n) => ({ id: `d${n}`, hostname: `site-${n}.example.com`, status: 'active', last_error: '', tls_mode: 'acme', url: '', app_id: `a${n}`, app_name: `app-${n}`, app_status: 'running', project_id: `p${n}`, node: 'n', no_proxy: false, address: '', dns: 'ok', found: [], certificate: 'ok' })) } }))
    await page.route('**/v1.DatabaseService/ListManagedDatabases', (route) =>
      route.fulfill({ json: { databases: many((n) => ({ id: `b${n}`, name: `data-${n}`, engine: 'postgres', status: 'ready', projectId: `p${n}`, environmentName: 'Production' })) } }))
  }

  for (const list of LISTS) {
    test(`${list.path}: 200 rows in pages, and the search looks at all of them`, async ({ page }) => {
      await fill(page)
      await signedIn(page)
      await page.goto(list.path)
      const main = page.getByRole('main')
      const rows = main.locator('tbody tr')
      await expect(main.getByText(list.first, { exact: true })).toBeVisible({ timeout: 15_000 })
      await expect(rows).toHaveCount(25)
      await main.getByRole('button', { name: 'Next page' }).click()
      await expect(main.getByText('26–50 of 200')).toBeVisible()
      await expect(main.getByText(list.first, { exact: true })).toHaveCount(0)

      // From the second page, something of the sixth.
      const search = main.getByRole('searchbox', { name: list.search })
      await search.fill(list.find)
      await expect(rows).toHaveCount(1)
      await expect(rows).toContainText(list.found)
      await search.fill('zzz')
      await expect(main.getByText('No results')).toBeVisible()
      await search.fill('')
      await main.getByLabel('Rows per page').selectOption('50')
      await expect(rows).toHaveCount(50)
      await expect(main.getByText('1–50 of 200')).toBeVisible()
    })
  }
})
