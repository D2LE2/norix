import { useEffect, useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { Box, Loader2Icon, Plus } from 'lucide-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { useLocale } from '../../../shared/i18n'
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
import type { Project } from '../../../gen/v1/workload_pb'
import { listProjects } from '../../projects/services/projects-api'
import { createSandbox, listSandboxes } from '../services/sandboxes-api'

const selectClass =
  'flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50'

function statusVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  const key = (status || '').toLowerCase()
  if (key === 'running' || key === 'ready') return 'default'
  if (key === 'failed') return 'destructive'
  if (key === 'pending') return 'secondary'
  return 'outline'
}

export function SandboxesPage() {
  const navigate = useNavigate()
  const { t } = useLocale()
  const [projects, setProjects] = useState<Project[]>([])
  const [items, setItems] = useState<Awaited<ReturnType<typeof listSandboxes>>>([])
  const [projectId, setProjectId] = useState('')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)
  const [modalOpen, setModalOpen] = useState(false)
  const [loading, setLoading] = useState(true)

  async function refresh(selectedProject = projectId) {
    const [projectItems, sandboxes] = await Promise.all([
      listProjects(),
      listSandboxes(selectedProject),
    ])
    setProjects(projectItems)
    setItems(sandboxes)
    if (!selectedProject && projectItems[0]) setProjectId(projectItems[0].id)
    setLoading(false)
  }

  useEffect(() => {
    void refresh().catch((cause) => {
      setError(cause instanceof Error ? cause.message : 'Could not load sandboxes')
      setLoading(false)
    })
  }, [])

  useEffect(() => {
    if (!projectId) return
    void listSandboxes(projectId).then(setItems).catch(() => { /* keep */ })
  }, [projectId])

  const poolReady = items.filter((item) => item.poolReady).length
  const running = items.filter((item) => item.status === 'running' || item.status === 'ready').length
  const failed = items.filter((item) => item.status === 'failed').length

  async function onCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setError('')
    setNotice('')
    const form = new FormData(event.currentTarget)
    try {
      const created = await createSandbox({
        projectId: String(form.get('projectId') ?? projectId),
        name: String(form.get('name') ?? ''),
        template: String(form.get('template') ?? 'default'),
        ttlSeconds: Number(form.get('ttlSeconds') ?? 3600),
        cpu: Number(form.get('cpu') ?? 1),
        memoryMb: Number(form.get('memoryMb') ?? 512),
        egressMode: String(form.get('egressMode') ?? 'restricted'),
      })
      setNotice('Sandbox provisioning queued')
      setModalOpen(false)
      await refresh(projectId)
      if (created?.id) navigate(`/sandboxes/${created.id}`)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not create sandbox')
    } finally {
      setBusy(false)
    }
  }

  const metrics = [
    { label: 'Sandboxes', value: loading ? null : String(items.length) },
    { label: 'Running', value: loading ? null : String(running) },
    { label: 'Pool ready', value: loading ? null : String(poolReady) },
    { label: 'Failed', value: loading ? null : String(failed) },
  ]

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="text-2xl font-semibold tracking-tight">Sandboxes</h1>
          <p className="text-sm text-muted-foreground">{t('platform.sandboxes.subtitle')}</p>
        </div>
        <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
          <Plus data-icon="inline-start" />
          New sandbox
        </Button>
      </header>

      <Alert>
        <AlertDescription>{t('platform.sandboxes.warning')}</AlertDescription>
      </Alert>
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
        <CardHeader className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <CardTitle>Sandboxes</CardTitle>
            <CardDescription>Project-scoped ephemeral environments · click a row for detail</CardDescription>
          </div>
          <Field className="w-full sm:w-48">
            <FieldLabel htmlFor="sb-project-filter" className="sr-only">Project</FieldLabel>
            <select
              id="sb-project-filter"
              className={selectClass}
              value={projectId}
              onChange={(e) => setProjectId(e.target.value)}
            >
              <option value="" disabled>Select project</option>
              {projects.map((project) => (
                <option key={project.id} value={project.id}>{project.name}</option>
              ))}
            </select>
          </Field>
        </CardHeader>
        <CardContent>
          {loading ? (
            <Skeleton className="h-24 w-full" />
          ) : items.length === 0 ? (
            <Empty className="border border-dashed py-10">
              <EmptyHeader>
                <EmptyMedia variant="icon"><Box /></EmptyMedia>
                <EmptyTitle>No sandboxes</EmptyTitle>
                <EmptyDescription>No sandboxes in this project.</EmptyDescription>
              </EmptyHeader>
              <EmptyContent>
                <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
                  <Plus data-icon="inline-start" />
                  New sandbox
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
                    <TableHead>Template</TableHead>
                    <TableHead>TTL</TableHead>
                    <TableHead>Pool</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {items.map((item) => (
                    <TableRow
                      key={item.id}
                      className="cursor-pointer"
                      onClick={() => navigate(`/sandboxes/${item.id}`)}
                    >
                      <TableCell>
                        <div className="flex flex-col gap-0.5">
                          <span className="font-medium">{item.name}</span>
                          <span className="font-mono text-xs text-muted-foreground">{item.id}</span>
                        </div>
                      </TableCell>
                      <TableCell>
                        <Badge variant={statusVariant(item.status || 'pending')}>{item.status || 'pending'}</Badge>
                      </TableCell>
                      <TableCell>{item.template || '—'}</TableCell>
                      <TableCell>{item.ttlSeconds}s</TableCell>
                      <TableCell>{item.poolReady ? 'ready' : '—'}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

      <Dialog open={modalOpen} onOpenChange={setModalOpen}>
        <DialogContent>
          <form className="flex flex-col gap-4" onSubmit={(event) => void onCreate(event)}>
            <DialogHeader>
              <DialogTitle>New sandbox</DialogTitle>
              <DialogDescription>Create an ephemeral sandbox in the selected project.</DialogDescription>
            </DialogHeader>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="sb-project">Project</FieldLabel>
                <select id="sb-project" name="projectId" className={selectClass} value={projectId} onChange={(e) => setProjectId(e.target.value)} required>
                  {projects.map((project) => (
                    <option key={project.id} value={project.id}>{project.name}</option>
                  ))}
                </select>
              </Field>
              <Field>
                <FieldLabel htmlFor="sb-name">Name</FieldLabel>
                <Input id="sb-name" name="name" required placeholder="eval-01" disabled={busy} />
              </Field>
              <Field>
                <FieldLabel htmlFor="sb-template">Template</FieldLabel>
                <Input id="sb-template" name="template" defaultValue="default" disabled={busy} />
              </Field>
              <Field>
                <FieldLabel htmlFor="sb-ttl">TTL (s)</FieldLabel>
                <Input id="sb-ttl" name="ttlSeconds" type="number" defaultValue={3600} disabled={busy} />
              </Field>
              <Field>
                <FieldLabel htmlFor="sb-cpu">vCPU</FieldLabel>
                <Input id="sb-cpu" name="cpu" type="number" defaultValue={1} disabled={busy} />
              </Field>
              <Field>
                <FieldLabel htmlFor="sb-mem">Memory (MB)</FieldLabel>
                <Input id="sb-mem" name="memoryMb" type="number" defaultValue={512} disabled={busy} />
              </Field>
              <Field>
                <FieldLabel htmlFor="sb-egress">Egress</FieldLabel>
                <select id="sb-egress" name="egressMode" className={selectClass} defaultValue="restricted">
                  <option value="restricted">restricted</option>
                  <option value="open">open</option>
                  <option value="none">none</option>
                </select>
              </Field>
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setModalOpen(false)} disabled={busy}>Cancel</Button>
              <Button type="submit" disabled={busy}>
                {busy ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                {busy ? 'Creating…' : 'Create sandbox'}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

    </section>
  )
}