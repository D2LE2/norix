import type { AuditEvent } from '../../../gen/v1/audit_pb'
import { messages, type MessageKey, type TFn } from '../../../shared/i18n'

/** What somebody did, in words. An action without words here shows its code. */
export function auditText(t: TFn, event: AuditEvent) {
  const key = `audit.did.${event.action}` as MessageKey
  if (messages.en[key]) return t(key, { name: event.resourceName || t('audit.unnamed') })
  if (event.action.startsWith('assistant.')) return t('audit.assistant', { tool: event.action.slice('assistant.'.length).replaceAll('_', ' ') })
  return event.resourceName ? `${event.action} (${event.resourceName})` : event.action
}
