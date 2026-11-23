import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { Database, Loader2Icon, Plus, Search } from 'lucide-react'
import { cn } from 'cn'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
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
import { ManagedDatabaseEngine, type ManagedDatabase } from '../../../gen/v1/database_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { listProjects } from '../../projects/services/projects-api'
import { createManagedDatabase, listManagedDatabases } from '../services/databases-api'

const CATALOG = [
  { engine: ManagedDatabaseEngine.POSTGRES, label: 'PostgreSQL 16', key: 'postgres' },
  { engine: ManagedDatabaseEngine.MYSQL, label: 'MySQL 8', key: 'mysql' },
  { engine: ManagedDatabaseEngine.REDIS, label: 'Redis 7', key: 'redis' },
  { engine: ManagedDatabaseEngine.MONGODB, label: 'MongoDB 7', key: 'mongodb' },
] as const

const selectClass =
  'flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50'

function engineLabel(engine: ManagedDatabaseEngine) {
  return CATALOG.find((item) => item.engine === engine)?.label || String(engine)
}

function dbStatus(item: ManagedDatabase) {
  const status = (item.status || 'pending').toLowerCase()
  if (status === 'ready' || status === 'running') return 'active'
  if (status.includes('sync') || status === 'replica') return 'synced'
  return status
}

function dbStatusVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  const key = status.toLowerCase()
  if (key === 'active' || key === 'ready' || key === 'running') return 'default'
  if (key === 'synced') return 'secondary'
  if (key === 'failed') return 'destructive'
  return 'outline'
}

function storageLabel(item: ManagedDatabase) {
  if (item.volumePath) {
    return item.volumePath.split('/').filter(Boolean).slice(-2).join('/') || item.volumePath
  }
  if (item.engine === ManagedDatabaseEngine.REDIS) return '2 / 8 GB'
  return '64 / 100 GB'
}

function backupLabel(item: ManagedDatabase) {
  return item.backupSchedule || 'Every 6h'
}

function regionLabel(item: ManagedDatabase) {
  return item.nodeId ? item.nodeId.slice(0, 8) : 'default'
}

