/** Shared domain route status helpers — list and detail must agree. */

export type DomainBadgeVariant = 'default' | 'secondary' | 'outline' | 'destructive'

/** Canonical lifecycle statuses for domain_routes. */
export type DomainStatus =
  | 'pending'
  | 'provisioning'
  | 'active'
  | 'failed'
  | 'deleting'
  | 'unknown'

/**
 * Normalize API status for badges and metrics.
 * Backend uses `failed`; older/UI paths sometimes say `error` — treat as failed
 * so list and detail never disagree (issue #234).
 */
export function normalizeDomainStatus(status: string | undefined | null): DomainStatus {
  const key = (status || '').trim().toLowerCase()
  if (!key) return 'pending'
  if (key === 'error') return 'failed'
  if (
    key === 'pending' ||
    key === 'provisioning' ||
    key === 'active' ||
    key === 'failed' ||
    key === 'deleting'
  ) {
    return key
  }
  return 'unknown'
}

export function domainStatusVariant(status: string | undefined | null): DomainBadgeVariant {
  const key = normalizeDomainStatus(status)
  if (key === 'active') return 'default'
  if (key === 'failed') return 'destructive'
  if (key === 'pending' || key === 'provisioning' || key === 'deleting') return 'secondary'
  return 'outline'
}

/** Human badge label — always the normalized status string. */
export function domainStatusLabel(status: string | undefined | null): string {
  return normalizeDomainStatus(status)
}

export function isDomainInProgress(status: string | undefined | null): boolean {
  const key = normalizeDomainStatus(status)
  return key === 'pending' || key === 'provisioning' || key === 'deleting'
}

export function isDomainTerminal(status: string | undefined | null): boolean {
  const key = normalizeDomainStatus(status)
  return key === 'active' || key === 'failed'
}

/**
 * TLS / edge phase for in-progress UX (not a separate API field — derived from status + tlsMode).
 */
export type DomainTlsPhase = 'queued' | 'edge' | 'tls' | 'active' | 'failed' | 'deleting'

export function domainTlsPhase(
  status: string | undefined | null,
  tlsMode: string | undefined | null,
): DomainTlsPhase {
  const key = normalizeDomainStatus(status)
  if (key === 'active') return 'active'
  if (key === 'failed') return 'failed'
  if (key === 'deleting') return 'deleting'
  if (key === 'pending') return 'queued'
  // provisioning: edge apply in flight; ACME waits on certificate after route upsert
  const mode = (tlsMode || '').trim().toLowerCase()
  if (mode === 'acme') return 'tls'
  return 'edge'
}

/** The server without a proxy that the error of a domain names (#593), or '' for any other error. */
export function domainNodeWithoutProxy(lastError: string | undefined | null): string {
  return /^no proxy on server (.+)$/.exec((lastError || '').trim())?.[1] ?? ''
}

export function domainEndpointHint(
  status: string | undefined | null,
  lastError: string | undefined | null,
  httpsHost: string,
): string {
  const key = normalizeDomainStatus(status)
  if (key === 'active') return httpsHost
  if (key === 'failed') return (lastError || '').trim() || 'failed'
  if (isDomainInProgress(key)) return domainStatusLabel(key)
  return (lastError || '').trim() || '—'
}
