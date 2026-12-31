import assert from 'node:assert/strict'
import { test } from 'node:test'
import { above, inside, lines, nameOf, parseSecrets, templateLabel, timeLeft } from './sandbox.ts'

const now = 1_800_000_000_000
const left = (seconds: number) => timeLeft(BigInt(now / 1000 + seconds), now)

test('the time left uses the biggest unit that fits', () => {
  assert.deepEqual(left(-5), { key: 'sandboxes.leftNow2', n: 0 })
  assert.deepEqual(left(20), { key: 'sandboxes.left', n: 1 })
  assert.deepEqual(left(41 * 60 - 10), { key: 'sandboxes.left', n: 41 })
  assert.deepEqual(left(86_400), { key: 'sandboxes.leftHours2', n: 24 })
  assert.deepEqual(left(7 * 86_400), { key: 'sandboxes.leftDays2', n: 7 })
})

test('a template of the CLI that has no name of its own is an empty one', () => {
  assert.equal(templateLabel('python'), 'sandboxes.python')
  assert.equal(templateLabel('container'), 'sandboxes.blank')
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
