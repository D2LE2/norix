import '../../../shared/i18n/sandboxes'
import { useCallback, useState } from 'react'
import { Link } from 'react-router-dom'
import { Bot, Boxes, Plus, SquareTerminal } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { Role } from '../../../gen/v1/auth_pb'
import { SandboxState, type Sandbox } from '../../../gen/v1/sandbox_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { fetchControlPlaneStatus } from '../../../shared/lib/status'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { MaturityTag, StatusBadge } from '../../../shared/ui/StatusBadge'
import { sessionStore } from '../../auth/services/session'
import { listProjects } from '../../projects/services/projects-api'
import { stateOf, templateLabel, timeLeft } from '../lib/sandbox'
import { listAgents, listSandboxes } from '../services/sandboxes-api'
import { SandboxForm } from './SandboxForm'

type Data = { sandboxes: Sandbox[]; available: boolean; hosted: boolean; projects: Project[]; agents: Record<string, string> }

export function SandboxesPage() {
  const { t, apiError } = useLocale()
  const [data, setData] = useState<Data | null>(null)
  const [error, setError] = useState('')
  const [creating, setCreating] = useState(false)

  const refresh = useCallback(async () => {
    try {
      // The list works without the names of the agents.
      const [found, projects, status, agents] = await Promise.all([listSandboxes(), listProjects(), fetchControlPlaneStatus(), listAgents().catch(() => [])])
      setData({ ...found, projects, agents: Object.fromEntries(agents.map((agent) => [agent.id, agent.name])), hosted: !!status?.features?.hosted })
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [apiError])
  useRefresh(refresh, 5000)

  const role = sessionStore.getUser()?.role
  const isAdmin = role === Role.OWNER || role === Role.ADMIN
  const canCreate = isAdmin && !!data?.available && data.projects.length > 0
  return (
    <section className="flex flex-col gap-6">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <div className="flex flex-wrap items-center gap-3">
            <h1 className="nx-title">{t('nav.sandboxes')}</h1>
            <MaturityTag level="beta" />
          </div>
          <p className="text-sm text-fg-dim">{t('sandboxes.subtitle')}</p>
        </div>
        {canCreate && data.sandboxes.length ? (
          <Button type="button" size="lg" onClick={() => setCreating(true)}><Plus data-icon="inline-start" aria-hidden />{t('sandboxes.create')}</Button>
        ) : null}
      </header>
      {error ? <ErrorState what={t('nav.sandboxes')} message={error} onRetry={() => void refresh()} /> : null}
      {!data ? (
        error ? null : <LoadingRows rows={3} columns={4} />
      ) : data.sandboxes.length ? (
        <LayerCard flush aria-label={t('nav.sandboxes')}>
          <table className="nx-table nx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t('ui.name')}</th>
                <th scope="col">{t('ui.state')}</th>
                <th scope="col">{t('sandboxes.isolation')}</th>
                <th scope="col">{t('sandboxes.endsAlone')}</th>
              </tr>
            </thead>
            <tbody>
              {data.sandboxes.map((item) => {
                const left = timeLeft(item.expiresAt)
                const state = stateOf(item.state)
                const tier = item.tier ? t(`sandboxes.tier.${item.tier}` as MessageKey) : ''
                return (
                  <tr key={item.id}>
                    <td className="nx-cell-primary">
                      <Link to={`/sandboxes/${item.id}`} className="group flex items-center gap-3">
                        <span className="nx-tile" aria-hidden>{item.agent ? <Bot /> : <SquareTerminal />}</span>
                        <span className="min-w-0 [overflow-wrap:anywhere]">
                          <span className="block group-hover:underline">{item.name}</span>
                          <span className="block text-xs font-normal text-fg-dim">{[item.agent ? data.agents[item.agent] ?? item.agent : t(templateLabel(item.template)), data.projects.find((project) => project.id === item.projectId)?.name].filter(Boolean).join(' · ')}</span>
                        </span>
                      </Link>
                    </td>
                    <td data-label={t('ui.state')}>
                      <div>
                        <StatusBadge tone={state.tone} label={t(state.label)} />
                        {item.state === SandboxState.FAILED && item.stateMessage ? <p className="mt-1 max-w-[44ch] text-xs text-err [overflow-wrap:anywhere]">{apiError(item.stateMessage)}</p> : null}
                      </div>
                    </td>
                    <td data-label={t('sandboxes.isolation')}>
                      <div className="[overflow-wrap:anywhere]">
                        {!tier ? '—' : item.nodeName ? t('sandboxes.place', { tier, node: item.nodeName }) : t('sandboxes.placePanel', { tier })}
                        {item.tier === 'container' ? <p className="mt-1 max-w-[44ch] text-xs text-warn-text">{t('sandboxes.weak')}</p> : null}
                      </div>
                    </td>
                    <td data-label={t('sandboxes.endsAlone')}>{t(left.key, { n: left.n })}</td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </LayerCard>
      ) : data.hosted && !data.available ? (
        <ResourceEmpty framed icon={<Boxes />} title={t('sandboxes.hostedTitle')} description={t('sandboxes.hostedDesc')} actionLabel={t('sandboxes.offAction')} actionHref="https://github.com/D2LE2/norix/blob/main/docs/user/hosted-mode.md" />
      ) : !data.available ? (
        <ResourceEmpty framed icon={<Boxes />} title={t('sandboxes.noNode')} description={t('sandboxes.noNodeHint')} actionLabel={isAdmin ? t('metrics.connect') : undefined} actionHref="/nodes/new" />
      ) : isAdmin && !data.projects.length ? (
        <ResourceEmpty framed icon={<Boxes />} title={t('sandboxes.none')} description={t('ui.projectFirst')} actionLabel={t('network.emptyAction')} actionHref="/projects" />
      ) : (
        <ResourceEmpty framed icon={<Boxes />} title={t('sandboxes.none')} description={t(isAdmin ? 'sandboxes.noneHint' : 'sandboxes.noneMember')} actionLabel={canCreate ? t('sandboxes.create') : undefined} onAction={() => setCreating(true)} />
      )}
      <Dialog open={creating} onOpenChange={setCreating}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">{creating && data ? <SandboxForm projects={data.projects} onClose={() => setCreating(false)} /> : null}</DialogContent>
      </Dialog>
    </section>
  )
}
