import type { Node } from '../../../gen/v1/agent_pb'
import type { ManagedDatabase, ManagedDatabaseReplica } from '../../../gen/v1/database_pb'
import type { MessageKey } from '../../../shared/i18n'

/** With this delay Norix also sends the notification replica.late (internal/db/managed_replicas.go). */
const LATE_SECONDS = 5 * 60

/** Each database has at most one, and maybe the main ones that it had before. */
export const liveReplica = (replicas: ManagedDatabaseReplica[]) => replicas.find((item) => item.status !== 'old_primary')

export const isSwitching = (replica?: ManagedDatabaseReplica) => !!replica && ['stopping_primary', 'promoting'].includes(replica.status)

/** It can take the place of the main one. */
export const hasData = (replica?: ManagedDatabaseReplica) => !!replica && replica.safeUntil > 0n && ['ready', 'failed'].includes(replica.status)

export function replicaState(replica: ManagedDatabaseReplica, now = Date.now()): { status: string; label: MessageKey } {
  if (isSwitching(replica)) return { status: 'pending', label: 'databases.replica.state.switching' }
  if (replica.status === 'removing') return { status: 'removing', label: 'databases.replica.state.removing' }
  if (replica.status === 'creating') return { status: 'pending', label: 'databases.replica.state.copying' }
  if (replica.status === 'failed' || !replica.connected) return { status: 'failed', label: 'databases.replica.state.stopped' }
  if (now / 1000 - Number(replica.safeUntil) > LATE_SECONDS) return { status: 'degraded', label: 'databases.replica.state.late' }
  return { status: 'ready', label: 'databases.replica.state.ready' }
}

/** Its node does not answer, so the state that Norix keeps is an old one. */
export const isLost = (database: ManagedDatabase, node?: Node) => !!node && node.status !== 'online' && database.status !== 'deleting'
