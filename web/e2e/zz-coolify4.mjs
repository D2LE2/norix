import { chromium } from '@playwright/test'
const out = '/home/xiron9090/.claude/jobs/6a119292/tmp/shots/coolify'
const base = 'http://212.56.35.28:8000'
const proj = base + '/project/wbmy0xyptysr2p9mxrvqaoum'
const env = proj + '/environment/723by8slq0vhwyshulpgdxjr'
const app = env + '/application/apsk5jl26kddayhbcdr8ib5x'
const pages = [
  ['c-envvars', app + '/environment-variables'], ['c-logs', app + '/logs'], ['c-deployment', app + '/deployment'],
  ['c-advanced', app + '/advanced'], ['c-danger', app + '/danger'], ['c-new', env + '/new'],
  ['c-env-edit', env + '/edit'], ['c-proj-edit', proj + '/edit'], ['c-servers', base + '/servers'], ['c-shared', base + '/shared-variables'],
]
const b = await chromium.launch()
const ctx = await b.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: 'dark' })
ctx.setDefaultTimeout(60000)
const p = await ctx.newPage()
await p.goto(base + '/login', { waitUntil: 'domcontentloaded' })
await p.fill('input[type=email], input[name=email]', process.env.CU)
await p.fill('input[type=password]', process.env.CP)
await p.locator('button[type=submit]').first().click()
await p.waitForTimeout(4000)
for (const [name, url] of pages) {
  try {
    await p.goto(url, { waitUntil: 'domcontentloaded', timeout: 60000 }); await p.waitForTimeout(3500)
    await p.evaluate(() => document.querySelectorAll('[x-data*="notification"], .toast').forEach(e => e.remove())).catch(()=>{})
    await p.screenshot({ path: `${out}/${name}.png`, timeout: 20000 })
    await p.mouse.move(800, 500); await p.mouse.wheel(0, 850); await p.waitForTimeout(700)
    await p.screenshot({ path: `${out}/${name}-2.png`, timeout: 20000 })
    const side = await p.evaluate(() => [...document.querySelectorAll('a[href]')].filter(a => a.offsetParent && a.getBoundingClientRect().left < 230).map(a => a.innerText.trim().replace(/\s+/g,' ')).join(' | '))
    console.log('==', name, p.url(), '\nSIDEBAR:', side.slice(0, 400))
  } catch (e) { console.log('FAIL', name, e.message.split('\n')[0]) }
}
await b.close()
