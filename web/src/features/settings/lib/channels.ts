import type { MessageKey } from '../../../shared/i18n'

export const KINDS = [
  { value: 'slack', label: 'notify.kind.slack', field: 'notify.link', help: 'notify.help.slack', example: 'https://hooks.slack.com/services/…' },
  { value: 'discord', label: 'notify.kind.discord', field: 'notify.link', help: 'notify.help.discord', example: 'https://discord.com/api/webhooks/…' },
  { value: 'telegram', label: 'notify.kind.telegram', field: 'notify.bot', help: 'notify.help.telegram', example: '123456:ABC-DEF…' },
  { value: 'email', label: 'notify.kind.email', field: 'notify.email', help: 'notify.help.email', example: 'team@example.com' },
  { value: 'webhook', label: 'notify.kind.webhook', field: 'notify.link', help: 'notify.help.webhook', example: 'https://example.com/norix' },
] as const satisfies ReadonlyArray<{ value: string; label: MessageKey; field: MessageKey; help: MessageKey; example: string }>

export const EVENTS = [
  { value: 'deploy.failed', label: 'notify.event.deployFail' },
  { value: 'node.down', label: 'notify.event.nodeDown' },
  { value: 'node.disk_low', label: 'notify.event.diskLow' },
  { value: 'backup.failed', label: 'notify.event.backupFail' },
  { value: 'export.late', label: 'notify.event.exportLate' },
  { value: 'replica.late', label: 'notify.event.replicaLate' },
  { value: 'job.failed', label: 'notify.event.jobFail' },
  { value: 'wake.failed', label: 'notify.event.wakeFail' },
  { value: 'sandbox.waits', label: 'notify.event.sandboxWaits' },
  { value: 'sandbox.changed', label: 'notify.event.sandboxChanged' },
  { value: 'deploy.succeeded', label: 'notify.event.deployOk' },
] as const satisfies ReadonlyArray<{ value: string; label: MessageKey }>

export const FAILURES = ['deploy.failed', 'node.down', 'backup.failed', 'job.failed', 'node.disk_low', 'export.late', 'replica.late', 'wake.failed']
export const EVERYTHING = [...FAILURES, 'sandbox.waits', 'deploy.succeeded']

export type When = 'failures' | 'everything' | 'some'

const same = (a: readonly string[], b: readonly string[]) => a.length === b.length && a.every((item) => b.includes(item))

/** The three answers of the form. */
export function whenOf(events: readonly string[]): When {
  if (same(events, FAILURES)) return 'failures'
  return same(events, EVERYTHING) ? 'everything' : 'some'
}
