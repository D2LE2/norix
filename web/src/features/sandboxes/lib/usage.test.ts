import assert from 'node:assert/strict'
import { test } from 'node:test'
import { duration, usageCsv } from './usage.ts'

test('minutes until there is an hour', () => {
  assert.equal(duration('en', 90), '1.5 min')
  assert.equal(duration('es', 44_640), '12,4 h')
})

test('a name cannot be a formula, nor break the file', () => {
  assert.equal(usageCsv([['=1+1', 'a "b", c', 1.23456], ['x', 'y', 2]]), '"\'=1+1","a ""b"", c",1.235\r\n"x","y",2\r\n')
})
