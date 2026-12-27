import type { MessageKey } from '../../../shared/i18n'

/** What a sandbox starts with. The values are the ones of the API and the CLI. */
export const TEMPLATES = [
  { value: 'blank', label: 'sandboxes.blank' },
  { value: 'python', label: 'sandboxes.python' },
  { value: 'node', label: 'sandboxes.node' },
  { value: 'go', label: 'sandboxes.go' },
] as const satisfies ReadonlyArray<{ value: string; label: MessageKey }>

export const DURATIONS = [
  { value: '600', label: 'sandboxes.for10m' },
  { value: '3600', label: 'sandboxes.for1h' },
  { value: '86400', label: 'sandboxes.for1d' },
] as const satisfies ReadonlyArray<{ value: string; label: MessageKey }>

export function templateLabel(template: string): MessageKey {
  return TEMPLATES.find((item) => item.value === template)?.label ?? 'sandboxes.blank'
}

/** Time left in the biggest unit that fits, rounded up: never “0 minutes” while it still runs. */
export function timeLeft(expiresAt: bigint, now = Date.now()): { key: MessageKey; n: number } {
  const minutes = Math.ceil((Number(expiresAt) * 1000 - now) / 60_000)
  if (minutes <= 0) return { key: 'sandboxes.leftNow', n: 0 }
  if (minutes === 1) return { key: 'sandboxes.leftMinute', n: 1 }
  if (minutes < 120) return { key: 'sandboxes.leftMinutes', n: minutes }
  const hours = Math.round(minutes / 60)
  if (hours < 48) return { key: 'sandboxes.leftHours', n: hours }
  return { key: 'sandboxes.leftDays', n: Math.round(hours / 24) }
}

/** A first command that works in each one. */
export const EXAMPLES: Record<string, string> = {
  blank: 'echo hello',
  python: 'python -c "print(1 + 1)"',
  node: 'node -e "console.log(1 + 1)"',
  go: 'go version',
}
