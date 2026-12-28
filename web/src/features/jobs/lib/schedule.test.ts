import assert from 'node:assert/strict'
import { test } from 'node:test'
import { readSchedule, writeSchedule } from './schedule.ts'

test('a schedule is the same after the form', () => {
  for (const [cron, every] of [['*/15 * * * *', 'quarter'], ['0 * * * *', 'hour'], ['30 4 * * *', 'day'], ['5 23 * * 0', 'week'], ['0 0 1 * *', 'other']]) {
    const schedule = readSchedule(cron)
    assert.equal(schedule.every, every)
    assert.equal(writeSchedule(schedule), cron)
  }
  assert.equal(readSchedule('0 3 * * 7').day, '0')
})

test('a new job is every day, and without an hour there is no schedule', () => {
  assert.equal(writeSchedule(readSchedule('')), '0 3 * * *')
  assert.equal(writeSchedule({ ...readSchedule(''), time: '' }), '')
})
