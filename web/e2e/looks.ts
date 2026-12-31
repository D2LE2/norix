import { expect, type Page } from '@playwright/test'

const SIZES = ['14px', '16px', '20px', '32px', '48px']

/** What is wrong for a finger, a keyboard or a screen reader in the page that is open. */
export const problems = (page: Page) =>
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
      // The field of a terminal is as small as one letter, and its box is what is pressed.
      if (!seen(item) || item.closest('.xterm')) continue
      const { width, height } = item.getBoundingClientRect()
      const labels = (item as HTMLInputElement).labels
      if (!labels?.length && Math.min(width, height) < 24) found.push(`too small, ${Math.round(width)}x${Math.round(height)}: ${say(item)}`)
      if (!labels?.length && !item.textContent?.trim() && !item.getAttribute('aria-label') && !item.getAttribute('aria-labelledby')) found.push(`without a name: ${say(item)}`)
      if (item.tagName === 'SELECT' && !labels?.length && !item.getAttribute('aria-label')) found.push(`without a name: ${say(item)}`)
    }
    return [...new Set(found)]
  })

/** Texts of the page that is open with another size. */
export const otherSizes = (page: Page) =>
    page.evaluate((sizes) => {
      const found = new Set<string>()
      for (const item of document.querySelectorAll('body *')) {
        const text = [...item.childNodes].some((node) => node.nodeType === Node.TEXT_NODE && node.textContent?.trim()) || item.matches('input, select, textarea')
        const { fontSize, display } = getComputedStyle(item)
        if (text && display !== 'none' && !sizes.includes(fontSize) && !item.closest('svg, script, style')) found.add(`${fontSize} ${item.tagName.toLowerCase()} "${(item.textContent ?? '').trim().slice(0, 40)}"`)
      }
      return [...found]
    }, SIZES)

/**
 * Opens a state of a page in both themes and both languages, and looks at it on a phone, a tablet and a
 * desktop, and with the text at 200 %. With NORIX_E2E_SHOTS, a folder, it also saves an image of each one.
 */
export async function looksGood(page: Page, name: string, open: (look: { theme: string; locale: string }) => Promise<unknown>) {
  for (const look of [{ theme: 'light', locale: 'en' }, { theme: 'dark', locale: 'es' }, { theme: 'dark', locale: 'en' }, { theme: 'light', locale: 'es' }]) {
    await page.setViewportSize({ width: 1440, height: 900 })
    await open(look)
    for (const [width, text] of [[1440, 16], [820, 16], [390, 16], [390, 32], [1440, 32]]) {
      await page.setViewportSize({ width, height: 900 })
      await page.evaluate((size) => { document.documentElement.style.fontSize = size === 16 ? '' : `${size}px` }, text)
      const where = `${name}, ${look.theme}, ${look.locale}, ${width} px, text of ${text} px`
      expect.soft(await problems(page), where).toEqual([])
      if (text === 16) expect.soft(await otherSizes(page), where).toEqual([])
      expect.soft(await page.locator('[data-slot=button][data-variant=default]:visible').count(), where).toBeLessThanOrEqual((await page.getByRole('dialog').count()) ? 2 : 1)
      if (process.env.NORIX_E2E_SHOTS) await page.screenshot({ path: `${process.env.NORIX_E2E_SHOTS}/${name}-${look.theme}-${look.locale}-${width}-${text}.png`, fullPage: true })
    }
    await page.evaluate(() => { document.documentElement.style.fontSize = '' })
  }
}
