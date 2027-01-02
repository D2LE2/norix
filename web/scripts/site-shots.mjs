// The captures of the website, from the built panel and the sample data of the tests. In web/:
//   bun run build && node scripts/site-shots.mjs [name…]
// The list is site/screens.json, with the names of PAGES and DOORS. Look at every capture before you save it.
import { existsSync, mkdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { extname } from 'node:path'
import { chromium } from '@playwright/test'
import { DOORS, openDoor, openSample, PAGES } from '../e2e/sample.ts'

const TYPES = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.woff2': 'font/woff2' }
const dist = (path) => new URL(`../dist${path}`, import.meta.url)
const site = (path) => new URL(`../../site/${path}`, import.meta.url)

// The tests need long names and things that fail. The website shows a normal day: two nodes that work, and one app that failed.
const TIDY = [
  ['a-node-with-a-very-long-name-that-has-to-fit', 'fra-2'], ['a-repository-with-a-very-long-name-that-has-to-fit', 'checkout'], ['reports-with-a-long-name', 'reports'], ['a-file-with-a-very-long-name-that-has-to-fit-in-a-phone', 'results'], ['something.new', 'database.created'],
  ['a-long-name-for-a-domain.staging', 'new.staging'], ['luis.with.a.long.name', 'luis'], ['"diskFreeMb":"2970"', '"diskFreeMb":"22970"'], ['"diskAlert":"critical"', '"diskAlert":""'],
  ['"status":"offline"', '"status":"online"'], ['"cpuUsagePercent":0', '"cpuUsagePercent":34'], ['"agentVersion":"0.9.0"', '"agentVersion":"1.0.0"'],
  ['"networkStatus":"degraded","lastError":"wg-quick: no route"', '"networkStatus":"ready"'],
  ['a-tracker-with-a-very-long-name.telemetry', 'tracker'], ['before-the-change-of-the-database', 'before-the-change'], [/"state":"failed","message":"[^"]*nft[^"]*"/g, '"state":"active"'],
]
const DAY = 86_400_000
const saved = (days) => String((Date.parse('2026-12-20T03:00:00Z') - days * DAY) / 1000)
const SERVICES = ['Actual Budget', 'Ghost', 'Gitea', 'Grafana', 'Jellyfin', 'Mealie', 'Metabase', 'n8n', 'Nextcloud', 'Umami', 'Uptime Kuma', 'WordPress']
const FIX = {
  '/api/home': (home) => ({ ...home, attention: home.attention.filter((item) => item.kind !== 'node') }),
  '/api/metrics': ({ nodes: [first], ...metrics }) => {
    const all = first.points.flatMap((point, i) => [point, ...(first.points[i + 1]?.at - point.at > 60 ? Array.from({ length: (first.points[i + 1].at - point.at) / 60 - 1 }, (_, n) => ({ ...point, at: point.at + (n + 1) * 60 })) : [])])
    const second = { ...first, id: 'n2', name: 'fra-2', cpu: 34, disk_free_mb: 41_000, points: all.map((point, i) => ({ at: point.at, cpu: 30 + (i % 7) * 2, memory_free_mb: 1100 - i * 4 })), cpu_peak: { ...first.cpu_peak, value: 43 }, memory_peak: { ...first.memory_peak, value: 3190 } }
    return { ...metrics, nodes: [{ ...first, points: all }, second], apps: metrics.apps.map((app) => ({ ...app, memory: Math.min(app.memory, 190 * 1048576), low: false })) }
  },
  '/api/apps/a1/usage': (usage) => ({ ...usage, now: { ...usage.now, memory: usage.now.memory * 0.7 }, memory_peak: { ...usage.memory_peak, value: usage.memory_peak.value * 0.7 }, points: usage.points.map((point) => ({ ...point, memory: point.memory * 0.7 })) }),
  '/api/projects/p1': (project) => ({ ...project, resources: project.resources.map((item) => (item.kind === 'job' ? { ...item, status: 'succeeded' } : item)) }),
  '/api/ops/backups': ({ backups }) => ({ backups: backups.map((item) => ({ ...item, Status: 'completed', Message: '', SizeBytes: 48_200_000 })) }),
  'ProjectService/ListProjects': ({ projects }) => ({ projects: projects.slice(0, 1) }),
  'ProjectService/ListProjectSharedVariables': () => ({ entries: [{ key: 'MAIL_FROM', value: 'shop@example.com' }, { key: 'STRIPE_KEY', value: '********', isSecret: true }] }),
  'ProjectService/ListAppTemplates': ({ templates: [one] }) => ({ templates: SERVICES.map((name) => ({ ...one, name, id: name.toLowerCase().replaceAll(' ', '-') })) }),
  'JobService/GetJob': ({ job }) => ({ job: { ...job, lastRun: worked(job.lastRun) } }),
  'JobService/ListJobRuns': ({ runs }) => ({ runs: runs.map(worked) }),
  'WorkloadService/ListWorkloadVolumeBackups': (answer) => ({ ...answer, operations: answer.operations.filter((item) => item.status === 'done') }),
  'SandboxService/ListSandboxTemplates': ({ templates }) => ({ templates: templates.map(ready) }),
  'SandboxService/GetSandboxTemplate': ({ template }) => ({ template: ready({ ...template, log: '$ npm install -g serve\nadded 84 packages in 6s\n$ serve --version\n14.2.4\n' }) }),
  'SandboxService/ListSandboxPools': ({ pools }) => ({ pools: pools.map((item) => ({ ...item, ready: item.size })) }),
  'SandboxService/ListSandboxSnapshots': ({ snapshots }) => ({ snapshots: snapshots.slice(0, 2) }),
  'SandboxService/ListSandboxUsage': ({ usage: [one] }) => ({ usage: [one] }),
  'WasmService/ListWasmFunctions': ({ functions }) => ({ functions: functions.map((item) => ({ ...item, status: 'running' })) }),
  'DatabaseService/GetManagedDatabase': (answer) => ({ ...answer, replicas: answer.replicas?.map((item) => ({ ...item, connected: true, safeUntil: String(Math.floor(Date.now() / 1000)) })), operations: [0, 1, 2].map((days) => ({ id: `o${days}`, kind: 'backup', status: 'done', scheduled: true, sizeBytes: '18400000', createdAt: saved(days), finishedAt: saved(days) })) }),
}
const worked = ({ reason: _reason, error: _error, exitCode: _exitCode, ...run }) => ({ ...run, status: 'succeeded', attempt: 1 })
const ready = ({ message: _message, ...item }) => ({ ...item, state: 'ready', ...(item.name === 'web' ? { steps: ['npm install -g serve', 'serve --version'] } : {}) })
const change = (json, call) => (FIX[call] ?? ((same) => same))(JSON.parse(TIDY.reduce((text, [from, to]) => text.replaceAll(from, to), JSON.stringify(json))))
const paths = { ...PAGES, ...DOORS, 'new-image': '/projects/p1/new/image' }

const only = process.argv.slice(2)
const names = JSON.parse(readFileSync(site('screens.json'), 'utf8')).flatMap((group) => group.items.map(([id]) => id)).filter((id) => !only.length || only.includes(id))
const browser = await chromium.launch()

async function capture(name, theme) {
  if (!paths[name]) throw new Error(`${name} is not in e2e/sample.ts`)
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 }, colorScheme: theme, reducedMotion: 'reduce', baseURL: 'http://panel.example.com' })
  await page.route('http://panel.example.com/**', (route) => {
    const wanted = new URL(route.request().url()).pathname
    const found = extname(wanted) && existsSync(dist(wanted)) && statSync(dist(wanted)).isFile() ? wanted : '/index.html'
    return route.fulfill({ body: readFileSync(dist(found)), contentType: TYPES[extname(found)] ?? 'application/octet-stream' })
  })
  if (name in DOORS) await openDoor(page, name, { theme, change })
  else {
    await openSample(page, { theme, change })
    await page.goto(paths[name])
  }
  await page.waitForLoadState('networkidle')
  await page.getByRole('main').getByRole('heading').first().waitFor()
  await page.waitForFunction(() => !document.querySelector('main [aria-busy=true]') && document.fonts.status === 'loaded')
  const png = (await page.screenshot({ animations: 'disabled' })).toString('base64')
  await page.goto('about:blank')
  const webp = await page.evaluate(async (data) => {
    const image = new Image()
    image.src = `data:image/png;base64,${data}`
    await image.decode()
    const canvas = Object.assign(document.createElement('canvas'), { width: image.width, height: image.height })
    canvas.getContext('2d').drawImage(image, 0, 0)
    return canvas.toDataURL('image/webp', 0.86).split(',')[1]
  }, png)
  writeFileSync(site(`assets/shots/${theme}/${name}.webp`), Buffer.from(webp, 'base64'))
  await page.close()
}

const jobs = ['light', 'dark'].flatMap((theme) => names.map((name) => [name, theme]))
for (const theme of ['light', 'dark']) mkdirSync(site(`assets/shots/${theme}/`), { recursive: true })
await Promise.all(Array.from({ length: 4 }, async () => { for (let job; (job = jobs.shift());) await capture(...job) }))
await browser.close()
console.log(`${names.length} pages, 2 themes`)
