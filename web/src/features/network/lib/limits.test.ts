import assert from 'node:assert/strict'
import test from 'node:test'
import { limitState, readAddresses } from './limits.ts'

test('reads addresses from lines, spaces and commas', () => {
  assert.deepEqual(readAddresses(' 1.1.1.1\n10.0.0.0/8, 2001:db8::/32 '), { list: ['1.1.1.1', '10.0.0.0/8', '2001:db8::/32'], bad: undefined })
})

test('finds what is not an address', () => {
  for (const bad of ['api.example.com', '1.1.1', '1.1.1.300', '1.1.1.1/33']) assert.equal(readAddresses(`1.1.1.1 ${bad}`).bad, bad)
})

test('never shows a limit as applied before the node confirms it', () => {
  assert.equal(limitState('active')?.tone, 'ok')
  for (const state of ['applying', 'failed', 'old_agent', 'not_running']) assert.notEqual(limitState(state)?.tone, 'ok')
  assert.equal(limitState('off'), null)
})
