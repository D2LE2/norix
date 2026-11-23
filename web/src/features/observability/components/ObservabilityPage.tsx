import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { Loader2Icon, Search, Server } from 'lucide-react'
import { cn } from 'cn'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { listNodes } from '../../nodes/services/nodes-api'
import type { Node } from '../../../gen/v1/agent_pb'
import type { LogSegment, MetricSample, ObservabilityAlertEvent } from '../../../gen/v1/metrics_pb'
import { getClusterMetrics, listAlerts, queryLogs } from '../services/observability-api'

function nodeStatusVariant(status: string): 'default' | 'secondary' | 'destructive' {
  return status === 'online' ? 'default' : 'destructive'
}

export function ObservabilityPage() {
  const [nodes, setNodes] = useState<Node[]>([])
  const [samples, setSamples] = useState<MetricSample[]>([])
  const [events, setEvents] = useState<ObservabilityAlertEvent[]>([])
  const [logs, setLogs] = useState<LogSegment[]>([])
  const [logQuery, setLogQuery] = useState('')
  const [selectedId, setSelectedId] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [searchBusy, setSearchBusy] = useState(false)

  useEffect(() => {
    async function refresh() {
      try {
        const [nodeItems, metrics, alerts] = await Promise.all([
          listNodes(),
          getClusterMetrics().catch(() => null),
          listAlerts().catch(() => null),
        ])
        setNodes(nodeItems)
        if (metrics) setSamples(metrics.samples)
        if (alerts) setEvents(alerts.events)
        if (selectedId && !nodeItems.some((node) => node.id === selectedId)) setSelectedId('')
        setError('')
      } catch (cause) {
        setError(cause instanceof Error ? cause.message : 'Could not load metrics')
      } finally {
        setLoading(false)
      }
    }
    void refresh()
    const timer = window.setInterval(() => { void refresh() }, 5000)
    return () => window.clearInterval(timer)
  }, [])

  useEffect(() => {
    setSearchBusy(true)
    void queryLogs({ query: logQuery, limit: 80 })
      .then((response) => setLogs(response.segments))
      .catch(() => setLogs([]))
      .finally(() => setSearchBusy(false))
  }, [logQuery])

  const online = nodes.filter((node) => node.status === 'online')
  const selected = nodes.find((node) => node.id === selectedId) ?? null
  const avgCpu = online.length
    ? (online.reduce((sum, node) => sum + Number(node.cpuUsagePercent ?? 0), 0) / online.length).toFixed(1)
    : null
  const freeMemGb = online.length
    ? Math.round(online.reduce((sum, node) => sum + Number(node.memoryFreeMb ?? 0), 0) / 1024)
    : null

  const tableRows = useMemo(() => nodes, [nodes])

  function onSearch(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    setLogQuery(String(form.get('q') ?? '').trim())
  }

  const metrics = [
    { label: 'Nodes online', value: loading ? null : String(online.length) },
    { label: 'Avg CPU', value: avgCpu != null ? `${avgCpu}%` : '—' },
    { label: 'Free RAM', value: freeMemGb != null ? `${freeMemGb} GB` : '—' },
    { label: 'Samples', value: loading ? null : String(samples.length) },
    { label: 'Alerts', value: loading ? null : String(events.length) },
  ]

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-1">
        <h1 className="text-2xl font-semibold tracking-tight">Observability</h1>
        <p className="text-sm text-muted-foreground">Node telemetry, log search, samples, and alerts</p>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
        {metrics.map((item) => (
          <Card key={item.label} size="sm">
            <CardHeader className="pb-2">
              <CardDescription>{item.label}</CardDescription>
              <CardTitle className="text-2xl tabular-nums">
                {item.value === null ? <Skeleton className="h-7 w-10" /> : item.value}
              </CardTitle>
            </CardHeader>
          </Card>
        ))}
      </div>

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(280px,380px)]">
        <Card>
          <CardHeader>
            <CardTitle>Nodes</CardTitle>
            <CardDescription>
              {loading ? '…' : `${nodes.length} node${nodes.length === 1 ? '' : 's'}`}
              {' · '}
              Poll every 5s · {samples.length} recent samples
            </CardDescription>
          </CardHeader>
          <CardContent>
            {loading ? (
              <Skeleton className="h-24 w-full" />
            ) : nodes.length === 0 ? (
              <Empty className="border border-dashed py-10">
                <EmptyHeader>
                  <EmptyMedia variant="icon"><Server /></EmptyMedia>
                  <EmptyTitle>No nodes</EmptyTitle>
                  <EmptyDescription>No enrolled nodes.</EmptyDescription>
                </EmptyHeader>
              </Empty>
            ) : (
              <div className="overflow-x-auto rounded-lg border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Node</TableHead>
                      <TableHead>Status</TableHead>
                      <TableHead>CPU</TableHead>
                      <TableHead>Free RAM</TableHead>
                      <TableHead>Free disk</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {tableRows.map((node) => (
                      <TableRow
                        key={node.id}
                        className={cn('cursor-pointer', selectedId === node.id && 'bg-muted')}
                        onClick={() => setSelectedId(node.id)}
                      >
                        <TableCell>
                          <div className="flex flex-col gap-0.5">
                            <span className="font-medium">{node.name}</span>
                            <span className="font-mono text-xs text-muted-foreground">{node.id}</span>
                          </div>
                        </TableCell>
                        <TableCell>
                          <Badge variant={nodeStatusVariant(node.status || 'offline')}>
                            {node.status || 'offline'}
                          </Badge>
                        </TableCell>
                        <TableCell>{Number(node.cpuUsagePercent || 0).toFixed(1)}%</TableCell>
                        <TableCell>{String(node.memoryFreeMb || 0)} MB</TableCell>
                        <TableCell>{String(node.diskFreeMb || 0)} MB</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">Detail</CardTitle>
            <CardDescription>
              {selected ? selected.name : 'Select a node or search logs / review alerts below.'}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            {selected ? (
              <dl className="grid grid-cols-1 gap-2 text-sm">
                <div className="flex justify-between gap-2"><dt className="text-muted-foreground">ID</dt><dd className="font-mono text-xs">{selected.id}</dd></div>
                <div className="flex justify-between gap-2"><dt className="text-muted-foreground">CPU</dt><dd>{Number(selected.cpuUsagePercent || 0).toFixed(1)}%</dd></div>
                <div className="flex justify-between gap-2"><dt className="text-muted-foreground">Free RAM</dt><dd>{String(selected.memoryFreeMb || 0)} MB</dd></div>
                <div className="flex justify-between gap-2"><dt className="text-muted-foreground">Free disk</dt><dd>{String(selected.diskFreeMb || 0)} MB</dd></div>
              </dl>
            ) : (
              <p className="text-sm text-muted-foreground">Select a node from the table.</p>
            )}

            <div className="flex flex-col gap-2 border-t pt-4">
              <h4 className="text-sm font-medium">Search logs</h4>
              <form className="flex flex-col gap-2" onSubmit={onSearch}>
                <Field>
                  <FieldLabel htmlFor="obs-log-q">Query</FieldLabel>
                  <Input id="obs-log-q" name="q" placeholder="Search logs…" defaultValue={logQuery} />
                </Field>
                <Button type="submit" size="sm" variant="outline" disabled={searchBusy}>
                  <Search data-icon="inline-start" />
                  {searchBusy ? <Loader2Icon className="size-4 animate-spin" /> : 'Search'}
                </Button>
              </form>
              {logs.length === 0 ? (
                <p className="text-sm text-muted-foreground">No matching lines.</p>
              ) : (
                <ul className="max-h-[180px] overflow-auto flex flex-col gap-2 text-sm">
                  {logs.slice(0, 20).map((line) => (
                    <li key={line.id} className="flex flex-col gap-0.5">
                      <Badge variant="outline" className="w-fit">{line.level || 'info'}</Badge>
                      <p className="font-mono text-xs break-all">{line.body}</p>
                    </li>
                  ))}
                </ul>
              )}
            </div>

            <div className="flex flex-col gap-2 border-t pt-4">
              <h4 className="text-sm font-medium">Alerts</h4>
              {events.length === 0 ? (
                <p className="text-sm text-muted-foreground">No alert events.</p>
              ) : (
                <ul className="flex flex-col gap-2 text-sm">
                  {events.slice(0, 10).map((event) => (
                    <li key={event.id}>
                      <span className="font-medium">{event.status}</span>
                      <p className="text-muted-foreground">{event.message}</p>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </CardContent>
        </Card>
      </div>
    </section>
  )
}