import type { LogDrain, LogDrainNode } from '../../../gen/v1/metrics_pb'
import type { MessageKey, TFn } from '../../../shared/i18n'
import { MIB, size } from '../../../shared/lib/size'
import type { StatusTone } from '../../../shared/ui/StatusBadge'
import type { Place } from '../services/outside-api'

export const DATA = ['logs', 'metrics', 'traces', 'sandboxes', 'sandboxTraces'] as const

/** The nodes send something, and not only the apps. */
export const fromNodes = (drain: LogDrain) => drain.logs || drain.metrics || drain.sandboxes || drain.sandboxTraces

export const failingNodes = (drain: LogDrain) => (drain.enabled ? drain.nodes.filter((node) => node.lastError) : [])

export function drainState(drain: LogDrain): { tone: StatusTone; label: MessageKey } {
  if (!drain.enabled) return { tone: 'idle', label: 'outside.state.stopped' }
  if (failingNodes(drain).length) return { tone: 'err', label: 'drains.state.failed' }
  if (!fromNodes(drain)) return { tone: 'idle', label: 'drains.state.traces' }
  return drain.nodes.some((node) => node.sent > 0n) ? { tone: 'ok', label: 'drains.state.ok' } : { tone: 'idle', label: 'drains.state.nothing' }
}

export const waitingBytes = (nodes: LogDrainNode[]) => nodes.reduce((sum, node) => sum + Number(node.waitingBytes), 0)

export const waitingSize = (t: TFn, locale: string, bytes: number) => (bytes < MIB ? t('drains.lessThanOne') : size(locale, bytes / MIB))

/** Why it does not arrive, and what waits. */
export function drainReason(t: TFn, locale: string, apiError: (cause: unknown) => string, node: LogDrainNode) {
  const reason = apiError(node.lastError)
  return node.waitingBytes > 0n ? `${reason} ${t('drains.waits', { size: waitingSize(t, locale, Number(node.waitingBytes)), node: node.nodeName })}` : reason
}

/** The name of what a destination receives. */
export function drainScope(t: TFn, drain: LogDrain, places: Place[]) {
  if (!drain.projectId) return t('drains.all')
  const place = places.find((item) => item.projectId === drain.projectId)
  if (!drain.workloadId) return place ? t('drains.ofProject', { name: place.projectName }) : t('drains.gone')
  return place?.apps.find((app) => app.id === drain.workloadId)?.name ?? t('drains.gone')
}
