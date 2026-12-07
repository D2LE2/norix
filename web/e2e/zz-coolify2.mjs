import { chromium } from '@playwright/test'
const out = '/home/xiron9090/.claude/jobs/6a119292/tmp/shots/coolify'
const base = 'http://212.56.35.28:8000'
const proj = base + '/project/wbmy0xyptysr2p9mxrvqaoum'
const env = proj + '/environment/723by8slq0vhwyshulpgdxjr'
const app = env + '/application/apsk5jl26kddayhbcdr8ib5x'
const b = await chromium.launch()
async function session(vp) {
  const ctx = await b.newContext({ viewport: vp, colorScheme: 'dark' })
  const p = await ctx.newPage()
  await p.goto(base + '/login', { waitUntil: 'domcontentloaded' })
  await p.fill('input[type=email], input[name=email]', process.env.CU)
  await p.fill('input[type=password]', process.env.CP)
  await p.locator('button[type=submit]').first().click()
  await p.waitForTimeout(3500)
  const close = p.getByRole('button', { name: /Accept And Close/i }); if (await close.count()) await close.first().click().catch(()=>{})
  return p
}
const p = await session({ width: 1440, height: 900 })
const side = () => p.evaluate(() => [...document.querySelectorAll('[data-main-nav], nav')].map(a => a.innerText.replace(/\s*\n\s*/g,' | ')).join(' ## ').slice(0,900))
for (const [name, url] of []) {
  await p.goto(url, { waitUntil: 'domcontentloaded' }); await p.waitForTimeout(3000)
  await p.screenshot({ path: `${out}/${name}.png` }); console.log('==', name, p.url(), '\n', await side())
}
await p.goto(app, { waitUntil: 'domcontentloaded' }); await p.waitForTimeout(3000)
// click back row
const back = p.locator('span.text-center:visible', { hasText: 'Dashboard' }).first()
await back.click(); await p.waitForTimeout(800)
await p.screenshot({ path: `${out}/app-backrow.png` }); console.log('== after back', p.url(), '\n', await side())
// breadcrumb dropdown: click on environment crumb chevron
await p.goto(app, { waitUntil: 'domcontentloaded' }); await p.waitForTimeout(3000)
const crumb = p.locator('header, nav').getByText('develop', { exact: true }).first()
await crumb.click().catch(e=>console.log('crumb click fail', e.message)); await p.waitForTimeout(800)
await p.screenshot({ path: `${out}/app-crumbmenu.png` })
// status dropdown
await p.keyboard.press('Escape')
await p.getByText('Running').first().click().catch(()=>{}); await p.waitForTimeout(700)
await p.screenshot({ path: `${out}/app-statusmenu.png` })
await p.keyboard.press('Escape')
// Deployment logs page
await p.locator('a:visible', { hasText: 'Deployment Logs' }).first().click(); await p.waitForTimeout(2500)
await p.screenshot({ path: `${out}/app-deploylogs.png` }); console.log('== deploylogs', p.url())
// collapsed sidebar
await p.keyboard.press('Control+b'); await p.waitForTimeout(800)
await p.screenshot({ path: `${out}/app-collapsed.png` })
const m = await session({ width: 390, height: 844 })
await m.goto(app, { waitUntil: 'domcontentloaded' }); await m.waitForTimeout(3000)
await m.screenshot({ path: `${out}/m-app.png` })
await b.close()
