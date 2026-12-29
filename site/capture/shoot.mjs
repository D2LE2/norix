// Called by shoot.sh: node shoot.mjs <address> <routes file> <output folder>
import fs from 'node:fs'
import { chromium } from '@playwright/test'

const [, , base, list, out] = process.argv
const signedIn = await (await fetch(`${base}/api/v1.AuthService/Login`, {
  method: 'POST',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({ email: 'alex@example.com', password: 'demo-Password-2026' }),
})).json()
const user = JSON.stringify({ id: signedIn.user.id, email: signedIn.user.email, name: signedIn.user.name, role: 2 })
const jobs = fs.readFileSync(list, 'utf8').trim().split('\n').map((line) => line.split(' '))
const browser = await chromium.launch()

for (const theme of ['light', 'dark']) {
  fs.mkdirSync(`${out}/${theme}`, { recursive: true })
  const open = async (token) => {
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: theme, locale: 'en-US' })
    await context.addInitScript(([t, u, s]) => {
      localStorage.setItem('norix-theme', s)
      localStorage.setItem('norix-locale', 'en')
      if (t) { localStorage.setItem('norix_session_token', t); localStorage.setItem('norix_session_user', u) }
    }, [token, user, theme])
    return context.newPage()
  }
  const inside = await open(signedIn.token)
  const outside = await open('')
  const canvas = await (await browser.newContext()).newPage()
  for (const [name, route] of jobs) {
    const page = name === 'login' ? outside : inside
    await page.goto(base + route)
    await page.waitForTimeout(3000)
    const png = (await page.screenshot()).toString('base64')
    const webp = await canvas.evaluate(async (data) => {
      const image = new Image()
      image.src = `data:image/png;base64,${data}`
      await image.decode()
      const c = document.createElement('canvas')
      c.width = image.width
      c.height = image.height
      c.getContext('2d').drawImage(image, 0, 0)
      return c.toDataURL('image/webp', 0.86).split(',')[1]
    }, png)
    fs.writeFileSync(`${out}/${theme}/${name}.webp`, Buffer.from(webp, 'base64'))
  }
}
await browser.close()
console.log(`${jobs.length} pages, 2 themes`)
