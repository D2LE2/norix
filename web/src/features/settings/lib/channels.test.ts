import assert from 'node:assert/strict'
import { test } from 'node:test'
import { EVENTS, EVERYTHING, FAILURES, whenOf } from './channels.ts'

test('the events of a channel are one of three answers, in any order', () => {
  assert.equal(whenOf([...FAILURES].reverse()), 'failures')
  assert.equal(whenOf([...EVERYTHING].reverse()), 'everything')
  assert.equal(whenOf(['deploy.failed']), 'some')
  assert.equal(whenOf(['deploy.failed', 'node.down', 'deploy.succeeded']), 'some')
})

test('everything has every event', () => {
  assert.deepEqual([...EVERYTHING].sort(), EVENTS.map((event) => event.value).sort())
})
