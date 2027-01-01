import assert from 'node:assert/strict'
import { test } from 'node:test'
import { above, eventText, inside, lines, nameOf, parseSecrets, templateName, timeLeft } from './sandbox.ts'

const now = 1_800_000_000_000
const left = (seconds: number) => timeLeft(BigInt(now / 1000 + seconds), now)

test('the time left uses the biggest unit that fits', () => {
  assert.deepEqual(left(-5), { key: 'sandboxes.leftNow2', n: 0 })
  assert.deepEqual(left(20), { key: 'sandboxes.left', n: 1 })
  assert.deepEqual(left(41 * 60 - 10), { key: 'sandboxes.left', n: 41 })
  assert.deepEqual(left(86_400), { key: 'sandboxes.leftHours2', n: 24 })
  assert.deepEqual(left(7 * 86_400), { key: 'sandboxes.leftDays2', n: 7 })
})

const t = (key: string, values?: Record<string, string | number>) => [key, ...Object.values(values ?? {})].join(' ')

test('a template of the CLI that has no name of its own is an empty one, and one of yours has its name', () => {
  assert.equal(templateName(t, 'python'), 'sandboxes.python')
  assert.equal(templateName(t, 'container'), 'sandboxes.blank')
  assert.equal(templateName(t, 'tools@2'), 'tools@2')
})

test('what happened, in words', () => {
  const say = (kind: string, detail = '') => eventText(t, (cause) => `<${String(cause)}>`, { kind, detail })
  assert.equal(say('command', 'python: exit 0'), 'sandboxes.activity.ran python')
  assert.equal(say('command', 'a: b: exit 3'), 'sandboxes.activity.ranCode a: b 3')
  assert.equal(say('command', 'sleep: it reached its limit of time'), 'sandboxes.activity.ranLong sleep')
  assert.equal(say('signal', 'scan: it tried 400 different destinations in a minute'), 'sandboxes.activity.scan')
  assert.equal(say('signal', 'new: something'), 'new: something')
  assert.equal(say('paused'), 'sandboxes.state.paused')
  assert.equal(say('pausing', 'nobody used it'), 'sandboxes.state.pausing: sandboxes.activity.idle')
  assert.equal(say('failed', 'it wrote more than its disk'), 'sandboxes.state.failed: <it wrote more than its disk>')
  assert.equal(say('other'), 'other')
})

test('what a person writes in several lines', () => {
  assert.deepEqual(lines(' pypi.org:443\n\nfiles.example.com, a.org '), ['pypi.org:443', 'files.example.com', 'a.org'])
  assert.deepEqual(parseSecrets('A=1\n B = x=y \n'), { A: '1', B: 'x=y' })
  assert.equal(parseSecrets('only a name'), null)
})

test('the folders never go above /', () => {
  assert.equal(above('/root'), '/')
  assert.equal(above('/'), '/')
  assert.equal(above('/root/work'), '/root')
  assert.equal(inside('/', 'a'), '/a')
  assert.equal(inside('/root', 'a b'), '/root/a b')
  assert.equal(nameOf('/root/a b'), 'a b')
})
