import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import {
  FileText,
  History,
  KeyRound,
  Loader2Icon,
  Rocket,
  Settings2,
  SquareTerminal,
  TriangleAlert,
} from 'lucide-react'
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
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { nodeCanRunContainers, shortId, workloadHint } from '../../../shared/lib/format'
import { ApplicationRemovalPanel } from './ApplicationRemovalPanel'
import { isRemoving } from '../lib/removal'
import { ApplicationSummaryPanel } from './ApplicationSummaryPanel'
import { DeployProgressSteps } from './DeployProgressSteps'
import type { Project, Workload } from '../../../gen/v1/workload_pb'
import { NodeShellPanel } from '../../nodes/components/NodeShellPanel'
import { listNodes } from '../../nodes/services/nodes-api'
import {
  backupWorkloadVolume,
  deleteWorkload,
  deleteWorkloadVolume,
  deployFromGit,
  deployWorkload,
  stopWorkload,
  getBuildLogs,
  getWorkloadLogs,
  listProjects,
  listWorkloadReleases,
  listWorkloads,
  parseVolumeMountsJson,
  revealWorkloadEnv,
  rollbackWorkload,
  updateWorkload,
} from '../services/projects-api'
import { EnvVarsEditor, envMapToRows, envRowsToMap, type EnvRow } from './EnvVarsEditor'
import { WebhooksPanel } from './WebhooksPanel'
import { WorkloadSharedRefsPanel } from './WorkloadSharedRefsPanel'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { ResourceWorkspace } from '../../../shared/ui/ResourceWorkspace'
import { SplitAction } from '../../../shared/ui/SplitAction'
import type { ResourceChrome } from '../../dashboard/resource-chrome'
import { LogViewer } from '../../../shared/ui/LogViewer'
import { PortMappingPreview } from './PortMappingPreview'
import { VolumeMountsEditor, volumeJsonToRows, volumeRowsToJson } from './VolumeMountsEditor'
import {
  applyAutoscaleToEnv,
  defaultAutoscaleForm,
  parseAutoscaleForm,
  stripAutoscaleKeys,
  type AutoscaleForm,
} from '../lib/autoscale-env'
import type { WorkloadRelease } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { DEFAULT_MEMORY_MB, MemoryField } from './MemoryField'
import { NodeField } from './NodeField'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'

type DetailTab = 'summary' | 'build' | 'releases' | 'shell' | 'edit'

const SECTION_TO_TAB: Record<string, DetailTab> = {
  general: 'summary',
  '': 'summary',
  logs: 'build',
  build: 'build',
  deployments: 'releases',
  releases: 'releases',
  terminal: 'shell',
  shell: 'shell',
  configuration: 'edit',
  edit: 'edit',
  'environment-variables': 'edit',
  env: 'edit',
}

const TAB_TO_SECTION: Record<DetailTab, string> = {
  summary: 'general',
  build: 'logs',
  releases: 'deployments',
  shell: 'terminal',
  edit: 'configuration',
}


function canDeployImage(workload: Workload) {
  const image = (workload.imageOrSource || '').trim()
  return !!image && image !== 'pending-build' && workload.status !== 'building'
}

function needsStart(workload: Workload) {
  const status = workload.status || 'pending'
  return status === 'failed' || status === 'stopped' || status === 'pending'
}

function deployLabel(
  workload: Workload,
  busy: boolean,
  t: ReturnType<typeof useLocale>['t'],
) {
  if (busy) return t('common.ellipsis')
  if (needsStart(workload)) return t('appDetail.action.start')
  if (workload.status === 'deploying' || workload.status === 'running') return t('appDetail.action.redeploy')
  return t('appDetail.action.deploy')
}

