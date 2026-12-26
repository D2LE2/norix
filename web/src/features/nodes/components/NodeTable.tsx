import { Link } from 'react-router-dom'
import { Server } from 'lucide-react'
import type { Node } from '../../../gen/v1/agent_pb'
import { useLocale } from '../../../shared/i18n'
import { relativeAge } from '../../../shared/lib/format'
import { StatusBadge } from '../../../shared/ui/StatusBadge'
import { nodeState } from '../lib/node-state'

/** The nodes of Home and of their own page (#297, #301). */
export function NodeTable({ nodes }: { nodes: Node[] }) {
  const { t } = useLocale()
  return (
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
          const state = nodeState(node)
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
                {node.status === 'online' ? <NodeUse node={node} /> : <span className="text-sm">{t('home.seen', { when: relativeAge(t, node.lastSeenAt) })}</span>}
              </td>
              <td data-label={t('ui.state')}>
                <StatusBadge status={state} label={state === 'failed' ? t('nodes.schedule.revoked') : undefined} />
              </td>
            </tr>
          )
        })}
      </tbody>
    </table>
  )
}

export function NodeUse({ node }: { node: Node }) {
  const { t } = useLocale()
  const total = Number(node.capabilities?.memoryTotalMb ?? 0)
  return (
    <div className="grid w-full max-w-72 gap-1 max-sm:max-w-52">
      <Use label={t('ui.cpu')} percent={node.cpuUsagePercent} />
      {total > 0 ? <Use label={t('ui.memory')} percent={((total - Number(node.memoryFreeMb)) / total) * 100} /> : null}
    </div>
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
