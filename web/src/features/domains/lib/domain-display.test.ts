import { normalizeDomainStatus } from './domain-display'
import { cleanHostname } from './domain-state'

function assert(cond: unknown, msg: string) {
  if (!cond) throw new Error(msg)
}

assert(normalizeDomainStatus('') === 'pending', 'empty → pending')
assert(normalizeDomainStatus('ERROR') === 'failed', 'ERROR → failed (#234)')
assert(normalizeDomainStatus('weird') === 'unknown', 'unknown')
assert(cleanHostname(' https://Shop.example.com/cart?a=1 ') === 'shop.example.com', 'a pasted address')
assert(cleanHostname('a b') === '', 'not a name')

console.log('domain-display.test.ts ok')
