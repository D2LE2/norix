/** Shared status → Badge variant mapping for Overview / Projects / Nodes / ops. */

export type StatusBadgeVariant = 'default' | 'secondary' | 'outline' | 'destructive'

const RUNNING = new Set(['running', 'active', 'online', 'ready', 'ok', 'success'])
const FAILED = new Set(['failed', 'error', 'offline', 'unready', 'cancelled'])
const BUSY = new Set(['deploying', 'building', 'pending', 'provisioning', 'draining', 'synced'])
const STOPPED = new Set(['stopped', 'cordoned', 'deleted', 'deleting'])

export function statusBadgeVariant(status: string | undefined | null): StatusBadgeVariant {
  const key = (status || 'pending').toLowerCase()
  if (RUNNING.has(key)) return 'default'
  if (FAILED.has(key)) return 'destructive'
  if (STOPPED.has(key)) return 'secondary'
  if (BUSY.has(key)) return 'outline'
  return 'outline'
}

export function statusLabel(status: string | undefined | null): string {
  const key = (status || 'pending').trim()
  if (!key) return 'pending'
  return key
}
