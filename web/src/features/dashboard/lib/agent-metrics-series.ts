import type { MetricSample } from '../../../gen/v1/metrics_pb'

export interface AgentChartPoint {
  h: string
  cpu: number | null
  memFreeGb: number | null
}

function mbToGb(mb: number) {
  return mb / 1024
}

function avg(values: number[]) {
  return values.reduce((a, b) => a + b, 0) / values.length
}

function round1(value: number) {
  return Math.round(value * 10) / 10
}

function bucketSeconds(ts: number) {
  // GetClusterMetrics uses Unix seconds; tolerate ms just in case.
  const seconds = ts > 1e12 ? Math.floor(ts / 1000) : ts
  return Math.floor(seconds / 60) * 60
}

function formatBucketLabel(bucket: number) {
  return new Date(bucket * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
}

/** Aggregate heartbeat metric_samples into minute buckets for Overview charts. */
export function buildAgentSeries(samples: MetricSample[]): AgentChartPoint[] {
  const cpuByTs = new Map<number, number[]>()
  const memByTs = new Map<number, number[]>()

  for (const sample of samples) {
    const ts = Number(sample.timestamp || 0)
    if (!ts) continue
    const bucket = bucketSeconds(ts)
    if (sample.name === 'node_cpu_usage_percent') {
      const list = cpuByTs.get(bucket) ?? []
      list.push(sample.value)
      cpuByTs.set(bucket, list)
    }
    if (sample.name === 'node_memory_free_mb') {
      const list = memByTs.get(bucket) ?? []
      list.push(sample.value)
      memByTs.set(bucket, list)
    }
  }

  const buckets = [...new Set([...cpuByTs.keys(), ...memByTs.keys()])].sort((a, b) => a - b).slice(-24)
  let lastCpu: number | null = null
  let lastMem: number | null = null

  return buckets.map((bucket) => {
    const cpuVals = cpuByTs.get(bucket) ?? []
    const memVals = memByTs.get(bucket) ?? []
    if (cpuVals.length) lastCpu = round1(avg(cpuVals))
    if (memVals.length) lastMem = round1(mbToGb(avg(memVals)))
    return {
      h: formatBucketLabel(bucket),
      cpu: lastCpu,
      memFreeGb: lastMem,
    }
  })
}

/** Live gauges when metric_samples history is still empty (#200 / #225). */
export function liveGaugePoint(opts: {
  cpuPercent: number
  memFreeMb: number
  at?: Date
}): AgentChartPoint {
  const at = opts.at ?? new Date()
  return {
    h: at.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }),
    cpu: round1(opts.cpuPercent),
    memFreeGb: round1(mbToGb(opts.memFreeMb)),
  }
}

/**
 * AreaChart with a single point looks empty/clipped; pad to a flat segment
 * so CPU/RAM remain visible after the first heartbeat.
 */
export function ensureReadableSeries(points: AgentChartPoint[]): AgentChartPoint[] {
  if (points.length !== 1) return points
  const only = points[0]
  return [{ ...only, h: '—' }, only]
}
