import { useEffect, useMemo, useState, type FormEvent } from 'react'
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
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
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
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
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
import { nodeCanRunContainers, shortId } from '../../../shared/lib/format'
import type { ComposeServiceSpec, Environment, Project, Workload } from '../../../gen/v1/workload_pb'
import { EnvironmentsSwitcher } from './EnvironmentsSwitcher'
import { ProjectSharedVariablesPanel } from './ProjectSharedVariablesPanel'
import { listNodes } from '../../nodes/services/nodes-api'
import {
  analyzeComposeFromGit,
  createComposeStack,
  createWorkload,
  deleteProject,
  parseVolumeMountsJson,
  deployComposeStack,
  deployFromGit,
  listEnvironments,
  listProjects,
  listWorkloads,
  type ComposeStackSettings,
} from '../services/projects-api'
import { parseDomainLines, parseServiceList, parseVariableLines } from '../services/compose-stack-form'
import { EnvVarsEditor, envRowsToMap, type EnvRow } from './EnvVarsEditor'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ComposeStacksPanel } from './ComposeStacksPanel'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { LayerCard, CardToolbar } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { ResourceWorkspace } from '../../../shared/ui/ResourceWorkspace'
import type { ResourceChrome } from '../../dashboard/resource-chrome'
import { PortMappingPreview } from './PortMappingPreview'
import { VolumeMountsEditor, volumeJsonToRows, volumeRowsToJson } from './VolumeMountsEditor'
import { guidanceKeyForMode, inferDeploySource, type InferredDeployMode } from '../lib/infer-deploy-source'

const PROJECT_SECTIONS = ['general', 'shared', 'danger'] as const

function artifactLabel(workload: Workload) {
  if (workload.sourceKind === 'git' || workload.gitUrl) {
    return workload.gitUrl || workload.imageOrSource || 'git'
  }
  return workload.imageOrSource || '—'
}


