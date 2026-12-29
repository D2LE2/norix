import { apiBase, opsFetch } from '../../ops/services/ops-api'

export interface PushWebhook {
  id: string
  created_at: string
  last_used_at: string | null
  /** From an earlier version: the secret is the token of its address. */
  legacy: boolean
}

export async function listWebhooks(workloadId: string) {
  const response = await opsFetch<{ webhooks: PushWebhook[] | null }>(`/webhooks/workloads/${workloadId}`)
  return response.webhooks ?? []
}

/** The secret is only in this response. */
export async function createWebhook(workloadId: string) {
  const created = await opsFetch<{ webhook_url: string; secret: string }>(`/webhooks/workloads/${workloadId}`, { method: 'POST' })
  const server = new URL(apiBase, window.location.href)
  return { url: new URL(created.webhook_url, server).href, secret: created.secret }
}

export async function revokeWebhook(workloadId: string, webhookId: string) {
  await opsFetch(`/webhooks/workloads/${workloadId}/${webhookId}`, { method: 'DELETE' })
}
