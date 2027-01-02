import { expect, test, type Page } from '@playwright/test'
import { ensureSessionToken, requireE2E } from './helpers'
import { looksGood } from './looks'

const NOW = Math.floor(Date.now() / 1000)
const IDLE = { seconds: 900, state: 'awake', since: String(NOW - 60), lastVisitAt: String(NOW - 180), wakesToday: 3, lastWakeMs: '1240' }
const APP = {
  id: 'a1', projectId: 'p1', name: 'web', runtime: 'RUNTIME_TYPE_CONTAINER', imageOrSource: 'nginx:1.29', sourceKind: 'image', status: 'running', environmentId: 'e1',
  desiredGeneration: '2', ready: true, endpoint: 'http://10.0.0.4:30001', containerPort: 80, replicaCount: 1, memoryLimitMb: '256', preferredNodeId: '', assignedNodeId: 'n1',
  envVars: { A: '********' }, placements: [{ index: 0, nodeId: 'n1', nodeName: 'nodo-2', status: 'running', ready: true }],
}
const OFF = { seconds: 0, blocked: '', state: '' }
const asleep = { status: 'asleep', idle: { ...IDLE, state: 'asleep' } }
const broken = (error: string) => ({ status: 'failed', lastError: error, idle: { ...IDLE, state: 'failed', error } })

