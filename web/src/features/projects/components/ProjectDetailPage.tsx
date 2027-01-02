import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Link, Navigate, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { FolderOpen, KeyRound, LayoutGrid, Plus, Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { cn } from 'cn'
import { useLocale } from '../../../shared/i18n'
import '../../../shared/i18n/map'
import { changes } from '../../../shared/lib/changes'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ResourceWorkspace } from '../../../shared/ui/ResourceWorkspace'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import type { ResourceChrome } from '../../dashboard/resource-chrome'
import { getProjectPage, type ProjectPage } from '../services/project-page-api'
import { createEnvironment, deleteEnvironment, deleteProject } from '../services/projects-api'
import { ProjectMap } from './ProjectMap'
import { ProjectResources } from './ProjectResources'
import { ProjectVariables } from './ProjectVariables'

const REFRESH_MS = 4000
const SECTIONS = ['shared', 'danger']

/** A project: its environments, everything that each one has, its shared variables (#299). */
export function ProjectDetailPage() {
  const { projectId = '', section = '' } = useParams()
  if (section && !SECTIONS.includes(section)) return <Navigate to={`/projects/${projectId}`} replace />
  // Another project starts from nothing: its data must not show under the wrong name.
  return <ProjectView key={projectId} projectId={projectId} section={section} />
}

