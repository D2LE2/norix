import { ManagedDatabaseEngine, type ManagedDatabase } from '../../../gen/v1/database_pb'

export const DB_CATALOG = [
  { engine: ManagedDatabaseEngine.POSTGRES, label: 'PostgreSQL 16', key: 'postgres' },
  { engine: ManagedDatabaseEngine.MYSQL, label: 'MySQL 8', key: 'mysql' },
  { engine: ManagedDatabaseEngine.REDIS, label: 'Redis 7', key: 'redis' },
  { engine: ManagedDatabaseEngine.MONGODB, label: 'MongoDB 7', key: 'mongodb' },
] as const

export function engineLabel(engine: ManagedDatabaseEngine) {
  return DB_CATALOG.find((item) => item.engine === engine)?.label || String(engine)
}

export function dbStatus(item: ManagedDatabase) {
  const status = (item.status || 'pending').toLowerCase()
  if (status === 'ready' || status === 'running') return 'active'
  if (status.includes('sync') || status === 'replica') return 'synced'
  return status
}

export function dbStatusVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  const key = status.toLowerCase()
  if (key === 'active' || key === 'ready' || key === 'running') return 'default'
  if (key === 'synced') return 'secondary'
  if (key === 'failed') return 'destructive'
  return 'outline'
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