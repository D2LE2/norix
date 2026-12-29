import { expect, test, type Page } from '@playwright/test'
import { openSample, PAGES } from './sample'

/** The approved style, on every page (#733, web/design/NORIX_UI.md). */
const SIZES = ['14px', '16px', '20px', '32px', '48px']

async function open(page: Page, path: string, name: string) {
  await page.goto(path)
  await expect(page.getByRole('main').getByRole('heading').first(), name).toBeVisible()
  await expect(page.getByRole('main').locator('[aria-busy=true]'), name).toHaveCount(0)
}

const glassOf = (page: Page, selector: string) =>
  page.locator(selector).first().evaluate((item) => {
    const style = getComputedStyle(item)
    return { blur: style.backdropFilter !== 'none', opaque: !/\/ 0?\.|rgba\(.*, 0?\.\d+\)/.test(style.backgroundColor) }
  })

test('every text has a size of the scale', async ({ page }) => {
  test.setTimeout(120_000)
  await openSample(page)
  for (const [name, path] of Object.entries(PAGES)) {
    await open(page, path, name)
    await page.locator('main details').evaluateAll((all) => all.forEach((item) => { (item as HTMLDetailsElement).open = true }))
    const others = await page.evaluate((sizes) => {
      const found = new Set<string>()
      for (const item of document.querySelectorAll('body *')) {
        const text = [...item.childNodes].some((node) => node.nodeType === Node.TEXT_NODE && node.textContent?.trim()) || item.matches('input, select, textarea')
        const { fontSize, display } = getComputedStyle(item)
        if (text && display !== 'none' && !sizes.includes(fontSize) && !item.closest('svg, script, style')) found.add(`${fontSize} ${item.tagName.toLowerCase()} "${(item.textContent ?? '').trim().slice(0, 40)}"`)
      }
      return [...found]
    }, SIZES)
    expect.soft(others, name).toEqual([])
  }
})

test('each page has at most one main action', async ({ page }) => {
  test.setTimeout(120_000)
  await openSample(page)
  for (const [name, path] of Object.entries(PAGES)) {
    await open(page, path, name)
    const main = page.locator('[data-slot=button][data-variant=default]:visible')
    expect.soft(await main.count(), `${name}: ${(await main.allTextContents()).join(', ')}`).toBeLessThanOrEqual(1)
  }
})

test('glass is only on what floats, and only for who wants it', async ({ page }) => {
  await openSample(page)
  await page.setViewportSize({ width: 1440, height: 500 })
  for (const reduced of [false, true]) {
    const session = await page.context().newCDPSession(page)
    await session.send('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-reduced-transparency', value: reduced ? 'reduce' : 'no-preference' }] })
    await open(page, PAGES.home, 'home')
    const glass = { blur: !reduced, opaque: reduced }
    expect(await glassOf(page, '.nx-card')).toEqual({ blur: false, opaque: true })
    await page.mouse.move(700, 300)
    await page.mouse.wheel(0, 200)
    await expect(page.locator('.nx-bar')).toHaveAttribute('data-over', 'true')
    expect(await glassOf(page, '.nx-bar')).toEqual(glass)
    await page.getByRole('button', { name: /Ana/ }).click()
    expect(await glassOf(page, '[role=menu]')).toEqual(glass)
    await page.keyboard.press('Escape')
    await page.goto('/projects?new=1')
    await expect(page.getByRole('dialog')).toBeVisible()
    expect(await glassOf(page, '[role=dialog]')).toEqual(glass)
  }
})
