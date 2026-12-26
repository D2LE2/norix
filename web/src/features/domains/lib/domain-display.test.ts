import {
  domainEndpointHint,
  domainNodeWithoutProxy,
  domainStatusLabel,
  domainStatusVariant,
  domainTlsPhase,
  isDomainInProgress,
  isDomainTerminal,
  normalizeDomainStatus,
} from './domain-display'

function assert(cond: unknown, msg: string) {
  if (!cond) throw new Error(msg)
}

assert(normalizeDomainStatus('') === 'pending', 'empty → pending')
assert(normalizeDomainStatus(null) === 'pending', 'null → pending')
assert(normalizeDomainStatus('error') === 'failed', 'error → failed (#234)')
assert(normalizeDomainStatus('ERROR') === 'failed', 'ERROR → failed')
assert(normalizeDomainStatus('Failed') === 'failed', 'Failed → failed')
assert(normalizeDomainStatus('provisioning') === 'provisioning', 'provisioning')
assert(normalizeDomainStatus('weird') === 'unknown', 'unknown')

assert(domainStatusLabel('error') === 'failed', 'label normalizes error')
assert(domainStatusVariant('error') === 'destructive', 'error badge destructive')
assert(domainStatusVariant('pending') === 'secondary', 'pending badge')
assert(domainStatusVariant('active') === 'default', 'active badge')

assert(isDomainInProgress('pending'), 'pending in progress')
assert(isDomainInProgress('provisioning'), 'provisioning in progress')
assert(!isDomainInProgress('active'), 'active not in progress')
assert(isDomainTerminal('failed'), 'failed terminal')
assert(isDomainTerminal('error'), 'error terminal via normalize')

assert(domainTlsPhase('pending', 'acme') === 'queued', 'pending phase queued')
assert(domainTlsPhase('provisioning', 'acme') === 'tls', 'acme provisioning → tls')
assert(domainTlsPhase('provisioning', 'internal') === 'edge', 'internal → edge')
assert(domainTlsPhase('active', 'acme') === 'active', 'active phase')
assert(domainTlsPhase('failed', '') === 'failed', 'failed phase')

assert(domainEndpointHint('active', '', 'app.localhost') === 'app.localhost', 'active endpoint')
assert(domainEndpointHint('pending', 'old', 'x') === 'pending', 'pending ignores stale error')
assert(domainEndpointHint('failed', 'caddy down', 'x') === 'caddy down', 'failed shows error')
assert(domainNodeWithoutProxy('no proxy on server nodo-2') === 'nodo-2', 'names the server without a proxy')
assert(domainNodeWithoutProxy('health check failed') === '', 'other errors stay as they are')
assert(domainEndpointHint('error', 'boom', 'x') === 'boom', 'error status shows lastError')

console.log('domain-display.test.ts ok')
