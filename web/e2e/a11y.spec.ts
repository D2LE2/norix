import { expect, test, type Page } from '@playwright/test'
import { openSample, PAGES } from './sample'

/** What is wrong for a finger, a keyboard or a screen reader in the page that is open. */
const problems = (page: Page) =>
  page.evaluate(() => {
    const found: string[] = []
    const seen = (item: Element) => {
      const box = item.getBoundingClientRect()
      return box.width > 1 && box.height > 1 && getComputedStyle(item).visibility !== 'hidden'
    }
    const say = (item: Element) => `${item.tagName.toLowerCase()} "${(item.textContent?.trim() || item.id || item.outerHTML).slice(0, 60)}"`
    if (document.documentElement.scrollWidth > innerWidth) found.push('the page moves sideways')
    for (const item of document.querySelectorAll('main *')) {
      if (!seen(item) || item.getBoundingClientRect().right <= innerWidth + 1) continue
      let parent = item.parentElement
      while (parent && !/auto|scroll|hidden/.test(getComputedStyle(parent).overflowX)) parent = parent.parentElement
      if (!parent) found.push(`outside of the screen: ${say(item)}`)
    }
    for (const item of document.querySelectorAll('main button, main table a, main input, main select, main textarea')) {
      if (!seen(item)) continue
      const { width, height } = item.getBoundingClientRect()
      const labels = (item as HTMLInputElement).labels
      if (!labels?.length && Math.min(width, height) < 24) found.push(`too small, ${Math.round(width)}x${Math.round(height)}: ${say(item)}`)
      if (!labels?.length && !item.textContent?.trim() && !item.getAttribute('aria-label') && !item.getAttribute('aria-labelledby')) found.push(`without a name: ${say(item)}`)
      if (item.tagName === 'SELECT' && !labels?.length && !item.getAttribute('aria-label')) found.push(`without a name: ${say(item)}`)
    }
    return [...new Set(found)]
  })

test.describe('On a phone and without a mouse (#320)', () => {
  test('every page fits in 375 px, and what can be pressed has a name and a size', async ({ page }) => {
    test.setTimeout(120_000)
    await page.setViewportSize({ width: 375, height: 812 })
    await openSample(page)
    for (const [name, path] of Object.entries(PAGES)) {
      await page.goto(path)
      await expect(page.getByRole('main').getByRole('heading').first(), name).toBeVisible()
      await expect(page.getByRole('main').locator('[aria-busy=true]'), name).toHaveCount(0)
      for (const more of await page.locator('main details:not([open]) > summary').all()) await more.click()
      expect.soft(await problems(page), name).toEqual([])
    }
  })

  test('the strip of sections shows the one that is open', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await openSample(page)
    await page.goto(PAGES['app-settings'])
    await expect(page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: 'Settings' })).toBeInViewport({ ratio: 1 })
  })

  for (const [name, path, button] of [['create', PAGES.projects, 'New project'], ['delete', PAGES['app-settings'], 'Delete app']]) {
    test(`the keyboard stays in the dialog to ${name}, and comes back to its button`, async ({ page }) => {
      await openSample(page)
      await page.goto(path)
      const open = page.getByRole('main').getByRole('button', { name: button, exact: true })
      await open.focus()
      await page.keyboard.press('Enter')
      const dialog = page.getByRole('dialog').or(page.getByRole('alertdialog'))
      await expect(dialog).toBeVisible()
      for (let i = 0; i < 8; i++) {
        expect(await dialog.evaluate((box) => box.contains(document.activeElement)), `after ${i} tabs`).toBe(true)
        await page.keyboard.press('Tab')
      }
      await page.keyboard.press('Escape')
      await expect(dialog).toBeHidden()
      await expect(open).toBeFocused()
    })
  }

  test('the first Tab goes to the content, and the focus is seen', async ({ page }) => {
    await openSample(page)
    await page.goto(PAGES.projects)
    await expect(page.getByRole('link', { name: 'Shop', exact: true })).toBeVisible()
    await page.keyboard.press('Tab')
    const skip = page.locator(':focus')
    await expect(skip).toHaveAttribute('href', /^#/)
    await expect(skip).toBeInViewport()
    await page.keyboard.press('Enter')
    await page.keyboard.press('Tab')
    const first = page.locator(':focus')
    expect(await first.evaluate((item) => !!item.closest('main'))).toBe(true)
    expect(await first.evaluate((item) => { const style = getComputedStyle(item); return style.outlineStyle !== 'none' || style.boxShadow !== 'none' })).toBe(true)
  })

  test('nothing moves when the system asks for less motion', async ({ page }) => {
    await page.emulateMedia({ reducedMotion: 'reduce' })
    await openSample(page)
    for (const path of [PAGES.home, PAGES.nodes, PAGES.app]) {
      await page.goto(path)
      await expect(page.getByRole('main').getByRole('heading').first()).toBeVisible()
      expect(await page.evaluate(() => document.getAnimations().filter((item) => item.playState === 'running' && Number(item.effect?.getComputedTiming().duration) > 50).length)).toBe(0)
    }
  })
})
