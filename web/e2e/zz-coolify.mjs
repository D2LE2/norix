import { chromium } from '@playwright/test'
const out = '/home/xiron9090/.claude/jobs/6a119292/tmp/shots/coolify'
const base = 'http://212.56.35.28:8000'
const app = base + '/project/wbmy0xyptysr2p9mxrvqaoum/environment/723by8slq0vhwyshulpgdxjr/application/apsk5jl26kddayhbcdr8ib5x'
const b = await chromium.launch()
const ctx = await b.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: 'dark' })
const p = await ctx.newPage()
await p.goto(base + '/login', { waitUntil: 'domcontentloaded' })
await p.fill('input[type=email], input[name=email]', process.env.CU)
await p.fill('input[type=password]', process.env.CP)
await p.locator('button[type=submit], button:has-text("Login")').first().click()
await p.waitForTimeout(4000)
console.log('after login', p.url())
const sidebarText = async () => p.evaluate(() => {
  const el = document.querySelector('aside, nav') 
  const navs = [...document.querySelectorAll('aside nav, aside, nav')].map(n => n.innerText.replace(/\n+/g,' | ').slice(0,700))
  return navs.slice(0,3)
})
for (const [name, url] of [['dashboard', base + '/'], ['projects', base + '/projects'], ['app', app]]) {
  await p.goto(url, { waitUntil: 'domcontentloaded' }); await p.waitForTimeout(3500)
  await p.screenshot({ path: `${out}/${name}.png` })
  console.log('==', name, p.url()); console.log(JSON.stringify(await sidebarText(), null, 1))
}
await b.close()
