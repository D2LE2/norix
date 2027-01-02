import { expect, test, type Page } from '@playwright/test'
import { looksGood } from './looks'
import { openSample } from './sample'

/** The map of a project (#823). It needs no control plane. */

const resource = (kind: string, id: string, name: string, more = {}) => ({ kind, id, name, environment_id: 'e1', source: '', from_git: false, status: 'running', domain: '', address: 'http://203.0.113.4:30001', nodes: 'nodo-1', changed_at: null, ...more })
const domain = (id: string, hostname: string, app_id: string, more = {}) => ({ id, hostname, app_id, status: 'active', last_error: '', tls_mode: 'acme', url: '', app_name: '', app_status: 'running', project_id: 'p1', node: 'nodo-1', no_proxy: false, address: '203.0.113.4', dns: 'ok', found: [], certificate: 'ok', ...more })
const RESOURCES = [
  resource('app', 'a2', 'api-pedidos'), resource('app', 'a1', 'tienda'), resource('app', 'a3', 'correo', { status: 'failed' }), resource('app', 'a9', 'otra', { environment_id: 'e2' }),
  resource('compose', 's1', 'todo'), resource('job', 'j1', 'informe', { status: 'succeeded', address: '' }),
  resource('database', 'd1', 'pedidos', { status: 'ready' }), resource('database', 'd2', 'cache', { status: 'ready' }), resource('database', 'd3', 'sola', { status: 'ready' }),
]
const DOMAINS = [domain('dom1', 'tienda.example.com', 'a1'), domain('dom2', 'api.example.com', 'a2', { no_proxy: true }), domain('dom3', 'www.tienda.example.com', 'a1'), domain('dom9', 'ajeno.example.com', 'zz')]
const CONNECTIONS = [{ app_id: 'a1', database_id: 'd1' }, { app_id: 'a2', database_id: 'd1' }, { app_id: 'a2', database_id: 'd2' }]

async function open(page: Page, { resources = RESOURCES as object[], domains = DOMAINS as object[], connections = CONNECTIONS, theme = 'light', locale = 'en', address = '/projects/p1?view=map' } = {}) {
  await openSample(page, { theme, locale })
  await page.route('**/api/projects/p1', (route) => route.fulfill({ json: { id: 'p1', name: 'Tienda', environments: [{ id: 'e1', name: 'Producción', slug: 'production', isolated: false }, { id: 'e2', name: 'Pruebas', slug: 'staging', isolated: true }], resources } }))
  await page.route('**/api/projects/p1/connections', (route) => route.fulfill({ json: { connections } }))
  await page.route('**/api/domains', (route) => route.fulfill({ json: { domains } }))
  await page.goto(address)
}
const column = (page: Page, name: string) => page.getByRole('region', { name, exact: true })

test('the list is first, the map has its own address, and it stays in another environment', async ({ page }) => {
  await open(page, { address: '/projects/p1' })
  await expect(page.getByRole('table')).toBeVisible()
  await page.getByRole('button', { name: 'Map' }).click()
  await expect(page).toHaveURL(/view=map/)
  await expect(column(page, 'Apps').getByRole('link')).toHaveCount(5)
  await page.getByRole('navigation', { name: 'Environments' }).getByRole('link', { name: /Pruebas/ }).click()
  await expect(page).toHaveURL(/env=staging&view=map/)
  await expect(column(page, 'Apps').getByRole('link')).toHaveText([/otra/])
  await expect(column(page, 'Domains').getByRole('link', { name: 'Add a domain' })).toHaveAttribute('href', '/domains/new')
  await expect(column(page, 'Databases')).toContainText('None')
  await page.getByRole('button', { name: 'List' }).click()
  await expect(page.getByRole('table')).toBeVisible()
})

test('each box goes to its page, and says with words what the lines join', async ({ page }) => {
  await open(page)
  const apps = column(page, 'Apps').getByRole('link')
  await expect(apps.first()).toHaveAccessibleName(/api-pedidos.*Domains: api\.example\.com\. Databases: cache, pedidos|api-pedidos.*Domains: api\.example\.com\. Databases: pedidos, cache/)
  await expect(apps.nth(1)).toHaveAttribute('href', '/projects/p1/workloads/a1')
  await expect(column(page, 'Domains').getByRole('link')).toHaveCount(3)
  await expect(column(page, 'Domains').getByRole('link', { name: /^api\.example\.com/ })).toContainText('The node has no proxy')
  await expect(column(page, 'Databases').getByRole('link', { name: /^pedidos/ })).toHaveAccessibleName(/Used by: api-pedidos, tienda/)
  await expect(column(page, 'Databases').getByRole('link', { name: /sola/ })).toContainText('No app uses it')
  await expect(apps.filter({ hasText: 'correo' })).toContainText('Without a domain')
  await expect(apps.filter({ hasText: 'informe' })).toContainText('Scheduled job')
  // Three domains and three connections; the domain that does not open is dashed.
  await expect(page.locator('[data-testid=map] path')).toHaveCount(6 + (await page.locator('[data-testid=map] a svg path').count()))
  await expect(page.locator('[data-testid=map] path[stroke-dasharray]')).toHaveCount(1)
  await expect(page.getByText('The dashed line is a domain that does not open.')).toBeVisible()
})

test('without a domain that fails there is nothing about the dashed line', async ({ page }) => {
  await open(page, { domains: [DOMAINS[0]] })
  await expect(page.getByText('A line joins an app and a database')).toBeVisible()
  await expect(page.getByText('The dashed line')).toHaveCount(0)
})

test('on a phone each app is a chain', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 800 })
  await open(page)
  const card = page.getByRole('main').getByRole('listitem').filter({ hasText: 'api-pedidos' }).first()
  await expect(card.getByRole('link')).toHaveText([/api\.example\.com/, /api-pedidos/, /pedidos|cache/, /pedidos|cache/])
  await expect(page.getByText('No app uses it').last()).toBeVisible()
})

test('an error is not an empty map', async ({ page }) => {
  await open(page)
  await expect(column(page, 'Apps')).toBeVisible()
  await page.route('**/api/projects/p1/connections', (route) => route.fulfill({ status: 500, body: 'broken' }))
  await page.reload()
  await expect(page.getByRole('alert').getByRole('button')).toBeVisible()
  await expect(column(page, 'Apps')).toHaveCount(0)
})

test('it looks good, also with 50 apps', async ({ page }) => {
  test.setTimeout(150_000)
  await looksGood(page, 'project-map', async (look) => {
    await open(page, look)
    await expect(page.getByText(/api-pedidos/).first()).toBeAttached()
  })
  const many = Array.from({ length: 50 }, (_, i) => resource('app', `m${i}`, `app-with-a-long-name-number-${i}`))
  await looksGood(page, 'project-map-50', async (look) => {
    await open(page, { ...look, resources: [...many, ...RESOURCES], connections: many.slice(0, 30).map((app, i) => ({ app_id: app.id, database_id: `d${(i % 3) + 1}` })) })
    await expect(page.getByText(/number-49/).first()).toBeAttached()
  })
})
