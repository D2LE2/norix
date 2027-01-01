import { cn } from 'cn'
import { useLocale, type MessageKey } from '../i18n'

export type StatusTone = 'ok' | 'warn' | 'err' | 'busy' | 'idle' | 'asleep'

const TONES: Record<string, StatusTone> = {
  running: 'ok',
  active: 'ok',
  online: 'ok',
  ready: 'ok',
  ok: 'ok',
  success: 'ok',
  succeeded: 'ok',
  healthy: 'ok',
  issued: 'ok',
  failed: 'err',
  error: 'err',
  offline: 'err',
  unready: 'err',
  unhealthy: 'err',
  crashed: 'err',
  deploying: 'busy',
  job_running: 'busy',
  building: 'busy',
  pending: 'busy',
  queued: 'busy',
  provisioning: 'busy',
  starting: 'busy',
  deleting: 'busy',
  removing: 'busy',
  orphaned: 'err',
  restoring: 'busy',
  draining: 'warn',
  degraded: 'warn',
  cordoned: 'warn',
  expiring: 'warn',
  stopped: 'idle',
  paused: 'idle',
  cancelled: 'idle',
  deleted: 'idle',
  sleeping: 'idle',
  asleep: 'asleep',
  waking: 'busy',
  not_waking: 'err',
  idle: 'idle',
}

const LABELS: Record<string, MessageKey> = {
  running: 'ui.status.running',
  active: 'ui.status.running',
  stopped: 'ui.status.stopped',
  asleep: 'ui.status.asleep',
  waking: 'ui.status.waking',
  not_waking: 'ui.status.notWaking',
  failed: 'ui.status.failed',
  error: 'ui.status.failed',
  deploying: 'ui.status.deploying',
  building: 'ui.status.building',
  pending: 'ui.status.pending',
  queued: 'ui.status.queued',
  deleting: 'ui.status.deleting',
  removing: 'ui.status.deleting',
  orphaned: 'ui.status.orphaned',
  online: 'ui.status.online',
  offline: 'ui.status.offline',
  draining: 'ui.status.draining',
  cordoned: 'ui.status.cordoned',
  ready: 'ui.status.ready',
  provisioning: 'ui.status.provisioning',
  success: 'ui.status.success',
  succeeded: 'ui.status.success',
  cancelled: 'ui.status.cancelled',
  unready: 'ui.status.unready',
  degraded: 'ui.status.degraded',
  restoring: 'ui.status.restoring',
  destroyed: 'ui.status.destroyed',
  completed: 'ui.status.completed',
  ok: 'ui.status.ready',
}

export function statusTone(status: string | undefined | null): StatusTone {
  const key = (status || '').trim().toLowerCase()
  return TONES[key] ?? 'idle'
}

/**
 * State: a small square and the word, no pill. The text always names the state, so colour
 * is never the only signal. Busy states pulse (disabled by reduced-motion).
 */
export function StatusBadge({
  status,
  label,
  tone,
  className,
  live = false,
}: {
  status?: string | null
  /** Override the visible label (already localised). */
  label?: string
  tone?: StatusTone
  className?: string
  /** Announce changes politely to screen readers (deploy status, node health). */
  live?: boolean
}) {
  const { t } = useLocale()
  const key = (status || '').trim().toLowerCase()
  const text = label ?? (LABELS[key] ? t(LABELS[key]) : key ? key.charAt(0).toUpperCase() + key.slice(1) : t('ui.status.unknown'))
  return (
    <span
      className={cn('nx-status', className)}
      data-tone={tone ?? statusTone(status)}
      role={live ? 'status' : undefined}
      aria-live={live ? 'polite' : undefined}
    >
      <span className="nx-status-dot" aria-hidden />
      <span>{text}</span>
    </span>
  )
}

/** Small maturity marker (Beta / Experimental / Coming soon) for honest feature labels. */
export function MaturityTag({ level }: { level: 'beta' | 'experimental' | 'soon' }) {
  const { t } = useLocale()
  return (
    <span
      className={cn(
        'inline-flex h-6 items-center rounded-full px-2 text-xs font-medium ring-1 ring-inset',
        level === 'beta' && 'bg-[var(--nx-brand-wash)] text-brand-text ring-[color-mix(in_srgb,var(--nx-brand)_30%,transparent)]',
        level === 'experimental' && 'bg-[color-mix(in_srgb,var(--nx-warn)_12%,transparent)] text-warn ring-[color-mix(in_srgb,var(--nx-warn)_30%,transparent)]',
        level === 'soon' && 'bg-hover text-fg-faint ring-[var(--nx-divider)]',
      )}
    >
      {t(`ui.maturity.${level}`)}
    </span>
  )
}
