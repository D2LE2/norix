import { useCallback, useEffect, useState, type ReactNode } from 'react'
import { Link, Navigate, useNavigate, useParams } from 'react-router-dom'
import { LayoutDashboard, Settings2, Terminal } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import type { Node } from '../../../gen/v1/agent_pb'
import { Role } from '../../../gen/v1/auth_pb'
import { useLocale, type MessageKey } from '../../../shared/i18n'
import '../../../shared/i18n/sandboxes'
import { changes } from '../../../shared/lib/changes'
import { relativeAge } from '../../../shared/lib/format'
import { fetchControlPlaneStatus } from '../../../shared/lib/status'
import { ConfirmDestructiveDialog } from '../../../shared/ui/ConfirmDestructiveDialog'
import { LayerCard } from '../../../shared/ui/LayerCard'
import { ResourceWorkspace } from '../../../shared/ui/ResourceWorkspace'
import { SplitAction, type SplitActionItem } from '../../../shared/ui/SplitAction'
import { ErrorState, LoadingRows } from '../../../shared/ui/States'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { sessionStore } from '../../auth/services/session'
import type { ResourceChrome } from '../../dashboard/resource-chrome'
import { resourcePath } from '../../projects/services/project-page-api'
import { Light } from '../../../shared/ui/Light'
import { diskLevel, diskTotal } from '../lib/disk'
import { agentUpdate, nodeState } from '../lib/node-state'
import { cordonNode, drainNode, listNodeResources, listNodes, updateNodeAgent, type NodeResource } from '../services/nodes-api'
import { NodeShellPanel } from './LazyNodeShellPanel'
import { FreeSpace } from './FreeSpace'
import { DiskCard, NodeSpace } from './NodeDisk'
import { NodeSettings } from './NodeSettings'
import { NodeUse } from './NodeTable'

const REFRESH_MS = 4000

/** A node: what it does, what it runs and how to take it out (#301). */
export function NodeDetailPage() {
  const { nodeId = '', section = '' } = useParams()
  if (section && !['shell', 'settings', 'clean'].includes(section)) return <Navigate to={`/nodes/${nodeId}`} replace />
  return <NodeView key={nodeId} nodeId={nodeId} section={section} />
}

