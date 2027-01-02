import { es } from './es'
import './idle'
import './usage'
import './map'
import './domain-proof'
import './requests'
import './outside'
import './sandboxes'
import { formatMessage, loadMessages, localizeApiError, messages, type MessageKey } from './messages'

await loadMessages('es')

/** `bun test src` runs it. */
function assert(cond: unknown, msg: string) {
  if (!cond) throw new Error(msg)
}

assert(formatMessage('es', 'auth.signIn') === 'Entrar', 'es sign-in')
assert(formatMessage('en', 'shell.nodesUp', { online: 1, total: 2 }) === '1 of 2', 'vars')
assert(
  localizeApiError('es', 'unschedulable: microvm_required but no node with KVM').includes('nodo'),
  'unschedulable es',
)

const enKeys = Object.keys(messages.en) as MessageKey[]
const esKeys = Object.keys(es) as MessageKey[]
assert(enKeys.length === esKeys.length, 'locale key count')
for (const key of enKeys) {
  assert(key in es, `missing es key: ${key}`)
}

console.log('i18n messages.test.ts ok')
