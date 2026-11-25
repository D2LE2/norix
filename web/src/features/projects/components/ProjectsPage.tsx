import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { ChevronRight, FolderKanban, LayoutTemplate, Loader2Icon, Plus, Search, Trash2 } from 'lucide-react'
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
import { shortId } from '../../../shared/lib/format'
import { statusBadgeVariant } from '../../../shared/ui/status-badge'
import type { Project } from '../../../gen/v1/workload_pb'
import { createProject, deleteProject, listProjects, listWorkloads } from '../services/projects-api'
import { useLocale } from '../../../shared/i18n'

interface ProjectSummary extends Project {
  workloadCount: number
  runningCount: number
  failedCount: number
}

function healthStatus(project: ProjectSummary) {
  if (project.failedCount > 0) return 'failed'
  if (project.runningCount > 0) return 'running'
  if (project.workloadCount > 0) return 'stopped'
  return 'pending'
}

function statusLabel(
  status: string,
  t: (key: 'projects.running' | 'projects.failed' | 'projects.stopped' | 'projects.pending') => string,
) {
  switch (status) {
    case 'running':
      return t('projects.running')
    case 'failed':
      return t('projects.failed')
    case 'stopped':
      return t('projects.stopped')
    default:
      return t('projects.pending')
  }
}

