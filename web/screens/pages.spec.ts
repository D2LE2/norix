import { existsSync, readFileSync, statSync } from 'node:fs'
import { extname } from 'node:path'
import { expect, test } from '@playwright/test'
import { DOORS, openDoor, openSample, PAGES } from '../e2e/sample'

const TYPES: Record<string, string> = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.woff2': 'font/woff2' }
const file = (path: string) => new URL(`../dist${path}`, import.meta.url)

/** The two themes and the two languages, without four images of each page. */
const LOOKS = [
  { name: 'desktop', theme: 'light', locale: 'en', size: { width: 1440, height: 900 } },
  { name: 'phone', theme: 'dark', locale: 'es', size: { width: 390, height: 844 } },
]

for (const look of LOOKS) {
  for (const [name, path] of Object.entries({ ...PAGES, ...DOORS })) {
    test(`${name}, ${look.name}`, async ({ page }) => {
      await page.setViewportSize(look.size)
      // The built panel, without a server.
      await page.route('http://panel.test/**', (route) => {
        const wanted = new URL(route.request().url()).pathname
        const found = extname(wanted) && existsSync(file(wanted)) && statSync(file(wanted)).isFile() ? wanted : '/index.html'
        return route.fulfill({ body: readFileSync(file(found)), contentType: TYPES[extname(found)] ?? 'application/octet-stream' })
      })
      if (name in DOORS) await openDoor(page, name as keyof typeof DOORS, look)
      else await openSample(page, look)
      if (!(name in DOORS)) await page.goto(path)
      await page.waitForLoadState('networkidle')
      await expect(page.getByRole('main').getByRole('heading').first()).toBeVisible()
      await expect(page.locator('main [aria-busy=true]')).toHaveCount(0)
      if (name === 'sandbox') await expect(page.getByTestId('sandbox-terminal')).toContainText('42')
      await page.evaluate(async () => {
        await document.fonts.ready
        // Chromium places the text of a <select> once, maybe with the font of before: one pixel higher or lower.
        for (const item of document.querySelectorAll('select')) {
          item.style.display = 'none'
          void item.offsetHeight
          item.style.display = ''
        }
      })
      await expect(page).toHaveScreenshot(`${name}-${look.name}.png`, { fullPage: true })
    })
  }
}