test.describe('Apps that stop without visits (#360)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })
  let app: object
  const open = async (page: Page, section: string, more: object, { role = 1, theme = 'light', locale = 'en' } = {}) => {
    app = { ...APP, ...more }
    const answers: Record<string, () => unknown> = {
      'WorkloadService/ListWorkloads': () => ({ workloads: [app] }),
      'WorkloadService/ListDomains': () => ({ routes: [] }),
      'AgentService/ListNodes': () => ({ nodes: [{ id: 'n1', name: 'nodo-2', status: 'online', capabilities: { dockerSocket: true }, memoryFreeMb: '900' }] }),
      'WorkloadService/GetWorkloadLogs': () => ({ lines: ['GET / 200'] }),
      'WorkloadService/SetWorkloadIdle': () => ({ idle: {} }),
      'WorkloadService/WakeWorkload': () => ({}),
    }
    for (const [name, json] of Object.entries(answers)) await page.route(`**/v1.${name}`, (route) => route.fulfill({ json: json() }))
    await page.route('**/api/apps/a1/deployments', (route) => route.fulfill({ json: { deployments: [] } }))
    await page.route('**/api/apps/*/usage', (route) => route.fulfill({ json: { now: null, points: [], cpu_peak: null, memory_peak: null, old_node: null, room: null } }))
    await page.route('**/api/apps/a1/git', (route) => route.fulfill({ json: { link: null } }))
    const token = await ensureSessionToken(page.request)
    await page.addInitScript(([token, role, theme, locale]) => {
      localStorage.setItem('norix_session_token', token)
      localStorage.setItem('norix_session_user', JSON.stringify({ id: 'e2e', email: 'e2e@example.com', name: 'Ana', role: Number(role) }))
      localStorage.setItem('norix-theme', theme)
      localStorage.setItem('norix-locale', locale)
    }, [token, String(role), theme, locale])
    await page.goto(`/projects/p1/workloads/a1${section}`)
    await expect(page.getByRole('heading', { name: 'web', level: 1 })).toBeVisible()
  }
  const sent = (page: Page, method: string) => page.waitForRequest(new RegExp(`${method}$`)).then((request) => request.postDataJSON())

  test('a person turns it on with the keyboard, and the summary says it', async ({ page }) => {
    await open(page, '/configuration', { idle: OFF })
    const always = page.getByRole('radio', { name: /Always on/ })
    await expect(always).toBeChecked()
    await expect(page.getByLabel('Stop it after')).toHaveCount(0)
    await always.focus()
    await page.keyboard.press('ArrowDown')
    await expect(page.getByRole('radio', { name: /Stop it, and start it with the next visit/ })).toBeChecked()
    await expect(page.getByText('up to 256 MB')).toBeVisible()
    await expect(page.getByLabel('Stop it after')).toContainText('15 minutes')
    await expect(page.getByText('if it sends emails')).toBeVisible()
    const saved = sent(page, 'SetWorkloadIdle')
    await page.getByRole('button', { name: 'Save', exact: true }).click()
    expect(await saved).toEqual({ workloadId: 'a1', seconds: 900 })
    await expect(page.getByText('web will stop after 15 minutes without visits')).toBeVisible()
    await expect(page).toHaveURL(/workloads\/a1$/)
  })

  test('another time, and always on again', async ({ page }) => {
    await open(page, '/configuration', { idle: { ...IDLE, seconds: 600 } })
    // One that the panel does not offer stays as it is.
    await expect(page.getByLabel('Stop it after')).toContainText('10 minutes')
    await page.getByLabel('Stop it after').click()
    await page.getByRole('option', { name: '4 hours' }).click()
    let saved = sent(page, 'SetWorkloadIdle')
    await page.getByRole('button', { name: 'Save', exact: true }).click()
    expect(await saved).toEqual({ workloadId: 'a1', seconds: 14400 })
    await page.goto('/projects/p1/workloads/a1/configuration')
    await page.getByRole('radio', { name: /Always on/ }).check()
    saved = sent(page, 'SetWorkloadIdle')
    await page.getByRole('button', { name: 'Save', exact: true }).click()
    expect((await saved).seconds ?? 0).toBe(0)
  })

  test('an app that cannot use it says why, and where to fix it', async ({ page }) => {
    const section = page.locator('main').getByText('This app cannot stop by itself').locator('..')
    for (const [blocked, more, text, link] of [
      ['volume', {}, 'It keeps files in a volume', 'See the volume'],
      ['replicas', { replicaCount: 3 }, 'It has 3 replicas', ''],
      ['compose', {}, 'several services', ''],
      ['node', {}, 'nodo-2 has an older version of Norix', 'See nodo-2'],
    ] as const) {
      await open(page, '/configuration', { ...more, idle: { ...OFF, blocked } })
      await expect(section).toContainText(text)
      await expect(section.getByRole('link')).toHaveCount(link ? 1 : 0)
      if (link) await expect(section.getByRole('link', { name: link })).toBeVisible()
      await expect(page.getByRole('radio', { name: /Always on/ })).toHaveCount(0)
    }
  })

  test('with the option on, it cannot get more replicas or a volume', async ({ page }) => {
    let updates = 0
    page.on('request', (request) => { if (request.url().endsWith('UpdateWorkload')) updates++ })
    await open(page, '/configuration', { idle: IDLE })
    await page.getByLabel('Replicas', { exact: true }).fill('2')
    await expect(page.getByText('it can have only one replica')).toBeVisible()
    await page.getByRole('button', { name: 'Save changes' }).click()
    await page.goto('/projects/p1/workloads/a1/volumes')
    await page.getByRole('button', { name: /Add/ }).first().click()
    await page.getByLabel('Volume name 1').fill('data')
    await page.getByLabel('Mount path 1').fill('/data')
    await page.getByRole('button', { name: 'Save changes' }).click()
    await expect(page.getByText('it cannot have volumes')).toBeVisible()
    expect(updates).toBe(0)
  })

  test('asleep is not a problem, and a person can start it', async ({ page }) => {
    await open(page, '', asleep)
    await expect(page.getByText('Asleep. It starts by itself with the next visit.')).toBeVisible()
    await expect(page.getByText('asleep, it uses no memory')).toBeVisible()
    await expect(page.getByRole('alert')).toHaveCount(0)
    await expect(page.getByText('3 min')).toBeVisible()
    await expect(page.getByText('1.2 s')).toBeVisible()
    const woken = sent(page, 'WakeWorkload')
    await page.getByRole('button', { name: 'Start it now' }).click()
    expect(await woken).toEqual({ workloadId: 'a1' })
    app = { ...APP, status: 'waking', idle: { ...IDLE, state: 'waking' } }
    await expect(page.getByText('Waking up. The visit waits for its answer.')).toBeVisible()
    app = { ...APP, idle: IDLE }
    await expect(page.getByText('Waking up. The visit waits')).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Start it now' })).toHaveCount(0)
  })

  test('its log and its terminal say that it sleeps, and opening them does not wake it', async ({ page }) => {
    let woken = 0
    page.on('request', (request) => { if (request.url().endsWith('WakeWorkload')) woken++ })
    await open(page, '/logs', asleep)
    await expect(page.getByText('Asleep: it writes nothing')).toBeVisible()
    await expect(page.getByText('Norix stopped it: 15 minutes without visits')).toBeVisible()
    await page.goto('/projects/p1/workloads/a1/terminal')
    await expect(page.getByText('The app is off.')).toBeVisible()
    await expect(page.locator('.xterm')).toHaveCount(0)
    expect(woken).toBe(0)
    await expect(page.getByRole('button', { name: 'Start it now' })).toBeVisible()
  })

  test('one that does not wake up says the reason and what to do', async ({ page }) => {
    await open(page, '', broken('the app ended with the code 3'))
    const box = page.getByRole('alert')
    await expect(box).toContainText('The app ended with the code 3.')
    await expect(box).toContainText('Who enters sees a message')
    await expect(page.getByText('Does not wake up').first()).toBeVisible()
    await expect(page.getByLabel('Image')).toHaveCount(0) // It is not a deploy that failed.
    await expect(box.getByRole('link', { name: 'See the variables' })).toHaveCount(0)
    await expect(box.getByRole('link', { name: 'See the logs' })).toBeVisible()
    const woken = sent(page, 'WakeWorkload')
    await box.getByRole('button', { name: 'Try again' }).click()
    await woken

    await page.route('**/api/home', (route) => route.fulfill({ json: { projects: [], deployments: [], attention: [{ kind: 'asleep', id: 'a1', project_id: 'p1', name: 'web', detail: 'the app ended with the code 3', answers: false, since: new Date().toISOString() }] } }))
    await page.goto('/')
    await expect(page.getByText('It could not wake up.')).toBeVisible()
    await page.getByRole('link', { name: /web/ }).filter({ hasText: 'Fix it' }).click()
    await expect(page).toHaveURL(/workloads\/a1$/)
  })

  test('an app that a person stopped says that a visit does not start it', async ({ page }) => {
    await open(page, '', { status: 'stopped', idle: { ...IDLE, state: '' } })
    await expect(page.getByText('You stopped it, so a visit does not start it.')).toBeVisible()
  })

  test('who cannot change the app only looks', async ({ page }) => {
    await open(page, '', asleep, { role: 3 })
    await expect(page.getByText('Asleep. It starts by itself')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Start it now' })).toHaveCount(0)
    await expect(page.getByRole('link', { name: 'Change', exact: true })).toHaveCount(0)
    await page.goto('/projects/p1/workloads/a1/configuration')
    await expect(page.getByText('It stops after 15 minutes without visits')).toBeVisible()
    await expect(page.getByRole('radio')).toHaveCount(0)
  })

  test('each state looks good in both themes, both languages and on a phone', async ({ page }) => {
    test.setTimeout(240_000)
    for (const [name, section, more] of [
      ['idle-settings', '/configuration', { idle: IDLE }],
      ['idle-cannot', '/configuration', { idle: { ...OFF, blocked: 'node' } }],
      ['idle-asleep', '', asleep],
      ['idle-failed', '', broken('it does not answer 60 seconds after it started')],
      ['idle-terminal', '/terminal', asleep],
    ] as const) {
      await looksGood(page, name, (look) => open(page, section, more, look))
    }
  })
})
