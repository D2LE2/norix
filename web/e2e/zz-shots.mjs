// Local screenshot helper for the UI redesign (not part of the test suite).
// Usage: node e2e/zz-shots.mjs <outDir> [/route,/route] ; env SCHEME=light|dark, ONLY=d|m
import { chromium } from '@playwright/test'

const out = process.argv[2]
const routes = (process.argv[3] || '/overview,/projects,/nodes,/domains,/databases,/network,/ops,/observability,/sandboxes,/previews,/wasm,/teams,/settings/notifications,/app-templates,/new').split(',')
const base = process.env.BASE || 'http://localhost:5173'
const login = await fetch('http://127.0.0.1:8080/api/v1.AuthService/Login', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json', 'Connect-Protocol-Version': '1' },
  body: JSON.stringify({ email: 'uxdev@norix.local', password: 'uxdev-local-pass' }),
}).then((r) => r.json())
const user = JSON.stringify({ id: login.user.id, email: login.user.email, name: login.user.name, role: 2 })
const browser = await chromium.launch()
const sizes = [['d', { width: 1440, height: 900 }], ['m', { width: 390, height: 844 }]].filter(([tag]) => !process.env.ONLY || process.env.ONLY === tag)
for (const [tag, vp] of sizes) {
  const ctx = await browser.newContext({ viewport: vp, colorScheme: process.env.SCHEME || 'dark' })
  await ctx.addInitScript(([token, u, scheme, locale]) => {
    localStorage.setItem('norix_session_token', token)
    localStorage.setItem('norix_session_user', u)
    localStorage.setItem('norix-theme', scheme)
    if (locale) localStorage.setItem('norix-locale', locale)
  }, [login.token, user, process.env.SCHEME || 'dark', process.env.LOCALE || ''])
  const page = await ctx.newPage()
  for (const r of routes) {
    await page.goto(base + r)
    await page.waitForTimeout(Number(process.env.WAIT || 2500))
    await page.screenshot({ path: `${out}/${tag}${r.replaceAll('/', '_').replaceAll('?', '_')}.png`, fullPage: tag === 'd' && !process.env.NOFULL })
  }
  await ctx.close()
}
await browser.close()
