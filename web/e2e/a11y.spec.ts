import { expect, test, type Locator, type Page } from '@playwright/test'
import { problems } from './looks'
import { openSample, PAGES } from './sample'

test.describe('On a phone and without a mouse (#320)', () => {
  test('every page fits in 375 px, and what can be pressed has a name and a size', async ({ page }) => {
    test.setTimeout(120_000)
    await page.setViewportSize({ width: 375, height: 812 })
    await openSample(page)
    for (const [name, path] of Object.entries(PAGES)) {
      await page.goto(path)
      await expect(page.getByRole('main').getByRole('heading').first(), name).toBeVisible()
      await expect(page.getByRole('main').locator('[aria-busy=true]'), name).toHaveCount(0)
      await page.locator('main details').evaluateAll((all) => all.forEach((item) => { (item as HTMLDetailsElement).open = true }))
      expect.soft(await problems(page), name).toEqual([])
    }
  })

  test('the strip of sections shows the one that is open', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await openSample(page)
    await page.goto(PAGES['app-settings'])
    await expect(page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: 'Settings' })).toBeInViewport({ ratio: 1 })
  })

  test('the section that is open stays in the middle when the font arrives late (#764)', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await page.route('**/*.woff2', async (route) => {
      await new Promise((done) => setTimeout(done, 500))
      await route.continue()
    })
    await openSample(page, { locale: 'es' })
    await page.goto(PAGES['project-variables'])
    const open = page.getByRole('navigation', { name: 'Secciones' }).locator('[aria-current]')
    await expect(open).toBeVisible()
    await page.evaluate(() => document.fonts.ready)
    await expect.poll(() => open.evaluate((item) => {
      const { left, right } = item.getBoundingClientRect()
      return Math.abs((left + right) / 2 - innerWidth / 2)
    })).toBeLessThan(2)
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

  test('an app is deployed, corrected and taken back only with the keyboard (#602)', async ({ page }) => {
    const reach = async (item: Locator) => {
      await expect(item).toBeVisible()
      for (let i = 0; i < 80 && !(await item.evaluate((node) => node === document.activeElement)); i++) await page.keyboard.press('Tab')
      await expect(item).toBeFocused()
    }
    const sent = (call: string) => page.waitForRequest(new RegExp(`WorkloadService/${call}$`)).then((request) => request.postDataJSON())
    await openSample(page)
    await page.route('**/v1.WorkloadService/CreateWorkload', (route) => route.fulfill({ json: { workload: { id: 'a2', projectId: 'p1', name: 'nginx' } } }))

    await page.goto(PAGES['new-resource'])
    await reach(page.getByPlaceholder(/Paste a GitHub link/))
    await page.keyboard.type('nginx:1.29')
    await page.keyboard.press('Enter')
    await expect(page.locator('#workload-image')).toHaveValue('nginx:1.29')
    await reach(page.getByRole('button', { name: 'Deploy', exact: true }))
    const deployed = sent('Deploy')
    await page.keyboard.press('Enter')
    await deployed

    // The page of the new app says why it failed, and the image is corrected there.
    const failure = page.getByRole('alert').filter({ hasText: 'manifest unknown' })
    await reach(failure.getByLabel('Image'))
    await page.keyboard.press('ControlOrMeta+A')
    await page.keyboard.type('nginx:1.30')
    await reach(failure.getByRole('button', { name: 'Correct and deploy' }))
    const corrected = sent('UpdateWorkload')
    await page.keyboard.press('Enter')
    expect((await corrected).workload.imageOrSource).toBe('nginx:1.30')

    await page.goto(PAGES['app-deployments'])
    await reach(page.getByRole('button', { name: 'Go back to this version' }).first())
    await page.keyboard.press('Enter')
    await reach(page.getByRole('alertdialog').getByRole('button', { name: 'Go back to this version' }))
    const back = sent('RollbackWorkload')
    await page.keyboard.press('Enter')
    expect(await back).toMatchObject({ workloadId: 'a1', releaseId: 'r1' })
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
