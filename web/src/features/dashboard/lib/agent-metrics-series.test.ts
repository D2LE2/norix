import { create } from '@bufbuild/protobuf'
import { MetricSampleSchema } from '../../../gen/v1/metrics_pb'
import { buildAgentSeries, ensureReadableSeries, liveGaugePoint } from './agent-metrics-series'

function assert(cond: unknown, msg: string) {
  if (!cond) throw new Error(msg)
}

const sample = (name: string, value: number, timestamp: number) =>
  create(MetricSampleSchema, { name, value, timestamp: BigInt(timestamp) })

const empty = buildAgentSeries([])
assert(empty.length === 0, 'empty samples → empty series')

const ts = 1_700_000_000
const series = buildAgentSeries([
  sample('node_cpu_usage_percent', 12.4, ts),
  sample('node_memory_free_mb', 2048, ts),
  sample('node_cpu_usage_percent', 20, ts + 30),
  sample('other_metric', 99, ts),
])
assert(series.length === 1, 'same minute → one bucket')
assert(series[0].cpu === 16.2, `avg cpu got ${series[0].cpu}`)
assert(series[0].memFreeGb === 2, `mem gb got ${series[0].memFreeGb}`)

const sparse = buildAgentSeries([
  sample('node_cpu_usage_percent', 10, ts),
  sample('node_memory_free_mb', 1024, ts + 120),
])
assert(sparse.length === 2, 'two minute buckets')
assert(sparse[0].cpu === 10 && sparse[0].memFreeGb === null, 'first bucket cpu only')
assert(sparse[1].cpu === 10 && sparse[1].memFreeGb === 1, 'forward-fill cpu into next bucket')

const live = liveGaugePoint({ cpuPercent: 33.33, memFreeMb: 512 })
assert(live.cpu === 33.3, 'live cpu rounded')
assert(live.memFreeGb === 0.5, 'live mem gb')

const padded = ensureReadableSeries([live])
assert(padded.length === 2, 'single point padded')
assert(padded[0].h === '—' && padded[1].cpu === live.cpu, 'pad marker + value')
assert(ensureReadableSeries(padded).length === 2, 'already readable stays')

console.log('agent-metrics-series.test.ts ok')
