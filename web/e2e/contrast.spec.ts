import { readFileSync } from 'node:fs'
import { expect, test } from '@playwright/test'

/** Every text of the panel is readable on every surface where it is used, in both themes (#598). */
const css = readFileSync(new URL('../src/index.css', import.meta.url), 'utf8')

function tokens(selector: string): Record<string, string> {
  const block = css.slice(css.indexOf(`\n${selector} {`), css.indexOf('\n}', css.indexOf(`\n${selector} {`)))
  return Object.fromEntries([...block.matchAll(/--nx-([a-z-]+): (#[0-9a-f]{6});/g)].map((m) => [m[1], m[2]]))
}

function luminance(hex: string) {
  const [r, g, b] = [1, 3, 5].map((at) => {
    const value = parseInt(hex.slice(at, at + 2), 16) / 255
    return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

function contrast(a: string, b: string) {
  const [high, low] = [luminance(a), luminance(b)].sort((x, y) => y - x)
  return (high + 0.05) / (low + 0.05)
}

const TEXT: Record<string, string[]> = {
  canvas: ['fg', 'fg-dim', 'fg-faint', 'brand-text', 'warn-text', 'err'],
  sidebar: ['fg', 'fg-dim', 'fg-faint', 'brand-text', 'err'],
  well: ['fg', 'fg-dim', 'fg-faint', 'brand-text', 'warn-text', 'err'],
  sunk: ['fg', 'fg-dim', 'fg-faint', 'warn-text', 'err'],
  'brand-wash': ['fg', 'fg-dim', 'brand-text'],
  'err-wash': ['fg', 'fg-dim', 'err'],
}
const SQUARES = ['ok', 'warn', 'err']

/** What is seen through a surface that is not opaque. */
const through = (surface: string, behind: string, opacity: number) =>
  '#' + [1, 3, 5].map((at) => Math.round(parseInt(surface.slice(at, at + 2), 16) * opacity + parseInt(behind.slice(at, at + 2), 16) * (1 - opacity)).toString(16).padStart(2, '0')).join('')
const opacity = (name: string) => Number(new RegExp(`${name}[^}]*?var\\(--nx-(?:well|canvas)\\) (\\d+)%, transparent`).exec(css.slice(css.indexOf('@supports (backdrop-filter')))?.[1]) / 100

for (const [theme, selector] of [['light', ':root'], ['dark', '.dark']]) {
  test(`contrast of the ${theme} theme`, () => {
    const color = tokens(selector)
    const block = css.slice(css.indexOf(`\n${selector} {`))
    const low: string[] = []
    const check = (text: string, surface: string, least: number, value = color[text]) => {
      expect(value && color[surface], `${text} on ${surface}`).toBeTruthy()
      const ratio = contrast(value, color[surface])
      if (ratio < least) low.push(`${text} on ${surface}: ${ratio.toFixed(2)}`)
    }
    for (const [surface, texts] of Object.entries(TEXT)) for (const text of texts) check(text, surface, 4.5)
    for (const surface of ['canvas', 'well']) for (const square of SQUARES) check(square, surface, 3)
    // Glass over the strongest things of a page: a green button, and blurred text (#733).
    const glass: [string, string, number, string[]][] = [['menu', 'well', opacity('\\.nx-glass'), TEXT.well], ['bar', 'canvas', opacity('\\.nx-bar'), TEXT.canvas]]
    for (const [name, surface, share, texts] of glass) {
      expect(share, name).toBeGreaterThan(0.5)
      for (const behind of [color.brand, through(color.fg, color.canvas, 0.4)]) {
        color[name] = through(color[surface], behind, share)
        for (const text of texts) check(text, name, 4.5)
      }
    }
    // The form of the sign-in over the darkest trees by day, and over the sun by night.
    color.door = through(color.well, theme === 'light' ? '#204e38' : '#e2efd2', Number(/--nx-door-tint: (\d+)%/.exec(block)![1]) / 100)
    for (const text of TEXT.well) check(text, 'door', 4.5)
    // The light at its strongest point. The words of the canvas there are these two (#733).
    for (const level of ['ok', 'warn', 'urgent']) {
      const [r, g, b, part] = new RegExp(`--nx-light-${level}: rgb\\((\\d+) (\\d+) (\\d+) / (\\d+)%\\)`).exec(block)!.slice(1).map(Number)
      const hex = '#' + [r, g, b].map((value) => value.toString(16).padStart(2, '0')).join('')
      color[`light ${level}`] = through(hex, color.canvas, part / 100)
      for (const text of ['fg', 'fg-dim']) check(text, `light ${level}`, 4.5)
    }
    check('white', 'brand', 4.5, '#ffffff')
    check('white', 'brand-hover', 3, '#ffffff')
    expect(low).toEqual([])
  })
}
