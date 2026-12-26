import { useEffect, useMemo, useState } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import {
  AppWindow,
  ChevronRight,
  LayoutGrid,
  Loader2Icon,
  Plus,
  Search,
  Share2,
  Trash2,
  TriangleAlert,
} from 'lucide-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { appUrl } from '../../../shared/lib/app-url'
import { nodeCanRunContainers, shortId } from '../../../shared/lib/format'
import type { Environment, Project, Workload } from '../../../gen/v1/workload_pb'
import { EnvironmentsSwitcher } from './EnvironmentsSwitcher'
import { ProjectSharedVariablesPanel } from './ProjectSharedVariablesPanel'
import { listNodes } from '../../nodes/services/nodes-api'
import { deleteProject, listEnvironments, listProjects, listWorkloads } from '../services/projects-api'
import { ComposeStacksPanel } from './ComposeStacksPanel'
import { useLocale } from '../../../shared/i18n'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard, CardToolbar } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { ResourceWorkspace } from '../../../shared/ui/ResourceWorkspace'
import type { ResourceChrome } from '../../dashboard/resource-chrome'

const PROJECT_SECTIONS = ['general', 'shared', 'danger'] as const

function artifactLabel(workload: Workload) {
  if (workload.sourceKind === 'git' || workload.gitUrl) {
    return workload.gitUrl || workload.imageOrSource || 'git'
  }
  return workload.imageOrSource || '—'
}


