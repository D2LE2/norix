import assert from 'node:assert/strict'
import { test } from 'node:test'
import { templateLabel, timeLeft } from './sandbox.ts'

const now = 1_800_000_000_000
const left = (seconds: number) => timeLeft(BigInt(now / 1000 + seconds), now)

test('the time left uses the biggest unit that fits', () => {
  assert.deepEqual(left(-5), { key: 'sandboxes.leftNow', n: 0 })
  assert.deepEqual(left(20), { key: 'sandboxes.leftMinute', n: 1 })
  assert.deepEqual(left(41 * 60 - 10), { key: 'sandboxes.leftMinutes', n: 41 })
  assert.deepEqual(left(3600), { key: 'sandboxes.leftMinutes', n: 60 })
  assert.deepEqual(left(86_400), { key: 'sandboxes.leftHours', n: 24 })
  assert.deepEqual(left(7 * 86_400), { key: 'sandboxes.leftDays', n: 7 })
})

test('a template of the CLI that has no name of its own is an empty one', () => {
  assert.equal(templateLabel('python'), 'sandboxes.python')
  assert.equal(templateLabel('container'), 'sandboxes.blank')
})
