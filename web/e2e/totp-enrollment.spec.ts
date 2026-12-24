import { createHmac } from 'node:crypto'
import { expect, test } from '@playwright/test'

// Needs a user without an authenticator in an organization with mandatory_2fa = true (#504).
const email = process.env.NORIX_E2E_2FA_EMAIL
const password = process.env.NORIX_E2E_2FA_PASSWORD ?? ''

function totp(secret: string) {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'
  const bits = [...secret].map((c) => alphabet.indexOf(c).toString(2).padStart(5, '0')).join('')
  const key = Buffer.from((bits.match(/.{8}/g) ?? []).map((byte) => parseInt(byte, 2)))
  const counter = Buffer.alloc(8)
  counter.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30_000)))
  const hash = createHmac('sha1', key).update(counter).digest()
  const offset = hash[19] & 15
  return String((hash.readUInt32BE(offset) & 0x7fffffff) % 1_000_000).padStart(6, '0')
}

test('a user who must have 2FA sets it up while signing in', async ({ page }) => {
  test.skip(!email, 'NORIX_E2E_2FA_EMAIL required')
  await page.goto('/login')
  await page.locator('#login-email').fill(email!)
  await page.locator('#login-password').fill(password)
  await page.locator('button[type=submit]').click()

  const secret = (await page.locator('form code').innerText()).trim()
  expect(await page.evaluate(() => localStorage.getItem('norix_session_token'))).toBeNull()

  await page.locator('#login-totp').fill('12345')
  await page.locator('button[type=submit]').click()
  await expect(page.getByText('invalid verification code')).toBeVisible()
  await expect(page.locator('form code')).toHaveText(secret)

  await page.locator('#login-totp').fill(totp(secret))
  await page.locator('button[type=submit]').click()
  await expect(page.locator('#login-email')).toHaveCount(0)
})
