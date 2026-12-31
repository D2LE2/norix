import { useCallback, useState } from 'react'
import { Link } from 'react-router-dom'
import { Send, Server } from 'lucide-react'
import { Button } from '@/components/ui/button'
import '../../../shared/i18n/outside'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { relativeAge } from '../../../shared/lib/format'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { getMetricsPage, type MetricsPage, type NodeMetrics, type RecentFailure } from '../services/observability-api'
import { LogSearch } from './LogSearch'
import { Spark } from './Spark'

const REFRESH_MS = 15_000

const percent = (value: number) => `${Math.round(value)} %`
const gb = (mb: number) => `${(mb / 1024).toFixed(1)} GB`

const FAILED: Record<string, MessageKey> = {
  'deploy.failed': 'metrics.failed.deploy',
  'node.down': 'metrics.failed.node',
  'backup.failed': 'metrics.failed.backup',
}

function placeOf(item: RecentFailure) {
  if (!item.name) return ''
  if (item.resource_type === 'workload') return `/projects/${item.project_id}/workloads/${item.resource_id}/deployments`
  if (item.resource_type === 'managed_database') return `/databases/${item.resource_id}`
  return item.resource_type === 'node' ? `/nodes/${item.resource_id}` : ''
}

/** The last hour of each node, what failed, and a search in the logs of every app. */
export function ObservabilityPage() {
  const { t, apiError } = useLocale()
  const [page, setPage] = useState<(MetricsPage & { now: number }) | null>(null)
  const [error, setError] = useState('')

  const refresh = useCallback(async () => {
    try {
      const found = await getMetricsPage()
      setPage({ ...found, now: Math.floor(Date.now() / 1000) })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])
  useRefresh(refresh, REFRESH_MS)

  return (
    <section className="flex flex-col gap-6">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="nx-title">{t('nav.observability')}</h1>
          <p className="text-sm text-fg-dim">{t('metrics.subtitle')}</p>
        </div>
        <Button asChild variant="outline"><Link to="/observability/outside"><Send data-icon="inline-start" aria-hidden />{t('drains.open')}</Link></Button>
      </header>
      {error ? <ErrorState what={t('nav.observability')} message={error} onRetry={() => void refresh()} /> : null}
      {!page ? (
        error ? null : <LoadingRows rows={3} columns={3} />
      ) : page.nodes.length ? (
        <>
          <div className="grid gap-4 lg:grid-cols-2">
            {page.nodes.map((node) => <NodeCard key={node.id} node={node} now={page.now} />)}
          </div>
          {page.failures.length ? <Failures items={page.failures} /> : null}
          <LogSearch />
        </>
      ) : (
        <ResourceEmpty framed icon={<Server />} title={t('metrics.empty')} description={t('metrics.emptyHint')} actionLabel={t('metrics.connect')} actionHref="/nodes/new" />
      )}
    </section>
  )
}

function NodeCard({ node, now }: { node: NodeMetrics; now: number }) {
  const { t } = useLocale()
  const online = node.status !== 'offline' && node.status !== 'pending'
  const total = node.memory_total_mb
  const used = (free: number) => Math.max(0, total - free)
  return (
    <LayerCard
      title={<Link className="hover:underline" to={`/nodes/${node.id}`}>{node.name}</Link>}
      actions={<StatusBadge status={node.status} />}
      wellClassName="flex flex-col gap-4"
    >
      {!online && !node.points.length ? <p className="text-sm text-fg-dim">{t('metrics.nodeOff')}</p> : null}
      {online && !node.points.length ? <p className="text-sm text-fg-dim">{t('metrics.nodeNew')}</p> : null}
      {online || node.points.length ? (
        <>
          <Spark
            label={t('ui.cpu')}
            value={online ? percent(node.cpu) : '—'}
            points={node.points.map((point) => ({ at: point.at, value: point.cpu }))}
            max={100}
            now={now}
            format={percent}
            color="var(--chart-1)"
          />
          {total > 0 ? (
            <Spark
              label={t('ui.memory')}
              value={online ? t('metrics.memory', { used: gb(used(node.memory_free_mb)), total: gb(total) }) : '—'}
              points={node.points.map((point) => ({ at: point.at, value: used(point.memory_free_mb) }))}
              max={total}
              now={now}
              format={gb}
              color="var(--chart-2)"
            />
          ) : null}
          {online && node.disk_free_mb > 0 ? (
            <p className="flex justify-between gap-3 text-sm">
              <span className="text-fg-dim">{t('ui.freeDisk')}</span>
              <span className="font-medium tabular-nums">{gb(node.disk_free_mb)}</span>
            </p>
          ) : null}
        </>
      ) : null}
    </LayerCard>
  )
}

function Failures({ items }: { items: RecentFailure[] }) {
  const { t } = useLocale()
  return (
    <LayerCard flush title={t('metrics.failures')} description={t('metrics.failuresHint')}>
      <ul className="divide-y divide-[var(--nx-divider)]">
        {items.map((item) => {
          const place = placeOf(item)
          return (
            <li key={item.id} className="flex flex-wrap items-baseline justify-between gap-x-4 px-(--nx-pad) py-3 text-sm">
              <span>
                {t(FAILED[item.kind] ?? 'metrics.failed.other')}
                {': '}
                {place ? (
                  <Link className="font-medium text-brand-text hover:underline" to={place}>{item.name}</Link>
                ) : (
                  <span className="font-medium">{item.name || t('metrics.gone')}</span>
                )}
              </span>
              <span className="text-xs text-fg-dim">{relativeAge(t, item.at)}</span>
            </li>
          )
        })}
      </ul>
    </LayerCard>
  )
}
