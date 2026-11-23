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
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import type { SessionUser } from '../auth/services/session'
import type { Project, Workload } from '../../gen/v1/workload_pb'
import type { Node } from '../../gen/v1/agent_pb'
import type { MetricSample, ObservabilityAlertEvent } from '../../gen/v1/metrics_pb'
import { listProjects, listWorkloads } from '../projects/services/projects-api'
import { listNodes } from '../nodes/services/nodes-api'
import { getClusterMetrics, listAlerts } from '../observability/services/observability-api'
import { relativeAge, shortId } from '../../shared/lib/format'
import { statusLabel } from '../../shared/ui/StatusPill'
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

interface ChartPoint {
  h: string
  cpu: number
  memFreeGb: number
}

function statusBadgeVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  if (status === 'running' || status === 'online') return 'default'
  if (status === 'failed') return 'destructive'
  if (status === 'building' || status === 'deploying' || status === 'pending') return 'secondary'
  return 'outline'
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

function buildAgentSeries(samples: MetricSample[]): ChartPoint[] {
  const cpuByTs = new Map<number, number[]>()
  const memByTs = new Map<number, number[]>()

  for (const sample of samples) {
    const ts = Number(sample.timestamp || 0)
    if (!ts) continue
    const bucket = Math.floor(ts / 60) * 60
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
  return buckets.map((bucket) => {
    const cpuVals = cpuByTs.get(bucket) ?? []
    const memVals = memByTs.get(bucket) ?? []
    const cpu = cpuVals.length ? cpuVals.reduce((a, b) => a + b, 0) / cpuVals.length : 0
    const memFree = memVals.length ? memVals.reduce((a, b) => a + b, 0) / memVals.length : 0
    const date = new Date(bucket * (bucket > 1e12 ? 1 : 1000))
    return {
      h: date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }),
      cpu: Math.round(cpu * 10) / 10,
      memFreeGb: Math.round(mbToGb(memFree) * 10) / 10,
    }
  })
}

