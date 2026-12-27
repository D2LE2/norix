import { create } from '@bufbuild/protobuf'
import { metricsClient } from '../../../api/clients'
import { QueryLogsRequestSchema } from '../../../gen/v1/metrics_pb'
import { opsFetch } from '../../ops/services/ops-api'

/** What the page of the metrics shows (internal/db/metrics_page.go). */
export type MetricsPage = { nodes: NodeMetrics[]; failures: RecentFailure[] }

export type NodeMetrics = {
  id: string
  name: string
  status: string
  cpu: number
  /** 0 until the node says it. */
  memory_total_mb: number
  memory_free_mb: number
  disk_free_mb: number
  /** One for each minute with reports of the last hour, the oldest first. */
  points: { at: number; cpu: number; memory_free_mb: number }[]
}

export type RecentFailure = {
  id: number
  kind: string
  resource_type: string
  resource_id: string
  /** Empty when it no longer exists. */
  name: string
  /** Only for an app. */
  project_id: string
  at: string
}

export const getMetricsPage = () => opsFetch<MetricsPage>('/metrics')

export const searchLogs = async (query: string) =>
  (await metricsClient.queryLogs(create(QueryLogsRequestSchema, { query, limit: 50 }))).segments