function ProjectView({ projectId, section }: { projectId: string; section: string }) {
  const { t, apiError } = useLocale()
  const [params, setParams] = useSearchParams()
  const [project, setProject] = useState<ProjectPage | null>(null)
  const [error, setError] = useState('')

  const refresh = useCallback(async () => {
    try {
      setProject(await getProjectPage(projectId))
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [projectId, apiError])

  useEffect(() => {
    const look = () => {
      if (!document.hidden) void refresh()
    }
    const first = window.setTimeout(look)
    const timer = window.setInterval(look, REFRESH_MS)
    const unsubscribe = changes.subscribe(look)
    return () => {
      window.clearTimeout(first)
      window.clearInterval(timer)
      unsubscribe()
    }
  }, [refresh])

  const failure = error ? <ErrorState what={t('ui.project')} message={error} onRetry={() => void refresh()} /> : null
  if (!project) {
    return (
      <ResourceWorkspace chrome={null}>
        <h1 className="sr-only">{t('ui.project')}</h1>
        {failure ?? <LoadingRows rows={4} />}
        {failure ? (
          <Button asChild variant="outline" className="self-start">
            <Link to="/projects">{t('projects.backProjects')}</Link>
          </Button>
        ) : null}
      </ResourceWorkspace>
    )
  }

  const wanted = params.get('env')
  const asMap = params.get('view') === 'map'
  const environment = project.environments.find((item) => item.slug === wanted || item.id === wanted) ?? project.environments[0]
  const add = `/projects/${project.id}/new${environment ? `?env=${environment.slug}` : ''}`
  const base = `/projects/${project.id}`
  const chrome: ResourceChrome = {
    id: project.id,
    name: project.name,
    kind: t('projects.kind'),
    crumbs: [{ label: t('projects.backProjects'), to: '/projects' }, { label: project.name }],
    actions: (
      <Button asChild size="sm" variant={section === 'shared' ? 'outline' : 'default'}>
        <Link to={add}>
          <Plus data-icon="inline-start" aria-hidden />
          {t('resources.list.new')}
        </Link>
      </Button>
    ),
    menu: {
      groups: [
        {
          items: [
            { to: base, label: t('project.menu.resources'), icon: LayoutGrid, end: true },
            { to: `${base}/shared`, label: t('projects.menu.shared'), icon: KeyRound },
            { to: `${base}/danger`, label: t('projects.menu.danger'), icon: Trash2 },
          ],
        },
      ],
    },
  }
  const inEnvironment = (id: string) => project.resources.filter((item) => item.environment_id === id)
  const resources = environment ? inEnvironment(environment.id) : project.resources

  return (
    <ResourceWorkspace chrome={chrome}>
      {failure}
      {section === 'shared' ? (
        <ProjectVariables project={project} />
      ) : section === 'danger' ? (
        <Danger project={project} onChanged={refresh} />
      ) : (
        <>
          <Environments project={project} view={asMap ? '&view=map' : ''} current={environment?.id ?? ''} count={(id) => inEnvironment(id).length} onCreated={refresh} />
          {resources.length ? (
            <>
              <div role="group" aria-label={t('map.view')} className="flex gap-2">
                {[false, true].map((map) => (
                  <Button
                    key={String(map)}
                    type="button"
                    variant="outline"
                    aria-pressed={map === asMap}
                    onClick={() => setParams((now) => {
                      if (map) now.set('view', 'map')
                      else now.delete('view')
                      return now
                    }, { replace: true })}
                  >
                    {t(map ? 'map.map' : 'map.list')}
                  </Button>
                ))}
              </div>
              {asMap ? <ProjectMap projectId={project.id} resources={resources} /> : <ProjectResources projectId={project.id} resources={resources} />}
            </>
          ) : (
            <ResourceEmpty
              icon={<FolderOpen />}
              title={t('project.emptyTitle', { name: environment?.name ?? project.name })}
              description={t('project.empty')}
              actionLabel={t('resources.list.new')}
              actionHref={add}
              framed
            />
          )}
        </>
      )}
    </ResourceWorkspace>
  )
}

function Environments({ project, view, current, count, onCreated }: { project: ProjectPage; /** To stay in the same view in another environment. */ view: string; current: string; count: (id: string) => number; onCreated: () => Promise<void> }) {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  // "Duplicate" in an app comes here when there is no other environment yet.
  const [open, setOpen] = useState(() => new URLSearchParams(window.location.search).has('newEnvironment'))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setBusy(true)
    setError('')
    try {
      const created = await createEnvironment({ projectId: project.id, name: String(new FormData(event.currentTarget).get('name') ?? '').trim() })
      await onCreated()
      setOpen(false)
      navigate(`?env=${created.slug}`)
    } catch (cause) {
      setError(apiError(cause))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="flex flex-wrap items-center gap-x-1 border-b border-[var(--nx-divider)]">
      <nav aria-label={t('project.environments')} className="flex min-w-0 flex-wrap gap-x-1">
        {project.environments.map((item) => (
          <Link
            key={item.id}
            to={`?env=${item.slug}${view}`}
            aria-current={item.id === current ? 'page' : undefined}
            className={cn(
              '-mb-px flex min-h-12 items-center gap-2 border-b-2 px-3 text-sm font-medium [overflow-wrap:anywhere]',
              item.id === current ? 'border-[var(--nx-brand-text)] text-fg' : 'border-transparent text-fg-dim hover:text-fg',
            )}
          >
            {item.name}
            <span className="text-xs font-normal text-fg-faint tabular-nums">{count(item.id)}</span>
          </Link>
        ))}
      </nav>
      <Button type="button" variant="ghost" size="sm" aria-label={t('projectEnvironments.add')} onClick={() => setOpen(true)}>
        <Plus data-icon="inline-start" aria-hidden />
        {t('project.environment')}
      </Button>
      <Dialog
        open={open}
        onOpenChange={(next) => {
          setOpen(next)
          setError('')
        }}
      >
        <DialogContent>
          <form className="flex flex-col gap-6" onSubmit={(event) => void onSubmit(event)}>
            <DialogHeader>
              <DialogTitle>{t('projectEnvironments.addTitle')}</DialogTitle>
              <DialogDescription>{t('projectEnvironments.addDesc')}</DialogDescription>
            </DialogHeader>
            <Field>
              <FieldLabel htmlFor="env-name">{t('projectEnvironments.name')}</FieldLabel>
              <Input id="env-name" name="name" required autoFocus autoComplete="off" disabled={busy} />
            </Field>
            {error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
            <DialogFooter>
              <Button type="button" variant="outline" disabled={busy} onClick={() => setOpen(false)}>{t('common.cancel')}</Button>
              <Button type="submit" disabled={busy}>{t('projectEnvironments.create')}</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}

function Danger({ project, onChanged }: { project: ProjectPage; onChanged: () => Promise<void> }) {
  const { t } = useLocale()
  const navigate = useNavigate()
  const [gone, setGone] = useState<ProjectPage['environments'][number] | null>(null)
  const [deleting, setDeleting] = useState(false)
  const others = project.environments.filter((item) => item.slug !== 'production')
  return (
    <>
      {others.length ? (
        <LayerCard flush title={t('project.environments')} description={t('project.environmentsDelete')}>
          <ul className="divide-y divide-[var(--nx-divider)]">
            {others.map((item) => (
              <li key={item.id} className="flex items-center justify-between gap-3 px-(--nx-pad) py-3 text-sm">
                <span className="min-w-0 [overflow-wrap:anywhere]">{item.name}</span>
                <Button type="button" variant="outline" size="sm" aria-label={t('ui.deleteName', { name: item.name })} onClick={() => setGone(item)}>
                  {t('common.delete')}
                </Button>
              </li>
            ))}
          </ul>
        </LayerCard>
      ) : null}
      <LayerCard title={t('projectDetail.deleteZoneTitle')} description={t('projectDetail.deleteZoneDesc')}>
        <Button type="button" variant="destructive" onClick={() => setDeleting(true)}>{t('projectDetail.deleteTitle')}</Button>
      </LayerCard>

      <ConfirmDestructiveDialog
        open={!!gone}
        onOpenChange={(open) => { if (!open) setGone(null) }}
        title={t('projectEnvironments.deleteTitle')}
        description={t('projectEnvironments.deleteBody', { name: gone?.name ?? '' })}
        actionLabel={t('projectEnvironments.deleteConfirm')}
        onConfirm={async () => { if (gone) await deleteEnvironment(gone.id) }}
        success={t('destroy.environment', { name: gone?.name ?? '' })}
        onDone={onChanged}
      />
      <ConfirmDestructiveDialog
        open={deleting}
        onOpenChange={setDeleting}
        title={t('projectDetail.deleteTitle')}
        description={t('projectDetail.deleteBody', { name: project.name })}
        actionLabel={t('common.delete')}
        onConfirm={() => deleteProject(project.id)}
        success={t('destroy.project', { name: project.name })}
        onDone={() => navigate('/projects')}
      />
    </>
  )
}
