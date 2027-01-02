import assert from 'node:assert/strict'
import { test } from 'node:test'
import { nearestPoint, sparkLines } from './spark.ts'

const now = 10_000
const from = now - 3600

test('the box is the time that was asked, and the scale is the maximum', () => {
  const { placed } = sparkLines([{ at: now - 7200, value: 9 }, { at: now - 1800, value: 25 }, { at: now, value: 200 }], 100, from, now)
  assert.deepEqual(placed.map(({ x, y }) => [x, y]), [[50, 75], [100, 0]])
})

test('a time without reports is a gap, not a line', () => {
  const at = [0, 60, 120, 900, 960].map((seconds) => ({ at: now - 1000 + seconds, value: 1 }))
  assert.deepEqual(sparkLines(at, 100, from, now).lines.map((line) => line.length), [3, 2])
  assert.equal(sparkLines(at, 100, from, now, 900).lines.length, 1)
})

test('without a maximum the line stays at the bottom', () => {
  assert.equal(sparkLines([{ at: now, value: 5 }], 0, from, now).placed[0].y, 100)
})

test('the nearest point', () => {
  assert.equal(nearestPoint([{ x: 0 }, { x: 40 }, { x: 100 }], 65), 1)
  assert.equal(nearestPoint([], 65), -1)
})
