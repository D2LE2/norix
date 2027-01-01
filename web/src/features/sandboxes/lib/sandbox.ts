import { SandboxState, type Sandbox, type SandboxEvent } from '../../../gen/v1/sandbox_pb'
import type { MessageKey, TFn } from '../../../shared/i18n'
import type { StatusTone } from '../../../shared/ui/StatusBadge'

/** What a sandbox starts with. The values are the ones of the API and the CLI. */
export const TEMPLATES = [
  { value: 'blank', label: 'sandboxes.blank' },
  { value: 'python', label: 'sandboxes.python' },
  { value: 'node', label: 'sandboxes.node' },
  { value: 'go', label: 'sandboxes.go' },
] as const satisfies ReadonlyArray<{ value: string; label: MessageKey }>

/** In seconds. The longest is the limit of the server. */
export const DURATIONS = ['600', '3600', '86400', '604800'] as const

const PLAIN = ['', 'alpine', 'container', 'default']

/** One of yours has only its name, such as tools@2. */
export function templateName(t: TFn, template: string): string {
  const known = TEMPLATES.find((item) => item.value === template)?.label ?? (PLAIN.includes(template) ? 'sandboxes.blank' : '')
  return known ? t(known) : template
}

/** Why its programs cannot be in a copy, or nothing. The server says the same. */
export function onlyFiles(sandbox: Sandbox): MessageKey | '' {
  if (sandbox.tier !== 'microvm') return 'sandboxes.why.microvm'
  if (sandbox.secretNames.length || sandbox.identityAudience) return 'sandboxes.why.secrets'
  if (sandbox.volumes.length) return 'sandboxes.why.volume'
  return sandbox.state === SandboxState.RUNNING ? '' : 'sandboxes.why.running'
}

const SIGNALS = ['connections', 'bandwidth', 'scan', 'mining']

/** What an event of a sandbox says (control-plane/internal/db/sandbox_activity.go). */
export function eventText(t: TFn, apiError: (cause: unknown) => string, { kind, detail }: Pick<SandboxEvent, 'kind' | 'detail'>): string {
  if (kind === 'command') {
    const [, program = detail, code] = /^(.*): (?:exit (-?\d+)|.*)$/.exec(detail) ?? []
    return code === '0' ? t('sandboxes.activity.ran', { program }) : code ? t('sandboxes.activity.ranCode', { program, code }) : t('sandboxes.activity.ranLong', { program })
  }
  if (kind === 'signal') {
    const signal = detail.split(':')[0]
    return SIGNALS.includes(signal) ? t(`sandboxes.activity.${signal}` as MessageKey) : detail
  }
  const state = SandboxState[kind.toUpperCase() as keyof typeof SandboxState]
  const text = state ? t(stateOf(state).label) : kind
  if (!detail) return text
  const why = detail === 'nobody used it' ? t('sandboxes.activity.idle') : detail.startsWith('it went over the limits') ? t('sandboxes.activity.limits') : apiError(detail)
  return `${text}: ${why}`
}

/** Time left in the biggest unit that fits, rounded up: never “0 minutes” while it still runs. */
export function timeLeft(expiresAt: bigint, now = Date.now()): { key: MessageKey; n: number } {
  const minutes = Math.ceil((Number(expiresAt) * 1000 - now) / 60_000)
  if (minutes <= 0) return { key: 'sandboxes.leftNow2', n: 0 }
  if (minutes < 120) return { key: 'sandboxes.left', n: minutes }
  const hours = Math.round(minutes / 60)
  if (hours < 48) return { key: 'sandboxes.leftHours2', n: hours }
  return { key: 'sandboxes.leftDays2', n: Math.round(hours / 24) }
}

/** A first command that works in each one. */
export const EXAMPLES: Record<string, string> = {
  blank: 'echo hello',
  python: 'python -c "print(1 + 1)"',
  node: 'node -e "console.log(1 + 1)"',
  go: 'go version',
}

export function stateOf(state: SandboxState): { tone: StatusTone; label: MessageKey } {
  switch (state) {
    case SandboxState.RUNNING: return { tone: 'ok', label: 'sandboxes.state.running' }
    case SandboxState.STOPPING: return { tone: 'busy', label: 'sandboxes.state.stopping' }
    case SandboxState.PAUSING: return { tone: 'busy', label: 'sandboxes.state.pausing' }
    case SandboxState.PAUSED: return { tone: 'idle', label: 'sandboxes.state.paused' }
    case SandboxState.STOPPED: return { tone: 'idle', label: 'sandboxes.state.stopped' }
    case SandboxState.FAILED: return { tone: 'err', label: 'sandboxes.state.failed' }
    default: return { tone: 'busy', label: 'sandboxes.state.creating' }
  }
}

export const lines = (text: string) => text.split(/[\n,]/).map((line) => line.trim()).filter(Boolean)

/** NAME=value in each line. `null`: one of them is something else. */
export function parseSecrets(text: string): Record<string, string> | null {
  const found: Record<string, string> = {}
  for (const line of text.split('\n').map((item) => item.trim()).filter(Boolean)) {
    const at = line.indexOf('=')
    if (at < 1 || at === line.length - 1) return null
    found[line.slice(0, at).trim()] = line.slice(at + 1).trim()
  }
  return found
}

/** The folder above, and never outside of /. */
export const above = (path: string) => path.replace(/\/[^/]*$/, '') || '/'
export const inside = (folder: string, name: string) => `${folder === '/' ? '' : folder}/${name}`
export const nameOf = (path: string) => path.slice(path.lastIndexOf('/') + 1)
