import { useEffect, useState, type FormEvent } from 'react'
import { ExternalLink, Globe, Loader2Icon, Plus } from 'lucide-react'
import { cn } from 'cn'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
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
import { domainPublicUrl } from '../../../shared/lib/edge'
import type { DomainRoute, Project, Workload } from '../../../gen/v1/workload_pb'
import { listProjects, listWorkloads } from '../../projects/services/projects-api'
import { assignDomain, listDomains, unassignDomain } from '../services/domains-api'
import { useLocale } from '../../../shared/i18n'

const selectClass =
  'flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50'

function routeStatusVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  const key = (status || '').toLowerCase()
  if (key === 'active') return 'default'
  if (key === 'failed') return 'destructive'
  if (key === 'pending' || key === 'provisioning') return 'secondary'
  return 'outline'
}

export function DomainsPage() {
  const { t } = useLocale()
  const [routes, setRoutes] = useState<DomainRoute[]>([])
  const [projects, setProjects] = useState<Project[]>([])
  const [workloads, setWorkloads] = useState<Workload[]>([])
  const [projectId, setProjectId] = useState('')
  const [workloadId, setWorkloadId] = useState('')
  const [selectedId, setSelectedId] = useState('')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [loading, setLoading] = useState(true)
  const [modalOpen, setModalOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [actionBusy, setActionBusy] = useState('')
  const [removeConfirmOpen, setRemoveConfirmOpen] = useState(false)

  async function refresh() {
    try {
      const [domainRoutes, projectItems] = await Promise.all([listDomains(), listProjects()])
      setRoutes(domainRoutes)
      setProjects(projectItems)
      if (!projectId && projectItems[0]) setProjectId(projectItems[0].id)
      if (selectedId && !domainRoutes.some((route) => route.id === selectedId)) setSelectedId('')
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not load domains')
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    void refresh()
    const timer = window.setInterval(() => {
      void listDomains().then(setRoutes).catch(() => { /* keep */ })
    }, 4000)
    return () => window.clearInterval(timer)
  }, [])

  useEffect(() => {
    if (!projectId) {
      setWorkloads([])
      setWorkloadId('')
      return
    }
    void listWorkloads(projectId)
      .then((items) => {
        setWorkloads(items)
        setWorkloadId((current) => current && items.some((item) => item.id === current) ? current : (items[0]?.id ?? ''))
      })
      .catch((cause) => setError(cause instanceof Error ? cause.message : 'Could not load workloads'))
  }, [projectId])

  const selected = routes.find((route) => route.id === selectedId) ?? null
  const active = routes.filter((route) => route.status === 'active').length
  const failed = routes.filter((route) => route.status === 'failed').length
  const pending = routes.filter((route) => route.status === 'pending' || route.status === 'provisioning').length

  async function onAssign(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setError('')
    setNotice('')
    const form = new FormData(event.currentTarget)
    try {
      const route = await assignDomain({
        workloadId: String(form.get('workloadId') ?? workloadId),
        hostname: String(form.get('hostname') ?? '').trim(),
        tlsMode: String(form.get('tlsMode') ?? ''),
      })
      setNotice(`Domain ${route.hostname} queued (${route.tlsMode}).`)
      setModalOpen(false)
      await refresh()
      setSelectedId(route.id)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not assign domain')
    } finally {
      setBusy(false)
    }
  }

  async function onRetry(route: DomainRoute) {
    setActionBusy(route.id)
    setError('')
    try {
      await assignDomain({
        workloadId: route.workloadId,
        hostname: route.hostname,
        tlsMode: route.tlsMode || 'internal',
      })
      setNotice(`Retry queued for ${route.hostname}`)
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not retry')
    } finally {
      setActionBusy('')
    }
  }

  async function onRemove(route: DomainRoute) {
    setActionBusy(route.id)
    setError('')
    try {
      await unassignDomain(route.id)
      setSelectedId('')
      setRemoveConfirmOpen(false)
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not delete')
    } finally {
      setActionBusy('')
    }
  }

  const metrics = [
    { label: t('domains.metric.count'), value: loading ? null : String(routes.length) },
    { label: t('domains.metric.tlsActive'), value: loading ? null : String(active) },
    { label: t('domains.metric.pending'), value: loading ? null : String(pending) },
    { label: t('domains.metric.failed'), value: loading ? null : String(failed) },
  ]

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="text-2xl font-semibold tracking-tight">{t('domains.title')}</h1>
          <p className="text-sm text-muted-foreground">{t('domains.subtitle')}</p>
        </div>
        <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
          <Plus data-icon="inline-start" />
          {t('domains.add')}
        </Button>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {notice ? (
        <p className="text-sm text-muted-foreground" role="status">{notice}</p>
      ) : null}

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

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(280px,380px)]">
        <Card>
          <CardHeader>
            <CardTitle>{t('domains.title')}</CardTitle>
            <CardDescription>
              {loading
                ? t('common.ellipsis')
                : routes.length === 1
                  ? t('common.oneResult', { count: routes.length })
                  : t('common.manyResults', { count: routes.length })}
            </CardDescription>
          </CardHeader>
          <CardContent>
            {loading ? (
              <div className="flex flex-col gap-2">
                <Skeleton className="h-10 w-full" />
                <Skeleton className="h-10 w-full" />
                <Skeleton className="h-10 w-3/4" />
              </div>
            ) : routes.length === 0 ? (
              <Empty className="border border-dashed py-10">
                <EmptyHeader>
                  <EmptyMedia variant="icon"><Globe /></EmptyMedia>
                  <EmptyTitle>{t('domains.emptyTitle')}</EmptyTitle>
                  <EmptyDescription>{t('domains.emptyDesc')}</EmptyDescription>
                </EmptyHeader>
                <EmptyContent>
                  <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
                    <Plus data-icon="inline-start" />
                    {t('domains.add')}
                  </Button>
                </EmptyContent>
              </Empty>
            ) : (
              <div className="overflow-x-auto rounded-lg border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t('domains.table.domain')}</TableHead>
                      <TableHead>{t('domains.table.status')}</TableHead>
                      <TableHead>{t('domains.table.tls')}</TableHead>
                      <TableHead>{t('domains.table.generation')}</TableHead>
                      <TableHead>{t('domains.table.endpoint')}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {routes.map((route) => {
                      const https = domainPublicUrl(route.hostname, route.httpsUrl)
                      const endpoint = route.status === 'active'
                        ? https.replace(/^https?:\/\//, '')
                        : (route.lastError || '—')
                      return (
                        <TableRow
                          key={route.id}
                          className={cn('cursor-pointer', selectedId === route.id && 'bg-muted')}
                          onClick={() => setSelectedId(route.id)}
                        >
                          <TableCell>
                            <div className="flex flex-col gap-0.5">
                              <span className="font-medium">{route.hostname}</span>
                              <span className="font-mono text-xs text-muted-foreground">{route.workloadId}</span>
                            </div>
                          </TableCell>
                          <TableCell>
                            <Badge variant={routeStatusVariant(route.status || 'pending')}>
                              {route.status || 'pending'}
                            </Badge>
                          </TableCell>
                          <TableCell>{route.tlsMode || 'auto'}</TableCell>
                          <TableCell>{String(route.edgeGeneration)}</TableCell>
                          <TableCell className="max-w-[200px] truncate text-muted-foreground">{endpoint}</TableCell>
                        </TableRow>
                      )
                    })}
                  </TableBody>
                </Table>
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t('domains.detail')}</CardTitle>
            <CardDescription>
              {selected ? selected.hostname : 'Select a domain to view TLS, errors, and actions.'}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            {!selected ? (
              <p className="text-sm text-muted-foreground">Select a row in the table.</p>
            ) : (
              <>
                <Badge variant={routeStatusVariant(selected.status || 'pending')}>
                  {selected.status || 'pending'}
                </Badge>
                <dl className="grid grid-cols-1 gap-2 text-sm">
                  <div className="flex justify-between gap-2">
                    <dt className="text-muted-foreground">TLS</dt>
                    <dd>{selected.tlsMode || 'auto'}</dd>
                  </div>
                  <div className="flex justify-between gap-2">
                    <dt className="text-muted-foreground">Generation</dt>
                    <dd>{String(selected.edgeGeneration)}</dd>
                  </div>
                  <div className="flex justify-between gap-2">
                    <dt className="text-muted-foreground">Workload</dt>
                    <dd className="font-mono text-xs">{selected.workloadId}</dd>
                  </div>
                  <div className="flex justify-between gap-2">
                    <dt className="text-muted-foreground">Error</dt>
                    <dd className="text-right">{selected.lastError || '—'}</dd>
                  </div>
                </dl>
                <div className="flex flex-wrap gap-2">
                  {selected.status === 'active' ? (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => window.open(domainPublicUrl(selected.hostname, selected.httpsUrl), '_blank', 'noopener,noreferrer')}
                    >
                      <ExternalLink data-icon="inline-start" />
                      Open HTTPS
                    </Button>
                  ) : (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={actionBusy === selected.id}
                      onClick={() => void onRetry(selected)}
                    >
                      {actionBusy === selected.id ? <Loader2Icon className="size-4 animate-spin" /> : null}
                      Retry
                    </Button>
                  )}
                  <Button
                    type="button"
                    size="sm"
                    variant="destructive"
                    disabled={actionBusy === selected.id}
                    onClick={() => setRemoveConfirmOpen(true)}
                  >
                    Delete
                  </Button>
                </div>
              </>
            )}
          </CardContent>
        </Card>
      </div>

      <Dialog open={modalOpen} onOpenChange={setModalOpen}>
        <DialogContent>
          <form className="flex flex-col gap-4" onSubmit={(event) => void onAssign(event)}>
            <DialogHeader>
              <DialogTitle>Add domain</DialogTitle>
              <DialogDescription>Assign a hostname and TLS mode to a workload.</DialogDescription>
            </DialogHeader>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="domain-project">Project</FieldLabel>
                <select
                  id="domain-project"
                  className={selectClass}
                  value={projectId}
                  onChange={(e) => setProjectId(e.target.value)}
                  required
                >
                  <option value="" disabled>Select</option>
                  {projects.map((project) => (
                    <option key={project.id} value={project.id}>{project.name}</option>
                  ))}
                </select>
              </Field>
              <Field>
                <FieldLabel htmlFor="domain-workload">Target application</FieldLabel>
                <select
                  id="domain-workload"
                  name="workloadId"
                  className={selectClass}
                  value={workloadId}
                  onChange={(e) => setWorkloadId(e.target.value)}
                  required
                >
                  <option value="" disabled>Select</option>
                  {workloads.map((workload) => (
                    <option key={workload.id} value={workload.id}>
                      {workload.name} · {workload.status || 'pending'}{workload.hostPort ? ` · :${workload.hostPort}` : ''}
                    </option>
                  ))}
                </select>
              </Field>
              <Field>
                <FieldLabel htmlFor="hostname">Domain</FieldLabel>
                <Input id="hostname" name="hostname" required placeholder="app.localhost" disabled={busy} />
              </Field>
              <Field>
                <FieldLabel htmlFor="tls-mode">TLS</FieldLabel>
                <select id="tls-mode" name="tlsMode" className={selectClass} defaultValue="internal">
                  <option value="internal">internal</option>
                  <option value="acme">acme</option>
                  <option value="">auto</option>
                </select>
              </Field>
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setModalOpen(false)} disabled={busy}>
                Cancel
              </Button>
              <Button type="submit" disabled={busy}>
                {busy ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                {busy ? 'Saving…' : 'Assign domain'}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <AlertDialog open={removeConfirmOpen} onOpenChange={setRemoveConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Remove domain?</AlertDialogTitle>
            <AlertDialogDescription>
              {selected ? `Unassign ${selected.hostname} from its workload. TLS routes will be torn down.` : 'Remove this domain route.'}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={!!actionBusy}>Cancel</AlertDialogCancel>
            <AlertDialogAction
              disabled={!selected || !!actionBusy}
              onClick={(event) => {
                event.preventDefault()
                if (selected) void onRemove(selected)
              }}
            >
              Delete
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  )
}