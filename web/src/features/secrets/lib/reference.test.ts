import { parseReference, showReference, writeReference } from './reference'

function assert(cond: unknown, msg: string) {
  if (!cond) throw new Error(msg)
}

const whole = { store: 'vault', path: 'kv/app', key: 'DB_PASSWORD' }
assert(writeReference(whole) === '${secret:vault:kv/app#DB_PASSWORD}', 'write')
assert(JSON.stringify(parseReference(writeReference(whole))) === JSON.stringify(whole), 'read')
assert(showReference(whole) === 'vault · kv/app · DB_PASSWORD', 'show')
assert(writeReference({ store: 'aws', path: 'prod/db', key: '' }) === '${secret:aws:prod/db}', 'without a key')
for (const other of ['x${secret:vault:kv/app#A}', '${secret:vault:kv/app#A}${secret:vault:kv/app#B}', '${secret:Vault:kv/app#A}', '********', '']) assert(parseReference(other) === null, other)

console.log('reference.test.ts ok')
