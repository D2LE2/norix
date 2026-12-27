import { defineConfig } from '@playwright/test'

/** Screenshots of every page (#601). They come from the image of Playwright, so run them with scripts/screens.sh. */
export default defineConfig({
  testDir: './screens',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  timeout: 60_000,
  reporter: [['list'], ['html', { open: 'never', outputFolder: 'screens-report' }]],
  snapshotPathTemplate: '{testDir}/images/{arg}{ext}',
  expect: { toHaveScreenshot: { animations: 'disabled', scale: 'css', threshold: 0.02, maxDiffPixels: 20 } },
  use: { baseURL: 'http://panel.test' },
})
