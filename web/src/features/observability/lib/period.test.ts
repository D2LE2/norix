import assert from 'node:assert/strict'
import { test } from 'node:test'
import { dataStart, gaps, moment, readPeriod } from './period.ts'

test('a period that does not exist is the last hour', () => {
  assert.deepEqual([null, 'day', 'week', 'year'].map(readPeriod), ['hour', 'day', 'week', 'hour'])
})

test('a gap goes from the end of a point to the next one', () => {
  const quarter = 900
  assert.deepEqual(gaps([0, 1, 2, 6, 7].map((n) => ({ at: n * quarter })), quarter), [{ from: 3 * quarter, to: 6 * quarter }])
  assert.deepEqual(gaps([{ at: 0 }, { at: 120 }], 60), [])
})

test('the page says where the data starts only when it is later', () => {
  assert.equal(dataStart([{ points: [] }, { points: [{ at: 9000 }, { at: 9900 }] }], 0, 900), 9000)
  assert.equal(dataStart([{ points: [{ at: 900 }] }], 0, 900), undefined)
  assert.equal(dataStart([{ points: [] }], 0, 900), undefined)
})

test('each moment has the day that it needs', () => {
  const at = (day: number, hour: number) => new Date(2027, 0, day, hour).getTime() / 1000
  const say = (seconds: number, period: 'hour' | 'day' | 'week') => moment(seconds, at(6, 18), period, 'es', (time) => `ayer, ${time}`)
  assert.equal(say(at(6, 9), 'day'), '09:00')
  assert.equal(say(at(5, 21), 'day'), 'ayer, 21:00')
  assert.equal(say(at(5, 10), 'week'), 'martes, 10:00')
  assert.equal(say(at(6, 10), 'week'), '10:00')
})

test('the hours are right also when the clock changes', () => {
  const zone = process.env.TZ
  process.env.TZ = 'Europe/Madrid'
  try {
    // On 25 October 2026, at 03:00, it is 02:00 again there.
    const now = Date.UTC(2026, 9, 25, 9) / 1000
    const say = (seconds: number, period: 'day' | 'week') => moment(seconds, now, period, 'es', (time) => `ayer, ${time}`)
    assert.equal(say(now, 'day'), '10:00')
    assert.equal(say(now - 86_400, 'day'), 'ayer, 11:00')
    assert.equal(say(Date.UTC(2026, 9, 25, 0, 30) / 1000, 'day'), '02:30')
    assert.equal(say(Date.UTC(2026, 9, 25, 1, 30) / 1000, 'day'), '02:30')
  } finally {
    if (zone === undefined) delete process.env.TZ
    else process.env.TZ = zone
  }
})