function NodeView({ nodeId, section }: { nodeId: string; section: string }) {
  const { t, apiError } = useLocale()
  const navigate = useNavigate()
  const [node, setNode] = useState<Node | null>(null)
  const [missing, setMissing] = useState(false)
  const [resources, setResources] = useState<NodeResource[] | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [emptying, setEmptying] = useState(false)
  const [panelVersion, setPanelVersion] = useState('')
  const role = sessionStore.getUser()?.role
  const canChange = role === Role.OWNER || role === Role.ADMIN

  const refresh = useCallback(async () => {
    try {
      const [nodes, runs] = await Promise.all([listNodes(), listNodeResources(nodeId)])
      const found = nodes.find((item) => item.id === nodeId) ?? null
      setNode(found)
      setMissing(!found)
      setResources(runs)
      setError('')
    } catch (cause) {
      setError(apiError(cause))
    }
  }, [nodeId, apiError])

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
    void fetchControlPlaneStatus().then((status) => setPanelVersion(typeof status?.version === 'string' ? status.version : ''))
  }, [])

  const failure = error ? <ErrorState what={t('infra.node.kind')} message={error} onRetry={() => void refresh()} /> : null
  if (!node || !resources) {
    return (
      <ResourceWorkspace chrome={null}>
        <h1 className="sr-only">{t('infra.node.kind')}</h1>
        {failure ?? (missing ? <p role="alert" className="text-sm">{t('nodes.missing')}</p> : <LoadingRows rows={3} />)}
        {failure || missing ? <Button asChild variant="outline" className="self-start"><Link to="/nodes">{t('common.back')}</Link></Button> : null}
      </ResourceWorkspace>
    )
  }
  const current = node

  async function run(action: () => Promise<unknown>, done?: string) {
    setBusy(true)
    try {
      await action()
      if (done) toast.success(done)
    } catch (cause) {
      toast.error(apiError(cause))
    } finally {
      changes.emit()
      await refresh()
      setBusy(false)
    }
  }

  const takeAppsAgain = () => run(async () => {
    if (current.draining) await drainNode(current.id, false)
    if (current.cordoned) await cordonNode(current.id, false)
  }, t('nodes.again', { name: current.name }))
  const update = () => run(() => updateNodeAgent({ nodeId: current.id, version: panelVersion }), t('nodes.updating'))

  const state = nodeState(node)
  const online = node.status === 'online'
  const works = !!(node.capabilities?.dockerSocket || node.capabilities?.containerdSocket)
  const paused = node.draining || node.cordoned
  const newVersion = agentUpdate(node, panelVersion)
  const leaving = resources.filter((item) => !item.stays)
  const staying = resources.filter((item) => item.stays)
  const base = `/nodes/${node.id}`

  const items: SplitActionItem[] = [
    ...(paused ? [] : [{ label: t('nodes.card.cordon'), description: t('nodes.pauseHint'), onSelect: () => void run(() => cordonNode(current.id, true), t('nodes.paused', { name: current.name })), disabled: busy }]),
    ...(node.cordoned && !node.draining ? [{ label: t('nodes.card.drain'), onSelect: () => setEmptying(true), disabled: busy }] : []),
    ...(newVersion && online ? [{ label: t('nodes.updateTo', { version: newVersion }), onSelect: () => void update(), disabled: busy }] : []),
  ]
  const chrome: ResourceChrome = {
    id: node.id,
    name: node.name,
    kind: t('infra.node.kind'),
    status: state,
    statusLabel: state === 'failed' ? t('nodes.schedule.revoked') : undefined,
    crumbs: [{ label: t('infra.nodes.back'), to: '/nodes' }, { label: node.name, to: section === 'clean' ? base : undefined }, ...(section === 'clean' ? [{ label: t('disk.clean') }] : [])],
    actions: canChange && !node.tokenRevoked ? (
      <SplitAction label={t(paused ? 'nodes.card.uncordon' : 'nodes.card.drain')} onClick={() => (paused ? void takeAppsAgain() : setEmptying(true))} busy={busy} disabled={busy} items={items} variant={paused ? 'default' : 'outline'} />
    ) : undefined,
    menu: {
      groups: [
        {
          items: [
            { to: base, label: t('infra.node.menu.overview'), icon: LayoutDashboard, end: true },
            { to: `${base}/shell`, label: t('infra.node.menu.shell'), icon: Terminal },
            { to: `${base}/settings`, label: t('ui.settings'), icon: Settings2 },
          ],
        },
      ],
    },
  }

  return (
    <ResourceWorkspace chrome={chrome} summary={online ? t('nodes.free', { memory: String(node.memoryFreeMb) }) : t('home.seen', { when: relativeAge(t, node.lastSeenAt) })}>
      {failure}
      {section === 'clean' ? (
        <FreeSpace node={node} canChange={canChange} onChanged={refresh} />
      ) : section === 'shell' ? (
        <LayerCard title={t('infra.node.menu.shell')}><NodeShellPanel nodeId={node.id} mode="host" /></LayerCard>
      ) : section === 'settings' ? (
        <NodeSettings node={node} resources={resources} canChange={canChange} onChanged={refresh} />
      ) : (
        <>
          <Light level={online && works && !node.tokenRevoked ? (diskLevel(node) === 'ok' && paused ? 'warn' : diskLevel(node)) : undefined} />
          {online && diskTotal(node) > 0 ? <NodeSpace node={node} canChange={canChange} /> : null}
          {node.tokenRevoked ? (
            <Notice title={t('nodes.revokedHintTitle')} bad>{t('nodes.revokedHintDesc')}</Notice>
          ) : !online ? (
            <Notice title={t('nodes.check')} bad>
              <ol className="list-decimal space-y-1 pl-6">
                <li>{t('nodes.check.on')}</li>
                <li>{t('nodes.check.agent')} <code className="nx-mono">systemctl status norix-agent</code></li>
                <li>{t('nodes.check.reach')}</li>
              </ol>
              <p className="mt-4">{t('nodes.check.apps')}</p>
            </Notice>
          ) : !works ? (
            <Notice title={t('nodes.noDocker')} bad>{t('nodes.noDockerDesc')}</Notice>
          ) : node.draining ? (
            leaving.length ? (
              <Notice title={t('nodes.drainingHintTitle')}>{t('nodes.draining.left', { names: leaving.map((item) => item.name).join(', ') })}</Notice>
            ) : staying.length ? (
              <Notice title={t('nodes.draining.notAll')} bad>{t('nodes.draining.stay', { names: staying.map((item) => item.name).join(', ') })}</Notice>
            ) : (
              <Notice title={t('nodes.draining.done')}>{t('nodes.draining.doneHint')}</Notice>
            )
          ) : node.cordoned ? (
            <Notice title={t('nodes.pausedTitle')}>{t('nodes.pauseHint')}</Notice>
          ) : null}
          {newVersion && online ? (
            <Notice title={t('nodes.newVersion', { version: newVersion })}>
              {node.desiredAgentVersion ? (
                t('nodes.updating')
              ) : (
                <>
                  <p>{t('nodes.newVersionHint', { version: node.capabilities?.agentVersion ?? '' })}</p>
                  {canChange ? <Button type="button" variant="outline" className="mt-4" disabled={busy} onClick={() => void update()}>{t('nodes.update')}</Button> : null}
                </>
              )}
            </Notice>
          ) : null}
          {!online ? null : diskTotal(node) > 0 ? <DiskCard node={node} canChange={canChange} onChanged={refresh} /> : <LayerCard title={t('home.use')}><NodeUse node={node} /></LayerCard>}
          {online && works ? <SandboxTiers node={node} /> : null}
          <LayerCard flush title={t('nodes.runs')}>
            {resources.length ? <Resources items={resources} /> : <p className="p-(--nx-pad) text-sm text-fg-dim">{t('nodes.runsNothing')}</p>}
          </LayerCard>
        </>
      )}
      <ConfirmDestructiveDialog
        open={emptying}
        onOpenChange={setEmptying}
        title={t('nodes.card.drainTitle')}
        description={t('nodes.card.drainDesc', { name: node.name })}
        consequences={staying.length ? [t('nodes.drainStay', { names: staying.map((item) => item.name).join(', ') })] : undefined}
        actionLabel={t('nodes.card.drain')}
        onConfirm={() => drainNode(node.id, true)}
        success={t('nodes.drainStarted', { name: node.name })}
        onDone={() => {
          changes.emit()
          if (section) navigate(base)
          return refresh()
        }}
      />
    </ResourceWorkspace>
  )
}

