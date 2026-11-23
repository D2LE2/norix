import { useEffect, useState, type FormEvent } from 'react'
import { ExternalLink, GitPullRequest, Loader2Icon, Plus } from 'lucide-react'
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
import type { PRPreview } from '../../../gen/v1/preview_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { listProjects } from '../../projects/services/projects-api'
import { destroyPreview, listPreviews, upsertPreview } from '../services/previews-api'

const selectClass =
  'flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50'

function statusVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  const key = (status || '').toLowerCase()
  if (key === 'ready' || key === 'active' || key === 'running') return 'default'
  if (key === 'destroyed') return 'secondary'
  if (key === 'failed') return 'destructive'
  if (key === 'building' || key === 'pending') return 'outline'
  return 'outline'
}

export function PreviewsPage() {
  const [projects, setProjects] = useState<Project[]>([])
  const [items, setItems] = useState<PRPreview[]>([])
  const [projectId, setProjectId] = useState('')
  const [selectedId, setSelectedId] = useState('')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)
  const [modalOpen, setModalOpen] = useState(false)
  const [loading, setLoading] = useState(true)
  const [actionBusy, setActionBusy] = useState('')
  const [destroyConfirmOpen, setDestroyConfirmOpen] = useState(false)

  async function refresh(selectedProject = projectId) {
    const [projectItems, previews] = await Promise.all([
      listProjects(),
      listPreviews(selectedProject),
    ])
    setProjects(projectItems)
    setItems(previews)
    if (!selectedProject && projectItems[0]) setProjectId(projectItems[0].id)
    if (selectedId && !previews.some((item) => item.id === selectedId)) setSelectedId('')
    setLoading(false)
  }

  useEffect(() => {
    void refresh().catch((cause) => {
      setError(cause instanceof Error ? cause.message : 'Could not load previews')
      setLoading(false)
    })
  }, [])

  useEffect(() => {
    if (!projectId) return
    void listPreviews(projectId).then((previews) => {
      setItems(previews)
      if (selectedId && !previews.some((item) => item.id === selectedId)) setSelectedId('')
    }).catch(() => { /* keep */ })
  }, [projectId])

  const selected = items.find((item) => item.id === selectedId) ?? null
  const active = items.filter((item) => item.status !== 'destroyed').length
  const building = items.filter((item) => item.status === 'building' || item.status === 'pending').length
  const destroyed = items.filter((item) => item.status === 'destroyed').length

  async function onCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setError('')
    setNotice('')
    const form = new FormData(event.currentTarget)
    try {
      const created = await upsertPreview({
        projectId: String(form.get('projectId') ?? projectId),
        repo: String(form.get('repo') ?? ''),
        prNumber: Number(form.get('prNumber') ?? 0),
        previewUrl: String(form.get('previewUrl') ?? ''),
        status: 'pending',
      })
      setNotice('Preview registered')
      setModalOpen(false)
      await refresh(projectId)
      if (created?.id) setSelectedId(created.id)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not register preview')
    } finally {
      setBusy(false)
    }
  }

  async function onDestroy(item: PRPreview) {
    setActionBusy(item.id)
    setError('')
    try {
      await destroyPreview(item)
      setNotice('Preview marked as destroyed')
      setDestroyConfirmOpen(false)
      await refresh(projectId)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not destroy preview')
    } finally {
      setActionBusy('')
    }
  }

  const metrics = [
    { label: 'Total', value: loading ? null : String(items.length) },
    { label: 'Active', value: loading ? null : String(active) },
    { label: 'Building', value: loading ? null : String(building) },
    { label: 'Destroyed', value: loading ? null : String(destroyed) },
  ]

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="text-2xl font-semibold tracking-tight">Previews PR</h1>
          <p className="text-sm text-muted-foreground">Ephemeral environments per pull request with auto-destroy on merge</p>
        </div>
        <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
          <Plus data-icon="inline-start" />
          Register preview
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

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(280px,380px)]">
        <Card>
          <CardHeader className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
            <CardTitle>Previews</CardTitle>
            <select
              aria-label="Project"
              className={cn(selectClass, 'sm:w-48')}
              value={projectId}
              onChange={(e) => setProjectId(e.target.value)}
            >
              <option value="" disabled>Select project</option>
              {projects.map((project) => (
                <option key={project.id} value={project.id}>{project.name}</option>
              ))}
            </select>
          </CardHeader>
          <CardContent>
            {loading ? (
              <Skeleton className="h-24 w-full" />
            ) : items.length === 0 ? (
              <Empty className="border border-dashed py-10">
                <EmptyHeader>
                  <EmptyMedia variant="icon"><GitPullRequest /></EmptyMedia>
                  <EmptyTitle>No previews</EmptyTitle>
                  <EmptyDescription>No previews in this project.</EmptyDescription>
                </EmptyHeader>
                <EmptyContent>
                  <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
                    <Plus data-icon="inline-start" />
                    Register preview
                  </Button>
                </EmptyContent>
              </Empty>
            ) : (
              <div className="overflow-x-auto rounded-lg border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Repository</TableHead>
                      <TableHead>Status</TableHead>
                      <TableHead>PR</TableHead>
                      <TableHead>URL</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {items.map((item) => (
                      <TableRow
                        key={item.id}
                        className={cn('cursor-pointer', selectedId === item.id && 'bg-muted')}
                        onClick={() => setSelectedId(item.id)}
                      >
                        <TableCell>
                          <div className="flex flex-col gap-0.5">
                            <span className="font-medium">{item.repo}</span>
                            <span className="text-xs text-muted-foreground">PR #{item.prNumber}</span>
                          </div>
                        </TableCell>
                        <TableCell>
                          <Badge variant={statusVariant(item.status || 'pending')}>{item.status || 'pending'}</Badge>
                        </TableCell>
                        <TableCell>#{item.prNumber}</TableCell>
                        <TableCell className="max-w-[180px] truncate text-muted-foreground">
                          {item.previewUrl ? item.previewUrl.replace(/^https?:\/\//, '') : '—'}
                        </TableCell>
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
              {selected ? selected.repo : 'Select a preview to view URL and actions.'}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4">
            {!selected ? (
              <p className="text-sm text-muted-foreground">Select a row in the table.</p>
            ) : (
              <>
                <p className="text-sm text-muted-foreground">
                  PR #{selected.prNumber} · {selected.status}
                </p>
                <dl className="grid grid-cols-1 gap-2 text-sm">
                  <div className="flex justify-between gap-2"><dt className="text-muted-foreground">Status</dt><dd>{selected.status || '—'}</dd></div>
                  <div className="flex justify-between gap-2"><dt className="text-muted-foreground">URL</dt><dd className="truncate">{selected.previewUrl || '—'}</dd></div>
                  <div className="flex justify-between gap-2"><dt className="text-muted-foreground">ID</dt><dd className="font-mono text-xs">{selected.id}</dd></div>
                </dl>
                <div className="flex flex-wrap gap-2">
                  {selected.previewUrl ? (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => window.open(selected.previewUrl, '_blank', 'noopener,noreferrer')}
                    >
                      <ExternalLink data-icon="inline-start" />
                      Open URL
                    </Button>
                  ) : null}
                  <Button
                    type="button"
                    size="sm"
                    variant="destructive"
                    disabled={actionBusy === selected.id || selected.status === 'destroyed'}
                    onClick={() => setDestroyConfirmOpen(true)}
                  >
                    Destroy
                  </Button>
                </div>
              </>
            )}
          </CardContent>
        </Card>
      </div>

      <Dialog open={modalOpen} onOpenChange={setModalOpen}>
        <DialogContent>
          <form className="flex flex-col gap-4" onSubmit={(event) => void onCreate(event)}>
            <DialogHeader>
              <DialogTitle>Register preview</DialogTitle>
              <DialogDescription>Link a PR to a preview URL in this project.</DialogDescription>
            </DialogHeader>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="pv-project">Project</FieldLabel>
                <select id="pv-project" name="projectId" className={selectClass} value={projectId} onChange={(e) => setProjectId(e.target.value)} required>
                  {projects.map((project) => (
                    <option key={project.id} value={project.id}>{project.name}</option>
                  ))}
                </select>
              </Field>
              <Field>
                <FieldLabel htmlFor="pv-repo">Repository</FieldLabel>
                <Input id="pv-repo" name="repo" required placeholder="org/app" disabled={busy} />
              </Field>
              <Field>
                <FieldLabel htmlFor="pv-pr">PR #</FieldLabel>
                <Input id="pv-pr" name="prNumber" type="number" required defaultValue={1} disabled={busy} />
              </Field>
              <Field>
                <FieldLabel htmlFor="pv-url">Preview URL</FieldLabel>
                <Input id="pv-url" name="previewUrl" placeholder="https://pr-42.preview.local" disabled={busy} />
              </Field>
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setModalOpen(false)} disabled={busy}>Cancel</Button>
              <Button type="submit" disabled={busy}>
                {busy ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                {busy ? 'Saving…' : 'Save preview'}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <AlertDialog open={destroyConfirmOpen} onOpenChange={setDestroyConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Destroy preview?</AlertDialogTitle>
            <AlertDialogDescription>
              {selected ? `Mark ${selected.repo} PR #${selected.prNumber} as destroyed.` : 'Destroy this preview.'}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={!!actionBusy}>Cancel</AlertDialogCancel>
            <AlertDialogAction
              disabled={!selected || !!actionBusy}
              onClick={(event) => {
                event.preventDefault()
                if (selected) void onDestroy(selected)
              }}
            >
              Destroy
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  )
}