import { chromium } from '@playwright/test'
const out = '/home/xiron9090/.claude/jobs/6a119292/tmp/shots/coolify'
const base = 'http://212.56.35.28:8000'
const proj = base + '/project/wbmy0xyptysr2p9mxrvqaoum'
const env = proj + '/environment/723by8slq0vhwyshulpgdxjr'
const app = env + '/application/apsk5jl26kddayhbcdr8ib5x'
const b = await chromium.launch()
const ctx = await b.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: 'dark' })
const p = await ctx.newPage()
await p.goto(base + '/login', { waitUntil: 'domcontentloaded' })
await p.fill('input[type=email], input[name=email]', process.env.CU)
await p.fill('input[type=password]', process.env.CP)
await p.locator('button[type=submit]').first().click()
await p.waitForTimeout(3500)
const close = p.getByRole('button', { name: /Accept And Close/i }); if (await close.count()) await close.first().click().catch(()=>{})
const links = async () => p.evaluate(() => [...document.querySelectorAll('a[href]')].filter(a => a.offsetParent && a.getBoundingClientRect().left < 230).map(a => a.innerText.trim().replace(/\s+/g,' ') + ' => ' + a.getAttribute('href')))
const shot = async (name, url) => {
  await p.goto(url, { waitUntil: 'domcontentloaded' }); await p.waitForTimeout(2800)
  try { await p.screenshot({ path: `${out}/${name}.png`, timeout: 15000 }) } catch (e) { console.log('shot fail', name) }
  try { await p.mouse.move(800, 500); await p.mouse.wheel(0, 850); await p.waitForTimeout(600); await p.screenshot({ path: `${out}/${name}-2.png`, timeout: 15000 }) } catch (e) {}
  console.log('\n==', name, p.url()); console.log((await links()).join('\n'))
}
await shot('app', app)
const sideHrefs = await p.evaluate(() => [...document.querySelectorAll('a[href]')].filter(a => a.offsetParent && a.getBoundingClientRect().left < 230).map(a => [a.innerText.trim().replace(/\s+/g,'-').toLowerCase(), a.href]))
for (const [label, href] of sideHrefs) {
  if (!href.includes('/application/') || href.includes('#')) continue
  await shot('app-' + label.slice(0,30), href)
}
// project / env settings (gear) and new resource
await p.goto(env, { waitUntil: 'domcontentloaded' }); await p.waitForTimeout(2500)
const envLinks = await p.evaluate(() => [...document.querySelectorAll('main a[href], a[href]')].map(a => [a.innerText.trim().replace(/\s+/g,' '), a.href]).filter(([t,h]) => /new|edit|settings|variables|resource/i.test(h)))
console.log('\nENV LINKS', JSON.stringify(envLinks))
for (const [t, h] of envLinks.slice(0, 8)) await shot('env-' + (t || 'x').replace(/\W+/g,'-').toLowerCase().slice(0,25) + '-' + h.split('/').pop().slice(0,12), h)
await p.goto(proj, { waitUntil: 'domcontentloaded' }); await p.waitForTimeout(2500)
const projLinks = await p.evaluate(() => [...document.querySelectorAll('a[href]')].map(a => [a.innerText.trim().replace(/\s+/g,' '), a.href]).filter(([t,h]) => /edit|settings/i.test(h)))
console.log('\nPROJ LINKS', JSON.stringify(projLinks))
for (const [t, h] of projLinks.slice(0, 4)) await shot('proj-' + h.split('/').slice(-2).join('-').slice(0,30), h)
await shot('servers', base + '/servers')
await b.close()
