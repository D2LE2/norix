import { expect, test, type Page } from '@playwright/test'
import { requireE2E, signedIn } from './helpers'

const GOOD = { ID: 'b1', Filename: 'norix-one.sql', SizeBytes: 2048, Status: 'completed', Message: '', CreatedBy: 'ana@example.com', CreatedAt: '2026-12-20T10:00:00Z' }
const BROKEN = { ...GOOD, ID: 'b2', Filename: 'norix-two.sql', SizeBytes: 0, Status: 'failed', Message: 'pg_dump failed: no space left on device', CreatedAt: '2026-12-19T10:00:00Z' }

test.describe('Backups of the panel (#306)', () => {
  test.beforeAll(() => {
    const skip = requireE2E()
    test.skip(!!skip, skip ?? undefined)
  })
  const open = async (page: Page, backups: object[]) => {
    await signedIn(page)
    await page.route(/\/api\/ops\/backups$/, (route) =>
      route.request().method() === 'POST' ? route.fulfill({ status: 400, json: { backup: BROKEN, error: BROKEN.Message } }) : route.fulfill({ json: { backups } }))
    await page.goto('/ops')
  }

  test('a failed backup says why, and only a good one can be used', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await open(page, [GOOD, BROKEN])
    const good = page.getByRole('row', { name: /Good/ })
    await expect(good).toContainText('2.0 KB')
    await expect(good).toContainText('ana@example.com')
    const broken = page.getByRole('row', { name: /Failed/ })
    await expect(broken).toContainText('There is no space left on the disk.')
    await expect(broken.getByRole('button')).toHaveCount(0)
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
    await page.route(/\/b1\/download$/, (route) => route.fulfill({ contentType: 'application/sql', body: 'SELECT 1;' }))
    const file = page.waitForEvent('download')
    await good.getByRole('button', { name: 'Download' }).click()
    expect((await file).suggestedFilename()).toBe('norix-one.sql')
  })

  test('restoring asks for the word, and an error stays in the dialog', async ({ page }) => {
    await open(page, [GOOD])
    let answer: { status: number; json: object } = { status: 400, json: { backup: GOOD, error: 'the file is broken' } }
    await page.route(/\/b1\/restore$/, (route) => route.fulfill(answer))
    await page.getByRole('row', { name: /Good/ }).getByRole('button', { name: 'Restore' }).click()
    const dialog = page.getByRole('alertdialog')
    await expect(dialog).toContainText('Remove what you changed in the panel later')
    const restore = dialog.getByRole('button', { name: 'Restore' })
    await expect(restore).toBeDisabled()
    await dialog.getByRole('textbox').fill('restore')
    await restore.click()
    await expect(dialog).toContainText('the file is broken')
    answer = { status: 200, json: { backup: { ...GOOD, Status: 'restored' } } }
    await restore.click()
    await expect(page.getByText('The panel is restored')).toBeVisible()
    await expect(dialog).toBeHidden()
  })

  test('without backups the page asks for the first one, and says why it failed', async ({ page }) => {
    await open(page, [])
    await expect(page.getByText('Create one before you update Norix.')).toBeVisible()
    await page.getByRole('button', { name: 'Create a backup' }).click()
    await expect(page.getByText('There is no space left on the disk.')).toBeVisible()
  })
})
