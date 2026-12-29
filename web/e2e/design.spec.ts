import { expect, test, type Page } from '@playwright/test'
import { DOORS, openDoor, openSample, PAGES } from './sample'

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

/** Texts of the page that is open with another size. */
const otherSizes = (page: Page) =>
    page.evaluate((sizes) => {
      const found = new Set<string>()
      for (const item of document.querySelectorAll('body *')) {
        const text = [...item.childNodes].some((node) => node.nodeType === Node.TEXT_NODE && node.textContent?.trim()) || item.matches('input, select, textarea')
        const { fontSize, display } = getComputedStyle(item)
        if (text && display !== 'none' && !sizes.includes(fontSize) && !item.closest('svg, script, style')) found.add(`${fontSize} ${item.tagName.toLowerCase()} "${(item.textContent ?? '').trim().slice(0, 40)}"`)
      }
      return [...found]
    }, SIZES)

test('every text has a size of the scale', async ({ page }) => {
  test.setTimeout(120_000)
  await openSample(page)
  for (const [name, path] of Object.entries(PAGES)) {
    await open(page, path, name)
    await page.locator('main details').evaluateAll((all) => all.forEach((item) => { (item as HTMLDetailsElement).open = true }))
    expect.soft(await otherSizes(page), name).toEqual([])
  }
})

for (const name of Object.keys(DOORS) as (keyof typeof DOORS)[]) {
  test(`${name}: the image fills the screen, in both themes, and the form is on it`, async ({ page }) => {
    const seen: string[] = []
    for (const theme of ['light', 'dark']) {
      await openDoor(page, name, { theme })
      await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
      const canvas = page.locator('canvas')
      await expect.poll(() => canvas.evaluate((item: HTMLCanvasElement) => [item.width === innerWidth, item.height === innerHeight, item.getContext('2d')!.getImageData(5, 5, 1, 1).data[3]])).toEqual([true, true, 255])
      seen.push((await canvas.evaluate((item: HTMLCanvasElement) => [...item.getContext('2d')!.getImageData(5, 5, 1, 1).data])).join())
    }
    expect(seen[0]).not.toBe(seen[1])
    expect(await otherSizes(page)).toEqual([])
    await expect(page.locator('[data-slot=button][data-variant=default]:visible')).toHaveCount(1)
    expect(await glassOf(page, '.nx-door')).toEqual({ blur: true, opaque: false })
    await page.setViewportSize({ width: 390, height: 700 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
    await expect.poll(() => page.locator('canvas').evaluate((item: HTMLCanvasElement) => item.width)).toBe(390)
    const session = await page.context().newCDPSession(page)
    await session.send('Emulation.setEmulatedMedia', { features: [{ name: 'prefers-reduced-transparency', value: 'reduce' }] })
    expect(await glassOf(page, '.nx-door')).toEqual({ blur: false, opaque: true })
  })
}

test('no other page has the image', async ({ page }) => {
  await openSample(page)
  for (const path of [PAGES.home, PAGES.projects, PAGES.node, PAGES.account]) {
    await open(page, path, path)
    await expect(page.locator('main canvas')).toHaveCount(0)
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
