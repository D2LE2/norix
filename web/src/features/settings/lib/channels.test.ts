import assert from 'node:assert/strict'
import { test } from 'node:test'
import { EVENTS, EVERYTHING, FAILURES, whenOf } from './channels.ts'

test('the events of a channel are one of three answers, in any order', () => {
  assert.equal(whenOf([...FAILURES].reverse()), 'failures')
  assert.equal(whenOf([...EVERYTHING].reverse()), 'everything')
  assert.equal(whenOf(['deploy.failed']), 'some')
  assert.equal(whenOf(['deploy.failed', 'node.down', 'deploy.succeeded']), 'some')
})

test('everything has every event, but not each change of a sandbox: that is for a program, and a person has to choose it', () => {
  const events = EVENTS.map((event) => event.value)
  assert.ok(events.includes('sandbox.changed'))
  assert.deepEqual([...EVERYTHING].sort(), events.filter((event) => event !== 'sandbox.changed').sort())
})
