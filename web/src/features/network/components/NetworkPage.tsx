import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { Box, Network } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import type { EgressPolicy, GetNetworkStatusResponse } from '../../../gen/v1/agent_pb'
import type { Project, Workload } from '../../../gen/v1/workload_pb'
import { useLocale } from '../../../shared/i18n'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { isRemoving } from '../../projects/lib/removal'
import { listProjects, listWorkloads } from '../../projects/services/projects-api'
import { limitState } from '../lib/limits'
import { getNetworkStatus, listEgressPolicies } from '../services/network-api'
import { LimitForm } from './LimitForm'

const REFRESH_MS = 5000

type App = { app: Workload; project: Project }

/** What each app can reach on the internet and, with more than one node, how the nodes talk. */
export function NetworkPage() {
  const { t, apiError } = useLocale()
  const [apps, setApps] = useState<App[] | null>(null)
  const [limits, setLimits] = useState<EgressPolicy[]>([])
  const [mesh, setMesh] = useState<GetNetworkStatusResponse | null>(null)
  const [error, setError] = useState('')
  const [editing, setEditing] = useState<App | null>(null)
  const loaded = useRef(false)

  const refresh = useCallback(async (all: boolean) => {
    try {
      const [found, network] = await Promise.all([listEgressPolicies(), getNetworkStatus()])
      if (all || !loaded.current) {
        const projects = await listProjects()
        const lists = await Promise.all(projects.map(async (project) => (await listWorkloads(project.id)).map((app) => ({ app, project }))))
        setApps(lists.flat().filter(({ app }) => !isRemoving(app.status)))
        loaded.current = true
      }
      setLimits(found)
      setMesh(network)
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])

  useEffect(() => {
    const first = window.setTimeout(() => void refresh(true))
    const timer = window.setInterval(() => {
      if (!document.hidden) void refresh(false)
    }, REFRESH_MS)
    return () => {
      window.clearTimeout(first)
      window.clearInterval(timer)
    }
  }, [refresh])

  const limitOf = (id: string) => limits.find((limit) => limit.workloadId === id)
  const reach = (limit?: EgressPolicy) => {
    if (limit?.mode === 'deny') return t('network.reach.nothing')
    if (limit?.mode === 'allowlist') return <span className="font-mono text-xs [overflow-wrap:anywhere]">{limit.allowlist.join(', ')}</span>
    return t('network.reach.all')
  }
  const nodes = mesh?.nodes ?? []

  return (
    <section className="flex flex-col gap-6">
      <header>
        <h1 className="nx-title">{t('nav.networks')}</h1>
        <p className="text-sm text-fg-dim">{t('network.subtitle')}</p>
      </header>
      {error ? <ErrorState what={t('nav.networks')} message={error} onRetry={() => void refresh(true)} /> : null}
      {!apps ? (
        error ? null : <LoadingRows rows={3} columns={4} />
      ) : apps.length ? (
        <LayerCard flush title={t('network.internet')} description={t('network.internetHint')}>
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('network.app')}</th>
                <th scope="col">{t('network.reach')}</th>
                <th scope="col">{t('ui.state')}</th>
                <th scope="col"><span className="sr-only">{t('network.change')}</span></th>
              </tr>
            </thead>
            <tbody>
              {apps.map((item) => {
                const limit = limitOf(item.app.id)
                const state = limitState(limit?.state)
                const why = limit?.state === 'old_agent' ? t('network.oldAgent') : limit?.message ? apiError(new Error(limit.message)) : ''
                return (
                  <tr key={item.app.id}>
                    <td className="nx-cell-primary">
                      <Link to={`/projects/${item.project.id}/workloads/${item.app.id}`} className="flex items-center gap-3 hover:underline">
                        <span className="nx-tile" aria-hidden><Box /></span>
                        <span className="min-w-0 [overflow-wrap:anywhere]">
                          {item.app.name}
                          <span className="block text-xs font-normal text-fg-faint">{item.project.name}</span>
                        </span>
                      </Link>
                    </td>
                    <td data-label={t('network.reach')}>{reach(limit)}</td>
                    <td data-label={t('ui.state')}><div>
                      {state ? <StatusBadge tone={state.tone} label={t(state.label)} /> : <span className="text-fg-faint">{t('network.state.off')}</span>}
                      {why ? <p className="mt-1 max-w-[44ch] text-xs text-err">{why}</p> : null}
                    </div></td>
                    <td className="text-right">
                      <Button type="button" variant="outline" size="sm" aria-label={t('network.changeApp', { name: item.app.name })} onClick={() => setEditing(item)}>{t('network.change')}</Button>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </LayerCard>
      ) : (
        <ResourceEmpty framed icon={<Network />} title={t('network.emptyTitle')} description={t('network.emptyDesc')} actionLabel={t('network.emptyAction')} actionHref="/projects" />
      )}
      {nodes.length > 1 ? (
        <LayerCard flush title={t('network.nodes')} description={t(mesh?.applyEnabled ? 'network.nodesHint' : 'network.nodesOff')}>
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('ui.node')}</th>
                <th scope="col">{t('network.address')}</th>
                <th scope="col">{t('ui.state')}</th>
              </tr>
            </thead>
            <tbody>
              {nodes.map((node) => (
                <tr key={node.nodeId}>
                  <td className="nx-cell-primary"><Link to={`/nodes/${node.nodeId}`} className="hover:underline [overflow-wrap:anywhere]">{node.name}</Link></td>
                  <td data-label={t('network.address')}><span className="font-mono text-xs">{node.wgAddress.replace('/32', '') || '—'}</span></td>
                  <td data-label={t('ui.state')}><div>
                    {mesh?.applyEnabled ? <StatusBadge status={node.networkStatus || 'pending'} /> : <span className="text-fg-faint">{t('network.off')}</span>}
                    {mesh?.applyEnabled && node.networkStatus !== 'ready' && node.lastError ? <p className="mt-1 max-w-[44ch] text-xs text-err [overflow-wrap:anywhere]">{apiError(new Error(node.lastError))}</p> : null}
                  </div></td>
                </tr>
              ))}
            </tbody>
          </table>
        </LayerCard>
      ) : null}
      <Dialog open={!!editing} onOpenChange={(open) => { if (!open) setEditing(null) }}>
        <DialogContent>
          {editing ? <LimitForm app={editing.app} limit={limitOf(editing.app.id)} onClose={() => setEditing(null)} onDone={() => refresh(false)} /> : null}
        </DialogContent>
      </Dialog>
    </section>
  )
}
