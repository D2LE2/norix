import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Link, Navigate, useNavigate, useParams } from 'react-router-dom'
import { LayoutGrid, Play, RotateCw, ScrollText, Settings, Square, Trash2 } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import type { ComposeStack, ComposeStackLogLine, ComposeStackService } from '../../../gen/v1/workload_pb'
import { useLocale, type TFn } from '../../../shared/i18n'
import '../../../shared/i18n/domain-proof'
import { changes } from '../../../shared/lib/changes'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { FormSelect } from '../../../shared/ui/FormSelect'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { LogViewer } from '../../../shared/ui/LogViewer'
import { ResourceWorkspace } from '../../../shared/ui/ResourceWorkspace'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { bytes, memoryLow, percent, type Usage } from '../../usage/lib'
import { UsageSection } from '../../usage/UsageSection'
import type { ResourceChrome } from '../../dashboard/resource-chrome'
import { getProjectPage } from '../services/project-page-api'
import { usesSsh } from '../lib/git-address'
import { DeployKeyPanel } from './DeployKey'
import { domainsToLines, parseDomainLines, parseServiceList, parseVariableLines } from '../services/compose-stack-form'
import {
  composeStackAction,
  getComposeStack,
  updateComposeStack,
  type ComposeStackAction,
  type ComposeStackSettings,
} from '../services/projects-api'

const REFRESH_MS = 4000
/** What a person writes in the file. */
const LIMIT = 'mem_limit: 512m'
const SECTIONS = ['logs', 'settings', 'danger']

/** A Compose app. It was a card inside its project, with everything in it (#299). */
export function ComposePage() {
  const { projectId = '', stackId = '', section = '' } = useParams()
  if (section && !SECTIONS.includes(section)) return <Navigate to={`/projects/${projectId}/compose/${stackId}`} replace />
  return <ComposeView key={stackId} projectId={projectId} stackId={stackId} section={section} />
}