export function ProjectDetailPage() {
  const { t } = useLocale()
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
  const [createStrategy, setCreateStrategy] = useState('spread')
  const [createContainerPort, setCreateContainerPort] = useState(80)
  const [createHostPort, setCreateHostPort] = useState(0)
  const [workloads, setWorkloads] = useState<Workload[]>([])
  const [onlineNodes, setOnlineNodes] = useState(0)
  const [totalNodes, setTotalNodes] = useState(0)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [loading, setLoading] = useState(true)
  const [creating, setCreating] = useState(false)
  const [modalMode, setModalMode] = useState<'newApp' | 'compose' | null>(null)
  const [resourceQuery, setResourceQuery] = useState('')
  const [newAppMode, setNewAppMode] = useState<'image' | 'git'>('image')
  const [sourceInput, setSourceInput] = useState('')
  const [imagePrefill, setImagePrefill] = useState('')
  const [gitUrlPrefill, setGitUrlPrefill] = useState('')
  const [composeStep, setComposeStep] = useState<'repo' | 'services'>('repo')
  const [composeServices, setComposeServices] = useState<ComposeServiceSpec[]>([])
  const [composeFile, setComposeFile] = useState('docker-compose.yml')
  const [composeGitUrl, setComposeGitUrl] = useState('')
  const [composeGitRef, setComposeGitRef] = useState('main')
  const [composeStackName, setComposeStackName] = useState('')
  const [composeSettings, setComposeSettings] = useState<ComposeStackSettings>({})
  const [composeAnalyzing, setComposeAnalyzing] = useState(false)
  const [stackRefresh, setStackRefresh] = useState(0)
  const [createEnvRows, setCreateEnvRows] = useState<EnvRow[]>([])
  const [createVolumesJson, setCreateVolumesJson] = useState('[]')
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [environments, setEnvironments] = useState<Environment[]>([])
  const [selectedEnvironmentId, setSelectedEnvironmentId] = useState('')

  function visibleWorkloads(items: Workload[]) {
    return items.filter((item) => item.status !== 'deleting')
  }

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
      setWorkloads(visibleWorkloads(items))
      setTotalNodes(nodes.length)
      setOnlineNodes(nodes.filter((node) => nodeCanRunContainers(node)).length)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not load workloads')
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
          setError('Project not found')
          setLoading(false)
          return
        }
        setEnvironments(envItems)
        const fromUrl = searchParams.get('env') || ''
        const urlMatch = envItems.find((e) => e.id === fromUrl || e.slug === fromUrl)
        setSelectedEnvironmentId((prev) => prev || urlMatch?.id || pickDefaultEnvironment(envItems))
      } catch (cause) {
        if (!cancelled) setError(cause instanceof Error ? cause.message : 'Could not load project')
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

  useEffect(() => {
    if (searchParams.get('compose') !== '1') return
    setComposeStep('repo')
    setComposeServices([])
    setComposeFile('docker-compose.yml')
    setComposeGitUrl('')
    setComposeGitRef('main')
    setComposeStackName('')
    setModalMode('compose')
    const next = new URLSearchParams(searchParams)
    next.delete('compose')
    setSearchParams(next, { replace: true })
  }, [searchParams, setSearchParams])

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

  async function onCreateImage(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setCreating(true)
    setError('')
    setNotice('')
    const form = new FormData(event.currentTarget)
    try {
      const created = await createWorkload({
        projectId,
        environmentId: selectedEnvironmentId,
        name: String(form.get('name') ?? ''),
        imageOrSource: String(form.get('image') ?? ''),
        containerPort: Number(form.get('port') || 80),
        preferredHostPort: Number(form.get('hostPort') || 0),
        replicaCount: Math.max(1, Number(form.get('replicas') || 1)),
        scheduleStrategy: String(form.get('strategy') || 'spread'),
        preferredZone: String(form.get('zone') || 'default'),
        requireKvm: form.get('requireKvm') === 'on',
        envVars: envRowsToMap(createEnvRows),
        volumeMounts: parseVolumeMountsJson(createVolumesJson),
      })
      setCreateEnvRows([])
      setCreateVolumesJson('[]')
      setModalMode(null)
      setNotice('Workload created.')
      await refresh()
      navigate(`/projects/${projectId}/workloads/${created.id}`)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not create workload')
    } finally {
      setCreating(false)
    }
  }

  async function onCreateGit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setCreating(true)
    setError('')
    setNotice('')
    const form = new FormData(event.currentTarget)
    const dockerfilePath = String(form.get('dockerfile') || 'Dockerfile')
    const containerPort = Number(form.get('port') || 80)
    try {
      const workload = await createWorkload({
        projectId,
        environmentId: selectedEnvironmentId,
        name: String(form.get('name') ?? ''),
        sourceKind: 'git',
        gitUrl: String(form.get('gitUrl') ?? ''),
        gitRef: String(form.get('gitRef') || 'main'),
        dockerfilePath,
        containerPort,
        preferredHostPort: Number(form.get('hostPort') || 0),
        envVars: envRowsToMap(createEnvRows),
      })
      const build = await deployFromGit({
        workloadId: workload.id,
        gitUrl: workload.gitUrl,
        gitRef: workload.gitRef || 'main',
        dockerfilePath: workload.dockerfilePath || dockerfilePath,
        containerPort: workload.containerPort || containerPort,
      })
      setCreateEnvRows([])
      setModalMode(null)
      setNotice(`Build queued (${shortId(build.buildId)}).`)
      await refresh()
      navigate(`/projects/${projectId}/workloads/${workload.id}`)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not start build')
    } finally {
      setCreating(false)
    }
  }

  async function onCreateStack(
    input: { name: string; gitUrl: string; gitRef: string; composePath: string },
    settings: ComposeStackSettings = {},
  ) {
    setCreating(true)
    setError('')
    setNotice('')
    try {
      const stack = await createComposeStack({ projectId, ...input, ...settings })
      setModalMode(null)
      setStackRefresh((value) => value + 1)
      setNotice(`Stack ${stack?.name ?? input.name} queued. An agent with Docker runs docker compose up on its next heartbeat.`)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not create compose stack')
    } finally {
      setCreating(false)
    }
  }

  async function onAnalyzeCompose(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const gitUrl = String(form.get('gitUrl') ?? '')
    const gitRef = String(form.get('gitRef') || 'main')
    const composePath = String(form.get('composePath') || 'docker-compose.yml')
    const stackName = String(form.get('stackName') ?? '')
    const submitter = (event.nativeEvent as SubmitEvent).submitter as HTMLButtonElement | null
    let settings: ComposeStackSettings
    try {
      settings = {
        publicServices: parseServiceList(String(form.get('publicServices') ?? '')),
        domains: parseDomainLines(String(form.get('domains') ?? '')),
        variables: parseVariableLines(String(form.get('variables') ?? ''), true),
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Invalid stack settings')
      return
    }
    setComposeSettings(settings)
    if (submitter?.value === 'deploy') {
      await onCreateStack({ name: stackName, gitUrl, gitRef, composePath }, settings)
      return
    }
    setComposeAnalyzing(true)
    setError('')
    try {
      const result = await analyzeComposeFromGit({ gitUrl, gitRef, composePath })
      setComposeGitUrl(gitUrl)
      setComposeGitRef(gitRef)
      setComposeFile(result.composeFile || composePath)
      setComposeStackName(stackName)
      setComposeServices(result.services.map((svc) => ({ ...svc })))
      setComposeStep('services')
      setNotice(`Detected ${result.services.length} compose service${result.services.length === 1 ? '' : 's'} in ${result.composeFile || composePath}.`)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not analyze compose file')
    } finally {
      setComposeAnalyzing(false)
    }
  }

  async function onDeployCompose() {
    setCreating(true)
    setError('')
    setNotice('')
    try {
      const result = await deployComposeStack({
        projectId,
        stackName: composeStackName,
        gitUrl: composeGitUrl,
        gitRef: composeGitRef,
        composePath: composeFile,
        services: composeServices,
      })
      setModalMode(null)
      setNotice(`Stack ${shortId(result.stackId)} created with ${result.workloads.length} service${result.workloads.length === 1 ? '' : 's'}.`)
      await refresh()
      const first = result.workloads[0]
      if (first?.id) navigate(`/projects/${projectId}/workloads/${first.id}`)
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not deploy compose stack')
    } finally {
      setCreating(false)
    }
  }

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


  function onSourceInputChange(value: string) {
    setSourceInput(value)
    const mode = inferDeploySource(value)
    if (mode === 'image') {
      setNewAppMode('image')
      setImagePrefill(value.trim())
    } else if (mode === 'git') {
      setNewAppMode('git')
      setGitUrlPrefill(value.trim())
    }
  }

  function openComposeFromWizard() {
    setModalMode('compose')
    setComposeStep('repo')
    setComposeServices([])
    setComposeFile(
      inferDeploySource(sourceInput) === 'compose' ? sourceInput.trim() : 'docker-compose.yml',
    )
    setComposeGitRef('main')
    setComposeStackName('')
    if (inferDeploySource(sourceInput) === 'git') {
      setComposeGitUrl(sourceInput.trim())
    } else {
      setComposeGitUrl('')
    }
  }

  const inferredSourceMode = useMemo(() => inferDeploySource(sourceInput), [sourceInput])
  const appGuideMode: InferredDeployMode = useMemo(() => {
    if (inferredSourceMode !== 'unknown') return inferredSourceMode
    return newAppMode
  }, [inferredSourceMode, newAppMode])

  function inferNoticeKey(mode: InferredDeployMode): MessageKey | null {
    if (!sourceInput.trim() || mode === 'unknown') return null
    if (mode === 'image') return 'projectDetail.newApp.inferImage'
    if (mode === 'git') return 'projectDetail.newApp.inferGit'
    if (mode === 'compose') return 'projectDetail.newApp.inferCompose'
    return null
  }

  const inferNotice = inferNoticeKey(inferredSourceMode)

  async function onDeleteProject() {
    if (!projectId) return
    setDeleting(true)
    setError('')
    setNotice('')
    try {
      await deleteProject(projectId)
      setDeleteConfirmOpen(false)
      navigate('/projects')
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not delete project')
      setDeleteConfirmOpen(false)
    } finally {
      setDeleting(false)
    }
  }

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
        <Button type="button" size="sm" onClick={() => navigate(`/projects/${project.id}/new`)}>
          <Plus data-icon="inline-start" />
          {t('resources.list.new')}
        </Button>
      </div>
    ),
    menu: {
      backLabel: t('projects.backProjects'),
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
      {notice ? (
        <Alert>
          <AlertDescription>{notice}</AlertDescription>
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
          <span className="font-medium">{project?.name ?? 'Project'}</span>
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

      <ComposeStacksPanel projectId={projectId} refreshKey={stackRefresh} />

      <LayerCard
        flush
        title={project.name}
        description={
          workloads.length === 1
            ? t('resources.list.countOne', { project: project.name })
            : t('resources.list.count', { count: workloads.length, project: project.name })
        }
        actions={
          <Button type="button" size="sm" onClick={() => navigate(`/projects/${project.id}/new`)}>
            <Plus data-icon="inline-start" />
            {t('resources.list.new')}
          </Button>
        }
      >
        <CardToolbar>
          <label className="relative min-w-0 flex-1">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-fg-faint" aria-hidden />
            <Input
              value={resourceQuery}
              onChange={(event) => setResourceQuery(event.target.value)}
              placeholder={t('resources.list.search')}
              className="h-8 pl-8"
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
                  ? () => navigate(`/projects/${project.id}/new`)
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
                            <div className="truncate text-[13px] font-medium text-fg">{workload.name}</div>
                            <div className="nx-mono truncate text-[12px] text-fg-faint">{subtitle}</div>
                          </div>
                        </div>
                      </td>
                      <td data-label={t('resources.list.col.type')} className="text-[13px] text-fg-dim">
                        {t('resources.list.type.application')}
                      </td>
                      <td data-label={t('resources.list.col.status')}>
                        <StatusBadge status={status} />
                      </td>
                      <td data-label={t('resources.list.col.endpoint')} className="nx-mono text-[12px] text-fg-faint">
                        {workload.endpoint || (workload.hostPort ? `:${workload.hostPort}` : '—')}
                      </td>
                      <td data-label={t('resources.list.col.node')} className="nx-mono text-[12px] text-fg-faint">
                        {workload.assignedNodeId ? shortId(workload.assignedNodeId, 8) : '—'}
                      </td>
                      <td className="text-right">
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-sm"
                          aria-label={`Open ${workload.name}`}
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
              disabled={deleting}
              onClick={() => setDeleteConfirmOpen(true)}
            >
              {t('projectDetail.deleteTitle')}
            </Button>
          </CardContent>
        </Card>
      ) : null}

      <AlertDialog open={deleteConfirmOpen} onOpenChange={setDeleteConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('projectDetail.deleteTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('projectDetail.deleteBody', { name: project.name })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={deleting}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction variant="destructive" disabled={deleting} onClick={() => void onDeleteProject()}>
              {t('common.delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <Dialog open={modalMode === 'newApp'} onOpenChange={(open) => { if (!open) setModalMode(null) }}>
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>New application</DialogTitle>
            <DialogDescription>
              {newAppMode === 'image' ? t('projectDetail.newApp.imageDesc') : t('projectDetail.newApp.gitDesc')}
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-4">
            <Field>
              <FieldLabel htmlFor="deploy-source">{t('projectDetail.newApp.source')}</FieldLabel>
              <Input
                id="deploy-source"
                value={sourceInput}
                onChange={(event) => onSourceInputChange(event.target.value)}
                placeholder={t('projectDetail.newApp.sourcePlaceholder')}
                disabled={creating}
                autoComplete="off"
              />
            </Field>
            <Alert>
              <AlertDescription>{t(guidanceKeyForMode(appGuideMode))}</AlertDescription>
            </Alert>
            {inferNotice ? (
              <Alert>
                <AlertDescription>{t(inferNotice)}</AlertDescription>
                {inferredSourceMode === 'compose' ? (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="mt-2 w-fit"
                    onClick={openComposeFromWizard}
                  >
                    {t('projectDetail.newApp.openCompose')}
                  </Button>
                ) : null}
              </Alert>
            ) : null}
            <Tabs
              value={newAppMode}
              onValueChange={(value) => setNewAppMode(value as 'image' | 'git')}
            >
              <TabsList className="w-full">
                <TabsTrigger value="image" className="flex-1">{t('projectDetail.newApp.tabImage')}</TabsTrigger>
                <TabsTrigger value="git" className="flex-1">{t('projectDetail.newApp.tabGit')}</TabsTrigger>
              </TabsList>
              <TabsContent value="image" className="mt-4">
                <form className="flex flex-col gap-4" onSubmit={(event) => void onCreateImage(event)}>
                  <p className="text-sm text-muted-foreground">{t('projectDetail.newApp.imageDesc')}</p>
                  <FieldGroup>
                    <Field>
                      <FieldLabel htmlFor="workload-name">Name</FieldLabel>
                      <Input id="workload-name" name="name" required placeholder="web" disabled={creating} />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="workload-image">Image</FieldLabel>
                      <Input
                        id="workload-image"
                        name="image"
                        required
                        placeholder="nginx:alpine"
                        disabled={creating}
                        value={imagePrefill}
                        onChange={(event) => setImagePrefill(event.target.value)}
                      />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="workload-port">Container port</FieldLabel>
                      <Input id="workload-port" name="port" type="number" placeholder="80" value={createContainerPort} onChange={(e) => setCreateContainerPort(Number(e.target.value || 80))} disabled={creating} />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="workload-host-port">Host port (optional)</FieldLabel>
                      <Input id="workload-host-port" name="hostPort" type="number" placeholder="auto (20000+)" value={createHostPort || ''} onChange={(e) => setCreateHostPort(Number(e.target.value || 0))} disabled={creating} />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="workload-replicas">Replicas</FieldLabel>
                      <Input id="workload-replicas" name="replicas" type="number" placeholder="1" defaultValue={1} min={1} max={32} disabled={creating} />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="workload-strategy">Strategy</FieldLabel>
                      <FormSelect
                        id="workload-strategy"
                        name="strategy"
                        formValue
                        value={createStrategy}
                        onValueChange={setCreateStrategy}
                        disabled={creating}
                        options={[
                          { value: 'spread', label: 'spread' },
                          { value: 'binpack', label: 'binpack' },
                        ]}
                      />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="workload-zone">Zone</FieldLabel>
                      <Input id="workload-zone" name="zone" placeholder="default" defaultValue="default" disabled={creating} />
                    </Field>
                    <Field orientation="horizontal">
                      <input id="workload-kvm" name="requireKvm" type="checkbox" disabled={creating} />
                      <FieldLabel htmlFor="workload-kvm" className="font-normal">Requires KVM</FieldLabel>
                    </Field>
                    <VolumeMountsEditor
                      idPrefix="create-vol"
                      rows={volumeJsonToRows(createVolumesJson)}
                      onChange={(rows) => setCreateVolumesJson(volumeRowsToJson(rows))}
                      disabled={creating}
                    />
                    <PortMappingPreview
                      containerPort={createContainerPort}
                      hostPort={createHostPort}
                    />
                  </FieldGroup>
                  <EnvVarsEditor
                    idPrefix="create-image-env"
                    rows={createEnvRows}
                    onChange={setCreateEnvRows}
                    hint="Stored encrypted at rest. Values are never shown again after save."
                  />
                  <DialogFooter>
                    <Button type="button" variant="outline" onClick={() => setModalMode(null)} disabled={creating}>
                      Cancel
                    </Button>
                    <Button type="submit" disabled={creating}>
                      {creating ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                      {creating ? 'Creating…' : 'Create'}
                    </Button>
                  </DialogFooter>
                </form>
              </TabsContent>
              <TabsContent value="git" className="mt-4">
                <form className="flex flex-col gap-4" onSubmit={(event) => void onCreateGit(event)}>
                  <p className="text-sm text-muted-foreground">{t('projectDetail.newApp.gitDesc')}</p>
                  <FieldGroup>
                    <Field>
                      <FieldLabel htmlFor="git-name">Name</FieldLabel>
                      <Input id="git-name" name="name" required placeholder="hello-go" disabled={creating} />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="git-url">Git URL</FieldLabel>
                      <Input
                        id="git-url"
                        name="gitUrl"
                        required
                        placeholder="https://github.com/org/repo.git"
                        disabled={creating}
                        value={gitUrlPrefill}
                        onChange={(event) => setGitUrlPrefill(event.target.value)}
                      />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="git-ref">Ref</FieldLabel>
                      <Input id="git-ref" name="gitRef" placeholder="main" defaultValue="main" disabled={creating} />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="git-dockerfile">Dockerfile / compose</FieldLabel>
                      <Input id="git-dockerfile" name="dockerfile" placeholder="Dockerfile or docker-compose.yml" defaultValue="Dockerfile" disabled={creating} />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="git-port">Container port</FieldLabel>
                      <Input id="git-port" name="port" type="number" placeholder="80" defaultValue={80} disabled={creating} />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="git-host-port">Host port (optional)</FieldLabel>
                      <Input id="git-host-port" name="hostPort" type="number" placeholder="auto (20000+)" disabled={creating} />
                    </Field>
                  </FieldGroup>
                  <EnvVarsEditor
                    idPrefix="create-git-env"
                    rows={createEnvRows}
                    onChange={setCreateEnvRows}
                    hint="Stored encrypted at rest. Values are never shown again after save."
                  />
                  {!hasOnlineNode ? (
                    <p className="text-sm text-muted-foreground">{t('projectDetail.newApp.needAgent')}</p>
                  ) : null}
                  <DialogFooter>
                    <Button type="button" variant="outline" onClick={() => setModalMode(null)} disabled={creating}>
                      Cancel
                    </Button>
                    <Button type="submit" disabled={creating}>
                      {creating ? <Loader2Icon data-icon="inline-start" className="animate-spin" /> : null}
                      {creating ? t('projectDetail.newApp.building') : t('projectDetail.newApp.buildDeploy')}
                    </Button>
                  </DialogFooter>
                </form>
              </TabsContent>
            </Tabs>
          </div>
        </DialogContent>
      </Dialog>

      <Dialog
        open={modalMode === 'compose'}
        onOpenChange={(open) => { if (!open) setModalMode(null) }}
      >
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>
              {composeStep === 'repo' ? 'Compose stack · analyze' : `Compose services · ${composeFile}`}
            </DialogTitle>
          </DialogHeader>
          {composeStep === 'repo' ? (
            <form className="flex flex-col gap-4" onSubmit={(event) => void onAnalyzeCompose(event)}>
              <DialogDescription asChild>
                <p className="text-sm text-muted-foreground">
                  The agent clones the repository and runs <code className="font-mono text-xs">docker compose up -d --build</code> exactly as the file says:
                  volumes, commands, healthchecks, depends_on and one-shot jobs included. Analyze first to preview the services,
                  or deploy directly (private repositories that only the agent can clone over SSH).
                </p>
              </DialogDescription>
              <FieldGroup>
                <Field>
                  <FieldLabel htmlFor="compose-name">Stack name</FieldLabel>
                  <Input id="compose-name" name="stackName" required placeholder="todo" disabled={composeAnalyzing || creating} />
                </Field>
                <Field>
                  <FieldLabel htmlFor="compose-url">Git URL</FieldLabel>
                  <Input id="compose-url" name="gitUrl" required placeholder="https://github.com/ajeetraina/todo-app-nodejs-docker.git" disabled={composeAnalyzing || creating} />
                </Field>
                <Field>
                  <FieldLabel htmlFor="compose-ref">Ref</FieldLabel>
                  <Input id="compose-ref" name="gitRef" defaultValue="main" disabled={composeAnalyzing || creating} />
                </Field>
                <Field>
                  <FieldLabel htmlFor="compose-path">Compose file</FieldLabel>
                  <Input id="compose-path" name="composePath" defaultValue="docker-compose.yml" placeholder="docker-compose.yml" disabled={composeAnalyzing || creating} />
                </Field>
                <Field>
                  <FieldLabel htmlFor="compose-public">Public services (host ports; comma-separated, optional)</FieldLabel>
                  <Input id="compose-public" name="publicServices" placeholder="web" disabled={composeAnalyzing || creating} />
                </Field>
                <Field>
                  <FieldLabel htmlFor="compose-domains">Domains (one service=hostname per line, optional)</FieldLabel>
                  <textarea id="compose-domains" name="domains" rows={2} placeholder="web=app.example.com" className="min-h-[2.5rem] w-full rounded-lg border border-input bg-transparent px-2.5 py-2 text-sm" disabled={composeAnalyzing || creating} />
                </Field>
                <Field>
                  <FieldLabel htmlFor="compose-variables">Variables (NAME=value per line, optional; values are stored encrypted and never shown again)</FieldLabel>
                  <textarea id="compose-variables" name="variables" rows={3} placeholder="DATABASE_PASSWORD=change-me" className="min-h-[4rem] w-full rounded-lg border border-input bg-transparent px-2.5 py-2 text-sm" disabled={composeAnalyzing || creating} />
                </Field>
              </FieldGroup>
              <DialogFooter className="flex-col gap-2 sm:flex-row">
                <Button type="submit" variant="outline" value="analyze" disabled={composeAnalyzing || creating}>
                  {composeAnalyzing ? 'Analyzing…' : 'Analyze compose'}
                </Button>
                <Button type="submit" value="deploy" disabled={composeAnalyzing || creating}>
                  {creating ? 'Deploying…' : 'Deploy stack'}
                </Button>
              </DialogFooter>
            </form>
          ) : (
            <div className="flex flex-col gap-4">
              <p className="text-sm text-muted-foreground">
                <strong>Deploy stack</strong> runs the whole file with docker compose; the table is a preview.
                The toggles and ports below only apply to <strong>Split into workloads (legacy)</strong>, which turns each
                service into a separate Norix workload and ignores volumes, commands and healthchecks.
              </p>
              <div className="overflow-x-auto rounded-lg border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>On</TableHead>
                      <TableHead>Service</TableHead>
                      <TableHead>Build / image</TableHead>
                      <TableHead>Depends</TableHead>
                      <TableHead>Public</TableHead>
                      <TableHead>Host</TableHead>
                      <TableHead>Container</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {composeServices.map((svc, index) => (
                      <TableRow key={svc.name}>
                        <TableCell>
                          <input
                            type="checkbox"
                            checked={svc.enabled}
                            onChange={(event) => {
                              const next = [...composeServices]
                              next[index] = { ...svc, enabled: event.target.checked }
                              setComposeServices(next)
                            }}
                          />
                        </TableCell>
                        <TableCell className="font-medium">{svc.name}</TableCell>
                        <TableCell className="font-mono text-xs text-muted-foreground">
                          {svc.hasBuild
                            ? `${svc.buildContext || '.'}/${svc.dockerfile || 'Dockerfile'}`
                            : (svc.image || '—')}
                        </TableCell>
                        <TableCell className="font-mono text-xs text-muted-foreground">
                          {svc.dependsOn?.length ? svc.dependsOn.join(', ') : '—'}
                        </TableCell>
                        <TableCell>
                          <input
                            type="checkbox"
                            checked={svc.exposePublic}
                            onChange={(event) => {
                              const next = [...composeServices]
                              next[index] = { ...svc, exposePublic: event.target.checked }
                              setComposeServices(next)
                            }}
                          />
                        </TableCell>
                        <TableCell>
                          <Input
                            className="h-7 w-20"
                            type="number"
                            min={0}
                            value={svc.hostPort || ''}
                            disabled={!svc.exposePublic}
                            onChange={(event) => {
                              const next = [...composeServices]
                              next[index] = { ...svc, hostPort: Number(event.target.value || 0) }
                              setComposeServices(next)
                            }}
                          />
                        </TableCell>
                        <TableCell>
                          <Input
                            className="h-7 w-20"
                            type="number"
                            min={1}
                            value={svc.containerPort || 80}
                            onChange={(event) => {
                              const next = [...composeServices]
                              next[index] = { ...svc, containerPort: Number(event.target.value || 80) }
                              setComposeServices(next)
                            }}
                          />
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
              <DialogFooter>
                <Button type="button" variant="outline" onClick={() => setComposeStep('repo')}>Back</Button>
                <Button
                  type="button"
                  variant="outline"
                  disabled={creating || !composeServices.some((s) => s.enabled)}
                  onClick={() => void onDeployCompose()}
                >
                  Split into workloads (legacy)
                </Button>
                <Button
                  type="button"
                  disabled={creating}
                  onClick={() => void onCreateStack({ name: composeStackName, gitUrl: composeGitUrl, gitRef: composeGitRef, composePath: composeFile }, composeSettings)}
                >
                  {creating ? 'Deploying…' : 'Deploy stack'}
                </Button>
              </DialogFooter>
            </div>
          )}
        </DialogContent>
      </Dialog>
    </ResourceWorkspace>
  )
}