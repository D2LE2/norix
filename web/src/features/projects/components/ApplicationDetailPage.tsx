import { useCallback, useEffect, useRef, useState } from 'react'
import { Link, Navigate, useNavigate, useParams } from 'react-router-dom'
import { DatabaseBackup, FileText, Globe, HardDrive, History, KeyRound, LayoutGrid, Rocket, Settings2, SquareTerminal } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import type { Workload } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { changes } from '../../../shared/lib/changes'
import { nodeCanRunContainers } from '../../../shared/lib/format'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceWorkspace } from '../../../shared/ui/ResourceWorkspace'
import { SplitAction } from '../../../shared/ui/SplitAction'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import type { ResourceChrome } from '../../dashboard/resource-chrome'
import { NodeShellPanel } from '../../nodes/components/LazyNodeShellPanel'
import { listNodes } from '../../nodes/services/nodes-api'
import { buildApp, deployApp, fromGit, needsBuild, patchApp, type AppPatch } from '../services/app-page-api'
import { getProjectPage, type ProjectPage } from '../services/project-page-api'
import { deleteWorkload, listWorkloads, stopWorkload } from '../services/projects-api'
import { shownStatus } from '../lib/idle'
import { isRemoving } from '../lib/removal'
import { ApplicationRemovalPanel } from './ApplicationRemovalPanel'
import { DuplicateApp } from './DuplicateApp'
import { AppBackups } from './app/AppBackups'
import { AppDeployments } from './app/AppDeployments'
import { AppDomains } from './app/AppDomains'
import { IdleTerminal } from './app/AppIdle'
import { AppLog } from './app/AppLog'
import { AppSettings } from './app/AppSettings'
import { AppSummary } from './app/AppSummary'
import { AppVariables } from './app/AppVariables'
import { AppVolumes } from './app/AppVolumes'

const REFRESH_MS = 4000
const SECTIONS = ['deployments', 'logs', 'environment-variables', 'domains', 'volumes', 'backups', 'terminal', 'configuration']
/** Addresses that Norix used before, so that a saved link still works. */
const OLD: Record<string, string> = { general: '', releases: 'deployments', build: 'deployments', env: 'environment-variables', shell: 'terminal', edit: 'configuration' }

/** An app: one section for each thing that a person wants to do (#300). */
export function ApplicationDetailPage() {
  const { projectId = '', workloadId = '', section = '' } = useParams()
  const base = `/projects/${projectId}/workloads/${workloadId}`
  if (section && !SECTIONS.includes(section)) {
    const now = OLD[section.toLowerCase()]
    return <Navigate to={now ? `${base}/${now}` : base} replace />
  }
  return <AppView key={workloadId} projectId={projectId} workloadId={workloadId} base={base} section={section} />
}

