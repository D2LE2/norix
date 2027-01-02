import { expect, test, type Page } from '@playwright/test'
import { looksGood } from './looks'
import { NOW, openSample, PAGES } from './sample'

/** An hour, a day or a week in Metrics, and the apps that use the most memory (#821). It needs no control plane. */

const MB = 1048576
const now = Math.floor(NOW.getTime() / 1000)
const STEP = { hour: 60, day: 900, week: 3600 }
const LONG = { hour: 3600, day: 86_400, week: 7 * 86_400 }
type Period = keyof typeof STEP

const node = (period: Period, more = {}) => {
  const step = STEP[period]
  const end = Math.floor(now / step) * step
  const points = Array.from({ length: LONG[period] / step }, (_, i) => ({ at: end - i * step, cpu: 20 + (i % 7), memory_free_mb: 4000 + (i % 9) * 40 })).reverse()
  return {
    id: 'n1', name: 'nodo-1', status: 'online', cpu: 23, memory_total_mb: 8192, memory_free_mb: 4096, disk_free_mb: 20480, last_seen: now, points,
    cpu_peak: { at: now - 10 * 3600, value: 88 }, memory_peak: { at: now - 3600, value: 4300 }, ...more,
  }
}
const app = (id: string, name: string, memory: number, limit = 768) => ({ id, name, project_id: 'p1', project: 'Tienda', environment: 'Producción', cpu: 12.4, memory: memory * MB, memory_limit: limit * MB })

async function open(page: Page, more: (period: Period) => object = () => ({}), { theme = 'light', locale = 'en', address = PAGES.metrics as string } = {}) {
  const asked: string[] = []
  await openSample(page, { theme, locale })
  await page.route('**/api/metrics?*', (route) => {
    const period = new URL(route.request().url()).searchParams.get('period') as Period
    asked.push(period)
    return route.fulfill({ json: { period, step: STEP[period], nodes: [node(period)], apps: [app('a1', 'api-pedidos', 740), app('a2', 'web', 210)], failures: [], ...more(period) } })
  })
  await page.goto(address)
  await expect(page.getByRole('link', { name: 'nodo-1' })).toBeVisible()
  return asked
}

test('the period is in the address, and one that does not exist is the last hour', async ({ page }) => {
  const asked = await open(page)
  await expect(page.getByRole('button', { name: '1 hour' })).toHaveAttribute('aria-pressed', 'true')
  await page.getByRole('button', { name: '7 days' }).click()
  await expect(page).toHaveURL(/\?period=week$/)
  await expect(page.getByText('What your nodes and your apps used in the last 7 days')).toBeVisible()
  await expect(page.getByRole('img', { name: /Processor\. The last 7 days\. Now: 23 %/ })).toBeVisible()
  await page.reload()
  await expect(page.getByRole('button', { name: '7 days' })).toHaveAttribute('aria-pressed', 'true')
  await page.goto('/observability?period=year')
  await expect(page.getByRole('button', { name: '1 hour' })).toHaveAttribute('aria-pressed', 'true')
  await expect.poll(() => asked.join()).toBe('hour,week,week,hour')
})

test.describe('in another time zone', () => {
  test.use({ timezoneId: 'America/Bogota' })
  test('the hours are the ones of the browser, and yesterday has its name', async ({ page }) => {
    // 10:00 in UTC is 05:00 there, and ten hours before is yesterday.
    await open(page, undefined, { address: '/observability?period=day' })
    await expect(page.getByText(/^Highest 88 %, yesterday, 07:00 PM$/)).toBeVisible()
    await page.goto('/observability?period=week')
    await expect(page.getByText(/^Highest 88 %, Saturday, 07:00 PM$/)).toBeVisible()
  })
})

test('a time without answers is a gap with its sentence, and a node that is off keeps its line', async ({ page }) => {
  const holes = (period: Period) => {
    const full = node(period)
    const points = full.points.filter(({ at }) => at < now - 2 * 3600 || at >= now - 3600)
    return { nodes: [{ ...full, points }, { ...full, id: 'n2', name: 'nodo-2', status: 'offline', last_seen: now - 42 * 60, points: full.points.slice(0, -3) }] }
  }
  await open(page, holes, { address: '/observability?period=day' })
  await expect(page.getByText(/There is no data between .* and .*: the node did not answer\./)).toHaveCount(1)
  await expect(page.getByRole('img').first().locator('polyline')).toHaveCount(2)
  await expect(page.getByText('It does not answer. The last time was 42 min ago.')).toBeVisible()
  await expect(page.getByText('No data now')).toHaveCount(2)
  await expect(page.getByRole('img')).toHaveCount(4)
})

test('after an update, the page says since when there is data', async ({ page }) => {
  await open(page, (period) => ({ nodes: [{ ...node(period), points: node(period).points.slice(-20) }] }), { address: '/observability?period=day' })
  await expect(page.getByText(/There is data since .*\. Before that, Norix did not keep it\./)).toBeVisible()
  await page.getByRole('button', { name: '1 hour' }).click()
  await expect(page.getByText(/There is data since/)).toHaveCount(0)
})

test('the apps that use the most memory, and which one is near its limit', async ({ page }) => {
  await open(page, () => ({ apps: [app('a1', 'api-pedidos', 740), app('a2', 'web', 210), { ...app('d1', 'libre', 100, 0), kind: 'database' }, { ...app('s1', 'varias', 90, 0), kind: 'compose', services: 3, low: true }] }), { address: '/observability?period=day' })
  await expect(page.getByText('The highest of each one in the last day.')).toBeVisible()
  const row = page.getByRole('row').filter({ hasText: 'api-pedidos' })
  await expect(row).toContainText('Tienda / Producción')
  await expect(row).toContainText('740 MB of 768 MB')
  await expect(row).toContainText('Little memory')
  await expect(row.getByRole('link')).toHaveAttribute('href', '/projects/p1/workloads/a1')
  await expect(page.getByRole('row').filter({ hasText: 'web' })).toContainText('It is fine')
  await expect(page.getByRole('row').filter({ hasText: 'libre' })).toContainText('100 MB, no limit')
  await expect(page.getByRole('link', { name: 'libre' })).toHaveAttribute('href', '/databases/d1')
  await expect(page.getByRole('row').filter({ hasText: 'varias' })).toContainText('90 MB, 3 services')
  await expect(page.getByRole('row').filter({ hasText: 'varias' })).toContainText('Little memory')
  await expect(page.getByRole('link', { name: 'varias' })).toHaveAttribute('href', '/projects/p1/compose/s1')
  await expect(page.getByRole('row').filter({ hasText: 'libre' })).toContainText('It is fine')
})

test('it looks good', async ({ page }) => {
  test.setTimeout(120_000)
  const two = (period: Period) => {
    const full = node(period)
    return { nodes: [{ ...full, points: full.points.filter(({ at }) => at < now - 2 * 3600 || at >= now - 3600) }, { ...full, id: 'n2', name: 'nodo-2', status: 'offline', last_seen: now - 42 * 60, points: full.points.slice(20, -3) }] }
  }
  await looksGood(page, 'metrics-day', (look) => open(page, two, { ...look, address: '/observability?period=day' }))
  await looksGood(page, 'metrics-week', (look) => open(page, two, { ...look, address: '/observability?period=week' }))
})
