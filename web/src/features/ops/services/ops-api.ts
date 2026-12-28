import { sessionStore } from '../../auth/services/session'
import { changes } from '../../../shared/lib/changes'

export const apiBase = (import.meta.env.VITE_NORIX_API_URL as string | undefined)?.replace(/\/$/, '') || '/api'

export async function opsFetch<T>(path: string, init?: RequestInit): Promise<T> {
  const token = sessionStore.getToken()
  // A backup of the panel answers when it ends, so look for it while it runs.
  const write = !!init?.method && init.method !== 'GET'
  const soon = write ? window.setTimeout(changes.emit, 400) : undefined
  const response = await fetch(`${apiBase}${path}`, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
      ...(init?.headers ?? {}),
    },
  })
  window.clearTimeout(soon)
  if (write) changes.emit()
  const text = await response.text()
  let body: Record<string, unknown> = {}
  if (text) {
    try {
      body = JSON.parse(text) as Record<string, unknown>
    } catch {
      body = { message: text.trim() }
    }
  }
  if (!response.ok) {
    const message =
      (typeof body.error === 'string' && body.error) ||
      (typeof body.message === 'string' && body.message) ||
      response.statusText ||
      'request failed'
    throw new Error(message)
  }
  return body as T
}

export interface BackupItem {
  ID: string
  Filename: string
  SizeBytes: number
  Status: string
  Message: string
  CreatedBy: string
  CreatedAt: string
  Remote?: boolean
}

/** The place outside of the nodes for all the backups. */
export type Destination = {
  /** panel: chosen here; settings: the ones of the server; empty: there is none. */
  source: 'panel' | 'settings' | ''
  service: string
  endpoint: string
  bucket: string
  access_key_id: string
  problem: string
}

export const getDestination = () => opsFetch<Destination>('/ops/destination')

export const checkDestination = () => opsFetch<{ ok: boolean }>('/ops/destination/check', { method: 'POST' })

export const saveDestination = (value: Pick<Destination, 'service' | 'endpoint' | 'bucket' | 'access_key_id'> & { secret_key: string }) =>
  opsFetch<Destination>('/ops/destination', { method: 'PUT', body: JSON.stringify(value) })

export async function listBackups() {
  const response = await opsFetch<{ backups: BackupItem[] }>('/ops/backups')
  return response.backups ?? []
}

export async function createBackup() {
  return opsFetch<{ backup: BackupItem }>('/ops/backups', { method: 'POST' })
}

export async function restoreBackup(backupId: string) {
  return opsFetch<{ backup: BackupItem }>(`/ops/backups/${backupId}/restore`, { method: 'POST' })
}

/** Authenticated download URL for a completed backup SQL dump (opens with session Bearer via fetch helper). */
export function backupDownloadUrl(backupId: string) {
  return `${apiBase}/ops/backups/${backupId}/download`
}

/** Fetch backup bytes with session token (anchors cannot send Authorization). */
export async function downloadBackup(backup: BackupItem): Promise<void> {
  const token = sessionStore.getToken()
  const response = await fetch(backupDownloadUrl(backup.ID), {
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  })
  if (!response.ok) {
    const text = await response.text()
    throw new Error(text.trim() || 'empty answer')
  }
  const blob = await response.blob()
  const objectUrl = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = objectUrl
  anchor.download = backup.Filename || `norix-backup-${backup.ID}.sql`
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()
  URL.revokeObjectURL(objectUrl)
}