export function ProjectsPage() {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [projects, setProjects] = useState<ProjectSummary[]>([])
  const [query, setQuery] = useState('')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [creating, setCreating] = useState(false)
  const [modalOpen, setModalOpen] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<ProjectSummary | null>(null)
  const [deleting, setDeleting] = useState(false)

  async function load() {
    const items = await listProjects()
    const summaries = await Promise.all(items.map(async (project) => {
      try {
        const workloads = await listWorkloads(project.id)
        const visible = workloads.filter((item) => item.status !== 'deleting')
        return {
          ...project,
          workloadCount: visible.length,
          runningCount: visible.filter((item) => item.status === 'running').length,
          failedCount: visible.filter((item) => item.status === 'failed').length,
        } satisfies ProjectSummary
      } catch {
        return { ...project, workloadCount: 0, runningCount: 0, failedCount: 0 } satisfies ProjectSummary
      }
    }))
    setProjects(summaries)
  }

  useEffect(() => {
    void (async () => {
      setLoading(true)
      try {
        await load()
      } catch (cause) {
        setError(cause instanceof Error ? apiError(cause.message) : t('projects.loadFailed'))
      } finally {
        setLoading(false)
      }
    })()
  }, [])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return projects
    return projects.filter((project) => project.name.toLowerCase().includes(q))
  }, [projects, query])

  const totalWorkloads = projects.reduce((sum, item) => sum + item.workloadCount, 0)
  const totalRunning = projects.reduce((sum, item) => sum + item.runningCount, 0)
  const totalFailed = projects.reduce((sum, item) => sum + item.failedCount, 0)

  async function onCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setCreating(true)
    setError('')
    const form = new FormData(event.currentTarget)
    try {
      const created = await createProject(String(form.get('name') ?? ''))
      setModalOpen(false)
      await load()
      navigate(`/projects/${created.id}`)
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : t('projects.createFailed'))
    } finally {
      setCreating(false)
    }
  }

  async function onConfirmDeleteProject() {
    if (!deleteTarget) return
    setDeleting(true)
    setError('')
    try {
      await deleteProject(deleteTarget.id)
      setDeleteTarget(null)
      await load()
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : t('projects.loadFailed'))
      setDeleteTarget(null)
    } finally {
      setDeleting(false)
    }
  }

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="text-2xl font-semibold tracking-tight">{t('projects.title')}</h1>
          <p className="text-sm text-muted-foreground">{t('projects.subtitle')}</p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button type="button" size="sm" variant="outline" asChild>
            <Link to="/app-templates">
              <LayoutTemplate data-icon="inline-start" />
              {t('appTemplates.browse')}
            </Link>
          </Button>
          <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
            <Plus data-icon="inline-start" />
            {t('projects.new')}
          </Button>
        </div>
      </header>

      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}

      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {[
          { label: t('projects.title'), value: loading ? null : String(projects.length) },
          { label: t('projects.workloads'), value: loading ? null : String(totalWorkloads) },
          { label: t('projects.running'), value: loading ? null : String(totalRunning) },
          { label: t('projects.failed'), value: loading ? null : String(totalFailed) },
        ].map((item) => (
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
        <CardHeader className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <CardTitle>{t('projects.title')}</CardTitle>
            <CardDescription>
              {loading
                ? '…'
                : t('projects.resultCount', { count: String(filtered.length) })}
            </CardDescription>
          </div>
          <label className="relative flex w-full max-w-xs items-center">
            <Search className="pointer-events-none absolute left-2.5 size-4 text-muted-foreground" aria-hidden />
            <Input
              className="pl-8"
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              aria-label={t('projects.search')}
              placeholder={t('projects.search')}
              disabled={loading || projects.length === 0}
            />
          </label>
        </CardHeader>
        <CardContent>
          {loading ? (
            <div className="flex flex-col gap-2">
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-10 w-3/4" />
            </div>
          ) : projects.length === 0 ? (
            <Empty className="border border-dashed py-10">
              <EmptyHeader>
                <EmptyMedia variant="icon"><FolderKanban /></EmptyMedia>
                <EmptyTitle>{t('projects.emptyTitle')}</EmptyTitle>
                <EmptyDescription>{t('projects.empty')}</EmptyDescription>
              </EmptyHeader>
              <EmptyContent>
                <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
                  <Plus data-icon="inline-start" />
                  {t('projects.new')}
                </Button>
              </EmptyContent>
            </Empty>
          ) : filtered.length === 0 ? (
            <Empty className="border border-dashed py-10">
              <EmptyHeader>
                <EmptyMedia variant="icon"><Search /></EmptyMedia>
                <EmptyTitle>{t('projects.noResults')}</EmptyTitle>
                <EmptyDescription>{t('projects.noResultsHint')}</EmptyDescription>
              </EmptyHeader>
              <EmptyContent>
                <Button type="button" size="sm" variant="outline" onClick={() => setQuery('')}>
                  {t('projects.clearSearch')}
                </Button>
              </EmptyContent>
            </Empty>
          ) : (
            <div className="overflow-x-auto rounded-lg border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('projects.name')}</TableHead>
                    <TableHead>{t('projects.status')}</TableHead>
                    <TableHead className="text-right">{t('projects.workloads')}</TableHead>
                    <TableHead className="text-right">{t('projects.running')}</TableHead>
                    <TableHead className="text-right">{t('projects.failed')}</TableHead>
                    <TableHead className="w-20"><span className="sr-only">Actions</span></TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {filtered.map((project) => {
                    const status = healthStatus(project)
                    return (
                      <TableRow
                        key={project.id}
                        className="cursor-pointer"
                        onClick={() => navigate(`/projects/${project.id}`)}
                      >
                        <TableCell>
                          <div className="flex flex-col gap-0.5">
                            <span className="font-medium">{project.name}</span>
                            <span className="font-mono text-xs text-muted-foreground">
                              {shortId(project.id, 12)}
                            </span>
                          </div>
                        </TableCell>
                        <TableCell>
                          <Badge variant={statusBadgeVariant(status)}>
                            {statusLabel(status, t)}
                          </Badge>
                        </TableCell>
                        <TableCell className="text-right tabular-nums">{project.workloadCount}</TableCell>
                        <TableCell className="text-right tabular-nums">{project.runningCount}</TableCell>
                        <TableCell className="text-right tabular-nums">{project.failedCount}</TableCell>
                        <TableCell className="text-right">
                          <div className="flex items-center justify-end gap-1">
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-sm"
                              aria-label={`Delete ${project.name}`}
                              onClick={(event) => {
                                event.stopPropagation()
                                setDeleteTarget(project)
                              }}
                            >
                              <Trash2 className="size-4" />
                            </Button>
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-sm"
                              aria-label={t('projects.open', { name: project.name })}
                              onClick={(event) => {
                                event.stopPropagation()
                                navigate(`/projects/${project.id}`)
                              }}
                            >
                              <ChevronRight />
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    )
                  })}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

      <AlertDialog open={!!deleteTarget} onOpenChange={(open) => { if (!open) setDeleteTarget(null) }}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete project</AlertDialogTitle>
            <AlertDialogDescription>
              {deleteTarget
                ? `Delete project “${deleteTarget.name}” and all applications in it? This cannot be undone.`
                : 'Delete this project.'}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={deleting}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction variant="destructive" disabled={deleting} onClick={() => void onConfirmDeleteProject()}>
              Delete
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <Dialog open={modalOpen} onOpenChange={setModalOpen}>
        <DialogContent>
          <form className="flex flex-col gap-4" onSubmit={(event) => void onCreate(event)}>
            <DialogHeader>
              <DialogTitle>{t('projects.new')}</DialogTitle>
              <DialogDescription>{t('projects.createHint')}</DialogDescription>
            </DialogHeader>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="project-name">{t('projects.name')}</FieldLabel>
                <Input
                  id="project-name"
                  name="name"
                  required
                  autoFocus
                  placeholder="api-platform"
                  disabled={creating}
                />
              </Field>
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setModalOpen(false)} disabled={creating}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={creating}>
                {creating ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                {creating ? t('projects.creating') : t('projects.create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </section>
  )
}
