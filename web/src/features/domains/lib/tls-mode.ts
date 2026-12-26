import type { MessageKey } from '../../../shared/i18n'

/** Who gives the certificate, in words. The API says auto, acme or internal. */
export function tlsModeLabel(mode: string): MessageKey {
  return mode === 'acme' ? 'domains.tls.acme' : mode === 'internal' ? 'domains.tls.internal' : 'domains.tls.auto'
}