export function ProjectDetailPage() {
  const { t, apiError } = useLocale()
  const { projectId = '', section: sectionParam } = useParams()
  const [searchParams, setSearchParams] = useSearchParams()
  const navigate = useNavigate()
  const sectionKey =
    sectionParam && PROJECT_SECTIONS.includes(sectionParam as (typeof PROJECT_SECTIONS)[number])
      ? sectionParam
      : 'general'

  useEffect(() => {
    if (!sectionParam || PROJECT_SECTIONS.includes(sectionParam as (typeof PROJECT_SECTIONS)[number])) return
    navigate(`/projects/${projectId}`, { replace: true })
  }, [sectionParam, projectId, navigate])

  const [project, setProject] = useState<Project | null>(null)
  const [workloads, setWorkloads] = useState<Workload[]>([])
  const [onlineNodes, setOnlineNodes] = useState(0)
  const [totalNodes, setTotalNodes] = useState(0)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [resourceQuery, setResourceQuery] = useState('')
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false)
  const [environments, setEnvironments] = useState<Environment[]>([])
  const [selectedEnvironmentId, setSelectedEnvironmentId] = useState('')

  function pickDefaultEnvironment(items: Environment[]): string {
    return items.find((e) => e.slug === 'production')?.id ?? items[0]?.id ?? ''
  }

  async function refreshEnvironments(): Promise<Environment[]> {
    if (!projectId) return []
    const items = await listEnvironments(projectId)
    setEnvironments(items)
    return items
  }

  async function refresh() {
    if (!projectId) return
    setError('')
    try {
      const envId = selectedEnvironmentId || pickDefaultEnvironment(environments)
      const [items, nodes] = await Promise.all([listWorkloads(projectId, envId), listNodes()])
      setWorkloads(items)
      setTotalNodes(nodes.length)
      setOnlineNodes(nodes.filter((node) => nodeCanRunContainers(node)).length)
    } catch (cause) {
      setError(apiError(cause))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    let cancelled = false
    void (async () => {
      if (!projectId) return
      setLoading(true)
      try {
        const [projects, envItems] = await Promise.all([listProjects(), listEnvironments(projectId)])
        if (cancelled) return
        const found = projects.find((item) => item.id === projectId) ?? null
        setProject(found)
        if (!found) {
          setError(t('projects.missing'))
          setLoading(false)
          return
        }
        setEnvironments(envItems)
        const fromUrl = searchParams.get('env') || ''
        const urlMatch = envItems.find((e) => e.id === fromUrl || e.slug === fromUrl)
        setSelectedEnvironmentId((prev) => prev || urlMatch?.id || pickDefaultEnvironment(envItems))
      } catch (cause) {
        if (!cancelled) setError(apiError(cause))
      } finally {
        if (!cancelled) setLoading(false)
      }
    })()
    return () => {
      cancelled = true
    }
  }, [projectId])

  useEffect(() => {
    if (!projectId || !selectedEnvironmentId) return
    let cancelled = false
    void refresh().then(() => {
      if (cancelled) return
    })
    const timer = window.setInterval(() => {
      void refresh()
    }, 4000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [projectId, selectedEnvironmentId])

  useEffect(() => {
    if (!selectedEnvironmentId) return
    const env = environments.find((item) => item.id === selectedEnvironmentId)
    const slugOrId = env?.slug || selectedEnvironmentId
    const current = searchParams.get('env')
    if (current === slugOrId || current === selectedEnvironmentId) return
    const next = new URLSearchParams(searchParams)
    next.set('env', slugOrId)
    setSearchParams(next, { replace: true })
  }, [selectedEnvironmentId, environments, searchParams, setSearchParams])

  const selectedEnvironment = environments.find((item) => item.id === selectedEnvironmentId)

  function onEnvironmentChange(id: string) {
    setSelectedEnvironmentId(id)
  }

  const filteredWorkloads = useMemo(() => {
    const q = resourceQuery.trim().toLowerCase()
    if (!q) return workloads
    return workloads.filter((workload) => {
      const hay = `${workload.name} ${artifactLabel(workload)} ${workload.status || ''}`.toLowerCase()
      return hay.includes(q)
    })
  }, [workloads, resourceQuery])

  const running = workloads.filter((item) => item.status === 'running').length
  const deploying = workloads.filter((item) => item.status === 'deploying').length
  const building = workloads.filter((item) => item.status === 'building').length
  const down = workloads.filter((item) => {
    const status = item.status || 'pending'
    return status === 'failed' || status === 'stopped' || status === 'pending'
  }).length
  const hasOnlineNode = onlineNodes > 0

  const metricCards = useMemo(() => [
    { label: t('projectDetail.metric.apps'), value: loading ? null : String(workloads.length) },
    { label: t('projectDetail.metric.active'), value: loading ? null : String(running) },
    { label: t('projectDetail.metric.inProgress'), value: loading ? null : String(deploying + building) },
    { label: t('projectDetail.metric.agents'), value: loading ? null : `${onlineNodes}/${totalNodes}` },
  ], [t, loading, workloads.length, running, deploying, building, onlineNodes, totalNodes])


  if (!project) {
    return (
      <ResourceWorkspace chrome={null}>
        <div className="flex flex-col gap-4">
          <div className="flex items-center gap-2 text-sm text-muted-foreground">
            {loading ? <Loader2Icon className="size-4 animate-spin" aria-hidden /> : null}
            <span>{loading ? t('projectDetail.loading') : (error || t('projectDetail.notFound'))}</span>
          </div>
          <Button type="button" variant="outline" onClick={() => navigate('/projects')}>{t('common.back')}</Button>
        </div>
      </ResourceWorkspace>
    )
  }

  const chrome: ResourceChrome = {
    id: project.id,
    name: project.name,
    kind: t('projects.kind'),
    crumbs: [
      { label: t('projects.backProjects'), to: '/projects' },
      { label: project.name },
    ],
    actions: (
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" size="sm" onClick={() => navigate(`/projects/${project.id}/shared`)}>
          {t('resources.list.sharedVars')}
        </Button>
        <Button type="button" size="sm" onClick={() => navigate(`/projects/${project.id}/new${selectedEnvironment ? `?env=${selectedEnvironment.slug || selectedEnvironment.id}` : ''}`)}>
          <Plus data-icon="inline-start" />
          {t('resources.list.new')}
        </Button>
      </div>
    ),
    menu: {
      groups: [
        {
          items: [
            { to: `/projects/${project.id}`, label: t('projects.menu.general'), icon: LayoutGrid, end: true },
            { to: `/projects/${project.id}/shared`, label: t('projects.menu.shared'), icon: Share2 },
            { to: `/projects/${project.id}/danger`, label: t('projects.menu.danger'), icon: Trash2 },
          ],
        },
      ],
    },
  }

  return (
    <ResourceWorkspace
      chrome={chrome}
      summary={
        <span>
          {t('projectDetail.subtitle', {
            id: shortId(project.id, 12),
            online: onlineNodes,
            total: totalNodes,
          })}
        </span>
      }
    >
      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
      {sectionKey === 'general' && down > 0 ? (
        <Alert>
          <TriangleAlert className="size-4" />
          <AlertTitle>
            {down === 1
              ? t('projectDetail.alert.downOne', { count: down })
              : t('projectDetail.alert.downMany', { count: down })}
          </AlertTitle>
          <AlertDescription>{t('projectDetail.alert.downDesc')}</AlertDescription>
        </Alert>
      ) : null}
      {sectionKey === 'general' && building > 0 ? (
        <Alert>
          <AlertTitle>
            {building === 1
              ? t('projectDetail.alert.buildingOne', { count: building })
              : t('projectDetail.alert.buildingMany', { count: building })}
          </AlertTitle>
          <AlertDescription>{t('projectDetail.alert.buildingDesc')}</AlertDescription>
        </Alert>
      ) : null}
      {sectionKey === 'general' && deploying > 0 ? (
        <Alert>
          <AlertTitle>
            {deploying === 1
              ? t('projectDetail.alert.deployingOne', { count: deploying })
              : t('projectDetail.alert.deployingMany', { count: deploying })}
          </AlertTitle>
          <AlertDescription>{t('projectDetail.alert.deployingDesc')}</AlertDescription>
        </Alert>
      ) : null}
      {!hasOnlineNode && sectionKey === 'general' ? (
        <Alert>
          <TriangleAlert className="size-4" />
          <AlertTitle>{t('projectDetail.alert.noAgent')}</AlertTitle>
          <AlertDescription>
            {totalNodes === 0
              ? t('projectDetail.alert.noAgentEmpty')
              : t('projectDetail.alert.noAgentOffline', { count: totalNodes })}
          </AlertDescription>
        </Alert>
      ) : null}

      {sectionKey !== 'danger' ? (
        <EnvironmentsSwitcher
          projectId={projectId}
          environments={environments}
          selectedId={selectedEnvironmentId}
          onChange={onEnvironmentChange}
          onRefresh={async () => {
            const items = await refreshEnvironments()
            const envId = pickDefaultEnvironment(items)
            if (!selectedEnvironmentId && envId) setSelectedEnvironmentId(envId)
          }}
        />
      ) : null}

      {sectionKey === 'shared' ? (
        <ProjectSharedVariablesPanel
          projectId={projectId}
          environmentId={selectedEnvironmentId}
          environmentName={selectedEnvironment?.name ?? ''}
        />
      ) : null}

      {sectionKey === 'general' ? (
      <>
      <Card size="sm" className="border-primary/20 bg-accent/30">
        <CardContent className="flex flex-wrap items-center gap-2 py-3 text-sm">
          <span className="font-medium">{project?.name ?? t('ui.project')}</span>
          <ChevronRight className="size-3.5 text-muted-foreground" aria-hidden />
          <Badge variant="outline">{selectedEnvironment?.name ?? '…'}</Badge>
          <ChevronRight className="size-3.5 text-muted-foreground" aria-hidden />
          <span className="text-muted-foreground">{t('projectDetail.metric.apps')}</span>
        </CardContent>
      </Card>
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {metricCards.map((item) => (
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

      <ComposeStacksPanel projectId={projectId} />

      <LayerCard
        flush
        title={project.name}
        description={
          workloads.length === 1
            ? t('resources.list.countOne', { project: project.name })
            : t('resources.list.count', { count: workloads.length, project: project.name })
        }
      >
        <CardToolbar>
          <label className="relative min-w-0 flex-1">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-fg-faint" aria-hidden />
            <Input
              value={resourceQuery}
              onChange={(event) => setResourceQuery(event.target.value)}
              placeholder={t('resources.list.search')}
              className="pl-9"
              aria-label={t('resources.list.search')}
            />
          </label>
        </CardToolbar>
        {loading ? (
          <div className="flex flex-col gap-2 p-4">
            <Skeleton className="h-12 w-full" />
            <Skeleton className="h-12 w-full" />
          </div>
        ) : filteredWorkloads.length === 0 ? (
          <div className="p-6">
            <ResourceEmpty
              icon={<AppWindow />}
              title={workloads.length === 0 ? t('resources.list.emptyTitle') : t('ui.noMatches', { query: resourceQuery })}
              description={workloads.length === 0 ? t('resources.list.emptyDesc') : t('ui.clearSearch')}
              actionLabel={workloads.length === 0 ? t('resources.list.emptyCta') : t('ui.clearSearch')}
              onAction={
                workloads.length === 0
                  ? () => navigate(`/projects/${project.id}/new${selectedEnvironment ? `?env=${selectedEnvironment.slug || selectedEnvironment.id}` : ''}`)
                  : () => setResourceQuery('')
              }
            />
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="nx-table nx-table--stack w-full">
              <thead>
                <tr>
                  <th>{t('resources.list.col.resource')}</th>
                  <th>{t('resources.list.col.type')}</th>
                  <th>{t('resources.list.col.status')}</th>
                  <th>{t('resources.list.col.endpoint')}</th>
                  <th>{t('resources.list.col.node')}</th>
                  <th className="w-10"><span className="sr-only">{t('projectDetail.table.openSr')}</span></th>
                </tr>
              </thead>
              <tbody>
                {filteredWorkloads.map((workload) => {
                  const status = workload.status || 'pending'
                  const subtitle = workload.composeService
                    ? `compose · ${workload.composeService}${workload.stackId ? ` · stack ${shortId(workload.stackId, 8)}` : ''}`
                    : shortId(artifactLabel(workload), 36)
                  return (
                    <tr
                      key={workload.id}
                      className="cursor-pointer"
                      onClick={() => navigate(`/projects/${projectId}/workloads/${workload.id}`)}
                    >
                      <td data-label={t('resources.list.col.resource')}>
                        <div className="flex items-center gap-3">
                          <span className="nx-tile !size-8 shrink-0 [&_svg]:!size-3.5" aria-hidden>
                            <AppWindow />
                          </span>
                          <div className="min-w-0">
                            <div className="truncate text-sm font-medium text-fg">{workload.name}</div>
                            <div className="nx-mono truncate text-xs text-fg-faint">{subtitle}</div>
                          </div>
                        </div>
                      </td>
                      <td data-label={t('resources.list.col.type')} className="text-sm text-fg-dim">
                        {t('resources.list.type.application')}
                      </td>
                      <td data-label={t('resources.list.col.status')}>
                        <StatusBadge status={status} />
                      </td>
                      <td data-label={t('resources.list.col.endpoint')} className="nx-mono text-xs text-fg-faint">
                        {appUrl(workload.endpoint) || (workload.hostPort ? `:${workload.hostPort}` : '—')}
                      </td>
                      <td data-label={t('resources.list.col.node')} className="nx-mono text-xs text-fg-faint">
                        {workload.assignedNodeId ? shortId(workload.assignedNodeId, 8) : '—'}
                      </td>
                      <td className="text-right">
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-sm"
                          aria-label={t('ui.openName', { name: workload.name })}
                          onClick={(event) => {
                            event.stopPropagation()
                            navigate(`/projects/${projectId}/workloads/${workload.id}`)
                          }}
                        >
                          <ChevronRight />
                        </Button>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </LayerCard>
      </>
      ) : null}

      {sectionKey === 'danger' ? (
        <Card className="border-destructive/30 bg-destructive/5">
          <CardContent className="flex flex-col gap-3 pt-6 sm:flex-row sm:items-center sm:justify-between">
            <div>
              <p className="text-sm font-medium">{t('projectDetail.deleteZoneTitle')}</p>
              <p className="text-sm text-muted-foreground">{t('projectDetail.deleteZoneDesc')}</p>
            </div>
            <Button
              type="button"
              variant="destructive"
              size="sm"
              onClick={() => setDeleteConfirmOpen(true)}
            >
              {t('projectDetail.deleteTitle')}
            </Button>
          </CardContent>
        </Card>
      ) : null}

      <ConfirmDestructiveDialog
        open={deleteConfirmOpen}
        onOpenChange={setDeleteConfirmOpen}
        title={t('projectDetail.deleteTitle')}
        description={t('projectDetail.deleteBody', { name: project.name })}
        actionLabel={t('common.delete')}
        onConfirm={() => deleteProject(project.id)}
        success={t('destroy.project', { name: project.name })}
        onDone={() => navigate('/projects')}
      />

    </ResourceWorkspace>
  )
}