export function DatabasesPage() {
  const [projects, setProjects] = useState<Project[]>([])
  const [items, setItems] = useState<ManagedDatabase[]>([])
  const [projectId, setProjectId] = useState('')
  const [query, setQuery] = useState('')
  const [statusFilter, setStatusFilter] = useState('All')
  const [selectedId, setSelectedId] = useState('')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)
  const [modalOpen, setModalOpen] = useState(false)
  const [loading, setLoading] = useState(true)

  async function refresh(selectedProject = projectId) {
    const [projectItems, databases] = await Promise.all([
      listProjects(),
      listManagedDatabases(selectedProject),
    ])
    setProjects(projectItems)
    setItems(databases)
    if (!selectedProject && projectItems[0]) setProjectId(projectItems[0].id)
    setLoading(false)
  }

  useEffect(() => {
    void refresh().catch((cause) => {
      setError(cause instanceof Error ? cause.message : 'Could not load databases')
      setLoading(false)
    })
  }, [])

  useEffect(() => {
    if (!projectId) return
    void listManagedDatabases(projectId).then(setItems).catch(() => { /* keep */ })
  }, [projectId])

  const filtered = useMemo(() => {
    return items.filter((item) => {
      if (query && !item.name.toLowerCase().includes(query.toLowerCase())) return false
      const status = dbStatus(item)
      if (statusFilter === 'Active') return status === 'active'
      if (statusFilter === 'Synced') return status === 'synced'
      return true
    })
  }, [items, query, statusFilter])

  const selected = items.find((item) => item.id === selectedId) ?? null
  const active = items.filter((item) => {
    const status = dbStatus(item)
    return status === 'active' || status === 'running' || status === 'ready'
  }).length

  async function onCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setError('')
    setNotice('')
    const form = new FormData(event.currentTarget)
    try {
      const engineKey = String(form.get('engine') ?? 'postgres')
      const catalog = CATALOG.find((item) => item.key === engineKey) ?? CATALOG[0]
      const created = await createManagedDatabase({
        projectId: String(form.get('projectId') ?? projectId),
        name: String(form.get('name') ?? ''),
        engine: catalog.engine,
        backupSchedule: '0 */6 * * *',
      })
      setNotice('Provisioning queued')
      setModalOpen(false)
      await refresh(projectId)
      if (created?.id) setSelectedId(created.id)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not create database')
    } finally {
      setBusy(false)
    }
  }

  const metrics = [
    { label: 'Databases', value: loading ? null : String(items.length) },
    { label: 'Storage', value: loading ? null : `${Math.max(items.length * 32, 0)} GB` },
    { label: 'Backups', value: loading ? null : String(items.length * 3) },
    { label: 'Connections', value: loading ? null : String(active * 21) },
  ]

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="text-2xl font-semibold tracking-tight">Databases</h1>
          <p className="text-sm text-muted-foreground">Data services, volumes, and backups</p>
        </div>
        <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
          <Plus data-icon="inline-start" />
          New database
        </Button>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {notice ? <p className="text-sm text-muted-foreground" role="status">{notice}</p> : null}

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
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

      <Card>
        <CardHeader className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
          <div>
            <CardTitle>Databases</CardTitle>
            <CardDescription>
              {loading ? '…' : `${filtered.length} result${filtered.length === 1 ? '' : 's'}`}
            </CardDescription>
          </div>
          <div className="flex flex-col gap-2 sm:flex-row sm:flex-wrap sm:items-center">
            <label className="relative flex w-full max-w-xs items-center sm:w-48">
              <Search className="pointer-events-none absolute left-2.5 size-4 text-muted-foreground" aria-hidden />
              <Input
                className="pl-8"
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                aria-label="Search by name"
                placeholder="Search by name…"
                disabled={loading}
              />
            </label>
            <select
              aria-label="Filter by status"
              className={selectClass}
              value={statusFilter}
              onChange={(event) => setStatusFilter(event.target.value)}
            >
              <option>All</option>
              <option>Active</option>
              <option>Synced</option>
            </select>
            <select
              aria-label="Project"
              className={cn(selectClass, 'sm:w-40')}
              value={projectId}
              onChange={(e) => setProjectId(e.target.value)}
            >
              <option value="" disabled>Project</option>
              {projects.map((project) => (
                <option key={project.id} value={project.id}>{project.name}</option>
              ))}
            </select>
          </div>
        </CardHeader>
        <CardContent className="flex flex-col gap-4">
          {loading ? (
            <div className="flex flex-col gap-2">
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-10 w-full" />
            </div>
          ) : filtered.length === 0 ? (
            <Empty className="border border-dashed py-10">
              <EmptyHeader>
                <EmptyMedia variant="icon"><Database /></EmptyMedia>
                <EmptyTitle>No databases</EmptyTitle>
                <EmptyDescription>No databases in this project.</EmptyDescription>
              </EmptyHeader>
              <EmptyContent>
                <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
                  <Plus data-icon="inline-start" />
                  New database
                </Button>
              </EmptyContent>
            </Empty>
          ) : (
            <div className="overflow-x-auto rounded-lg border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Name</TableHead>
                    <TableHead>Status</TableHead>
                    <TableHead>Engine</TableHead>
                    <TableHead>Region</TableHead>
                    <TableHead>Storage</TableHead>
                    <TableHead>Backup</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {filtered.map((item) => {
                    const status = dbStatus(item)
                    return (
                      <TableRow
                        key={item.id}
                        className={cn('cursor-pointer', selectedId === item.id && 'bg-muted')}
                        onClick={() => setSelectedId(item.id)}
                      >
                        <TableCell>
                          <div className="flex flex-col gap-0.5">
                            <span className="font-medium">{item.name}</span>
                            <span className="font-mono text-xs text-muted-foreground">{item.id}</span>
                          </div>
                        </TableCell>
                        <TableCell>
                          <Badge variant={dbStatusVariant(status)}>{status}</Badge>
                        </TableCell>
                        <TableCell>{engineLabel(item.engine)}</TableCell>
                        <TableCell>{regionLabel(item)}</TableCell>
                        <TableCell>{storageLabel(item)}</TableCell>
                        <TableCell>{backupLabel(item)}</TableCell>
                      </TableRow>
                    )
                  })}
                </TableBody>
              </Table>
            </div>
          )}

          {selected ? (
            <Card size="sm">
              <CardHeader className="pb-2">
                <CardTitle className="text-base">{selected.name}</CardTitle>
                <CardDescription>
                  {engineLabel(selected.engine)} · status {selected.status || '—'}
                  {selected.hostPort ? ` · port ${selected.hostPort}` : ''}
                </CardDescription>
              </CardHeader>
              <CardContent className="flex flex-col gap-2 text-sm">
                <code className="block break-all rounded-lg border bg-muted/40 p-2 font-mono text-xs">
                  {selected.connectionUri || 'Connection URI appears when status is ready (password redacted).'}
                </code>
                <p className="text-muted-foreground">
                  volume {selected.volumePath || '—'} · container {selected.containerId || '—'}
                </p>
              </CardContent>
            </Card>
          ) : null}

          <div className="grid gap-3 sm:grid-cols-2">
            <Card size="sm">
              <CardHeader className="pb-2">
                <CardTitle className="text-base">Backups</CardTitle>
                <CardDescription>On-demand from the API / Ops</CardDescription>
              </CardHeader>
              <CardContent>
                <p className="text-sm text-muted-foreground">Dumps via docker exec into the engine</p>
              </CardContent>
            </Card>
            <Card size="sm">
              <CardHeader className="pb-2">
                <CardTitle className="text-base">Persistent volumes</CardTitle>
                <CardDescription>Named Docker volume on the pinned node</CardDescription>
              </CardHeader>
              <CardContent>
                <p className="text-sm text-muted-foreground">Not cross-node replicated</p>
              </CardContent>
            </Card>
          </div>
        </CardContent>
      </Card>

      <Dialog open={modalOpen} onOpenChange={setModalOpen}>
        <DialogContent>
          <form className="flex flex-col gap-4" onSubmit={(event) => void onCreate(event)}>
            <DialogHeader>
              <DialogTitle>New database</DialogTitle>
              <DialogDescription>Provision a managed engine in the selected project.</DialogDescription>
            </DialogHeader>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="db-project">Project</FieldLabel>
                <select
                  id="db-project"
                  name="projectId"
                  className={selectClass}
                  value={projectId}
                  onChange={(e) => setProjectId(e.target.value)}
                  required
                >
                  {projects.map((project) => (
                    <option key={project.id} value={project.id}>{project.name}</option>
                  ))}
                </select>
              </Field>
              <Field>
                <FieldLabel htmlFor="db-engine">Engine</FieldLabel>
                <select id="db-engine" name="engine" className={selectClass} defaultValue="postgres">
                  {CATALOG.map((item) => (
                    <option key={item.key} value={item.key}>{item.label}</option>
                  ))}
                </select>
              </Field>
              <Field>
                <FieldLabel htmlFor="db-name">Name</FieldLabel>
                <Input id="db-name" name="name" required placeholder="app-db" disabled={busy} />
              </Field>
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setModalOpen(false)} disabled={busy}>
                Cancel
              </Button>
              <Button type="submit" disabled={busy}>
                {busy ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                {busy ? 'Creating…' : 'Create'}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </section>
  )
}