function Notice({ title, bad, children }: { title: string; bad?: boolean; children: ReactNode }) {
  return (
    <section role="status" className={`rounded-2xl px-(--nx-pad) py-4 text-sm ${bad ? 'bg-err-wash' : 'bg-hover'}`}>
      <h2 className="mb-1 font-[650] text-fg">{title}</h2>
      <div className="text-fg-dim [overflow-wrap:anywhere]">{children}</div>
    </section>
  )
}

/** The isolation that its sandboxes can have (#342). */
function SandboxTiers({ node }: { node: Node }) {
  const { t } = useLocale()
  const names = ['microvm', 'gvisor', 'container'].filter((tier) => node.sandboxTiers.includes(tier)).map((tier, index) => {
    const name = t(`sandboxes.tier.${tier}` as MessageKey)
    return index && tier !== 'gvisor' ? name.toLowerCase() : name
  })
  const text = names.length > 1 ? t('nodes.sandboxes.and', { first: names.slice(0, -1).join(', '), last: names.at(-1) ?? '' }) : names[0]
  const more = !names.length ? t('nodes.sandboxes.none') : node.sandboxTiers.includes('microvm') ? '' : t(node.capabilities?.kvmLevel ? 'nodes.sandboxes.prepare' : 'nodes.sandboxes.noKvm')
  return (
    <LayerCard title={t('nodes.sandboxes')}>
      {text ? <p className="text-sm">{text}</p> : null}
      {more ? <p className="max-w-[70ch] text-sm text-fg-dim">{more}</p> : null}
    </LayerCard>
  )
}

function Resources({ items }: { items: NodeResource[] }) {
  const { t } = useLocale()
  return (
    <table className="nx-table nx-table--stack">
      <thead>
        <tr>
          <th scope="col">{t('ui.name')}</th>
          <th scope="col">{t('ui.state')}</th>
          <th scope="col">{t('ui.replicas')}</th>
          <th scope="col">{t('nodes.memoryMost')}</th>
          <th scope="col">{t('nodes.whenEmptied')}</th>
        </tr>
      </thead>
      <tbody>
        {items.map((item) => (
          <tr key={`${item.kind}-${item.id}`}>
            <td className="nx-cell-primary"><Link to={resourcePath(item.project_id, item)} className="hover:underline [overflow-wrap:anywhere]">{item.name}</Link></td>
            <td data-label={t('ui.state')}><StatusBadge status={item.status} /></td>
            <td data-label={t('ui.replicas')}>{item.replicas}</td>
            <td data-label={t('nodes.memoryMost')}>{item.memory_mb ? `${item.memory_mb} MB` : '—'}</td>
            <td data-label={t('nodes.whenEmptied')}>{t(item.stays ? 'nodes.stays' : 'nodes.moves')}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}
