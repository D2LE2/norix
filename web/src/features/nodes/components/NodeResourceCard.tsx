import { ChevronRight, Loader2Icon, Pause, Play, Server } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardFooter, CardHeader, CardTitle } from '@/components/ui/card'
import { relativeAge, shortId } from '../../../shared/lib/format'
import type { Node } from '../../../gen/v1/agent_pb'
import { useLocale } from '../../../shared/i18n'
import { scheduleBadge } from '../lib/node-display'
import { StatusBadge } from '../../../shared/ui/StatusBadge'

function Meter({ label, value }: { label: string; value: number }) {
  const pct = Math.min(100, Math.max(0, value))
  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-center justify-between text-xs text-muted-foreground">
        <span>{label}</span>
        <span className="font-mono tabular-nums">{pct.toFixed(0)}%</span>
      </div>
      <div className="h-1.5 overflow-hidden rounded-full bg-muted">
        <div
          className={`h-full rounded-full ${pct > 85 ? 'bg-destructive' : pct > 70 ? 'bg-warn' : 'bg-primary'}`}
          style={{ width: `${pct}%` }}
        />
      </div>
    </div>
  )
}

function memoryUsedPercent(node: Node): number {
  const total = Number(node.capabilities?.memoryTotalMb ?? 0)
  const free = Number(node.memoryFreeMb ?? 0)
  if (total <= 0) return 0
  return Math.min(100, Math.max(0, ((total - free) / total) * 100))
}

export function NodeResourceCard({
  node,
  busy,
  onOpen,
  onCordon,
  onDrainRequest,
}: {
  node: Node
  busy: boolean
  onOpen: () => void
  onCordon: (cordoned: boolean) => void
  onDrainRequest: () => void
}) {
  const { t } = useLocale()
  const status = node.status || 'offline'
  const online = status === 'online'
  const sched = scheduleBadge(t, node)
  const workloadCount = node.reportedWorkloadIds?.length ?? 0
  const subtitle = node.isLocal
    ? t('nodes.localHost')
    : node.capabilities?.hostname || shortId(node.id, 12)

  return (
    <Card size="sm" className="transition-colors hover:ring-foreground/20">
      <CardHeader className="flex flex-row items-start justify-between gap-2">
        <button
          type="button"
          className="flex min-w-0 flex-1 flex-col gap-1 text-left"
          onClick={onOpen}
        >
          <div className="flex items-center gap-2">
            <span
              className={`size-2 shrink-0 rounded-full ${online ? 'bg-ok' : 'bg-muted-foreground/40'}`}
              aria-hidden
            />
            <CardTitle className="truncate">{node.name}</CardTitle>
          </div>
          <p className="truncate text-xs text-muted-foreground">{subtitle}</p>
        </button>
        <StatusBadge status={node.tokenRevoked ? 'failed' : status} label={node.tokenRevoked ? t('nodes.schedule.revoked') : undefined} />
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        <div className="grid grid-cols-2 gap-3">
          <Meter label={t('nodes.card.cpu')} value={Number(node.cpuUsagePercent || 0)} />
          <Meter label={t('nodes.card.memory')} value={memoryUsedPercent(node)} />
        </div>
        <dl className="grid grid-cols-2 gap-x-3 gap-y-1 text-xs">
          <div className="flex justify-between gap-2">
            <dt className="text-muted-foreground">{t('nodes.table.roleZone')}</dt>
            <dd className="truncate font-medium">
              {node.role || 'worker'} · {node.zone || 'default'}
            </dd>
          </div>
          <div className="flex justify-between gap-2">
            <dt className="text-muted-foreground">{t('nodes.table.seen')}</dt>
            <dd className="font-medium">{relativeAge(t, node.lastSeenAt)}</dd>
          </div>
          <div className="flex justify-between gap-2">
            <dt className="text-muted-foreground">{t('nodes.table.schedule')}</dt>
            <dd>
              <Badge variant={sched.variant} className="h-5 px-1.5 text-xs">
                {sched.label}
              </Badge>
            </dd>
          </div>
          <div className="flex justify-between gap-2">
            <dt className="text-muted-foreground">{t('nodes.table.workloads')}</dt>
            <dd className="tabular-nums font-medium">{workloadCount}</dd>
          </div>
        </dl>
      </CardContent>
      <CardFooter className="flex flex-wrap gap-1.5">
        <Button type="button" size="sm" variant="outline" onClick={onOpen}>
          <Server data-icon="inline-start" className="size-3.5" />
          {t('nodes.card.open')}
          <ChevronRight className="size-3.5 opacity-60" />
        </Button>
        {node.cordoned ? (
          <Button
            type="button"
            size="sm"
            variant="secondary"
            disabled={busy}
            onClick={() => onCordon(false)}
          >
            {busy ? <Loader2Icon className="size-3.5 animate-spin" /> : <Play className="size-3.5" />}
            {t('nodes.card.uncordon')}
          </Button>
        ) : (
          <Button
            type="button"
            size="sm"
            variant="secondary"
            disabled={busy || !online}
            onClick={() => onCordon(true)}
          >
            {busy ? <Loader2Icon className="size-3.5 animate-spin" /> : <Pause className="size-3.5" />}
            {t('nodes.card.cordon')}
          </Button>
        )}
        {node.draining ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={onDrainRequest}
          >
            {t('nodes.card.stopDrain')}
          </Button>
        ) : (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={onDrainRequest}
          >
            {t('nodes.card.drain')}
          </Button>
        )}
      </CardFooter>
    </Card>
  )
}
