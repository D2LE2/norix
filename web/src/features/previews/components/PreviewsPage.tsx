import { useEffect, useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { GitPullRequest, Loader2Icon, Plus } from 'lucide-react'
import { cn } from 'cn'
import { Alert, AlertDescription } from '@/components/ui/alert'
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
import { listPreviews, upsertPreview } from '../services/previews-api'
import { useLocale } from '../../../shared/i18n'
import { StatusBadge } from '../../../shared/ui/StatusBadge'

const selectClass =
  'flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50'

export function PreviewsPage() {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [projects, setProjects] = useState<Project[]>([])
  const [items, setItems] = useState<Awaited<ReturnType<typeof listPreviews>>>([])
  const [projectId, setProjectId] = useState('')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)
  const [modalOpen, setModalOpen] = useState(false)
  const [loading, setLoading] = useState(true)

  async function refresh(selectedProject = projectId) {
    const [projectItems, previews] = await Promise.all([
      listProjects(),
      listPreviews(selectedProject),
    ])
    setProjects(projectItems)
    setItems(previews)
    if (!selectedProject && projectItems[0]) setProjectId(projectItems[0].id)
    setLoading(false)
  }

  useEffect(() => {
    void refresh().catch((cause) => {
      setError(apiError(cause))
      setLoading(false)
    })
  }, [])

  useEffect(() => {
    if (!projectId) return
    void listPreviews(projectId).then(setItems).catch(() => { /* keep */ })
  }, [projectId])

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
      setNotice(t('previews.registered'))
      setModalOpen(false)
      await refresh(projectId)
      if (created?.id) navigate(`/previews/${created.id}`)
    } catch (cause) {
      setError(apiError(cause))
    } finally {
      setBusy(false)
    }
  }

  const metrics = [
    { label: t('ui.total'), value: loading ? null : String(items.length) },
    { label: t('ui.active'), value: loading ? null : String(active) },
    { label: t('previews.building'), value: loading ? null : String(building) },
    { label: t('previews.destroyed'), value: loading ? null : String(destroyed) },
  ]

  return (
    <section className="flex flex-col gap-4">
      <header className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="flex flex-col gap-1">
          <h1 className="nx-title">{t('previews.title')}</h1>
          <p className="text-sm text-muted-foreground">{t('previews.desc')}</p>
        </div>
        <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
          <Plus data-icon="inline-start" />
          {t('previews.register')}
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
        <CardHeader className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <CardTitle>{t('nav.previews')}</CardTitle>
            <CardDescription>{t('previews.click')}</CardDescription>
          </div>
          <select
            aria-label={t('ui.project')}
            className={cn(selectClass, 'sm:w-48')}
            value={projectId}
            onChange={(e) => setProjectId(e.target.value)}
          >
            <option value="" disabled>{t('ui.chooseProject')}</option>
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
                <EmptyTitle>{t('previews.none')}</EmptyTitle>
                <EmptyDescription>{t('previews.noneDesc')}</EmptyDescription>
              </EmptyHeader>
              <EmptyContent>
                <Button type="button" size="sm" onClick={() => setModalOpen(true)}>
                  <Plus data-icon="inline-start" />
                  {t('previews.register')}
                </Button>
              </EmptyContent>
            </Empty>
          ) : (
            <div className="overflow-x-auto rounded-lg border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t('ui.repository')}</TableHead>
                    <TableHead>{t('ui.state')}</TableHead>
                    <TableHead>PR</TableHead>
                    <TableHead>{t('previews.url')}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {items.map((item) => (
                    <TableRow
                      key={item.id}
                      className="cursor-pointer"
                      onClick={() => navigate(`/previews/${item.id}`)}
                    >
                      <TableCell>
                        <div className="flex flex-col gap-0.5">
                          <span className="font-medium">{item.repo}</span>
                          <span className="text-xs text-muted-foreground">PR #{item.prNumber}</span>
                        </div>
                      </TableCell>
                      <TableCell>
                        <StatusBadge status={item.status || 'pending'} />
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

      <Dialog open={modalOpen} onOpenChange={setModalOpen}>
        <DialogContent>
          <form className="flex flex-col gap-4" onSubmit={(event) => void onCreate(event)}>
            <DialogHeader>
              <DialogTitle>{t('previews.register')}</DialogTitle>
              <DialogDescription>{t('previews.registerDesc')}</DialogDescription>
            </DialogHeader>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="pv-project">{t('ui.project')}</FieldLabel>
                <select id="pv-project" name="projectId" className={selectClass} value={projectId} onChange={(e) => setProjectId(e.target.value)} required>
                  {projects.map((project) => (
                    <option key={project.id} value={project.id}>{project.name}</option>
                  ))}
                </select>
              </Field>
              <Field>
                <FieldLabel htmlFor="pv-repo">{t('ui.repository')}</FieldLabel>
                <Input id="pv-repo" name="repo" required placeholder="org/app" disabled={busy} />
              </Field>
              <Field>
                <FieldLabel htmlFor="pv-pr">PR #</FieldLabel>
                <Input id="pv-pr" name="prNumber" type="number" required defaultValue={1} disabled={busy} />
              </Field>
              <Field>
                <FieldLabel htmlFor="pv-url">{t('previews.previewUrl')}</FieldLabel>
                <Input id="pv-url" name="previewUrl" placeholder="https://pr-42.preview.local" disabled={busy} />
              </Field>
            </FieldGroup>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setModalOpen(false)} disabled={busy}>{t('ui.cancel')}</Button>
              <Button type="submit" disabled={busy}>
                {busy ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                {busy ? t('ui.saving') : t('previews.save')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </section>
  )
}