function ComposeView({ projectId, stackId, section }: { projectId: string; stackId: string; section: string }) {
  const { t, locale, apiError } = useLocale()
  const navigate = useNavigate()
  const [stack, setStack] = useState<ComposeStack | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [purge, setPurge] = useState(false)
  const [projectName, setProjectName] = useState('')
  const [usage, setUsage] = useState<Usage | null>(null)
  const project = `/projects/${projectId}`

  useEffect(() => {
    // Only for the path above: without it, the path says "Project".
    getProjectPage(projectId).then((page) => setProjectName(page.name)).catch(() => undefined)
  }, [projectId])

  const refresh = useCallback(async () => {
    try {
      const { stack: found } = await getComposeStack(stackId, '', 1)
      if (found) setStack(found)
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [stackId, apiError])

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

  const failure = error ? <ErrorState what={t('project.type.compose')} message={error} onRetry={() => void refresh()} /> : null
  if (!stack) {
    return (
      <ResourceWorkspace chrome={null}>
        <h1 className="sr-only">{t('project.type.compose')}</h1>
        {failure ?? <LoadingRows rows={4} />}
        {failure ? (
          <Button asChild variant="outline" className="self-start">
            <Link to={project}>{t('project.back')}</Link>
          </Button>
        ) : null}
      </ResourceWorkspace>
    )
  }

  async function act(action: ComposeStackAction) {
    setBusy(true)
    try {
      const updated = await composeStackAction(stackId, action)
      if (updated) setStack(updated)
      changes.emit()
    } catch (cause) {
      toast.error(apiError(cause))
    } finally {
      setBusy(false)
    }
  }

  const base = `${project}/compose/${stack.id}`
  const removing = stack.desiredAction === 'down'
  const chrome: ResourceChrome = {
    id: stack.id,
    name: stack.name,
    kind: t('project.type.compose'),
    status: stack.status,
    crumbs: [
      { label: t('projects.backProjects'), to: '/projects' },
      { label: projectName || t('ui.project'), to: project },
      { label: stack.name },
    ],
    actions: removing ? undefined : (
      <>
        {stack.desiredAction === 'stop' ? (
          <Button type="button" variant="outline" size="sm" disabled={busy} onClick={() => void act('start')}>
            <Play data-icon="inline-start" aria-hidden />
            {t('appDetail.action.start')}
          </Button>
        ) : (
          <Button type="button" variant="outline" size="sm" disabled={busy} onClick={() => void act('stop')}>
            <Square data-icon="inline-start" aria-hidden />
            {t('application.action.stop')}
          </Button>
        )}
        <Button type="button" size="sm" disabled={busy} onClick={() => void act('redeploy')}>
          <RotateCw data-icon="inline-start" aria-hidden />
          {t('appDetail.action.deploy')}
        </Button>
      </>
    ),
    menu: {
      groups: [
        {
          items: [
            { to: base, label: t('compose.services'), icon: LayoutGrid, end: true },
            { to: `${base}/logs`, label: t('ui.logs'), icon: ScrollText },
            { to: `${base}/settings`, label: t('ui.settings'), icon: Settings },
            { to: `${base}/danger`, label: t('projects.menu.danger'), icon: Trash2 },
          ],
        },
      ],
    },
  }
  const hint = stackHint(t, stack)
  const [before, after] = t('usage.serviceTip', { code: '\n' }).split('\n')

  return (
    <ResourceWorkspace chrome={chrome} summary={<span className="[overflow-wrap:anywhere]">{stack.gitUrl.replace(/^https?:\/\/|\.git$/g, '')} · {stack.gitRef} · {stack.composePath}</span>}>
      {failure}
      {hint ? (
        <p role="status" className={stack.status === 'failed' ? 'text-sm text-err [overflow-wrap:anywhere]' : 'text-sm text-fg-dim [overflow-wrap:anywhere]'}>{hint}</p>
      ) : null}
      {section === 'logs' ? (
        <LayerCard title={t('compose.logs')}><StackLogs stack={stack} /></LayerCard>
      ) : section === 'settings' ? (
        <>
          <LayerCard title={t('ui.settings')} description={t('compose.settingsHint')}><StackConfigForm stack={stack} onSaved={setStack} /></LayerCard>
          {usesSsh(stack.gitUrl) ? <DeployKeyPanel owner={`compose/${stack.id}`} gitUrl={stack.gitUrl} /> : null}
        </>
      ) : section === 'danger' ? (
        <LayerCard title={t('compose.deleteTitle')} description={t('compose.deleteHint')}>
          <Button type="button" variant="destructive" disabled={removing} onClick={() => setDeleting(true)}>{t('compose.deleteTitle')}</Button>
        </LayerCard>
      ) : (
        <>
          <UsageSection compose path={`/compose/${stack.id}/usage`} quiet={stack.desiredAction === 'stop' ? 'usage.stopped' : undefined} onUsage={setUsage} />
          <LayerCard flush={stack.services.length > 0} title={t('compose.services')} description={t('compose.unit')}>
            {stack.services.length ? (
              <table className="nx-table nx-table--stack">
                <thead>
                  <tr>
                    <th scope="col">{t('compose.service')}</th>
                    <th scope="col">{t('ui.state')}</th>
                    <th scope="col">{t('ui.cpu')}</th>
                    <th scope="col">{t('ui.memory')}</th>
                    <th scope="col">{t('compose.ports')}</th>
                  </tr>
                </thead>
                <tbody>
                  {stack.services.map((service) => {
                    const uses = stack.desiredAction === 'stop' ? undefined : usage?.services?.find((item) => item.name === service.name)
                    return (
                      <tr key={service.name}>
                        <td className="nx-cell-primary">{service.name}</td>
                        <td data-label={t('ui.state')}><StatusBadge status={serviceStatus(service)} label={serviceLabel(t, service)} /></td>
                        <td data-label={t('ui.cpu')}>{uses ? percent(uses.cpu, locale) : '—'}</td>
                        <td data-label={t('ui.memory')}>
                          {!uses ? '—' : uses.memory_limit ? t('usage.of', { value: bytes(uses.memory, locale), whole: bytes(uses.memory_limit, locale) }) : t('usage.free', { value: bytes(uses.memory, locale) })}
                          {uses && memoryLow(uses.memory, uses.memory_limit) ? <span className="block"><StatusBadge tone="warn" label={t('metrics.appLow')} /></span> : null}
                        </td>
                        <td data-label={t('compose.ports')} className="nx-mono [overflow-wrap:anywhere]">{service.ports || '—'}</td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            ) : (
              <p className="text-sm text-fg-dim">{t('compose.noServices')}</p>
            )}
          </LayerCard>
          <p className="text-sm text-fg-dim">{before}<code className="nx-mono">{LIMIT}</code>{after}</p>
          <LayerCard title={t('compose.access')}><StackSettings stack={stack} /></LayerCard>
        </>
      )}

      <ConfirmDestructiveDialog
        open={deleting}
        onOpenChange={setDeleting}
        title={t('compose.deleteTitle')}
        description={t(purge ? 'compose.askPurge' : 'compose.askDelete', { name: stack.name })}
        confirmText={purge ? stack.name : undefined}
        actionLabel={t('common.delete')}
        onConfirm={() => composeStackAction(stack.id, 'delete', purge)}
        success={t('compose.deleting', { name: stack.name })}
        onDone={() => {
          changes.emit()
          navigate(project)
        }}
      >
        <label className="flex items-center gap-2 text-sm">
          <input type="checkbox" className="size-4 accent-primary" checked={purge} onChange={(event) => setPurge(event.target.checked)} />
          {t('compose.purge')}
        </label>
      </ConfirmDestructiveDialog>
    </ResourceWorkspace>
  )
}

function serviceStatus(svc: ComposeStackService): string {
  if (svc.state === 'exited') return svc.exitCode === 0 ? 'stopped' : 'failed'
  if (svc.state === 'running' && svc.health === 'unhealthy') return 'degraded'
  if (svc.state === 'running' && svc.health === 'starting') return 'deploying'
  if (svc.state === 'running') return 'running'
  if (svc.state === 'restarting' || svc.state === 'dead') return 'failed'
  return 'pending'
}

function serviceLabel(t: TFn, svc: ComposeStackService): string {
  if (svc.state === 'exited') return svc.exitCode === 0 ? t('compose.completed') : t('compose.exited', { code: svc.exitCode })
  if (svc.state === 'running') return svc.health === 'unhealthy' ? t('ui.status.unready') : svc.health === 'starting' ? t('compose.starting') : t('ui.status.running')
  if (svc.state === 'restarting') return t('compose.restarting')
  if (svc.state === 'created') return t('compose.created')
  if (svc.state === 'paused') return t('compose.paused')
  return svc.state || t('ui.unknown')
}

function stackHint(t: TFn, stack: ComposeStack): string {
  if (stack.message) return stack.message
  if (!stack.assignedNodeId) return t('compose.hint.waiting')
  if (stack.status === 'pending') return t('compose.hint.deploying')
  if (stack.status === 'removing') return t('compose.hint.removing')
  return ''
}

function StackLogs({ stack }: { stack: ComposeStack }) {
  const { t } = useLocale()
  const [service, setService] = useState('')
  const [lines, setLines] = useState<ComposeStackLogLine[]>([])
  const [loaded, setLoaded] = useState(false)

  useEffect(() => {
    let cancelled = false
    const load = () => {
      void getComposeStack(stack.id, service, 300)
        .then((result) => {
          if (cancelled) return
          setLines(result.logs)
          setLoaded(true)
        })
        .catch(() => {
          /* keep last lines */
        })
    }
    load()
    const timer = window.setInterval(load, 4000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [stack.id, service])

  const names = ['_deploy', ...stack.services.map((svc) => svc.name)]
  const logText = lines.length
    ? lines
        .slice(-200)
        .map((line) => (service ? line.line : `${line.service.padEnd(14)} | ${line.line}`))
        .join('\n')
    : ''

  return (
    <div className="space-y-4">
      <div className="space-y-2">
        <Label htmlFor={`stack-logs-${stack.id}`}>{t('compose.service')}</Label>
        <FormSelect
          id={`stack-logs-${stack.id}`}
          value={service || '__all__'}
          onValueChange={(value) => setService(value === '__all__' ? '' : value)}
          options={[
            { value: '__all__', label: t('compose.allServices') },
            ...names.map((name) => ({
              value: name,
              label: name === '_deploy' ? t('compose.output') : name,
            })),
          ]}
        />
      </div>
      <LogViewer
        label={t('compose.logs')}
        text={logText}
        loading={!loaded && !logText}
        emptyMessage={t('compose.noLogs')}
        maxHeightClass="max-h-[60vh]"
      />
    </div>
  )
}

function StackSettings({ stack }: { stack: ComposeStack }) {
  const { t } = useLocale()
  const domains = Object.entries(stack.domains)
  return (
    <dl className="grid gap-4 text-sm sm:grid-cols-2">
      <div>
        <dt className="text-fg-faint">{t('compose.public')}</dt>
        <dd className="nx-mono [overflow-wrap:anywhere]">
          {stack.publicServices.length ? stack.publicServices.join(', ') : t('compose.nonePublic')}
        </dd>
      </div>
      <div>
        <dt className="text-fg-faint">{t('nav.domains')}</dt>
        <dd className="nx-mono [overflow-wrap:anywhere]">
          {domains.length ? domains.map(([svc, host]) => `${host} → ${svc}`).join(' · ') : t('compose.none')}
        </dd>
      </div>
      <div>
        <dt className="text-fg-faint">{t('compose.variables')}</dt>
        <dd className="nx-mono [overflow-wrap:anywhere]">
          {stack.variableNames.length ? stack.variableNames.join(', ') : t('compose.none')}
        </dd>
      </div>
      <div>
        <dt className="text-fg-faint">{t('compose.volumes')}</dt>
        <dd className="nx-mono [overflow-wrap:anywhere]">
          {stack.volumes.length
            ? stack.volumes
                .map((volume) => `${volume.name} (${volume.kind}${volume.source ? `: ${volume.source}` : ''})`)
                .join(' · ')
            : t('compose.none')}
        </dd>
      </div>
    </dl>
  )
}

function StackConfigForm({ stack, onSaved }: { stack: ComposeStack; onSaved: (stack: ComposeStack) => void }) {
  const { t, apiError } = useLocale()
  const [publicText, setPublicText] = useState(stack.publicServices.join(', '))
  const [domainText, setDomainText] = useState(domainsToLines(stack.domains))
  const [variableText, setVariableText] = useState('')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError('')
    let settings: ComposeStackSettings
    try {
      settings = {
        publicServices: parseServiceList(publicText),
        domains: parseDomainLines(domainText),
        variables: parseVariableLines(variableText, false),
      }
    } catch (cause) {
      setError(apiError(cause))
      return
    }
    setSaving(true)
    try {
      const updated = await updateComposeStack({ id: stack.id, ...settings })
      setVariableText('')
      if (updated) onSaved(updated)
    } catch (cause) {
      setError(apiError(cause))
    } finally {
      setSaving(false)
    }
  }

  return (
    <form className="space-y-6" onSubmit={(event) => void onSubmit(event)}>
      <div className="space-y-2">
        <Label htmlFor={`stack-public-${stack.id}`}>{t('compose.publicField')}</Label>
        <Input
          id={`stack-public-${stack.id}`}
          value={publicText}
          onChange={(event) => setPublicText(event.target.value)}
          placeholder="web"
        />
      </div>
      <div className="space-y-2">
        <Label htmlFor={`stack-domains-${stack.id}`}>{t('compose.domainsField')}</Label>
        <Textarea
          id={`stack-domains-${stack.id}`}
          rows={3}
          value={domainText}
          onChange={(event) => setDomainText(event.target.value)}
          placeholder="web=app.example.com"
        />
      </div>
      <div className="space-y-2">
        <Label htmlFor={`stack-vars-${stack.id}`}>{t('compose.variablesField')}</Label>
        <Textarea
          id={`stack-vars-${stack.id}`}
          rows={3}
          value={variableText}
          onChange={(event) => setVariableText(event.target.value)}
          placeholder="DATABASE_PASSWORD=change-me"
        />
      </div>
      {error ? <p role="alert" className="text-sm text-err">{error}</p> : null}
      <Button type="submit" disabled={saving}>
        {saving ? t('ui.saving') : t('compose.save')}
      </Button>
    </form>
  )
}
