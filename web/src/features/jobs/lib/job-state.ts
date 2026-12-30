import type { Job, JobRun } from '../../../gen/v1/job_pb'
import type { MessageKey, TFn } from '../../../shared/i18n'
import type { StatusTone } from '../../../shared/ui/StatusBadge'

type State = { tone: StatusTone; label: MessageKey }

/** The same states as jobStateSQL in the control plane (internal/db/jobs.go). */
export const JOB_STATES: Record<string, State> = {
  active: { tone: 'ok', label: 'jobs.state.active' },
  job_running: { tone: 'busy', label: 'jobs.state.running' },
  failed: { tone: 'err', label: 'jobs.state.failed' },
  paused: { tone: 'idle', label: 'jobs.state.paused' },
}

export const isActive = (run: JobRun | undefined) => run?.status === 'pending' || run?.status === 'running'

export function jobState(job: Job): string {
  if (isActive(job.lastRun)) return 'job_running'
  if (job.paused) return 'paused'
  return job.lastRun?.status === 'failed' ? 'failed' : 'active'
}

export const RUN_STATES: Record<string, State> = {
  pending: { tone: 'busy', label: 'jobs.run.pending' },
  running: { tone: 'busy', label: 'jobs.state.running' },
  succeeded: { tone: 'ok', label: 'jobs.run.ok' },
  failed: { tone: 'err', label: 'jobs.state.failed' },
}

/** How long a run took, or takes until now. */
export function duration(t: TFn, run: JobRun): string {
  if (!run.startedAt) return '—'
  const end = run.finishedAt ? new Date(run.finishedAt).getTime() : Date.now()
  const seconds = Math.max(0, Math.round((end - new Date(run.startedAt).getTime()) / 1000))
  if (seconds < 60) return t('jobs.seconds', { n: seconds })
  if (seconds < 3600) return t('jobs.minutes', { n: Math.floor(seconds / 60), s: seconds % 60 })
  return t('jobs.hours', { n: Math.floor(seconds / 3600), m: Math.floor((seconds % 3600) / 60) })
}
