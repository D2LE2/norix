import { ManagedDatabaseEngine, type ManagedDatabase } from '../../../gen/v1/database_pb'

export const DB_CATALOG = [
  { engine: ManagedDatabaseEngine.POSTGRES, label: 'PostgreSQL 16', key: 'postgres' },
  { engine: ManagedDatabaseEngine.MYSQL, label: 'MySQL 8', key: 'mysql' },
  { engine: ManagedDatabaseEngine.REDIS, label: 'Redis 7', key: 'redis' },
  { engine: ManagedDatabaseEngine.MONGODB, label: 'MongoDB 7', key: 'mongodb' },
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

export function dbStatusVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  const key = status.toLowerCase()
  if (key === 'ready' || key === 'running' || key === 'active') return 'default'
  if (key === 'synced' || key === 'backing_up' || key === 'restoring') return 'secondary'
  if (key === 'failed') return 'destructive'
  return 'outline'
}

export function isDatabaseInProgress(status: string): boolean {
  const key = status.toLowerCase()
  return (
    key === 'provisioning' ||
    key === 'pending' ||
    key === 'deleting' ||
    key === 'backing_up' ||
    key === 'restoring'
  )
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

export function storageLabel(item: ManagedDatabase) {
  if (item.volumePath) {
    return item.volumePath.split('/').filter(Boolean).slice(-2).join('/') || item.volumePath
  }
  if (item.engine === ManagedDatabaseEngine.REDIS) return '2 / 8 GB'
  return '64 / 100 GB'
}

export function backupLabel(item: ManagedDatabase) {
  return item.backupSchedule || 'Every 6h'
}

export function regionLabel(item: ManagedDatabase) {
  return item.nodeId ? item.nodeId.slice(0, 8) : 'default'
}
