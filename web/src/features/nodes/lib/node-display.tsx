import { statusBadgeVariant } from '../../../shared/ui/status-badge'
import { relativeAge, shortId } from '../../../shared/lib/format'
import { useLocale, type TFn } from '../../../shared/i18n'
import type { Node } from '../../../gen/v1/agent_pb'

export function nodeStatusVariant(status: string): 'default' | 'secondary' | 'outline' | 'destructive' {
  return statusBadgeVariant(status === 'online' ? 'online' : 'offline')
}

export function scheduleBadge(t: TFn, node: Node): {
  label: string
  variant: 'default' | 'secondary' | 'destructive' | 'outline'
} {
  if (node.tokenRevoked) return { label: t('nodes.schedule.revoked'), variant: 'destructive' }
  if (node.draining) return { label: t('ui.status.draining'), variant: 'secondary' }
  if (node.cordoned) return { label: t('ui.status.cordoned'), variant: 'destructive' }
  return { label: t('nodes.schedule.ok'), variant: 'default' }
}

export function nodeFleetStatusLabel(t: TFn, node: Node): string {
  if (node.tokenRevoked) return t('nodes.schedule.revoked')
  return t(node.status === 'online' ? 'ui.status.online' : 'ui.status.offline')
}

export function NodeDetailFields({
  selected,
  controlPlaneVersion,
}: {
  selected: Node
  controlPlaneVersion: string
}) {
  const { t } = useLocale()
  return (
    <>
      <div>
        <dt className="text-muted-foreground">ID</dt>
        <dd className="font-mono text-xs">{shortId(selected.id, 16)}</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">{t('nodes.roleZone')}</dt>
        <dd>
          {selected.role || 'worker'} · {selected.zone || 'default'}
        </dd>
      </div>
      <div>
        <dt className="text-muted-foreground">{t('nodes.table.schedule')}</dt>
        <dd>
          {scheduleBadge(t, selected).label}
        </dd>
      </div>
      <div>
        <dt className="text-muted-foreground">{t('nodes.seen')}</dt>
        <dd>{relativeAge(t, selected.lastSeenAt)}</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">{t('nodes.agentVersion')}</dt>
        <dd className="font-mono text-xs">{selected.capabilities?.agentVersion || '—'}</dd>
      </div>
      {selected.desiredAgentVersion ? (
        <div>
          <dt className="text-muted-foreground">{t('nodes.agentNext')}</dt>
          <dd className="font-mono text-xs">{selected.desiredAgentVersion}</dd>
        </div>
      ) : null}
      {selected.isLocal && controlPlaneVersion ? (
        <div>
          <dt className="text-muted-foreground">{t('nodes.panelVersion')}</dt>
          <dd className="font-mono text-xs">{controlPlaneVersion}</dd>
        </div>
      ) : null}
      <div>
        <dt className="text-muted-foreground">{t('nodes.hostname')}</dt>
        <dd>{selected.capabilities?.hostname || '—'}</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">{t('nodes.size')}</dt>
        <dd>
          {selected.capabilities?.cpuCores ?? 0}c · {String(selected.capabilities?.memoryTotalMb ?? 0)} MB
        </dd>
      </div>
      <div>
        <dt className="text-muted-foreground">{t('nodes.cpuUse')}</dt>
        <dd>{Number(selected.cpuUsagePercent || 0).toFixed(1)}%</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">{t('ui.freeMemory')}</dt>
        <dd>{String(selected.memoryFreeMb || 0)} MB</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">Docker</dt>
        <dd>{selected.capabilities?.dockerSocket ? t('ui.yes') : t('ui.no')}</dd>
      </div>
      <div>
        <dt className="text-muted-foreground">KVM</dt>
        <dd>{selected.capabilities?.kvmLevel ?? 0}</dd>
      </div>
      {!selected.isLocal ? (
        <>
          <div>
            <dt className="text-muted-foreground">{t('nodes.keyChange')}</dt>
            <dd>{selected.credentialRotatePending ? t('nodes.keySoon') : t('nodes.keyNone')}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">{t('nodes.cert.short')}</dt>
            <dd>{selected.clientCertConfigured ? t('nodes.cert.set') : t('nodes.cert.unset')}</dd>
          </div>
        </>
      ) : null}
    </>
  )
}