export function ApplicationDetailPage() {
  const { t, apiError } = useLocale()
  const { projectId = '', workloadId = '', section: sectionParam } = useParams()
  const navigate = useNavigate()
  const sectionKey = (sectionParam || 'general').toLowerCase()
  const tab: DetailTab = SECTION_TO_TAB[sectionKey] ?? 'summary'
  const basePath = `/projects/${projectId}/workloads/${workloadId}`
  const goTab = (next: DetailTab) => {
    const seg = TAB_TO_SECTION[next]
    navigate(seg === 'general' ? basePath : `${basePath}/${seg}`)
  }
  const [project, setProject] = useState<Project | null>(null)
  const [workload, setWorkload] = useState<Workload | null>(null)
  const [onlineNodes, setOnlineNodes] = useState(0)
  const [totalNodes, setTotalNodes] = useState(0)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  const [gitBusy, setGitBusy] = useState(false)
  const [savingEdit, setSavingEdit] = useState(false)
  const [runtimeLines, setRuntimeLines] = useState<string[]>([])
  const [buildLines, setBuildLines] = useState<string[]>([])
  const [logsLoading, setLogsLoading] = useState(false)

  const [editName, setEditName] = useState('')
  const [editImage, setEditImage] = useState('')
  const [editPort, setEditPort] = useState(80)
  const [editHostPort, setEditHostPort] = useState(0)
  const [editReplicas, setEditReplicas] = useState(1)
  const [editNodeId, setEditNodeId] = useState('')
  const [editMemory, setEditMemory] = useState(DEFAULT_MEMORY_MB)
  const [editStrategy, setEditStrategy] = useState('spread')
  const [editZone, setEditZone] = useState('default')
  const [editGitUrl, setEditGitUrl] = useState('')
  const [editGitRef, setEditGitRef] = useState('main')
  const [editDockerfile, setEditDockerfile] = useState('Dockerfile')
  const [editEnvRows, setEditEnvRows] = useState<EnvRow[]>([])
  const [editAutoscale, setEditAutoscale] = useState<AutoscaleForm>(defaultAutoscaleForm)
  const [editUpdateStrategy, setEditUpdateStrategy] = useState('rolling')
  const [editMaxSurge, setEditMaxSurge] = useState(1)
  const [editMaxUnavailable, setEditMaxUnavailable] = useState(0)
  const [editProbeJson, setEditProbeJson] = useState('{"readiness":{"type":"http","path":"/"},"liveness":{"type":"none"}}')
  const [editVolumesJson, setEditVolumesJson] = useState('[]')
  const [volumeOpBusy, setVolumeOpBusy] = useState('')
  const [releases, setReleases] = useState<WorkloadRelease[]>([])
  const [releasesLoading, setReleasesLoading] = useState(false)
  const [rollbackId, setRollbackId] = useState('')
  const [revealBusy, setRevealBusy] = useState(false)
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false)
  const [stopConfirmOpen, setStopConfirmOpen] = useState(false)
  const [revealConfirmOpen, setRevealConfirmOpen] = useState(false)
  const [rollbackConfirmId, setRollbackConfirmId] = useState<string | null>(null)
  const [volumeDeleteName, setVolumeDeleteName] = useState<string | null>(null)
  const tabRef = useRef(tab)
  tabRef.current = tab
  // Application whose saved values are in the Edit form.
  const filledRef = useRef('')
  const shownBuildRef = useRef('')
  // The row disappears when the delete is confirmed: that is the end of this page, not an error.
  const removingRef = useRef(false)

  async function refreshReleases() {
    if (!workloadId) return
    setReleasesLoading(true)
    try {
      setReleases(await listWorkloadReleases(workloadId))
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not load releases')
    } finally {
      setReleasesLoading(false)
    }
  }

  function fillEdit(item: Workload) {
    filledRef.current = item.id
    setEditName(item.name)
    setEditImage(item.imageOrSource || '')
    setEditPort(item.containerPort || 80)
    setEditHostPort(item.preferredHostPort || 0)
    setEditReplicas(item.replicaCount || 1)
    setEditNodeId(item.preferredNodeId ?? '')
    setEditMemory(Number(item.memoryLimitMb) || DEFAULT_MEMORY_MB)
    setEditStrategy(item.scheduleStrategy || 'spread')
    setEditZone(item.preferredZone || 'default')
    setEditGitUrl(item.gitUrl || '')
    setEditGitRef(item.gitRef || 'main')
    setEditDockerfile(item.dockerfilePath || 'Dockerfile')
    setEditAutoscale(parseAutoscaleForm(item.envVars))
    setEditEnvRows(envMapToRows(stripAutoscaleKeys(item.envVars || {})))
    setEditUpdateStrategy(item.updateStrategy || 'rolling')
    setEditMaxSurge(item.maxSurge || 1)
    setEditMaxUnavailable(item.maxUnavailable || 0)
    setEditProbeJson(item.probeSpecJson || '{"readiness":{"type":"http","path":"/"},"liveness":{"type":"none"}}')
    setEditVolumesJson(JSON.stringify(
      (item.volumeMounts || []).map((m) => ({
        name: m.name,
        mount_path: m.mountPath,
        read_only: m.readOnly || undefined,
      })),
      null,
      2,
    ))
  }

  async function refresh() {
    if (!projectId || !workloadId) return
    const [projects, items, nodes] = await Promise.all([
      listProjects(),
      listWorkloads(projectId),
      listNodes(),
    ])
    const foundProject = projects.find((item) => item.id === projectId) ?? null
    const foundWorkload = items.find((item) => item.id === workloadId) ?? null
    if (foundProject && !foundWorkload && removingRef.current) {
      navigate(`/projects/${projectId}`, { replace: true })
      return
    }
    removingRef.current = isRemoving(foundWorkload?.status)
    setProject(foundProject)
    setWorkload(foundWorkload)
    setTotalNodes(nodes.length)
    setOnlineNodes(nodes.filter((node) => nodeCanRunContainers(node)).length)
    // Don't clobber the Edit form while the user is typing (env values especially), but fill it the
    // first time: a direct link opens this tab with an empty form (#514).
    if (foundWorkload && (tabRef.current !== 'edit' || filledRef.current !== foundWorkload.id)) fillEdit(foundWorkload)
    if (!foundProject) setError('Project not found')
    else if (!foundWorkload) setError('Application not found')
  }

  useEffect(() => {
    let cancelled = false
    void (async () => {
      setLoading(true)
      try {
        await refresh()
      } catch (cause) {
        if (!cancelled) setError(cause instanceof Error ? cause.message : 'Could not load application')
      } finally {
        if (!cancelled) setLoading(false)
      }
    })()
    const timer = window.setInterval(() => {
      void refresh().catch(() => { /* keep */ })
    }, 4000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [projectId, workloadId])

  useEffect(() => {
    // Show the log of a new build once. The other tabs stay open to the user: an application whose first
    // build failed needs its configuration to correct it (#514).
    if (workload?.status !== 'building' || shownBuildRef.current === workload.latestBuildId) return
    shownBuildRef.current = workload.latestBuildId
    if (tab === 'summary') navigate(`${basePath}/logs`, { replace: true })
  }, [workload?.status, workload?.latestBuildId, tab, basePath, navigate])

  useEffect(() => {
    if (tab !== 'releases') return
    void refreshReleases()
  }, [tab, workloadId, workload?.desiredGeneration, workload?.status])

  const workloadIdForLogs = workload?.id ?? ''
  const latestBuildId = workload?.latestBuildId ?? ''

  useEffect(() => {
    if (!workloadIdForLogs || (tab !== 'summary' && tab !== 'build')) return
    let cancelled = false
    const tick = async () => {
      try {
        if (tab === 'build') {
          if (!latestBuildId) {
            if (!cancelled) setBuildLines(['No build yet. Deploy from git to produce build logs.'])
            return
          }
          const result = await getBuildLogs(latestBuildId, 300)
          if (cancelled) return
          const header = result.build
            ? [`build ${result.build.id} · ${result.build.status} · image ${result.build.image || '—'}`, '']
            : []
          setBuildLines([
            ...header,
            ...(result.lines.length ? result.lines : ['No build log lines yet. Waiting for builder…']),
          ])
        } else {
          const lines = await getWorkloadLogs(workloadIdForLogs, 80)
          if (cancelled) return
          setRuntimeLines(lines.length ? lines : ['No runtime log lines yet.'])
        }
      } catch (cause) {
        if (cancelled) return
        const message = cause instanceof Error ? cause.message : 'Could not load logs'
        if (tab === 'build') setBuildLines([message])
        else setRuntimeLines([message])
      } finally {
        if (!cancelled) setLogsLoading(false)
      }
    }
    void tick()
    const timer = window.setInterval(() => { void tick() }, 1500)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [tab, workloadIdForLogs, latestBuildId])

  const hasOnlineNode = onlineNodes > 0
  const selectedBusy = !!workload && (
    workload.status === 'deploying'
    || workload.status === 'building'
    || busy
    || gitBusy
  )

  async function onStop() {
    if (!workload) return
    setStopConfirmOpen(false)
    setError('')
    setNotice('')
    setBusy(true)
    try {
      await stopWorkload(workload.id)
      setNotice('Stop queued. The agent stops the container on the next heartbeat. Start brings it back.')
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not stop')
    } finally {
      setBusy(false)
    }
  }

  async function onDeploy() {
    if (!workload) return
    setError('')
    setNotice('')
    if (!canDeployImage(workload)) {
      setError(t('deploy.imageNotReady'))
      return
    }
    setBusy(true)
    try {
      const result = await deployWorkload(workload.id, workload.containerPort || 80, workload.preferredHostPort || 0)
      setNotice(t('deploy.queued', {
        node: shortId(result.assignedNodeId),
        port: result.hostPort,
      }))
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? apiError(cause.message) : t('deploy.failed'))
    } finally {
      setBusy(false)
    }
  }

  async function onRevealEnv() {
    if (!workload) return
    setRevealConfirmOpen(false)
    setRevealBusy(true)
    setError('')
    try {
      const env = await revealWorkloadEnv(workload.id)
      setEditEnvRows(envMapToRows(env))
      setNotice('Secrets revealed in the editor (audited). Save only if you intend to change them.')
      goTab('edit')
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not reveal env')
    } finally {
      setRevealBusy(false)
    }
  }

  async function onRollback(releaseId: string) {
    if (!workload) return
    setRollbackConfirmId(null)
    setError('')
    setNotice('')
    setRollbackId(releaseId)
    try {
      await rollbackWorkload(workload.id, releaseId)
      setNotice('Rollback queued. Watching status…')
      await refresh()
      await refreshReleases()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not roll back')
    } finally {
      setRollbackId('')
    }
  }

  async function onRebuildGit() {
    if (!workload) return
    setError('')
    setNotice('')
    setGitBusy(true)
    try {
      const build = await deployFromGit({
        workloadId: workload.id,
        gitUrl: workload.gitUrl,
        gitRef: workload.gitRef || 'main',
        dockerfilePath: workload.dockerfilePath || 'Dockerfile',
        containerPort: workload.containerPort || 80,
      })
      setNotice(`Rebuild queued (${shortId(build.buildId)}).`)
      goTab('build')
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not rebuild from git')
    } finally {
      setGitBusy(false)
    }
  }


  async function onVolumeBackup(name: string) {
    if (!workload) return
    setVolumeOpBusy(`backup:${name}`)
    setError('')
    setNotice('')
    try {
      const result = await backupWorkloadVolume(workload.id, name)
      setNotice(`Volume backup queued (${result.opId}). Tar lands on the pinned node under /var/lib/norix/volume-backups.`)
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not backup volume')
    } finally {
      setVolumeOpBusy('')
    }
  }


  async function onSaveEdit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!workload) return
    setSavingEdit(true)
    setError('')
    try {
      let volumeMounts
      try {
        volumeMounts = parseVolumeMountsJson(editVolumesJson)
      } catch (cause) {
        throw new Error(cause instanceof Error ? cause.message : 'Invalid volume mounts JSON')
      }
      const updated = await updateWorkload({
        id: workload.id,
        projectId,
        name: editName,
        imageOrSource: editImage,
        containerPort: editPort,
        preferredHostPort: editHostPort || 0,
        replicaCount: editReplicas,
        scheduleStrategy: editStrategy,
        preferredZone: editZone,
        sourceKind: editGitUrl ? 'git' : (workload.sourceKind || 'image'),
        gitUrl: editGitUrl,
        gitRef: editGitRef,
        dockerfilePath: editDockerfile,
        preferredNodeId: editNodeId,
        memoryLimitMb: editMemory || DEFAULT_MEMORY_MB,
        cpuShares: workload.cpuShares || 1024,
        envVars: applyAutoscaleToEnv(envRowsToMap(editEnvRows), editAutoscale),
        updateStrategy: editUpdateStrategy,
        maxSurge: editMaxSurge,
        maxUnavailable: editMaxUnavailable,
        probeSpecJson: editProbeJson,
        volumeMounts,
      })
      setWorkload(updated)
      fillEdit(updated)
      setNotice('Details saved.')
      goTab('summary')
      await refresh()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Could not update')
    } finally {
      setSavingEdit(false)
    }
  }

  if (!project || !workload) {
    return (
      <section className="flex flex-col gap-4">
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          {loading ? <Loader2Icon className="size-4 animate-spin" aria-hidden /> : null}
          <span>{loading ? t('appDetail.loading') : (error || t('appDetail.notFound'))}</span>
        </div>
        <Button variant="outline" type="button" onClick={() => navigate('/projects')}>{t('appDetail.backToProjects')}</Button>
      </section>
    )
  }

  const workloadStatus = workload.status || 'pending'
  const splitBusy = busy || gitBusy || selectedBusy
  const removing = isRemoving(workloadStatus)

  const chrome: ResourceChrome = {
    id: workload.id,
    name: workload.name,
    kind: t('application.kind'),
    status: workloadStatus,
    statusLabel: workloadStatus,
    crumbs: [
      { label: t('nav.projects'), to: '/projects' },
      { label: project.name, to: `/projects/${project.id}` },
      { label: workload.name },
    ],
    actions: removing ? undefined : (
      <SplitAction
        label={deployLabel(workload, busy, t)}
        icon={<Rocket className="size-3.5" aria-hidden />}
        onClick={() => void onDeploy()}
        busy={busy || gitBusy}
        disabled={!hasOnlineNode || splitBusy || !canDeployImage(workload)}
        items={[
          ...((workload.sourceKind === 'git' || workload.gitUrl)
            ? [{
                label: t('application.action.rebuild'),
                onSelect: () => void onRebuildGit(),
                disabled: !hasOnlineNode || gitBusy,
              }]
            : []),
          ...(workload.status === 'running'
            ? [{
                label: t('application.action.restart'),
                onSelect: () => void onDeploy(),
                disabled: !hasOnlineNode || splitBusy || !canDeployImage(workload),
              }]
            : []),
          ...(['running', 'deploying', 'failed'].includes(workload.status || '')
            ? [{
                label: t('application.action.stop'),
                onSelect: () => setStopConfirmOpen(true),
                disabled: busy || gitBusy,
                destructive: true as const,
              }]
            : []),
          {
            label: t('application.action.delete'),
            onSelect: () => setDeleteConfirmOpen(true),
            destructive: true,
          },
        ]}
      />
    ),
    menu: {
      backLabel: t('application.backProjects'),
      groups: [
        {
          items: [
            { to: basePath, label: t('application.menu.general'), icon: Settings2, end: true },
            { to: `${basePath}/deployments`, label: t('application.menu.deployments'), icon: History },
            { to: `${basePath}/logs`, label: t('application.menu.logs'), icon: FileText },
            { to: `${basePath}/terminal`, label: t('application.menu.terminal'), icon: SquareTerminal },
            { to: `${basePath}/configuration`, label: t('application.menu.configuration'), icon: Settings2 },
            { to: `${basePath}/environment-variables`, label: t('application.menu.envVars'), icon: KeyRound },
          ],
        },
      ],
    },
  }

  if (removing) {
    return (
      <ResourceWorkspace chrome={chrome}>
        <ApplicationRemovalPanel workload={workload} onRemoved={() => navigate(`/projects/${projectId}`)} />
      </ResourceWorkspace>
    )
  }

  return (
    <ResourceWorkspace
      chrome={chrome}
      summary={
        <span>
          {t('appDetail.subtitle', {
            source: workload.sourceKind || 'image',
            id: shortId(workload.id, 12),
            online: onlineNodes,
            total: totalNodes,
          })}
        </span>
      }
    >
    <section className="flex flex-col gap-4">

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

      <DeployProgressSteps
        status={workload.status || 'pending'}
        sourceKind={workload.sourceKind || (workload.gitUrl ? 'git' : 'image')}
        endpoint={workload.endpoint || ''}
        lastError={workload.lastError || ''}
      />

      {selectedBusy ? (
        <Alert>
          <AlertTitle>
            {workload.status === 'building'
              ? t('appDetail.progress.build')
              : workload.status === 'deploying' || busy
                ? t('appDetail.progress.deploy')
                : t('appDetail.progress.action')}
          </AlertTitle>
          <AlertDescription>
            {workloadHint(workload.status, workload.observedGeneration, workload.desiredGeneration, hasOnlineNode)}
          </AlertDescription>
        </Alert>
      ) : null}

      {workload.lastError ? (
        <Alert variant="destructive">
          <TriangleAlert className="size-4" />
          <AlertTitle>
            {t(workload.status !== 'failed' ? 'appDetail.lastError' : workload.ready ? 'appDetail.failedStillRunning' : 'appDetail.failedNotRunning')}
          </AlertTitle>
          <AlertDescription className="flex flex-col items-start gap-2">
            <span className="font-mono whitespace-pre-wrap">{workload.lastError}</span>
            {workload.status === 'failed' && workload.ready && tab !== 'releases' ? (
              <Button type="button" variant="outline" size="sm" onClick={() => goTab('releases')}>{t('appDetail.failedOpenReleases')}</Button>
            ) : null}
          </AlertDescription>
        </Alert>
      ) : null}

        {tab === 'summary' ? (
        <div className="flex flex-col gap-4">
          <ApplicationSummaryPanel
            workload={workload}
            hasOnlineNode={hasOnlineNode}
            busy={busy}
            volumeOpBusy={volumeOpBusy}
            runtimeLines={runtimeLines}
            logsLoading={logsLoading}
            t={t}
            onOpenBuildLogs={() => goTab('build')}
            onOpenEdit={() => goTab('edit')}
            onVolumeBackup={(name) => void onVolumeBackup(name)}
            onVolumeDeleteRequest={setVolumeDeleteName}
            onDeleteRequest={() => setDeleteConfirmOpen(true)}
          />
        </div>
        ) : null}

        {tab === 'build' ? (
        <div>
          <Card>
            <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
              <CardTitle>Build logs</CardTitle>
              <span className="font-mono text-xs text-muted-foreground">
                {workload.latestBuildId ? shortId(workload.latestBuildId, 12) : 'no build'}
              </span>
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
              <p className="text-sm text-muted-foreground">
                {workload.status === 'building' || workload.imageOrSource === 'pending-build'
                  ? 'The agent is building this image. The log lines appear here when the build finishes. An image deploy (mysql, traefik) has no build.'
                  : 'Build logs exist only after a git build (default 800 lines, 14 days, or 32 MiB). An image such as nginx:alpine has no build.'}
              </p>
              <LogViewer
                label="Build logs"
                text={buildLines.join('\n')}
                loading={logsLoading && buildLines.length === 0}
                emptyMessage="No build log lines yet."
                maxHeightClass="max-h-[32rem]"
              />
            </CardContent>
          </Card>
        </div>
        ) : null}

        {tab === 'releases' ? (
        <div>
          <Card>
            <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
              <CardTitle>Release history</CardTitle>
              <Button type="button" variant="link" size="sm" className="h-auto p-0" onClick={() => void refreshReleases()}>
                Refresh
              </Button>
            </CardHeader>
            <CardContent className="flex flex-col gap-4">
              <p className="text-sm text-muted-foreground">
                Each deploy stores an immutable snapshot (image + env + limits). Roll back to restore and redeploy.
              </p>
              {releasesLoading && releases.length === 0 ? (
                <div className="flex items-center gap-2 text-sm text-muted-foreground">
                  <Loader2Icon className="size-4 animate-spin" aria-hidden />
                  Loading releases…
                </div>
              ) : releases.length === 0 ? (
                <p className="text-sm text-muted-foreground">No releases yet. Deploy once to create history.</p>
              ) : (
                <ul className="flex flex-col gap-4">
                  {releases.map((rel, index) => (
                    <li key={rel.id} className="flex flex-col gap-2 rounded-lg border p-3">
                      <div className="flex flex-wrap items-center gap-2 text-sm">
                        <strong className="font-mono">gen {String(rel.generation)}</strong>
                        <span className="text-muted-foreground">{rel.source || 'deploy'}</span>
                        <span className="font-mono text-muted-foreground">{rel.createdAt || ''}</span>
                        {index === 0 ? <Badge>latest</Badge> : null}
                      </div>
                      <div className="font-mono text-sm">{rel.imageOrSource || '—'}</div>
                      {rel.imageDigest ? <div className="font-mono text-xs text-muted-foreground">{rel.imageDigest}</div> : null}
                      <div>
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          disabled={index === 0 || !!rollbackId || selectedBusy || !hasOnlineNode}
                          onClick={() => setRollbackConfirmId(rel.id)}
                        >
                          {rollbackId === rel.id ? 'Rolling back…' : 'Roll back'}
                        </Button>
                      </div>
                    </li>
                  ))}
                </ul>
              )}
            </CardContent>
          </Card>
        </div>
        ) : null}

        {tab === 'shell' ? (
        <div className="mt-4">
          <Card>
            <CardHeader>
              <CardTitle>{t('appDetail.shellTitle')}</CardTitle>
              <CardDescription>{t('appDetail.shellDesc')}</CardDescription>
            </CardHeader>
            <CardContent>
              <NodeShellPanel
                mode="workload"
                nodeId={workload.assignedNodeId || ''}
                workloadId={workload.id}
              />
            </CardContent>
          </Card>
        </div>
        ) : null}

        {tab === 'edit' ? (
        <div className="flex flex-col gap-4">
          <Card>
            <form onSubmit={(event) => void onSaveEdit(event)}>
              <CardHeader>
                <CardTitle>Edit application</CardTitle>
              </CardHeader>
              <CardContent className="flex flex-col gap-4">
                <FieldGroup className="grid gap-4 sm:grid-cols-2">
                  <Field>
                    <FieldLabel htmlFor="edit-name">Name</FieldLabel>
                    <Input id="edit-name" value={editName} onChange={(e) => setEditName(e.target.value)} required />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="edit-image">Image</FieldLabel>
                    <Input id="edit-image" value={editImage} onChange={(e) => setEditImage(e.target.value)} />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="edit-port">{t('appDetail.field.containerPort')}</FieldLabel>
                    <Input id="edit-port" type="number" min={1} max={65535} value={editPort} onChange={(e) => setEditPort(Number(e.target.value || 80))} />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="edit-host-port">{t('appDetail.field.preferredHostPort')}</FieldLabel>
                    <Input
                      id="edit-host-port"
                      type="number"
                      min={0}
                      max={65535}
                      placeholder={t('appDetail.field.hostPortAuto')}
                      value={editHostPort || ''}
                      onChange={(e) => setEditHostPort(Number(e.target.value || 0))}
                    />
                    <p className="text-xs text-muted-foreground">{t('appDetail.field.hostPortHint')}</p>
                  </Field>
                  <MemoryField id="edit-memory" value={editMemory} onChange={setEditMemory} />
                  <NodeField id="edit-node" value={editNodeId} onChange={setEditNodeId} />
                  <Field>
                    <FieldLabel htmlFor="edit-replicas">Replicas</FieldLabel>
                    <Input id="edit-replicas" type="number" min={1} max={32} value={editReplicas} onChange={(e) => setEditReplicas(Number(e.target.value || 1))} />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="edit-strategy">Strategy</FieldLabel>
                    <FormSelect
                      id="edit-strategy"
                      value={editStrategy}
                      onValueChange={setEditStrategy}
                      options={[
                        { value: 'spread', label: 'spread' },
                        { value: 'binpack', label: 'binpack' },
                      ]}
                    />
                  </Field>
                </FieldGroup>
                <div className="grid gap-3 sm:col-span-2">
                  <strong className="text-sm">Autoscaler</strong>
                  <span className="text-sm text-muted-foreground">
                    Requires control plane <code className="font-mono text-xs">NORIX_AUTOSCALER=1</code>. Policy is stored as workload env
                    (<code className="font-mono text-xs">NORIX_AUTOSCALE_*</code>) and applied with cooldown to avoid flapping.
                  </span>
                  <label className="flex items-center gap-2 text-sm">
                    <input
                      type="checkbox"
                      checked={editAutoscale.enabled}
                      onChange={(e) => setEditAutoscale({ ...editAutoscale, enabled: e.target.checked })}
                    />
                    Enable autoscaling for this app
                  </label>
                  {editAutoscale.enabled ? (
                    <div className="grid gap-4 sm:grid-cols-2">
                      <Field>
                        <FieldLabel htmlFor="edit-as-min">Min replicas</FieldLabel>
                        <Input id="edit-as-min" type="number" min={1} max={32} value={editAutoscale.minReplicas} onChange={(e) => setEditAutoscale({ ...editAutoscale, minReplicas: Number(e.target.value || 1) })} />
                      </Field>
                      <Field>
                        <FieldLabel htmlFor="edit-as-max">Max replicas</FieldLabel>
                        <Input id="edit-as-max" type="number" min={1} max={32} value={editAutoscale.maxReplicas} onChange={(e) => setEditAutoscale({ ...editAutoscale, maxReplicas: Number(e.target.value || 1) })} />
                      </Field>
                      <Field>
                        <FieldLabel htmlFor="edit-as-cpu">CPU target %</FieldLabel>
                        <Input id="edit-as-cpu" type="number" min={0} max={100} value={editAutoscale.cpuTarget} onChange={(e) => setEditAutoscale({ ...editAutoscale, cpuTarget: Number(e.target.value || 0) })} />
                      </Field>
                      <Field>
                        <FieldLabel htmlFor="edit-as-mem">Memory target % (0=off)</FieldLabel>
                        <Input id="edit-as-mem" type="number" min={0} max={100} value={editAutoscale.memTarget} onChange={(e) => setEditAutoscale({ ...editAutoscale, memTarget: Number(e.target.value || 0) })} />
                      </Field>
                      <Field>
                        <FieldLabel htmlFor="edit-as-rps">RPS target (0=off)</FieldLabel>
                        <Input id="edit-as-rps" type="number" min={0} value={editAutoscale.rpsTarget} onChange={(e) => setEditAutoscale({ ...editAutoscale, rpsTarget: Number(e.target.value || 0) })} />
                      </Field>
                      <Field>
                        <FieldLabel htmlFor="edit-as-cd">Cooldown ms</FieldLabel>
                        <Input id="edit-as-cd" type="number" min={0} value={editAutoscale.cooldownMs} onChange={(e) => setEditAutoscale({ ...editAutoscale, cooldownMs: Number(e.target.value || 0) })} />
                      </Field>
                    </div>
                  ) : null}
                </div>
                <FieldGroup className="grid gap-4 sm:grid-cols-2">
                  <Field>
                    <FieldLabel htmlFor="edit-zone">Zone</FieldLabel>
                    <Input id="edit-zone" value={editZone} onChange={(e) => setEditZone(e.target.value)} />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="edit-git">Git URL</FieldLabel>
                    <Input id="edit-git" value={editGitUrl} onChange={(e) => setEditGitUrl(e.target.value)} />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="edit-ref">Git ref</FieldLabel>
                    <Input id="edit-ref" value={editGitRef} onChange={(e) => setEditGitRef(e.target.value)} />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="edit-dockerfile">Dockerfile</FieldLabel>
                    <Input id="edit-dockerfile" value={editDockerfile} onChange={(e) => setEditDockerfile(e.target.value)} />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="edit-update-strategy">Update strategy</FieldLabel>
                    <FormSelect
                      id="edit-update-strategy"
                      value={editUpdateStrategy}
                      onValueChange={setEditUpdateStrategy}
                      options={[
                        { value: 'rolling', label: 'rolling (start before stop)' },
                        { value: 'recreate', label: 'recreate (stop then start)' },
                      ]}
                    />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="edit-max-surge">Max surge</FieldLabel>
                    <Input id="edit-max-surge" type="number" min={0} max={32} value={editMaxSurge} onChange={(e) => setEditMaxSurge(Number(e.target.value || 0))} />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="edit-max-unavail">Max unavailable</FieldLabel>
                    <Input id="edit-max-unavail" type="number" min={0} max={32} value={editMaxUnavailable} onChange={(e) => setEditMaxUnavailable(Number(e.target.value || 0))} />
                  </Field>
                </FieldGroup>
                <Field>
                  <FieldLabel htmlFor="edit-probes">Probes (JSON)</FieldLabel>
                  <textarea
                    id="edit-probes"
                    className="min-h-[6rem] w-full rounded-lg border border-input bg-transparent px-2.5 py-2 font-mono text-sm"
                    rows={5}
                    value={editProbeJson}
                    onChange={(e) => setEditProbeJson(e.target.value)}
                    spellCheck={false}
                  />
                  <p className="text-xs text-muted-foreground">readiness/liveness: type http|tcp|exec|none. Liveness fail restarts; readiness fail removes edge routing.</p>
                </Field>
                <VolumeMountsEditor
                  idPrefix="edit-vol"
                  rows={volumeJsonToRows(editVolumesJson)}
                  onChange={(rows) => setEditVolumesJson(volumeRowsToJson(rows))}
                  disabled={savingEdit}
                />
                <p className="text-xs text-muted-foreground">
                  Named Docker volumes are node-local. Prefer recreate updates; drain warns before moving the node.
                </p>
                <PortMappingPreview containerPort={editPort} hostPort={editHostPort} />
                <EnvVarsEditor
                  idPrefix="edit-env"
                  rows={editEnvRows}
                  onChange={setEditEnvRows}
                  onReveal={() => setRevealConfirmOpen(true)}
                  revealBusy={revealBusy}
                  hint="Private app env (workloads.env_vars). Leave ******** to keep the current secret. Import .env to merge keys. Reveal (owner/admin) loads plaintext and is audited."
                />
                <WorkloadSharedRefsPanel workloadId={workload.id} />
                <div className="flex flex-wrap gap-2 pt-2">
                  <Button type="submit" disabled={savingEdit}>{savingEdit ? 'Saving…' : 'Save changes'}</Button>
                  <Button type="button" variant="outline" onClick={() => { fillEdit(workload); goTab('summary') }}>Cancel</Button>
                </div>
              </CardContent>
            </form>
          </Card>
          {workload.sourceKind === 'git' ? <WebhooksPanel key={workload.id} workloadId={workload.id} branch={workload.gitRef || 'main'} /> : null}
        </div>
        ) : null}

      <ConfirmDestructiveDialog
        open={deleteConfirmOpen}
        onOpenChange={setDeleteConfirmOpen}
        title={t('appDetail.deleteAppTitle')}
        description={t('appDetail.deleteAppDesc')}
        actionLabel={t('common.delete')}
        onConfirm={() => deleteWorkload(workload.id)}
        success={t('destroy.app', { name: workload.name })}
        onDone={() => navigate(`/projects/${projectId}`)}
      />

      <AlertDialog open={stopConfirmOpen} onOpenChange={setStopConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Stop application</AlertDialogTitle>
            <AlertDialogDescription>
              {t('appDetail.stopBody')}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction onClick={() => void onStop()}>Stop</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={revealConfirmOpen} onOpenChange={setRevealConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Reveal secrets</AlertDialogTitle>
            <AlertDialogDescription>Reveal plaintext secrets? This action is audited.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction onClick={() => void onRevealEnv()}>Reveal</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={rollbackConfirmId !== null} onOpenChange={(open) => { if (!open) setRollbackConfirmId(null) }}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Roll back release</AlertDialogTitle>
            <AlertDialogDescription>
              Roll back to this release? Current image/env will be replaced and redeployed.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction onClick={() => rollbackConfirmId && void onRollback(rollbackConfirmId)}>
              Roll back
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <ConfirmDestructiveDialog
        open={volumeDeleteName !== null}
        onOpenChange={(open) => { if (!open) setVolumeDeleteName(null) }}
        title={t('destroy.volumeTitle')}
        description={t('destroy.volumeBody', { name: volumeDeleteName ?? '' })}
        confirmText={volumeDeleteName ?? undefined}
        actionLabel={t('common.delete')}
        onConfirm={async () => { if (volumeDeleteName) await deleteWorkloadVolume(workload.id, volumeDeleteName) }}
        success={t('destroy.volume')}
        onDone={refresh}
      />
    </section>
    </ResourceWorkspace>
  )
}
