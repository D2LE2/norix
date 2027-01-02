import type { MessageKey } from '../../../shared/i18n'
import type { StatusTone } from '../../../shared/ui/StatusBadge'
import type { DomainPage } from '../services/domain-page-api'
import { normalizeDomainStatus } from './domain-display'

/** The state of a domain in one word: the first thing that has to be done. */
export function domainState(domain: DomainPage): { tone: StatusTone; label: MessageKey } {
  const status = normalizeDomainStatus(domain.status)
  if (status === 'deleting') return { tone: 'busy', label: 'ui.status.deleting' }
  if (domain.proof) return { tone: 'warn', label: 'proof.state' }
  if (domain.no_proxy) return { tone: 'err', label: 'domains.state.noProxy' }
  if (domain.dns === 'missing') return { tone: 'warn', label: 'domains.state.noDns' }
  if (status === 'failed') return { tone: 'err', label: 'domains.state.failed' }
  // A proxy such as Cloudflare also points to another place, and there the certificate is right.
  if (domain.dns === 'other' && domain.certificate !== 'ok') return { tone: 'warn', label: 'domains.state.otherDns' }
  if (domain.certificate === 'closed') return { tone: 'err', label: 'domains.state.closed' }
  if (status !== 'active' || domain.certificate === 'waiting') return { tone: 'busy', label: 'domains.state.preparing' }
  return { tone: 'ok', label: 'domains.state.ok' }
}

/**
 * What a person writes or pastes, as the name of a domain: without https:// and what goes after it,
 * and in the form of the DNS when it has letters such as ñ. Empty when it is not a name.
 */
export function cleanHostname(value: string): string {
  const text = value.trim()
  if (!text) return ''
  try {
    const name = new URL(/^[a-z]+:\/\//i.test(text) ? text : `https://${text}`).hostname.replace(/\.$/, '')
    // Some browsers accept a space and write it as %20.
    return /^[a-z0-9*_.-]+$/.test(name) ? name : ''
  } catch {
    return ''
  }
}
