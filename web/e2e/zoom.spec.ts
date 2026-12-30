import { expect, test } from '@playwright/test'
import { DOORS, openDoor, openSample, PAGES } from './sample'

test.describe.configure({ mode: 'parallel' })

// The setting of the browser, and not its zoom: only what is measured in rem grows.
test.use({ launchOptions: async ({ launchOptions }, give) => give({ ...launchOptions, args: ['--blink-settings=defaultFontSize=32,defaultFixedFontSize=26'] }) })

for (const width of [390, 1440]) {
  test(`with the text of the browser at 200 %, no page moves sideways at ${width} px (#733)`, async ({ page }) => {
    test.setTimeout(180_000)
    await openSample(page)
    await page.setViewportSize({ width, height: 900 })
    for (const [name, path] of Object.entries(PAGES)) {
      await page.goto(path)
      await expect(page.getByRole('main').getByRole('heading').first(), name).toBeVisible()
      await expect(page.getByRole('main').locator('[aria-busy=true]'), name).toHaveCount(0)
      expect(await page.evaluate(() => getComputedStyle(document.documentElement).fontSize)).toBe('32px')
      const wide = await page.evaluate(() => (document.documentElement.scrollWidth <= innerWidth ? [] : [...document.querySelectorAll('body *')]
        .filter((item) => item.getBoundingClientRect().right > innerWidth + 1 && !item.closest('.overflow-x-auto, thead, .sr-only')).slice(0, 5).map((item) => `${item.tagName.toLowerCase()}.${item.className}`.slice(0, 120))))
      expect.soft(wide, name).toEqual([])
    }
  })

  test(`the same for who has not signed in, at ${width} px (#733)`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 })
    for (const name of Object.keys(DOORS) as (keyof typeof DOORS)[]) {
      await openDoor(page, name)
      await expect(page.getByRole('heading', { level: 1 }), name).toBeVisible()
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), name).toBe(true)
    }
  })
}
