import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import {
  Activity,
  FolderKanban,
  Gauge,
  GitBranch,
  Globe,
  MemoryStick,
  Plus,
  Search,
  Server,
  Terminal,
} from 'lucide-react'
import {
  Area,
  AreaChart,
  CartesianGrid,
  Legend,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import type { SessionUser } from '../auth/services/session'
import type { Project, Workload } from '../../gen/v1/workload_pb'
import type { Node } from '../../gen/v1/agent_pb'
import type { ObservabilityAlertEvent } from '../../gen/v1/metrics_pb'
import { isRemoving } from '../projects/lib/removal'
import { listProjects, listWorkloads } from '../projects/services/projects-api'
import { listNodes } from '../nodes/services/nodes-api'
import { getClusterMetrics, listAlerts } from '../observability/services/observability-api'
import {
  buildAgentSeries,
  ensureReadableSeries,
  liveGaugePoint,
  type AgentChartPoint,
} from './lib/agent-metrics-series'
import { relativeAge, shortId } from '../../shared/lib/format'
import { statusLabel } from '../../shared/ui/status-badge'
import { statusBadgeVariant } from '../../shared/ui/status-badge'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { useLocale } from '../../shared/i18n'
import { SharedVariablesUsageCard } from './SharedVariablesUsageCard'

interface OverviewPageProps {
  user: SessionUser
}

interface AppRow {
  id: string
  name: string
  projectId: string
  projectName: string
  status: string
  zone: string
  replicas: number
  runtime: string
  image: string
  error: string
  cpu: number | null
  memory: number | null
  commit: string
  ago: string
}

function mbToGb(mb: number) {
  return mb / 1024
}

function formatGb(value: number) {
  if (!Number.isFinite(value) || value <= 0) return '0'
  return value >= 10 ? value.toFixed(0) : value.toFixed(1)
}

function nodeMem(node: Node) {
  const totalMb = Number(node.capabilities?.memoryTotalMb ?? 0)
  const freeMb = Number(node.memoryFreeMb ?? 0)
  return { totalMb, freeMb, usedMb: totalMb > 0 ? Math.max(0, totalMb - freeMb) : 0 }
}

export function OverviewPage({ user }: OverviewPageProps) {
  const { t } = useLocale()
  const navigate = useNavigate()
  const [projects, setProjects] = useState<Project[]>([])
  const [nodes, setNodes] = useState<Node[]>([])
  const [apps, setApps] = useState<AppRow[]>([])
  const [alerts, setAlerts] = useState<ObservabilityAlertEvent[]>([])
  const [chart, setChart] = useState<AgentChartPoint[]>([])
  const [query, setQuery] = useState('')
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    let cancelled = false

    async function refresh() {
      try {
        const [projectItems, nodeItems, metrics, alertResp] = await Promise.all([
          listProjects(),
          listNodes(),
          getClusterMetrics().catch(() => null),
          listAlerts().catch(() => null),
        ])
        if (cancelled) return
        setProjects(projectItems)
        setNodes(nodeItems)
        if (alertResp?.events) setAlerts(alertResp.events.slice(0, 12))
        let series = buildAgentSeries(metrics?.samples ?? [])
        // Fallback: gauges on nodes update every heartbeat even before metric_samples history exists (#200).
        if (series.length === 0) {
          const live = nodeItems.filter((node) => node.status === 'online')
          if (live.length > 0) {
            const cpu = live.reduce((sum, node) => sum + (node.cpuUsagePercent || 0), 0) / live.length
            const memFree = live.reduce((sum, node) => sum + Number(node.memoryFreeMb || 0), 0) / live.length
            series = [liveGaugePoint({ cpuPercent: cpu, memFreeMb: memFree })]
          }
        }
        setChart(ensureReadableSeries(series))

        const rows: AppRow[] = []
        await Promise.all(projectItems.map(async (project) => {
          try {
            const workloads = await listWorkloads(project.id)
            for (const workload of workloads) {
              if (isRemoving(workload.status)) continue
              rows.push(toAppRow(workload, project, nodeItems))
            }
          } catch {
            /* keep partial */
          }
        }))
        if (!cancelled) {
          rows.sort((a, b) => a.name.localeCompare(b.name))
          setApps(rows)
        }
      } catch {
        if (!cancelled) {
          setProjects([])
          setNodes([])
          setApps([])
          setChart([])
        }
      } finally {
        if (!cancelled) setLoading(false)
      }
    }

    void refresh()
    const timer = window.setInterval(() => { void refresh() }, 5000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [])

  const onlineNodes = nodes.filter((node) => node.status === 'online')
  const online = onlineNodes.length
  const avgCpu = onlineNodes.length
    ? onlineNodes.reduce((sum, node) => sum + (node.cpuUsagePercent || 0), 0) / onlineNodes.length
    : 0

  const memTotals = onlineNodes.reduce((acc, node) => {
    const { totalMb, freeMb, usedMb } = nodeMem(node)
    return {
      totalMb: acc.totalMb + totalMb,
      freeMb: acc.freeMb + freeMb,
      usedMb: acc.usedMb + usedMb,
    }
  }, { totalMb: 0, freeMb: 0, usedMb: 0 })

  const memLabel = (() => {
    if (loading) return '—'
    if (memTotals.totalMb > 0) {
      return `${formatGb(mbToGb(memTotals.usedMb))} / ${formatGb(mbToGb(memTotals.totalMb))} GB`
    }
    if (memTotals.freeMb > 0) {
      return `${formatGb(mbToGb(memTotals.freeMb))} GB free`
    }
    return '—'
  })()

  const runningApps = apps.filter((app) => app.status === 'running').length
  const failedApps = apps.filter((app) => app.status === 'failed')
  const filteredApps = apps.filter((app) => app.name.toLowerCase().includes(query.toLowerCase()))

  const zones = useMemo(() => {
    const counts = new Map<string, { label: string; count: number }>()
    for (const node of nodes) {
      const key = node.zone || (node.isLocal ? 'local' : 'default')
      const current = counts.get(key) ?? { label: key, count: 0 }
      current.count += 1
      counts.set(key, current)
    }
    const total = Math.max(nodes.length, 1)
    return [...counts.entries()]
      .map(([name, meta]) => ({
        name,
        label: meta.label,
        pct: Math.round((meta.count / total) * 100),
      }))
      .sort((a, b) => b.pct - a.pct)
      .slice(0, 3)
  }, [nodes])

  const displayZones = loading
    ? []
    : zones.length
      ? zones
      : [{ name: 'local', label: 'local', pct: 100 }]
  const liveEvents = useMemo(() => buildEvents(apps, alerts, nodes), [apps, alerts, nodes])
  const incident = failedApps[0] ?? null
  const hasChart = chart.length > 0
  const needsOnboarding = !loading && (online === 0 || projects.length === 0 || apps.length === 0)

  const regionLine =
    displayZones.length === 1
      ? t('overview.regionsOne', { count: displayZones.length })
      : t('overview.regionsMany', { count: displayZones.length })

  const metrics = [
    {
      icon: Server,
      label: t('overview.metric.nodesOnline'),
      value: loading ? null : `${online}/${nodes.length}`,
      hint: t('overview.metric.nodesOnlineHint'),
    },
    {
      icon: Activity,
      label: t('overview.metric.avgCpu'),
      value: loading || !online ? null : `${Math.round(avgCpu)}%`,
      hint: 'cpu_usage_percent',
    },
    {
      icon: MemoryStick,
      label: t('overview.metric.memory'),
      value: loading ? null : memLabel,
      hint: memTotals.totalMb > 0 ? t('overview.metric.memoryUsedHint') : t('overview.metric.memoryWaitHint'),
    },
    {
      icon: Gauge,
      label: t('overview.metric.appsRunning'),
      value: loading ? null : String(runningApps),
      hint: t('overview.metric.appsTotalHint', { count: apps.length }),
    },
  ]

  const appTableHeaders = [
    t('overview.table.name'),
    t('overview.table.status'),
    t('overview.table.region'),
    t('overview.table.instances'),
    t('overview.table.nodeCpu'),
    t('overview.table.nodeRam'),
    t('overview.table.lastDeploy'),
  ]

  return (
    <section className="flex flex-col gap-4" aria-busy={loading}>
      {loading ? (
        <span className="sr-only">{t('common.loading')}</span>
      ) : null}
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <span className="size-1.5 rounded-full bg-emerald-500" aria-hidden />
            {regionLine}
          </div>
          <h1 className="text-2xl font-semibold tracking-tight">{t('overview.title')}</h1>
          <p className="text-sm text-muted-foreground">{t('overview.subtitle')}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant="outline" className="gap-1 font-normal">
            <Terminal data-icon="inline-start" />
            norix deploy
          </Badge>
          <Badge variant="secondary" className="gap-1 font-normal">
            <GitBranch data-icon="inline-start" />
            main
          </Badge>
          <Button asChild size="sm">
            <Link to="/projects">
              <Plus data-icon="inline-start" />
              {t('projects.new')}
            </Link>
          </Button>
        </div>
      </header>

      <SharedVariablesUsageCard />

      {needsOnboarding ? (
        <Card>
          <CardHeader>
            <CardTitle>{t('overview.getStarted')}</CardTitle>
            <CardDescription>
              {t('overview.getStartedBody')}{' '}
              <a
                className="underline underline-offset-4"
                href="https://github.com/D2LE2/norix/blob/main/docs/user/getting-started.md"
                target="_blank"
                rel="noreferrer"
              >
                {t('overview.gettingStarted')}
              </a>
            </CardDescription>
          </CardHeader>
          <CardContent className="grid gap-3 md:grid-cols-3">
            <OnboardingStep
              done={online > 0}
              title={t('overview.onboard.nodeTitle')}
              body={t('overview.onboard.nodeBody')}
              to="/nodes"
              cta={t('nav.nodes')}
              doneLabel={t('common.done')}
              todoLabel={t('common.todo')}
            />
            <OnboardingStep
              done={apps.length > 0}
              title={t('overview.onboard.deployTitle')}
              body={t('overview.onboard.deployBody')}
              to="/projects"
              cta={t('nav.projects')}
              doneLabel={t('common.done')}
              todoLabel={t('common.todo')}
            />
            <OnboardingStep
              done={false}
              title={t('overview.onboard.domainTitle')}
              body={t('overview.onboard.domainBody')}
              to="/domains"
              cta={t('nav.domains')}
              doneLabel={t('common.done')}
              todoLabel={t('common.todo')}
            />
          </CardContent>
        </Card>
      ) : null}

      <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
        <div className="relative max-w-md flex-1">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" aria-hidden />
          <Input
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            aria-label={t('overview.searchApps')}
            placeholder={t('overview.searchAppsPlaceholder')}
            className="pl-8"
          />
        </div>
        <div className="flex flex-wrap gap-2">
          <Button asChild variant="outline" size="sm">
            <Link to="/nodes"><Server data-icon="inline-start" /> {t('overview.link.nodes')}</Link>
          </Button>
          <Button asChild variant="outline" size="sm">
            <Link to="/projects"><FolderKanban data-icon="inline-start" /> {t('nav.projects')}</Link>
          </Button>
          <Button asChild variant="outline" size="sm">
            <Link to="/domains"><Globe data-icon="inline-start" /> {t('nav.domains')}</Link>
          </Button>
        </div>
      </div>

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        {metrics.map((item) => (
          <Card key={item.label} size="sm">
            <CardHeader className="flex flex-row items-center justify-between gap-2 space-y-0 pb-0">
              <CardDescription>{item.label}</CardDescription>
              <item.icon className="size-4 text-muted-foreground" aria-hidden />
            </CardHeader>
            <CardContent>
              {item.value == null ? (
                <Skeleton className="h-8 w-20" />
              ) : (
                <div className="text-2xl font-semibold tracking-tight">{item.value}</div>
              )}
              <p className="mt-1 text-xs text-muted-foreground">{item.hint}</p>
            </CardContent>
          </Card>
        ))}
      </div>

      <div className="grid gap-4 xl:grid-cols-[1.6fr_1fr]">
        <Card>
          <CardHeader className="flex flex-row items-start justify-between gap-2">
            <div>
              <CardTitle>{t('overview.agentMetrics')}</CardTitle>
              <CardDescription>{t('overview.agentMetricsDesc')}</CardDescription>
            </div>
            <div className="flex shrink-0 flex-col items-end gap-1 text-xs text-muted-foreground sm:flex-row sm:items-center sm:gap-3">
              <span className="inline-flex items-center gap-1.5">
                <span className="size-2 rounded-full bg-chart-1" aria-hidden /> {t('overview.chart.cpuPct')}
              </span>
              <span className="inline-flex items-center gap-1.5">
                <span className="size-2 rounded-full bg-chart-4" aria-hidden /> {t('overview.chart.freeRamGb')}
              </span>
            </div>
          </CardHeader>
          <CardContent>
            <div className="h-64 w-full min-h-[16rem]">
              {hasChart ? (
                <ResponsiveContainer width="100%" height="100%" minHeight={240}>
                  <AreaChart data={chart} margin={{ top: 12, right: 12, left: 4, bottom: 8 }}>
                    <defs>
                      <linearGradient id="ovCpuFill" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="0%" stopColor="var(--chart-1)" stopOpacity={0.35} />
                        <stop offset="100%" stopColor="var(--chart-1)" stopOpacity={0} />
                      </linearGradient>
                      <linearGradient id="ovMemFill" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="0%" stopColor="var(--chart-4)" stopOpacity={0.2} />
                        <stop offset="100%" stopColor="var(--chart-4)" stopOpacity={0} />
                      </linearGradient>
                    </defs>
                    <CartesianGrid stroke="var(--border)" strokeDasharray="3 3" vertical={false} />
                    <XAxis
                      dataKey="h"
                      stroke="var(--muted-foreground)"
                      fontSize={11}
                      tickLine={false}
                      axisLine={false}
                      interval="preserveStartEnd"
                      minTickGap={28}
                    />
                    <YAxis
                      yAxisId="cpu"
                      domain={[0, 100]}
                      ticks={[0, 25, 50, 75, 100]}
                      stroke="var(--muted-foreground)"
                      fontSize={11}
                      tickLine={false}
                      axisLine={false}
                      width={44}
                      tickFormatter={(value: number) => `${value}%`}
                    />
                    <YAxis
                      yAxisId="mem"
                      orientation="right"
                      domain={[0, (dataMax: number) => Math.max(1, Math.ceil(Number(dataMax) || 0))]}
                      stroke="var(--muted-foreground)"
                      fontSize={11}
                      tickLine={false}
                      axisLine={false}
                      width={48}
                      tickFormatter={(value: number) => `${value} GB`}
                    />
                    <Tooltip
                      contentStyle={{
                        background: 'var(--card)',
                        border: '1px solid var(--border)',
                        borderRadius: 8,
                        fontSize: 12,
                      }}
                      formatter={(value, name) => {
                        const n = typeof value === 'number' ? value : Number(value)
                        if (!Number.isFinite(n)) return ['—', String(name)]
                        if (name === t('overview.chart.cpuPct')) return [`${n}%`, String(name)]
                        return [`${n} GB`, String(name)]
                      }}
                    />
                    <Legend
                      verticalAlign="bottom"
                      height={28}
                      wrapperStyle={{ fontSize: 12, color: 'var(--muted-foreground)' }}
                    />
                    <Area
                      yAxisId="cpu"
                      type="monotone"
                      dataKey="cpu"
                      name={t('overview.chart.cpuPct')}
                      stroke="var(--chart-1)"
                      strokeWidth={2}
                      fill="url(#ovCpuFill)"
                      connectNulls
                      dot={{ r: 3, strokeWidth: 0, fill: 'var(--chart-1)' }}
                      activeDot={{ r: 5 }}
                      isAnimationActive={false}
                    />
                    <Area
                      yAxisId="mem"
                      type="monotone"
                      dataKey="memFreeGb"
                      name={t('overview.chart.freeRamGb')}
                      stroke="var(--chart-4)"
                      strokeWidth={2}
                      fill="url(#ovMemFill)"
                      connectNulls
                      dot={{ r: 3, strokeWidth: 0, fill: 'var(--chart-4)' }}
                      activeDot={{ r: 5 }}
                      isAnimationActive={false}
                    />
                  </AreaChart>
                </ResponsiveContainer>
              ) : loading ? (
                <div className="flex h-full flex-col justify-end gap-2">
                  <Skeleton className="h-36 w-full" />
                  <Skeleton className="h-3 w-1/3" />
                </div>
              ) : (
                <Empty className="h-full min-h-[16rem] border border-dashed">
                  <EmptyHeader>
                    <EmptyMedia variant="icon"><Activity /></EmptyMedia>
                    <EmptyTitle>
                      {online === 0 ? t('overview.noMetricsOfflineTitle') : t('overview.noMetricsTitle')}
                    </EmptyTitle>
                    <EmptyDescription>
                      {online === 0 ? t('overview.noMetricsOfflineDesc') : t('overview.noMetricsDesc')}
                    </EmptyDescription>
                  </EmptyHeader>
                  {online === 0 ? (
                    <EmptyContent>
                      <Button asChild size="sm" variant="outline">
                        <Link to="/nodes">{t('overview.link.nodes')}</Link>
                      </Button>
                    </EmptyContent>
                  ) : null}
                </Empty>
              )}
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>{t('overview.regionsHealth')}</CardTitle>
            <CardDescription>{t('overview.regionsHealthDesc')}</CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            {loading ? (
              <div className="flex flex-col gap-3" aria-hidden>
                <Skeleton className="h-3 w-full" />
                <Skeleton className="h-1.5 w-full rounded-full" />
                <Skeleton className="h-3 w-4/5" />
                <Skeleton className="h-1.5 w-full rounded-full" />
              </div>
            ) : (
            <ul className="flex flex-col gap-3">
              {displayZones.map((zone) => (
                <li key={zone.name} className="flex flex-col gap-1.5">
                  <div className="flex items-center justify-between text-sm">
                    <span className="font-mono text-xs text-muted-foreground">{zone.name}</span>
                    <span className="font-mono text-xs">{zone.pct}%</span>
                  </div>
                  <div className="h-1.5 overflow-hidden rounded-full bg-muted">
                    <div className="h-full rounded-full bg-primary" style={{ width: `${zone.pct}%` }} />
                  </div>
                </li>
              ))}
            </ul>
            )}
            {loading ? (
              <Skeleton className="h-16 w-full rounded-lg" />
            ) : incident ? (
              <div className="rounded-lg border border-destructive/30 bg-destructive/5 p-3 text-sm" role="status">
                <div className="font-medium text-destructive">{t('overview.incidentActive')}</div>
                <p className="mt-1 text-muted-foreground">
                  <button
                    type="button"
                    className="font-medium text-foreground underline underline-offset-4"
                    onClick={() => navigate(`/projects/${incident.projectId}`)}
                  >
                    {incident.name}
                  </button>
                  {' '}
                  {incident.error || t('overview.incidentFailing', { zone: incident.zone })}
                </p>
              </div>
            ) : (
              <div className="rounded-lg border bg-muted/40 p-3 text-sm" role="status">
                <div className="font-medium">{t('overview.noIncidents')}</div>
                <p className="mt-1 text-muted-foreground">
                  {t('overview.noIncidentsMeta', {
                    online,
                    total: nodes.length || 0,
                    projects: projects.length,
                    user: user.name || user.email,
                  })}
                </p>
              </div>
            )}
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader className="flex flex-row items-center justify-between gap-2">
          <div>
            <CardTitle>{t('overview.applications')}</CardTitle>
            <CardDescription>
              {loading
                ? t('common.loading')
                : filteredApps.length === 1
                  ? t('common.oneResult', { count: filteredApps.length })
                  : t('common.manyResults', { count: filteredApps.length })}
            </CardDescription>
          </div>
        </CardHeader>
        <CardContent>
          {loading ? (
            <div className="flex flex-col gap-2">
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-10 w-3/4" />
            </div>
          ) : filteredApps.length === 0 ? (
            <Empty className="border border-dashed py-10">
              <EmptyHeader>
                <EmptyMedia variant="icon"><FolderKanban /></EmptyMedia>
                <EmptyTitle>{t('overview.noAppsTitle')}</EmptyTitle>
                <EmptyDescription>{t('overview.noAppsDesc')}</EmptyDescription>
              </EmptyHeader>
              <EmptyContent>
                <Button asChild size="sm">
                  <Link to="/projects">{t('projects.new')}</Link>
                </Button>
              </EmptyContent>
            </Empty>
          ) : (
            <div className="overflow-x-auto rounded-lg border">
              <table className="w-full min-w-[720px] text-left text-sm">
                <thead className="border-b bg-muted/40 text-xs text-muted-foreground">
                  <tr>
                    {appTableHeaders.map((header) => (
                      <th key={header} className="px-3 py-2 font-medium">{header}</th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {filteredApps.slice(0, 8).map((app) => (
                    <tr
                      key={app.id}
                      className="cursor-pointer border-b last:border-0 hover:bg-muted/30"
                      onClick={() => navigate(`/projects/${app.projectId}/workloads/${app.id}`)}
                    >
                      <td className="px-3 py-2.5">
                        <button
                          type="button"
                          className="font-medium underline-offset-4 hover:underline"
                          onClick={(event) => {
                            event.stopPropagation()
                            navigate(`/projects/${app.projectId}/workloads/${app.id}`)
                          }}
                        >
                          {app.name}
                        </button>
                        <div className="text-xs text-muted-foreground">{app.projectName} · {app.runtime}</div>
                      </td>
                      <td className="px-3 py-2.5">
                        <Badge variant={statusBadgeVariant(app.status)}>{statusLabel(app.status)}</Badge>
                      </td>
                      <td className="px-3 py-2.5 font-mono text-xs">{app.zone}</td>
                      <td className="px-3 py-2.5 font-mono text-xs">{app.replicas}</td>
                      <td className="px-3 py-2.5">{app.cpu == null ? <span className="text-muted-foreground">—</span> : <UsageBar value={app.cpu} />}</td>
                      <td className="px-3 py-2.5">{app.memory == null ? <span className="text-muted-foreground">—</span> : <UsageBar value={app.memory} />}</td>
                      <td className="px-3 py-2.5 font-mono text-xs text-muted-foreground">{app.commit} · {app.ago}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Terminal className="size-4" aria-hidden />
            {t('overview.liveEvents')}
          </CardTitle>
          <CardDescription>{t('overview.liveEventsDesc')}</CardDescription>
        </CardHeader>
        <CardContent>
          {liveEvents.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('overview.noEvents')}</p>
          ) : (
            <ul className="flex flex-col gap-2">
              {liveEvents.map((event) => (
                <li
                  key={event.id}
                  className="grid gap-1 rounded-lg border px-3 py-2 text-sm sm:grid-cols-[5.5rem_4.5rem_1fr] sm:items-center sm:gap-3"
                >
                  <span className="font-mono text-xs text-muted-foreground">{event.time}</span>
                  <Badge
                    variant={event.tone === 'danger' ? 'destructive' : event.tone === 'warn' ? 'secondary' : 'outline'}
                    className="w-fit"
                  >
                    {event.level}
                  </Badge>
                  <div className="min-w-0">
                    <span className="font-medium">{event.subject}</span>
                    <span className="text-muted-foreground"> — {event.detail}</span>
                  </div>
                </li>
              ))}
            </ul>
          )}
        </CardContent>
      </Card>
    </section>
  )
}

function OnboardingStep({
  done,
  title,
  body,
  to,
  cta,
  doneLabel,
  todoLabel,
}: {
  done: boolean
  title: string
  body: string
  to: string
  cta: string
  doneLabel: string
  todoLabel: string
}) {
  return (
    <div className={`rounded-lg border p-3 ${done ? 'border-emerald-500/30 bg-emerald-500/5' : 'bg-muted/20'}`}>
      <div className="flex items-center justify-between gap-2">
        <strong className="text-sm">{title}</strong>
        {done ? <Badge variant="default">{doneLabel}</Badge> : <Badge variant="outline">{todoLabel}</Badge>}
      </div>
      <p className="mt-1 text-xs text-muted-foreground">{body}</p>
      <Link className="mt-2 inline-block text-xs font-medium underline underline-offset-4" to={to}>
        {cta} →
      </Link>
    </div>
  )
}

function UsageBar({ value }: { value: number }) {
  return (
    <div className="flex items-center gap-2">
      <div className="h-1.5 w-16 overflow-hidden rounded-full bg-muted">
        <div
          className={`h-full rounded-full ${value > 70 ? 'bg-amber-500' : 'bg-primary'}`}
          style={{ width: `${Math.min(100, Math.max(0, value))}%` }}
        />
      </div>
      <span className="font-mono text-xs text-muted-foreground">{value}%</span>
    </div>
  )
}

function runtimeLabel(workload: Workload) {
  if (workload.sourceKind === 'git') return 'git'
  if (workload.requireKvm) return 'Cloud Hypervisor'
  const value = Number(workload.runtime)
  if (value === 3) return 'Cloud Hypervisor'
  if (value === 4) return 'WASM'
  if (value === 2) return 'Compose'
  return 'Docker'
}

function toAppRow(workload: Workload, project: Project, nodes: Node[]): AppRow {
  const node = nodes.find((item) => item.id === workload.assignedNodeId)
  const running = workload.status === 'running'
  let cpu: number | null = null
  let memory: number | null = null
  if (running && node) {
    cpu = Math.round(Number(node.cpuUsagePercent || 0))
    const { totalMb, usedMb } = nodeMem(node)
    if (totalMb > 0) memory = Math.round((usedMb / totalMb) * 100)
  }
  const gen = String(workload.observedGeneration || workload.desiredGeneration || workload.id)
  return {
    id: workload.id,
    name: workload.name,
    projectId: project.id,
    projectName: project.name,
    status: workload.status || 'pending',
    zone: workload.preferredZone || node?.zone || 'default',
    replicas: running || workload.status === 'building' || workload.status === 'deploying' ? (workload.replicaCount || 1) : 0,
    runtime: runtimeLabel(workload),
    image: workload.imageOrSource || '',
    error: workload.lastError || '',
    cpu,
    memory,
    commit: shortId(gen, 7),
    ago: workload.status === 'building' || workload.status === 'deploying' ? 'now' : 'live',
  }
}

function buildEvents(
  apps: AppRow[],
  alerts: ObservabilityAlertEvent[],
  nodes: Node[],
) {
  const events: Array<{ id: string; time: string; level: string; tone: string; subject: string; detail: string }> = []

  for (const alert of alerts.slice(0, 5)) {
    const created = alert.createdAt ? new Date(Number(alert.createdAt) * (Number(alert.createdAt) > 1e12 ? 1 : 1000)) : null
    events.push({
      id: `alert-${alert.id}`,
      time: created ? created.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' }) : '—',
      level: 'info',
      tone: (alert.status || '').toLowerCase().includes('fail') || (alert.status || '').toLowerCase().includes('error') ? 'danger' : 'info',
      subject: 'alert',
      detail: alert.message || 'Observability alert',
    })
  }

  for (const app of apps.filter((item) => item.status === 'failed').slice(0, 4)) {
    events.push({
      id: `app-fail-${app.id}`,
      time: new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' }),
      level: 'error',
      tone: 'danger',
      subject: app.name,
      detail: app.error || 'Health check failed',
    })
  }

  for (const app of apps.filter((item) => item.status === 'building' || item.status === 'deploying').slice(0, 3)) {
    events.push({
      id: `app-busy-${app.id}`,
      time: new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' }),
      level: 'info',
      tone: 'info',
      subject: app.name,
      detail: `${statusLabel(app.status)} · project ${app.projectName}`,
    })
  }

  for (const node of nodes.filter((item) => item.status !== 'online').slice(0, 3)) {
    events.push({
      id: `node-${node.id}`,
      time: relativeAge(node.lastSeenAt),
      level: 'warn',
      tone: 'warn',
      subject: node.name,
      detail: `Node ${node.status || 'offline'}`,
    })
  }

  if (events.length === 0) {
    for (const app of apps.filter((item) => item.status === 'running').slice(0, 4)) {
      events.push({
        id: `app-ok-${app.id}`,
        time: new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' }),
        level: 'info',
        tone: 'info',
        subject: app.name,
        detail: `Active · ${app.zone} · ${app.replicas} instance${app.replicas === 1 ? '' : 's'}`,
      })
    }
  }

  return events.slice(0, 8)
}
