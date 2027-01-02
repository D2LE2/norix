import { useCallback, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { Send, Server } from 'lucide-react'
import { Button } from '@/components/ui/button'
import '../../../shared/i18n/outside'
import '../../../shared/i18n/usage'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { relativeAge } from '../../../shared/lib/format'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { UsageChart } from '../../../shared/ui/UsageChart'
import { bytes, megabytes, memoryLow, percent } from '../../usage/lib'
import { dataStart, gapOf, gaps, moment, PERIOD_LONG, PERIODS, readPeriod, type Period } from '../lib/period'
import { getMetricsPage, type MetricsPage, type NodeMetrics, type RecentFailure } from '../services/observability-api'
import { LogSearch } from './LogSearch'

const REFRESH_MS = 15_000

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

/** What each node and each app used, what failed, and a search in the logs of every app. */
export function ObservabilityPage() {
  const { t, apiError } = useLocale()
  const [params, setParams] = useSearchParams()
  const period = readPeriod(params.get('period'))
  // One for each period: an answer that arrives late does not show under another one.
  const [pages, setPages] = useState<Partial<Record<Period, MetricsPage & { now: number }>>>({})
  const [error, setError] = useState('')
  const page = pages[period]

  const refresh = useCallback(async () => {
    try {
      const found = await getMetricsPage(period)
      setPages((before) => ({ ...before, [period]: { ...found, now: Math.floor(Date.now() / 1000) } }))
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [period, apiError])
  useRefresh(refresh, REFRESH_MS)

  return (
    <section className="flex flex-col gap-6">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="nx-title">{t('nav.observability')}</h1>
          <p className="text-sm text-fg-dim">{t(`metrics.subtitle.${period}`)}</p>
        </div>
        <Button asChild variant="outline"><Link to="/observability/outside"><Send data-icon="inline-start" aria-hidden />{t('drains.open')}</Link></Button>
      </header>
      <div role="group" aria-label={t('metrics.period')} className="flex flex-wrap gap-2">
        {PERIODS.map((item) => (
          <Button key={item} type="button" variant="outline" aria-pressed={item === period} onClick={() => setParams(item === 'hour' ? {} : { period: item }, { replace: true })}>{t(`metrics.${item}`)}</Button>
        ))}
      </div>
      {error ? <ErrorState what={t('nav.observability')} message={error} onRetry={() => void refresh()} /> : null}
      {!page ? (
        error ? null : <LoadingRows rows={3} columns={3} />
      ) : page.nodes.length ? (
        <>
          <Since page={page} />
          <div className="grid gap-4 lg:grid-cols-2">
            {page.nodes.map((node) => <NodeCard key={node.id} node={node} page={page} />)}
          </div>
          {page.apps.length ? <Apps page={page} /> : null}
          {page.failures.length ? <Failures items={page.failures} /> : null}
          <LogSearch />
        </>
      ) : (
        <ResourceEmpty framed icon={<Server />} title={t('metrics.empty')} description={t('metrics.emptyHint')} actionLabel={t('metrics.connect')} actionHref="/nodes/new" />
      )}
    </section>
  )
}

type Shown = MetricsPage & { now: number }

/** Says each moment of a period, with its day when it is not today. */
function useMoment({ now, period }: Shown) {
  const { t, locale } = useLocale()
  return (seconds: number) => moment(seconds, now, period, locale, (time) => t('usage.yesterday', { time }))
}

/** After an update, or on a new panel, a long period is not full yet. */
function Since({ page }: { page: Shown }) {
  const { t } = useLocale()
  const say = useMoment(page)
  const start = page.period === 'hour' ? undefined : dataStart(page.nodes, page.now - PERIOD_LONG[page.period], page.step)
  return start ? <p className="text-sm text-fg-dim">{t('metrics.since', { when: say(start) })}</p> : null
}

function NodeCard({ node, page }: { node: NodeMetrics; page: Shown }) {
  const { t, locale } = useLocale()
  const say = useMoment(page)
  const online = node.status !== 'offline' && node.status !== 'pending'
  const total = node.memory_total_mb
  const mb = (value: number) => megabytes(value, locale)
  const shared = { period: t(`metrics.last.${page.period}`), from: page.now - PERIOD_LONG[page.period], to: page.now, gap: gapOf(page.step), time: say }
  return (
    <LayerCard
      title={<Link className="hover:underline" to={`/nodes/${node.id}`}>{node.name}</Link>}
      actions={<StatusBadge status={node.status} />}
      wellClassName="flex flex-col gap-4"
    >
      {!online && node.last_seen ? <p className="text-sm text-err">{t('metrics.silent', { age: relativeAge(t, new Date(node.last_seen * 1000).toISOString()) })}</p> : null}
      {!node.points.length ? <p className="text-sm text-fg-dim">{t(online ? 'metrics.nodeNew' : 'metrics.nodeOff')}</p> : null}
      {online || node.points.length ? (
        <>
          <UsageChart
            {...shared}
            label={t('ui.cpu')}
            value={online ? percent(node.cpu, locale) : t('usage.noData')}
            points={node.points.map((point) => ({ at: point.at, value: point.cpu }))}
            peak={node.cpu_peak}
            max={100}
            cap={percent(100, locale)}
            format={(value) => percent(value, locale)}
            color="var(--chart-1)"
          />
          {total > 0 ? (
            <UsageChart
              {...shared}
              label={t('ui.memory')}
              value={online ? t('usage.of', { value: mb(Math.max(0, total - node.memory_free_mb)), whole: mb(total) }) : t('usage.noData')}
              points={node.points.map((point) => ({ at: point.at, value: Math.max(0, total - point.memory_free_mb) }))}
              peak={node.memory_peak}
              max={total}
              cap={mb(total)}
              format={mb}
              color="var(--chart-2)"
            />
          ) : null}
          {gaps(node.points, page.step).map((gap) => <p key={gap.from} className="text-sm text-fg-dim">{t('metrics.gap', { from: say(gap.from), to: say(gap.to) })}</p>)}
          {online && node.disk_free_mb > 0 ? (
            <p className="flex justify-between gap-3 text-sm">
              <span className="text-fg-dim">{t('ui.freeDisk')}</span>
              <span className="font-medium tabular-nums">{mb(node.disk_free_mb)}</span>
            </p>
          ) : null}
        </>
      ) : null}
    </LayerCard>
  )
}

function Apps({ page }: { page: Shown }) {
  const { t, locale } = useLocale()
  return (
    <LayerCard flush title={t('metrics.apps')} description={t(`metrics.apps.${page.period}`)}>
      <table className="nx-table nx-table--stack">
        <thead>
          <tr>{[t('application.kind'), t('ui.cpu'), t('ui.memory'), t('ui.state')].map((name) => <th key={name} scope="col">{name}</th>)}</tr>
        </thead>
        <tbody>
          {page.apps.map((app) => {
            const low = app.low || memoryLow(app.memory, app.memory_limit)
            const used = bytes(app.memory, locale)
            return (
              <tr key={app.id}>
                <td className="nx-cell-primary">
                  <Link to={app.kind === 'database' ? `/databases/${app.id}` : `/projects/${app.project_id}/${app.kind === 'compose' ? 'compose' : 'workloads'}/${app.id}`} className="inline-block min-h-6 min-w-6 leading-6 hover:underline [overflow-wrap:anywhere]">{app.name}</Link>
                  <span className="block text-sm font-normal text-fg-dim [overflow-wrap:anywhere]">{[app.project, app.environment].filter(Boolean).join(' / ')}</span>
                </td>
                <td data-label={t('ui.cpu')}>{percent(app.cpu, locale)}</td>
                <td data-label={t('ui.memory')}>{app.memory_limit ? t('usage.of', { value: used, whole: bytes(app.memory_limit, locale) }) : app.kind === 'compose' ? t(app.services === 1 ? 'usage.oneService' : 'usage.services', { value: used, n: app.services }) : t('usage.free', { value: used })}</td>
                <td data-label={t('ui.state')}><StatusBadge tone={low ? 'warn' : 'ok'} label={t(low ? 'metrics.appLow' : 'metrics.appFine')} /></td>
              </tr>
            )
          })}
        </tbody>
      </table>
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
