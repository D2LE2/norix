import assert from 'node:assert/strict'
import { test } from 'node:test'
import { bytes, cpuScale, databaseSizes, firstDatabaseSize, megabytes, memoryLow, nextSizes, percent } from './lib.ts'

test('the warning starts at 90 % of the limit, and only with a limit', () => {
  assert.equal(memoryLow(899, 1000), false)
  assert.equal(memoryLow(900, 1000), true)
  assert.equal(memoryLow(900, 0), false)
})

test('the top of the processor is near the line', () => {
  assert.deepEqual([0, 5, 5.1, 19, 50, 51, 100].map(cpuScale), [5, 5, 10, 25, 50, 100, 100])
})

test('the proposal is the next size', () => {
  assert.equal(nextSizes(768)[0], 1024)
  assert.equal(nextSizes(700)[0], 768)
  assert.deepEqual(nextSizes(65536), [131072])
})

test('the numbers are as people write them', () => {
  assert.equal(megabytes(1638.4, 'es'), '1,6 GB')
  assert.equal(bytes(706 * 1024 * 1024, 'en'), '706 MB')
  assert.equal(percent(0.42, 'en'), '0.4 %')
  assert.equal(percent(19.4, 'es'), '19 %')
})

test('the limit of a database leaves a margin', () => {
  const MB = 1 << 20
  assert.equal(firstDatabaseSize(0, 342 * MB), 512)
  assert.equal(firstDatabaseSize(0, 240 * MB), 512)
  assert.equal(firstDatabaseSize(0, 200 * MB), 256)
  assert.equal(firstDatabaseSize(512, 200 * MB), 768)
  assert.equal(firstDatabaseSize(0, 9000 * MB), 0)
  assert.ok(databaseSizes(700).includes(700))
})
