import type { Workload } from '../../../gen/v1/workload_pb'
import type { MessageKey, TFn } from '../../../shared/i18n'

/** What the panel offers. The API takes any time from a minute to a day. */
export const IDLE_TIMES = [300, 900, 1800, 3600, 14400]

/** An app that did not wake up with its last visit is not one whose deploy failed. */
export const notWaking = (app: Workload) => app.status === 'failed' && app.idle?.state === 'failed'

export const shownStatus = (app: Workload) => (notWaking(app) ? 'not_waking' : app.status || 'pending')

export function idleTime(t: TFn, seconds: number) {
  const [n, unit] = seconds % 3600 === 0 ? [seconds / 3600, 'hour'] : seconds % 60 === 0 ? [seconds / 60, 'minute'] : [seconds, 'second']
  return t(`idle.${unit}${n === 1 ? '' : 's'}` as MessageKey, { n })
}

/** Seconds since 1970 to what the dates of the panel take. */
export const at = (seconds: bigint) => (seconds > 0n ? new Date(Number(seconds) * 1000).toISOString() : undefined)