function AppView({ projectId, workloadId, base, section }: { projectId: string; workloadId: string; base: string; section: string }) {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [app, setApp] = useState<Workload | null>(null)
  const [missing, setMissing] = useState(false)
  const [owner, setOwner] = useState<ProjectPage | null>(null)
  const [hasNode, setHasNode] = useState(false)
  const [error, setError] = useState('')
  const [formError, setFormError] = useState('')
  const [busy, setBusy] = useState(false)
  const [stopping, setStopping] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [duplicating, setDuplicating] = useState(false)
  // Changes when a save ends: the forms start again from what the server has.
  const [saved, setSaved] = useState(0)
  // The app disappears when its delete is confirmed: that is the end of this page, not an error.
  const removing = useRef(false)
  const project = `/projects/${projectId}`

  const refresh = useCallback(async () => {
    try {
      const [items, nodes] = await Promise.all([listWorkloads(projectId), listNodes()])
      const found = items.find((item) => item.id === workloadId) ?? null
      setHasNode(nodes.some(nodeCanRunContainers))
      setError('')
      if (!found && removing.current) {
        navigate(`/projects/${projectId}`, { replace: true })
        return
      }
      removing.current = isRemoving(found?.status)
      setMissing(!found)
      setApp(found)
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [projectId, workloadId, navigate, apiError])

  useEffect(() => {
    const look = () => {
      if (!document.hidden) void refresh()
    }
    const first = window.setTimeout(look)
    const timer = window.setInterval(look, REFRESH_MS)
    return () => {
      window.clearTimeout(first)
      window.clearInterval(timer)
    }
  }, [refresh])

  useEffect(() => {
    // For the path above and for Duplicate: the page works without it.
    getProjectPage(projectId).then(setOwner).catch(() => undefined)
  }, [projectId])

  // An error of one form must not follow the person to another section.
  const [lastSection, setLastSection] = useState(section)
  if (section !== lastSection) {
    setLastSection(section)
    setFormError('')
  }

  const failure = error ? <ErrorState what={t('application.kind')} message={error} onRetry={() => void refresh()} /> : null
  if (!app) {
    return (
      <ResourceWorkspace chrome={null}>
        <h1 className="sr-only">{t('application.kind')}</h1>
        {failure ?? (missing ? <p role="alert" className="text-sm">{t('appDetail.notFound')}</p> : <LoadingRows rows={4} />)}
        {failure || missing ? (
          <Button asChild variant="outline" className="self-start"><Link to={project}>{t('project.back')}</Link></Button>
        ) : null}
      </ResourceWorkspace>
    )
  }
  const current = app

  /** Runs one action at a time. */
  async function run(action: () => Promise<void>, onError: (message: string) => void, onRead?: () => void) {
    setBusy(true)
    try {
      await action()
    } catch (cause) {
      onError(apiError(cause))
    } finally {
      changes.emit()
      await refresh()
      onRead?.()
      setBusy(false)
    }
  }

  const started = () => toast.success(t('app.deploying', { name: current.name }))
  const deploy = () => run(async () => { await deployApp(current); started() }, toast.error)
  const rebuild = () => run(async () => {
    await buildApp(current)
    started()
    navigate(`${base}/deployments`)
  }, toast.error)

  function save(patch: AppPatch, andDeploy: boolean) {
    setFormError('')
    let done = false
    return run(async () => {
      const next = await patchApp(current, patch)
      done = true
      // Its image is still the one of the previous repository.
      const rebuildIt = fromGit(next) && !needsBuild(next) && (['gitUrl', 'gitRef', 'dockerfilePath'] as const).some((field) => field in patch && patch[field] !== current[field])
      toast.success(t(rebuildIt && !andDeploy ? 'app.savedRebuild' : 'appDetail.saved'))
      if (!andDeploy) return
      if (rebuildIt) await buildApp(next)
      else await deployApp(next)
      started()
      navigate(base)
    }, setFormError, () => {
      // Only after the new values arrive: a form that starts before them shows the old ones.
      if (done) setSaved((count) => count + 1)
    })
  }

  const status = app.status || 'pending'
  const working = busy || status === 'building' || status === 'deploying'
  const canDeploy = hasNode && !working
  const stopped = ['failed', 'stopped', 'pending'].includes(status)

  const others = owner?.environments.filter((item) => item.id !== app.environmentId) ?? []

  const chrome: ResourceChrome = {
    id: app.id,
    name: app.name,
    kind: t('application.kind'),
    status: shownStatus(app),
    crumbs: [
      { label: t('nav.projects'), to: '/projects' },
      { label: owner?.name || t('ui.project'), to: project },
      { label: app.name },
    ],
    actions: isRemoving(status) ? undefined : (
      <SplitAction
        label={t(stopped ? 'appDetail.action.start' : 'appDetail.action.deploy')}
        icon={<Rocket className="size-3.5" aria-hidden />}
        onClick={() => void deploy()}
        busy={busy}
        disabled={!canDeploy}
        // The other sections have their own main action.
        variant={['', 'deployments', 'logs', 'terminal'].includes(section) ? 'default' : 'outline'}
        items={[
          ...(fromGit(app) && !needsBuild(app) ? [{ label: t('application.action.rebuild'), onSelect: () => void rebuild(), disabled: !canDeploy }] : []),
          ...(app.stackId || !owner ? [] : [{
            label: t('app.duplicate'),
            onSelect: () => (others.length ? setDuplicating(true) : navigate(`${project}?newEnvironment=1`)),
          }]),
          ...(['running', 'unready', 'deploying', 'failed', 'asleep', 'waking'].includes(status) ? [{ label: t('application.action.stop'), onSelect: () => setStopping(true), disabled: busy, destructive: true as const }] : []),
          { label: t('application.action.delete'), onSelect: () => setDeleting(true), destructive: true as const },
        ]}
      />
    ),
    menu: {
      groups: [
        {
          items: [
            { to: base, label: t('application.menu.general'), icon: LayoutGrid, end: true },
            { to: `${base}/deployments`, label: t('application.menu.deployments'), icon: History },
            { to: `${base}/logs`, label: t('ui.logs'), icon: FileText },
            { to: `${base}/environment-variables`, label: t('application.menu.envVars'), icon: KeyRound },
            { to: `${base}/domains`, label: t('nav.domains'), icon: Globe },
            { to: `${base}/volumes`, label: t('appDetail.field.volumes'), icon: HardDrive },
            { to: `${base}/backups`, label: t('databases.backupsTitle'), icon: DatabaseBackup },
            { to: `${base}/terminal`, label: t('application.menu.terminal'), icon: SquareTerminal },
            { to: `${base}/configuration`, label: t('ui.settings'), icon: Settings2 },
          ],
        },
      ],
    },
  }

  if (isRemoving(status)) {
    return (
      <ResourceWorkspace chrome={chrome}>
        <ApplicationRemovalPanel workload={app} onRemoved={() => navigate(project)} />
      </ResourceWorkspace>
    )
  }

  const props = { app, projectId, base, canDeploy, busy, error: formError, save }
  const changed = () => void refresh()
  const source = fromGit(app) ? `${app.gitUrl.replace(/^https?:\/\/|\.git$/g, '')} · ${app.gitRef || 'main'}` : app.imageOrSource

  return (
    <ResourceWorkspace chrome={chrome} summary={<span className="[overflow-wrap:anywhere]">{source}</span>}>
      {failure}
      {hasNode ? null : <p role="status" className="text-sm text-err">{t('app.noNode')} <Link to="/nodes" className="underline underline-offset-4">{t('app.seeNodes')}</Link></p>}
      {section === 'deployments' ? (
        <AppDeployments app={app} canDeploy={canDeploy} onChanged={changed} />
      ) : section === 'logs' ? (
        <AppLog app={app} />
      ) : section === 'environment-variables' ? (
        <AppVariables key={saved} {...props} />
      ) : section === 'domains' ? (
        <AppDomains app={app} />
      ) : section === 'volumes' ? (
        <AppVolumes key={saved} {...props} onChanged={changed} />
      ) : section === 'backups' ? (
        <AppBackups app={app} base={base} />
      ) : section === 'terminal' ? (
        <LayerCard title={t('appDetail.shellTitle')} description={t('appDetail.shellDesc')}>
          {status === 'asleep' ? <IdleTerminal app={app} /> : <NodeShellPanel mode="workload" nodeId={app.assignedNodeId || ''} workloadId={app.id} />}
        </LayerCard>
      ) : section === 'configuration' ? (
        <AppSettings key={saved} {...props} onDelete={() => setDeleting(true)} />
      ) : (
        <AppSummary {...props} onRetry={() => void (fromGit(app) ? rebuild() : deploy())} onChanged={changed} />
      )}

      <Dialog open={duplicating} onOpenChange={setDuplicating}>
        <DialogContent>
          <DuplicateApp app={app} environments={others} onClose={() => setDuplicating(false)} />
        </DialogContent>
      </Dialog>
      <ConfirmDestructiveDialog
        open={stopping}
        onOpenChange={setStopping}
        title={t('appDetail.stopTitle')}
        description={t('appDetail.stopBody')}
        actionLabel={t('application.action.stop')}
        onConfirm={() => stopWorkload(app.id)}
        success={t('appDetail.stopping')}
        onDone={refresh}
      />
      <ConfirmDestructiveDialog
        open={deleting}
        onOpenChange={setDeleting}
        title={t('appDetail.deleteAppTitle')}
        description={t('appDetail.deleteAppDesc')}
        actionLabel={t('common.delete')}
        onConfirm={() => deleteWorkload(app.id)}
        success={t('destroy.app', { name: app.name })}
        onDone={() => navigate(project)}
      />
    </ResourceWorkspace>
  )
}
