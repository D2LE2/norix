import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { ArrowRight, Check, FolderKanban, Plus, Server } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { Node } from '../../gen/v1/agent_pb'
import { changes } from '../../shared/lib/changes'
import { relativeAge } from '../../shared/lib/format'
import { useLocale, type MessageKey } from '../../shared/i18n'
import { ErrorState, LoadingRows } from '../../shared/ui/States'
import { StatusBadge } from '../../shared/ui/StatusBadge'
import { listNodes } from '../nodes/services/nodes-api'
import { getHome, type Home } from './home-api'

const REFRESH_MS = 5000

/** Home: projects and nodes on the left, what needs a person and the last deployments on the right (#297). */
export function OverviewPage() {
  const { t, apiError } = useLocale()
  const [home, setHome] = useState<Home | null>(null)
  const [nodes, setNodes] = useState<Node[]>([])
  const [error, setError] = useState('')

  const refresh = useCallback(async () => {
    try {
      const [nextHome, nextNodes] = await Promise.all([getHome(), listNodes()])
      setHome(nextHome)
      setNodes(nextNodes)
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])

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

  const servers = nodes.filter((node) => canRun(node) || !node.isLocal)
  const connected = servers.some((node) => node.status === 'online')
  const hasApps = !!home?.projects.some((project) => project.resources > 0)

  return (
    <div aria-busy={!home && !error}>
      <h1 className="sr-only">{t('shell.home')}</h1>
      {error ? <ErrorState what={t('shell.home')} message={error} onRetry={() => void refresh()} className="mb-6" /> : null}
      {!home ? (
        error ? null : <LoadingRows rows={6} />
      ) : (
        <>
          {!connected || !hasApps ? <Start connected={connected} hasApps={hasApps} /> : null}
          <div className="grid items-start gap-x-7 gap-y-8 lg:grid-cols-[minmax(0,1fr)_minmax(300px,340px)] lg:grid-rows-[auto_1fr]">
            {home.attention.length ? (
              <div className="min-w-0 lg:col-start-2">
                <Attention items={home.attention} />
              </div>
            ) : null}
            <div className="flex min-w-0 flex-col gap-8 lg:col-start-1 lg:row-span-2 lg:row-start-1">
              <Projects projects={home.projects} />
              <Nodes nodes={servers} />
            </div>
            <div className="min-w-0 lg:col-start-2">
              <Deployments items={home.deployments} />
            </div>
          </div>
        </>
      )}
    </div>
  )
}

/** The control plane is a node too, but it can only run apps with a container engine. */
const canRun = (node: Node) => !!(node.capabilities?.dockerSocket || node.capabilities?.containerdSocket)

function Section({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section>
      <div className="mb-2 flex min-h-10 items-center justify-between gap-3">
        <h2 className="text-base font-[650] text-fg">{title}</h2>
        {action}
      </div>
      <div className="nx-card">
        <div className="nx-well nx-well--flush">{children}</div>
      </div>
    </section>
  )
}

function Nothing({ children }: { children: ReactNode }) {
  return <p className="px-5 py-6 text-sm text-fg-dim">{children}</p>
}

function Start({ connected, hasApps }: { connected: boolean; hasApps: boolean }) {
  const { t } = useLocale()
  const steps = [
    { done: connected, title: t('home.start.node'), body: t('home.start.nodeBody'), to: '/nodes', action: t('home.connectNode') },
    { done: hasApps, title: t('home.start.app'), body: t('home.start.appBody'), to: '/new', action: t('home.start.appAction') },
  ]
  const next = steps.findIndex((step) => !step.done)
  return (
    <section className="nx-card mb-8" aria-labelledby="home-start">
      <div className="nx-well">
        <h2 id="home-start" className="text-lg font-[650] text-fg">{t('home.start.title')}</h2>
        <ol className="mt-3 flex flex-col">
          {steps.map((step, index) => (
            <li key={step.to} className="flex flex-wrap items-center gap-3 border-t border-[var(--nx-divider)] py-3 last:pb-0">
              <span
                className={`flex size-7 shrink-0 items-center justify-center rounded-full text-sm font-[650] ${step.done ? 'bg-[var(--nx-brand)] text-white' : 'border border-[var(--nx-control-border)] text-fg-dim'}`}
              >
                {step.done ? <Check className="size-4" aria-label={t('common.done')} /> : index + 1}
              </span>
              <span className="min-w-0 flex-1">
                <strong className="block font-[650] text-fg">{step.title}</strong>
                <span className="text-sm text-fg-dim">{step.body}</span>
              </span>
              {step.done ? null : (
                <Button asChild variant={index === next ? 'default' : 'outline'}>
                  <Link to={step.to}>{step.action}</Link>
                </Button>
              )}
            </li>
          ))}
        </ol>
      </div>
    </section>
  )
}

function Projects({ projects }: { projects: Home['projects'] }) {
  const { t } = useLocale()
  return (
    <Section
      title={t('nav.projects')}
      action={
        <Button asChild variant="outline">
          <Link to="/projects?new=1">
            <Plus data-icon="inline-start" aria-hidden />
            {t('projects.new')}
          </Link>
        </Button>
      }
    >
      {projects.length === 0 ? (
        <Nothing>{t('home.noProjects')}</Nothing>
      ) : (
        <table className="nx-table nx-table--stack">
          <thead>
            <tr>
              <th scope="col">{t('ui.project')}</th>
              <th scope="col">{t('home.contents')}</th>
              <th scope="col">{t('ui.state')}</th>
              <th scope="col">
                <span className="sr-only">{t('ui.actions')}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {projects.map((project) => (
              <tr key={project.id} className="relative">
                <td className="nx-cell-primary max-sm:!min-h-12">
                  <Link to={`/projects/${project.id}`} className="flex min-w-0 items-center gap-3 hover:underline max-sm:mr-12">
                    <span className="nx-tile border border-[var(--nx-divider)]">
                      <FolderKanban aria-hidden />
                    </span>
                    <span className="min-w-0 [overflow-wrap:anywhere]">{project.name}</span>
                  </Link>
                </td>
                <td data-label={t('home.contents')}>
                  {t(project.environments === 1 ? 'home.environmentOne' : 'home.environments', { n: project.environments })}
                  {', '}
                  {t(project.resources === 1 ? 'home.resourceOne' : 'home.resources', { n: project.resources })}
                </td>
                <td data-label={t('ui.state')}>
                  <ProjectState project={project} />
                </td>
                <td className="nx-cell-actions max-sm:absolute max-sm:top-2 max-sm:right-3.5 max-sm:!w-auto">
                  <Button asChild variant="outline" size="icon">
                    <Link to={`/projects/${project.id}/new`} aria-label={t('home.addTo', { name: project.name })} title={t('home.addTo', { name: project.name })}>
                      <Plus aria-hidden />
                    </Link>
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Section>
  )
}

function ProjectState({ project }: { project: Home['projects'][number] }) {
  const { t } = useLocale()
  if (project.failing) return <StatusBadge status="failed" label={t('shell.failing', { n: project.failing })} />
  if (project.busy) return <StatusBadge status="deploying" label={t('home.busy', { n: project.busy })} />
  if (project.running) return <StatusBadge status="running" />
  return <StatusBadge status="stopped" label={project.resources ? undefined : t('home.empty')} />
}

function Nodes({ nodes }: { nodes: Node[] }) {
  const { t } = useLocale()
  return (
    <Section
      title={t('shell.nodes')}
      action={
        <Button asChild variant="outline">
          <Link to="/nodes">
            <Plus data-icon="inline-start" aria-hidden />
            {t('home.connectNode')}
          </Link>
        </Button>
      }
    >
      {nodes.length === 0 ? (
        <Nothing>{t('home.noNodes')}</Nothing>
      ) : (
        <table className="nx-table nx-table--stack">
          <thead>
            <tr>
              <th scope="col">{t('ui.node')}</th>
              <th scope="col">{t('home.use')}</th>
              <th scope="col">{t('ui.state')}</th>
            </tr>
          </thead>
          <tbody>
            {nodes.map((node) => {
              const total = Number(node.capabilities?.memoryTotalMb ?? 0)
              const online = node.status === 'online'
              const state = !online ? 'offline' : node.draining ? 'draining' : node.cordoned ? 'cordoned' : 'online'
              return (
                <tr key={node.id}>
                  <td className="nx-cell-primary">
                    <Link to={`/nodes/${node.id}`} className="flex min-w-0 items-center gap-3 hover:underline">
                      <span className="nx-tile border border-[var(--nx-divider)]">
                        <Server aria-hidden />
                      </span>
                      <span className="min-w-0 [overflow-wrap:anywhere]">{node.name}</span>
                    </Link>
                  </td>
                  <td data-label={t('home.use')}>
                    {online ? (
                      <div className="grid w-full max-w-72 gap-1 max-sm:max-w-52">
                        <Use label={t('ui.cpu')} percent={node.cpuUsagePercent} />
                        {total > 0 ? <Use label={t('ui.memory')} percent={((total - Number(node.memoryFreeMb)) / total) * 100} /> : null}
                      </div>
                    ) : (
                      <span className="text-sm">{t('home.seen', { when: relativeAge(t, node.lastSeenAt) })}</span>
                    )}
                  </td>
                  <td data-label={t('ui.state')}>
                    <StatusBadge status={state} />
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      )}
    </Section>
  )
}

function Use({ label, percent }: { label: string; percent: number }) {
  const value = Math.min(100, Math.max(0, Math.round(percent || 0)))
  return (
    <div className="grid grid-cols-[76px_1fr_40px] items-center gap-2 text-left text-xs">
      <span>{label}</span>
      <span className="h-1.5 overflow-hidden rounded-full bg-[var(--nx-divider)]" aria-hidden>
        <span className="block h-full rounded-full" style={{ width: `${value}%`, background: value >= 90 ? 'var(--nx-err)' : value >= 75 ? 'var(--nx-warn)' : 'var(--nx-ok)' }} />
      </span>
      <span className="text-right tabular-nums">{value} %</span>
    </div>
  )
}

const REASONS: Record<string, MessageKey> = {
  app: 'home.need.app',
  unready: 'home.need.unready',
  domain: 'home.need.domain',
  database: 'home.need.database',
  backup: 'home.need.backup',
  panel_backup: 'home.need.panelBackup',
  node: 'home.need.node',
}

function Attention({ items }: { items: Home['attention'] }) {
  const { t, apiError } = useLocale()
  const path = (item: Home['attention'][number]) => {
    if (item.kind === 'app' || item.kind === 'unready') return `/projects/${item.project_id}/workloads/${item.id}`
    if (item.kind === 'domain') return `/domains/${item.id}`
    if (item.kind === 'node') return `/nodes/${item.id}`
    return item.kind === 'panel_backup' ? '/ops' : `/databases/${item.id}`
  }
  return (
    <Section title={t(items.length === 1 ? 'home.needOne' : 'home.need', { n: items.length })}>
      <ul>
        {items.map((item) => {
          const name = item.name || t('home.panel')
          return (
            <li key={`${item.kind}:${item.id}`} className="flex items-center gap-3 border-b border-[var(--nx-divider)] py-3 pr-3 pl-4 last:border-b-0">
              <span className="nx-status shrink-0 self-start pt-1.5" data-tone={item.kind === 'node' ? 'idle' : 'err'} aria-hidden>
                <span className="nx-status-dot" />
              </span>
              <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">
                <strong className="block text-sm font-[650] text-fg">{name}</strong>
                <span className="block text-xs text-fg-dim">
                  {t(REASONS[item.kind] ?? 'home.need.app', { when: relativeAge(t, item.since) })}
                  {item.answers ? ` ${t('home.need.answers')}` : ''}
                </span>
                {item.detail ? <span className="mt-0.5 line-clamp-2 text-xs text-fg-dim">{apiError(item.detail)}</span> : null}
              </span>
              <Button asChild variant="outline" size="sm">
                <Link to={path(item)} aria-label={t('home.need.openName', { name })}>
                  {t('home.need.open')}
                </Link>
              </Button>
            </li>
          )
        })}
      </ul>
    </Section>
  )
}

function Deployments({ items }: { items: Home['deployments'] }) {
  const { t } = useLocale()
  const labels: Record<string, MessageKey> = { running: 'ui.status.ready', pending: 'tasks.now', deploying: 'tasks.now', replaced: 'home.replaced' }
  return (
    <Section title={t('home.recent')}>
      {items.length === 0 ? (
        <Nothing>{t('home.noDeployments')}</Nothing>
      ) : (
        <ul>
          {items.map((item) => (
            <li key={item.id} className="border-b border-[var(--nx-divider)] last:border-b-0">
              <Link to={`/projects/${item.project_id}/workloads/${item.workload_id}/deployments`} className="group block px-4 py-3 hover:bg-hover">
                <strong className="flex items-center justify-between gap-2 text-sm font-[650] text-fg">
                  <span className="min-w-0 [overflow-wrap:anywhere]">{item.name}</span>
                  <ArrowRight className="size-4 shrink-0 text-fg-faint opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100" aria-hidden />
                </strong>
                <span className="mt-0.5 flex flex-wrap items-center gap-x-3 text-xs text-fg-dim">
                  <StatusBadge status={item.status === 'replaced' ? 'stopped' : item.status} label={labels[item.status] ? t(labels[item.status]) : undefined} />
                  <span className="min-w-0 flex-1 truncate">{item.place}</span>
                  <span className="shrink-0">{relativeAge(t, item.at)}</span>
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </Section>
  )
}