export function OverviewPage({ user }: OverviewPageProps) {
  const navigate = useNavigate()
  const [projects, setProjects] = useState<Project[]>([])
  const [nodes, setNodes] = useState<Node[]>([])
  const [apps, setApps] = useState<AppRow[]>([])
  const [alerts, setAlerts] = useState<ObservabilityAlertEvent[]>([])
  const [chart, setChart] = useState<ChartPoint[]>([])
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
        setChart(buildAgentSeries(metrics?.samples ?? []))

        const rows: AppRow[] = []
        await Promise.all(projectItems.map(async (project) => {
          try {
            const workloads = await listWorkloads(project.id)
            for (const workload of workloads) {
              if (workload.status === 'deleting') continue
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

  const displayZones = zones.length ? zones : [{ name: 'local', label: 'local', pct: 100 }]
  const liveEvents = useMemo(() => buildEvents(apps, alerts, nodes), [apps, alerts, nodes])
  const incident = failedApps[0] ?? null
  const hasChart = chart.length > 0
  const needsOnboarding = !loading && (online === 0 || projects.length === 0 || apps.length === 0)

  const metrics = [
    {
      icon: Server,
      label: 'Nodes online',
      value: loading ? null : `${online}/${nodes.length}`,
      hint: 'agent heartbeats',
    },
    {
      icon: Activity,
      label: 'Avg CPU',
      value: loading || !online ? null : `${Math.round(avgCpu)}%`,
      hint: 'cpu_usage_percent',
    },
    {
      icon: MemoryStick,
      label: 'Memory',
      value: loading ? null : memLabel,
      hint: memTotals.totalMb > 0 ? 'used / total from agent' : 'waiting for agent',
    },
    {
      icon: Gauge,
      label: 'Apps running',
      value: loading ? null : String(runningApps),
      hint: `${apps.length} total workloads`,
    },
  ]

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <span className="size-1.5 rounded-full bg-emerald-500" aria-hidden />
            Multi-node cluster · {displayZones.length} region{displayZones.length === 1 ? '' : 's'}
          </div>
          <h1 className="text-2xl font-semibold tracking-tight">Overview</h1>
          <p className="text-sm text-muted-foreground">
            Live metrics from node agents · Docker · KVM · WASM
          </p>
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
              New project
            </Link>
          </Button>
        </div>
      </header>

      {needsOnboarding ? (
        <Card>
          <CardHeader>
            <CardTitle>Get started</CardTitle>
            <CardDescription>
              Finish these steps once after bootstrap.{' '}
              <a
                className="underline underline-offset-4"
                href="https://github.com/xiron902224/norix/blob/main/docs/user/getting-started.md"
                target="_blank"
                rel="noreferrer"
              >
                Getting started
              </a>
            </CardDescription>
          </CardHeader>
          <CardContent className="grid gap-3 md:grid-cols-3">
            <OnboardingStep
              done={online > 0}
              title="1. Add a node"
              body="Create a join token and enroll an agent with Docker."
              to="/nodes"
              cta="Regions & nodes"
            />
            <OnboardingStep
              done={apps.length > 0}
              title="2. Deploy a sample app"
              body="Create a project, then deploy an image (e.g. nginx:alpine) or Git."
              to="/projects"
              cta="Projects"
            />
            <OnboardingStep
              done={false}
              title="3. Attach a domain"
              body="Publish a hostname once the app is running."
              to="/domains"
              cta="Domains"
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
            aria-label="Search apps"
            placeholder="Search apps…"
            className="pl-8"
          />
        </div>
        <div className="flex flex-wrap gap-2">
          <Button asChild variant="outline" size="sm">
            <Link to="/nodes"><Server data-icon="inline-start" /> Nodes</Link>
          </Button>
          <Button asChild variant="outline" size="sm">
            <Link to="/projects"><FolderKanban data-icon="inline-start" /> Projects</Link>
          </Button>
          <Button asChild variant="outline" size="sm">
            <Link to="/domains"><Globe data-icon="inline-start" /> Domains</Link>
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
          <CardHeader className="flex flex-row items-center justify-between gap-2">
            <div>
              <CardTitle>Agent metrics</CardTitle>
              <CardDescription>CPU % and free RAM from heartbeats</CardDescription>
            </div>
            <div className="flex gap-3 text-xs text-muted-foreground">
              <span className="inline-flex items-center gap-1.5">
                <span className="size-2 rounded-full bg-chart-1" aria-hidden /> CPU
              </span>
              <span className="inline-flex items-center gap-1.5">
                <span className="size-2 rounded-full bg-chart-4" aria-hidden /> Free RAM
              </span>
            </div>
          </CardHeader>
          <CardContent>
            <div className="h-56 w-full">
              {hasChart ? (
                <ResponsiveContainer width="100%" height="100%">
                  <AreaChart data={chart} margin={{ top: 8, right: 8, left: 0, bottom: 0 }}>
                    <defs>
                      <linearGradient id="ovCpuFill" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="0%" stopColor="var(--chart-1)" stopOpacity={0.35} />
                        <stop offset="100%" stopColor="var(--chart-1)" stopOpacity={0} />
                      </linearGradient>
                    </defs>
                    <XAxis dataKey="h" stroke="var(--muted-foreground)" fontSize={11} tickLine={false} axisLine={false} interval="preserveStartEnd" />
                    <YAxis stroke="var(--muted-foreground)" fontSize={11} tickLine={false} axisLine={false} width={40} />
                    <Tooltip
                      contentStyle={{
                        background: 'var(--card)',
                        border: '1px solid var(--border)',
                        borderRadius: 8,
                        fontSize: 12,
                      }}
                    />
                    <Area type="monotone" dataKey="cpu" name="CPU %" stroke="var(--chart-1)" strokeWidth={2} fill="url(#ovCpuFill)" />
                    <Area type="monotone" dataKey="memFreeGb" name="Free RAM GB" stroke="var(--chart-4)" strokeWidth={1.5} fill="transparent" />
                  </AreaChart>
                </ResponsiveContainer>
              ) : loading ? (
                <div className="flex h-full flex-col justify-end gap-2">
                  <Skeleton className="h-24 w-full" />
                  <Skeleton className="h-3 w-1/3" />
                </div>
              ) : (
                <Empty className="h-full border border-dashed">
                  <EmptyHeader>
                    <EmptyMedia variant="icon"><Activity /></EmptyMedia>
                    <EmptyTitle>No metric samples yet</EmptyTitle>
                    <EmptyDescription>Keep an agent online — heartbeats write CPU/RAM samples.</EmptyDescription>
                  </EmptyHeader>
                </Empty>
              )}
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Regions & health</CardTitle>
            <CardDescription>Zone distribution and incidents</CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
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
            {incident ? (
              <div className="rounded-lg border border-destructive/30 bg-destructive/5 p-3 text-sm" role="status">
                <div className="font-medium text-destructive">Active incident</div>
                <p className="mt-1 text-muted-foreground">
                  <button
                    type="button"
                    className="font-medium text-foreground underline underline-offset-4"
                    onClick={() => navigate(`/projects/${incident.projectId}`)}
                  >
                    {incident.name}
                  </button>
                  {' '}
                  {incident.error || `is failing health checks in ${incident.zone}.`}
                </p>
              </div>
            ) : (
              <div className="rounded-lg border bg-muted/40 p-3 text-sm" role="status">
                <div className="font-medium">No active incidents</div>
                <p className="mt-1 text-muted-foreground">
                  {online}/{nodes.length || 0} nodes online · {projects.length} projects · {user.name || user.email}
                </p>
              </div>
            )}
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader className="flex flex-row items-center justify-between gap-2">
          <div>
            <CardTitle>Applications</CardTitle>
            <CardDescription>
              {loading ? 'Loading…' : `${filteredApps.length} result${filteredApps.length === 1 ? '' : 's'}`}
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
                <EmptyTitle>No applications yet</EmptyTitle>
                <EmptyDescription>Create a project and deploy a workload to populate this list.</EmptyDescription>
              </EmptyHeader>
              <EmptyContent>
                <Button asChild size="sm">
                  <Link to="/projects">New project</Link>
                </Button>
              </EmptyContent>
            </Empty>
          ) : (
            <div className="overflow-x-auto rounded-lg border">
              <table className="w-full min-w-[720px] text-left text-sm">
                <thead className="border-b bg-muted/40 text-xs text-muted-foreground">
                  <tr>
                    {['Name', 'Status', 'Region', 'Instances', 'Node CPU', 'Node RAM', 'Last deploy'].map((header) => (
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
            Live events
          </CardTitle>
          <CardDescription>Alerts, deploys, and node status</CardDescription>
        </CardHeader>
        <CardContent>
          {liveEvents.length === 0 ? (
            <p className="text-sm text-muted-foreground">No events yet — deploy an app to populate this feed.</p>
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
}: {
  done: boolean
  title: string
  body: string
  to: string
  cta: string
}) {
  return (
    <div className={`rounded-lg border p-3 ${done ? 'border-emerald-500/30 bg-emerald-500/5' : 'bg-muted/20'}`}>
      <div className="flex items-center justify-between gap-2">
        <strong className="text-sm">{title}</strong>
        {done ? <Badge variant="default">Done</Badge> : <Badge variant="outline">Todo</Badge>}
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
