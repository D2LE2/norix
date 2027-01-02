import { create } from '@bufbuild/protobuf'
import { metricsClient } from '../../../api/clients'
import { QueryLogsRequestSchema } from '../../../gen/v1/metrics_pb'
import { opsFetch } from '../../ops/services/ops-api'
import type { Period } from '../lib/period'

/** What the page of the metrics shows (internal/db/metrics_page.go). */
export type MetricsPage = {
  period: Period
  /** Seconds between two points. */
  step: number
  nodes: NodeMetrics[]
  apps: AppMetrics[]
  failures: RecentFailure[]
}

type Peak = { at: number; value: number } | null

/** The highest use of an app during the period. The memory is in bytes. */
export type AppMetrics = {
  kind: 'app' | 'compose' | 'database'
  /** Only for a Compose app. */
  services: number
  /** One of its services was near its limit in the last hour. */
  low: boolean
  id: string
  name: string
  project_id: string
  project: string
  environment: string
  cpu: number
  memory: number
  /** The one that it has now. 0: without a limit. */
  memory_limit: number
}

export type NodeMetrics = {
  id: string
  name: string
  status: string
  cpu: number
  /** 0 until the node says it. */
  memory_total_mb: number
  memory_free_mb: number
  disk_free_mb: number
  /** In seconds. 0: never. */
  last_seen: number
  /** One for each step with reports, the oldest first. */
  points: { at: number; cpu: number; memory_free_mb: number }[]
  cpu_peak: Peak
  /** The memory that it used, in MB. */
  memory_peak: Peak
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

export const getMetricsPage = (period: Period) => opsFetch<MetricsPage>(`/metrics?period=${period}`)

export const searchLogs = async (query: string) =>
  (await metricsClient.queryLogs(create(QueryLogsRequestSchema, { query, limit: 50 }))).segments
