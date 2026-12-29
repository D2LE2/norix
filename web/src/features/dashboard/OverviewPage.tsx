import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { ArrowRight, Check, Plus } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { Node } from '../../gen/v1/agent_pb'
import { changes } from '../../shared/lib/changes'
import { relativeAge } from '../../shared/lib/format'
import { useLocale, type MessageKey } from '../../shared/i18n'
import { ErrorState, LoadingRows } from '../../shared/ui/States'
import { StatusBadge } from '../../shared/ui/StatusBadge'
import { NodeTable } from '../nodes/components/NodeTable'
import { ownNodes } from '../nodes/lib/node-state'
import { listNodes } from '../nodes/services/nodes-api'
import { ProjectTable } from '../projects/components/ProjectTable'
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

  const servers = ownNodes(nodes)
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

function Section({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section>
      <div className="mb-2 flex min-h-10 flex-wrap items-center justify-between gap-x-4 gap-y-2">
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
    { done: connected, title: t('home.start.node'), body: t('home.start.nodeBody'), to: '/nodes/new', action: t('home.connectNode') },
    { done: hasApps, title: t('home.start.app'), body: t('home.start.appBody'), to: '/new', action: t('home.start.appAction') },
  ]
  const next = steps.findIndex((step) => !step.done)
  return (
    <section className="nx-card mb-8" aria-labelledby="home-start">
      <div className="nx-well">
        <h2 id="home-start" className="text-base font-[650] text-fg">{t('home.start.title')}</h2>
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
        <ProjectTable projects={projects} />
      )}
    </Section>
  )
}

function Nodes({ nodes }: { nodes: Node[] }) {
  const { t } = useLocale()
  return (
    <Section
      title={t('shell.nodes')}
      action={
        <Button asChild variant="outline">
          <Link to="/nodes/new">
            <Plus data-icon="inline-start" aria-hidden />
            {t('home.connectNode')}
          </Link>
        </Button>
      }
    >
      {nodes.length === 0 ? (
        <Nothing>{t('home.noNodes')}</Nothing>
      ) : (
        <NodeTable nodes={nodes} />
      )}
    </Section>
  )
}

const REASONS: Record<string, MessageKey> = {
  app: 'home.need.app',
  unready: 'home.need.unready',
  compose: 'home.need.compose',
  compose_part: 'home.need.composePart',
  domain: 'home.need.domain',
  database: 'home.need.database',
  backup: 'home.need.backup',
  job: 'home.need.job',
  panel_backup: 'home.need.panelBackup',
  node: 'home.need.node',
  panel_server: 'home.need.panelServer',
}

function Attention({ items }: { items: Home['attention'] }) {
  const { t, apiError } = useLocale()
  const path = (item: Home['attention'][number]) => {
    if (item.kind === 'app' || item.kind === 'unready') return `/projects/${item.project_id}/workloads/${item.id}`
    if (item.kind === 'compose' || item.kind === 'compose_part') return `/projects/${item.project_id}/compose/${item.id}`
    if (item.kind === 'job') return `/projects/${item.project_id}/jobs/${item.id}`
    if (item.kind === 'domain') return `/domains/${item.id}`
    if (item.kind === 'node') return `/nodes/${item.id}`
    if (item.kind === 'panel_server') return '/nodes'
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
