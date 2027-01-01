import { useCallback, useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { Bot, Boxes, Plus, SquareTerminal } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { SandboxState, type Sandbox } from '../../../gen/v1/sandbox_pb'
import type { Project } from '../../../gen/v1/workload_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import { fetchControlPlaneStatus } from '../../../shared/lib/status'
import { useRefresh } from '../../../shared/lib/useRefresh'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceEmpty } from '../../../shared/ui/ResourceEmpty'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { listProjects } from '../../projects/services/projects-api'
import { stateOf, templateName, timeLeft } from '../lib/sandbox'
import { listAgents, listSandboxes } from '../services/sandboxes-api'
import { SandboxForm } from './SandboxForm'
import { SandboxTabs, useRole } from './SandboxTabs'
import type { StartFrom } from './SavedPage'

type Data = { sandboxes: Sandbox[]; available: boolean; hosted: boolean; projects: Project[]; agents: Record<string, string> }

export function SandboxesPage() {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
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

  const { isAdmin } = useRole()
  // From what is saved, the form opens with it.
  const from = (useLocation().state as { from?: StartFrom } | null)?.from
  const canCreate = isAdmin && !!data?.available && data.projects.length > 0
  const open = canCreate && (creating || !!from)
  const close = () => {
    setCreating(false)
    if (from) navigate('/sandboxes', { replace: true })
  }
  return (
    <SandboxTabs
      subtitle={t('sandboxes.subtitle')}
      action={canCreate && data.sandboxes.length ? <Button type="button" size="lg" onClick={() => setCreating(true)}><Plus data-icon="inline-start" aria-hidden />{t('sandboxes.create')}</Button> : null}
    >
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
                          <span className="block text-xs font-normal text-fg-dim">{[item.agent ? data.agents[item.agent] ?? item.agent : templateName(t, item.template), data.projects.find((project) => project.id === item.projectId)?.name].filter(Boolean).join(' · ')}</span>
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
      <Dialog open={open} onOpenChange={close}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">{open ? <SandboxForm projects={data.projects} from={from} onClose={close} /> : null}</DialogContent>
      </Dialog>
    </SandboxTabs>
  )
}
