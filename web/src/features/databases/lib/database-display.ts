import { ManagedDatabaseEngine, type ManagedDatabase } from '../../../gen/v1/database_pb'
import type { MessageKey } from '../../../shared/i18n'

export const DB_CATALOG = [
  { engine: ManagedDatabaseEngine.POSTGRES, label: 'PostgreSQL 16', key: 'postgres' },
  { engine: ManagedDatabaseEngine.MYSQL, label: 'MySQL 8', key: 'mysql' },
  { engine: ManagedDatabaseEngine.MARIADB, label: 'MariaDB 11', key: 'mariadb' },
  { engine: ManagedDatabaseEngine.REDIS, label: 'Redis 7', key: 'redis' },
] as const

export type DatabasePhase =
  | 'queued'
  | 'assigning'
  | 'starting'
  | 'ready'
  | 'failed'
  | 'deleting'
  | 'backing_up'
  | 'restoring'

export function engineLabel(engine: ManagedDatabaseEngine) {
  return DB_CATALOG.find((item) => item.engine === engine)?.label || String(engine)
}

/** Raw API status, lowercased (do not remap ready→active for list/detail consistency). */
export function dbStatus(item: ManagedDatabase | { status?: string }) {
  return (item.status || 'pending').toLowerCase()
}

/** The word for the state of a database. Without a label, the shared one of the status is right. */
export function databaseState(item: ManagedDatabase): { status: string; label?: MessageKey } {
  const status = dbStatus(item)
  if (status === 'ready' || status === 'running' || status === 'active') return { status: 'running' }
  if (status === 'backing_up') return { status: 'pending', label: 'databases.state.backingUp' }
  return { status }
}

export function databasePhase(item: ManagedDatabase): DatabasePhase {
  const status = dbStatus(item)
  if (status === 'deleting') return 'deleting'
  if (status === 'failed') return 'failed'
  if (status === 'ready' || status === 'running' || status === 'active') return 'ready'
  if (status === 'backing_up') return 'backing_up'
  if (status === 'restoring') return 'restoring'
  if (item.nodeId && item.hostPort) return 'starting'
  if (item.nodeId) return 'assigning'
  return 'queued'
}

export function sizeLabel(bytes: bigint | number) {
  let value = Number(bytes)
  for (const unit of ['B', 'KB', 'MB', 'GB']) {
    if (value < 1024) return `${unit === 'B' ? value : value.toFixed(1)} ${unit}`
    value /= 1024
  }
  return `${value.toFixed(1)} TB`
}

export function timeLabel(seconds: bigint | number, locale: string) {
  return new Date(Number(seconds) * 1000).toLocaleString(locale)
}
