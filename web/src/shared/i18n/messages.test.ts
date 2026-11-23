import { formatMessage, localizeApiError, messages, type MessageKey } from './messages'

/** Lightweight asserts runnable via `npx tsx` or Vitest if added later. */
function assert(cond: unknown, msg: string) {
  if (!cond) throw new Error(msg)
}

assert(formatMessage('es', 'auth.signIn') === 'Iniciar sesión', 'es sign-in')
assert(formatMessage('en', 'nav.nodesOnline', { online: 1, total: 2 }) === '1/2 nodes online', 'vars')
assert(
  localizeApiError('es', 'unschedulable: microvm_required but no node with KVM').includes('nodo'),
  'unschedulable es',
)

const enKeys = Object.keys(messages.en) as MessageKey[]
const esKeys = Object.keys(messages.es) as MessageKey[]
assert(enKeys.length === esKeys.length, 'locale key count')
for (const key of enKeys) {
  assert(key in messages.es, `missing es key: ${key}`)
}

console.log('i18n messages.test.ts ok')
