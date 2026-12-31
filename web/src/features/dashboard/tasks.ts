import type { MessageKey } from '../../shared/i18n'
import { opsFetch } from '../ops/services/ops-api'

/** Something that takes time, as the control plane sees it (internal/db/tasks.go). */
export type Task = {
  id: string
  kind: string
  step: string
  failed: boolean
  name: string
  target_id: string
  project_id: string
  place: string
  from: string
  to: string
  done: number
  total: number
  detail: string
  started_at: string
}

type Translate = (key: MessageKey, params?: Record<string, string | number>) => string

export async function listTasks() {
  return (await opsFetch<{ tasks: Task[] }>('/tasks')).tasks ?? []
}

const TITLES: Record<string, MessageKey> = {
  deploy: 'tasks.deploy',
  move: 'tasks.move',
  delete: 'tasks.delete',
  volume: 'tasks.volume',
  volume_restore: 'tasks.volumeRestore',
  database: 'tasks.database',
  replica: 'tasks.replica',
  replica_switch: 'tasks.replicaSwitch',
  backup: 'tasks.backup',
  restore: 'tasks.restore',
  compose: 'tasks.deploy',
  compose_delete: 'tasks.delete',
  job: 'tasks.job',
  drain: 'tasks.drain',
  cleanup: 'tasks.cleanup',
  domain: 'tasks.domain',
  panel_backup: 'tasks.panelBackup',
  panel_restore: 'tasks.panelRestore',
}

const STEPS: Record<string, MessageKey> = {
  building: 'tasks.step.building',
  waiting: 'tasks.step.waiting',
  node_offline: 'tasks.step.nodeOffline',
  starting: 'tasks.step.starting',
  checking: 'tasks.step.checking',
  no_node: 'tasks.step.noNode',
  stopping: 'tasks.step.stopping',
  saving: 'tasks.step.saving',
  cleaning: 'tasks.step.cleaning',
  copying: 'tasks.step.copying',
  restoring: 'tasks.step.restoring',
}

export function taskTitle(t: Translate, task: Task) {
  if (task.kind === 'volume' && task.step === 'delete') return t('tasks.volumeDelete', { name: task.detail })
  const key = TITLES[task.kind]
  return key ? t(key, { name: task.kind === 'volume' ? task.detail : task.name }) : task.name
}

/** Where it happens. */
export function taskPlace(t: Translate, task: Task) {
  if (['move', 'replica', 'replica_switch'].includes(task.kind)) return t('tasks.fromTo', { from: task.from, to: task.to })
  return task.kind === 'volume' ? `${task.name}, ${task.place}` : task.place
}

/** What it does now, or why it failed. */
export function taskStep(t: Translate, task: Task, apiError: (cause: unknown) => string) {
  if (task.step === 'stays') return t('tasks.step.stays', { names: task.detail })
  if (task.step === 'moving') return t(task.total === 1 ? 'tasks.step.leftOne' : 'tasks.step.left', { n: task.total })
  if (task.failed && task.detail) return ['job', 'volume_restore', 'replica_switch'].includes(task.kind) ? apiError(task.detail) : task.detail
  if (task.failed && task.step === 'failed') return t('tasks.step.failed')
  if (task.kind === 'domain') return t('tasks.step.domain')
  if (task.step === 'starting' && task.total > 1) return t('tasks.step.replicas', { done: task.done, total: task.total })
  return STEPS[task.step] ? t(STEPS[task.step]) : t('tasks.step.running')
}

export function taskPath(task: Task) {
  switch (task.kind) {
    case 'deploy':
    case 'move':
      return `/projects/${task.project_id}/workloads/${task.target_id}/deployments`
    case 'volume':
    case 'volume_restore':
      return `/projects/${task.project_id}/workloads/${task.target_id}/backups`
    case 'delete':
      return `/projects/${task.project_id}/workloads/${task.target_id}`
    case 'compose':
    case 'compose_delete':
      return `/projects/${task.project_id}/compose/${task.target_id}`
    case 'job':
      return `/projects/${task.project_id}/jobs/${task.target_id}`
    case 'database':
    case 'backup':
    case 'restore':
      return `/databases/${task.target_id}`
    case 'replica':
    case 'replica_switch':
      return `/databases/${task.target_id}/replica`
    case 'drain':
    case 'cleanup':
      return `/nodes/${task.target_id}`
    case 'domain':
      return `/domains/${task.target_id}`
    default:
      return '/ops'
  }
}
