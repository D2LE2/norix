import type { MessageKey } from '../../../shared/i18n'
import type { StatusTone } from '../../../shared/ui/StatusBadge'

const STATES: Record<string, { tone: StatusTone; label: MessageKey }> = {
  active: { tone: 'ok', label: 'network.state.active' },
  applying: { tone: 'busy', label: 'network.state.applying' },
  not_running: { tone: 'idle', label: 'network.state.notRunning' },
  failed: { tone: 'err', label: 'network.state.failed' },
  old_agent: { tone: 'err', label: 'network.state.failed' },
}

/** What the node confirms, not what was asked. `null`: the app has no limit. */
export function limitState(state: string | undefined) {
  return STATES[state ?? ''] ?? null
}

const byte = '(25[0-5]|2[0-4]\\d|1?\\d?\\d)'
const V4 = new RegExp(`^${byte}(\\.${byte}){3}(/(3[0-2]|[12]?\\d))?$`)
const V6 = /^[\da-f:.]*:[\da-f:.]*(\/(12[0-8]|1[01]\d|\d?\d))?$/i

/** One address in each line, or separated by spaces or commas. `bad` is the first that is not valid. */
export function readAddresses(text: string) {
  const list = text.split(/[\s,]+/).filter(Boolean)
  return { list, bad: list.find((item) => !V4.test(item) && !V6.test(item)) }
}
